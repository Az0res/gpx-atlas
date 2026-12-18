package tiles

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Az0res/gpx-atlas/internal/config"
	"github.com/Az0res/gpx-atlas/internal/db"
	"github.com/Az0res/gpx-atlas/internal/geo"
)

type Service struct {
	cfg    *config.Config
	store  *db.Store
	client *http.Client

	demMu    sync.RWMutex
	demCache map[string]image.Image // small in-mem cache of decoded DEM tiles

	emptyPNG []byte
}

func New(cfg *config.Config, store *db.Store) *Service {
	empty := image.NewNRGBA(image.Rect(0, 0, 256, 256))
	var buf bytes.Buffer
	_ = png.Encode(&buf, empty)
	return &Service{
		cfg:      cfg,
		store:    store,
		client:   &http.Client{Timeout: 15 * time.Second},
		demCache: make(map[string]image.Image),
		emptyPNG: buf.Bytes(),
	}
}

// --- Cached Regional Topo Map Tile Proxy (Scandinavia: Norway Kartverket, Sweden Lantmäteriet, Finland MML) ---

func (s *Service) GetRegionalMapTile(provider string, z, x, y int) ([]byte, string, error) {
	if z < 0 || z > 18 {
		return nil, "", fmt.Errorf("zoom out of range")
	}
	maxTile := 1 << z
	if x < 0 || x >= maxTile || y < 0 || y >= maxTile {
		return nil, "", fmt.Errorf("tile out of range")
	}

	var upstream string
	switch provider {
	case "norway-topo":
		upstream = fmt.Sprintf("https://cache.kartverket.no/v1/wmts/1.0.0/topo/default/webmercator/%d/%d/%d.png", z, y, x)
	case "norway-raster":
		upstream = fmt.Sprintf("https://cache.kartverket.no/v1/wmts/1.0.0/toporaster/default/webmercator/%d/%d/%d.png", z, y, x)
	case "sweden-topo":
		upstream = fmt.Sprintf("https://minkarta.lantmateriet.se/map/topowebbcache/?layer=topowebb&style=default&tilematrixset=3857&Service=WMTS&Request=GetTile&Version=1.0.0&Format=image/png&TileMatrix=%d&TileCol=%d&TileRow=%d", z, x, y)
	case "finland-topo":
		if s.cfg.MMLAPIKey == "" {
			return nil, "", fmt.Errorf("MML_API_KEY not configured for official Finland Maanmittauslaitos topo")
		}
		upstream = fmt.Sprintf("https://avoin-karttakuva.maanmittauslaitos.fi/avoin/wmts/1.0.0/maastokartta/default/WGS84_Pseudo-Mercator/%d/%d/%d.png?api-key=%s", z, y, x, s.cfg.MMLAPIKey)
	default:
		return nil, "", fmt.Errorf("unknown map provider %q", provider)
	}

	diskPath := filepath.Join(s.cfg.CacheDir, "maps", provider, strconv.Itoa(z), strconv.Itoa(x), fmt.Sprintf("%d.png", y))
	if info, err := os.Stat(diskPath); err == nil && time.Since(info.ModTime()) < 30*24*time.Hour {
		if raw, err := os.ReadFile(diskPath); err == nil && len(raw) > 0 {
			return raw, "image/png", nil
		}
	}

	req, err := http.NewRequest("GET", upstream, nil)
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("User-Agent", s.cfg.UserAgent)
	resp, err := s.client.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusNoContent {
		return s.emptyPNG, "image/png", nil
	}
	if resp.StatusCode != http.StatusOK {
		return nil, "", fmt.Errorf("upstream %s status %d", provider, resp.StatusCode)
	}
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, "", err
	}
	if err := os.MkdirAll(filepath.Dir(diskPath), 0o755); err == nil {
		_ = os.WriteFile(diskPath, raw, 0o644)
	}
	ct := resp.Header.Get("Content-Type")
	if ct == "" {
		ct = "image/png"
	}
	return raw, ct, nil
}

// --- Terrarium DEM Tiles & Elevation Sampler ---

func (s *Service) GetDEMTileBytes(z, x, y int) ([]byte, error) {
	if z < 0 || z > 15 {
		return nil, fmt.Errorf("dem zoom out of range")
	}
	maxTile := 1 << z
	if x < 0 || x >= maxTile || y < 0 || y >= maxTile {
		return nil, fmt.Errorf("dem tile out of range")
	}

	diskPath := filepath.Join(s.cfg.CacheDir, "dem", strconv.Itoa(z), strconv.Itoa(x), fmt.Sprintf("%d.png", y))
	if raw, err := os.ReadFile(diskPath); err == nil && len(raw) > 0 {
		return raw, nil
	}

	u := s.cfg.DEMTileURL
	u = strings.ReplaceAll(u, "{z}", strconv.Itoa(z))
	u = strings.ReplaceAll(u, "{x}", strconv.Itoa(x))
	u = strings.ReplaceAll(u, "{y}", strconv.Itoa(y))

	req, err := http.NewRequest("GET", u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", s.cfg.UserAgent)
	resp, err := s.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("dem upstream status %d", resp.StatusCode)
	}
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}

	if err := os.MkdirAll(filepath.Dir(diskPath), 0o755); err == nil {
		_ = os.WriteFile(diskPath, raw, 0o644)
	}
	return raw, nil
}

func (s *Service) getDecodedDEMTile(z, x, y int) (image.Image, error) {
	key := fmt.Sprintf("%d/%d/%d", z, x, y)
	s.demMu.RLock()
	if img, ok := s.demCache[key]; ok {
		s.demMu.RUnlock()
		return img, nil
	}
	s.demMu.RUnlock()

	raw, err := s.GetDEMTileBytes(z, x, y)
	if err != nil {
		return nil, err
	}
	img, err := png.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}

	s.demMu.Lock()
	if len(s.demCache) > 64 {
		// Simple eviction
		s.demCache = make(map[string]image.Image)
	}
	s.demCache[key] = img
	s.demMu.Unlock()
	return img, nil
}

// SampleElevations fills missing elevations (or overwrites if force=true) using cached z=12 Terrarium DEM tiles.
func (s *Service) SampleElevations(pts []geo.Point, force bool) []geo.Point {
	const z = 12
	out := make([]geo.Point, len(pts))
	copy(out, pts)

	for i := range out {
		if out[i].HasEle && !force {
			continue
		}
		txF, tyF := latLonToTileFloat(out[i].Lat, out[i].Lon, z)
		tx, ty := int(math.Floor(txF)), int(math.Floor(tyF))
		img, err := s.getDecodedDEMTile(z, tx, ty)
		if err != nil {
			continue
		}
		pxF := (txF - float64(tx)) * 256.0
		pyF := (tyF - float64(ty)) * 256.0
		ele := sampleBilinearTerrarium(img, pxF, pyF)
		if !math.IsNaN(ele) && ele > -500 && ele < 9000 {
			out[i].Ele = math.Round(ele*10) / 10
			out[i].HasEle = true
		}
	}
	return out
}

func sampleBilinearTerrarium(img image.Image, pxF, pyF float64) float64 {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w == 0 || h == 0 {
		return math.NaN()
	}
	x0 := int(math.Floor(pxF))
	y0 := int(math.Floor(pyF))
	dx := pxF - float64(x0)
	dy := pyF - float64(y0)
	x1 := x0 + 1
	y1 := y0 + 1
	clamp := func(v, lo, hi int) int {
		if v < lo {
			return lo
		}
		if v > hi {
			return hi
		}
		return v
	}
	x0, x1 = clamp(x0, 0, w-1), clamp(x1, 0, w-1)
	y0, y1 = clamp(y0, 0, h-1), clamp(y1, 0, h-1)

	e00 := decodeTerrariumPixel(img.At(b.Min.X+x0, b.Min.Y+y0))
	e10 := decodeTerrariumPixel(img.At(b.Min.X+x1, b.Min.Y+y0))
	e01 := decodeTerrariumPixel(img.At(b.Min.X+x0, b.Min.Y+y1))
	e11 := decodeTerrariumPixel(img.At(b.Min.X+x1, b.Min.Y+y1))

	top := e00*(1-dx) + e10*dx
	bot := e01*(1-dx) + e11*dx
	return top*(1-dy) + bot*dy
}

func decodeTerrariumPixel(c color.Color) float64 {
	r, g, b, _ := c.RGBA()
	rf := float64(r >> 8)
	gf := float64(g >> 8)
	bf := float64(b >> 8)
	return (rf*256.0 + gf + bf/256.0) - 32768.0
}

// --- Google Timeline PNG Heatmap Tile Renderer ---

func (s *Service) RenderTimelineTile(z, x, y int) ([]byte, error) {
	if z < 0 || z > 18 {
		return s.emptyPNG, nil
	}
	minLon, maxLon, minLat, maxLat := tileToBBox(z, x, y, 0.08)
	segs, err := s.store.QueryTimelineBBox(minLon, maxLon, minLat, maxLat, 180000)
	if err != nil {
		return nil, err
	}
	if len(segs) == 0 {
		return s.emptyPNG, nil
	}

	const size = 256
	const pad = 6
	const gridW = size + pad*2
	heat := make([]float32, gridW*gridW)

	scale := float64(uint64(1) << uint(z))
	originX := float64(x) * float64(size)
	originY := float64(y) * float64(size)

	toPixel := func(lat, lon float64) (float64, float64) {
		px := ((lon+180.0)/360.0)*scale*size - originX + pad
		latRad := lat * math.Pi / 180.0
		py := ((1.0-math.Log(math.Tan(latRad)+1.0/math.Cos(latRad))/math.Pi)/2.0)*scale*size - originY + pad
		return px, py
	}

	stamp := func(px, py float64, weight float32) {
		ix, iy := int(math.Round(px)), int(math.Round(py))
		if ix < 0 || ix >= gridW || iy < 0 || iy >= gridW {
			return
		}
		heat[iy*gridW+ix] += weight
	}

	for _, seg := range segs {
		x1, y1 := toPixel(seg.Lat1, seg.Lon1)
		x2, y2 := toPixel(seg.Lat2, seg.Lon2)

		dx := x2 - x1
		dy := y2 - y1
		dist := math.Hypot(dx, dy)
		if dist < 1.0 {
			stamp(x1, y1, 1.0)
			continue
		}
		// Clip very long lines roughly to tile bounds before stepping
		if (x1 < -pad && x2 < -pad) || (x1 > gridW+pad && x2 > gridW+pad) ||
			(y1 < -pad && y2 < -pad) || (y1 > gridW+pad && y2 > gridW+pad) {
			continue
		}
		steps := int(math.Ceil(dist))
		if steps > 1024 {
			steps = 1024
		}
		for i := 0; i <= steps; i++ {
			t := float64(i) / float64(steps)
			px := x1 + dx*t
			py := y1 + dy*t
			if px >= 0 && px < gridW && py >= 0 && py < gridW {
				heat[int(py)*gridW+int(px)] += 0.65
			}
		}
	}

	// Fast separable Gaussian blur for smooth heatmap glow
	radius := 3
	if z >= 12 {
		radius = 4
	}
	blurred := separableBlur(heat, gridW, gridW, radius)

	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	// Zoom-adaptive normalization so low zoom doesn't blow out and high zoom stays visible
	gain := 1.8
	if z <= 6 {
		gain = 0.6
	} else if z <= 10 {
		gain = 1.1
	}

	for py := 0; py < size; py++ {
		for px := 0; px < size; px++ {
			v := float64(blurred[(py+pad)*gridW+(px+pad)])
			if v < 0.04 {
				continue
			}
			t := math.Log1p(v*gain) / math.Log1p(18.0)
			if t > 1.0 {
				t = 1.0
			}
			c := heatPalette(t)
			img.SetNRGBA(px, py, c)
		}
	}

	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func separableBlur(src []float32, w, h, radius int) []float32 {
	kernel := make([]float32, radius*2+1)
	sigma := float64(radius) / 2.0
	var sum float64
	for i := -radius; i <= radius; i++ {
		v := math.Exp(-float64(i*i) / (2 * sigma * sigma))
		kernel[i+radius] = float32(v)
		sum += v
	}
	for i := range kernel {
		kernel[i] /= float32(sum)
	}

	tmp := make([]float32, w*h)
	for y := 0; y < h; y++ {
		row := y * w
		for x := 0; x < w; x++ {
			var acc float32
			for k := -radius; k <= radius; k++ {
				nx := x + k
				if nx >= 0 && nx < w {
					acc += src[row+nx] * kernel[k+radius]
				}
			}
			tmp[row+x] = acc
		}
	}

	dst := make([]float32, w*h)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			var acc float32
			for k := -radius; k <= radius; k++ {
				ny := y + k
				if ny >= 0 && ny < h {
					acc += tmp[ny*w+x] * kernel[k+radius]
				}
			}
			dst[y*w+x] = acc
		}
	}
	return dst
}

// heatPalette maps [0..1] to a clean transparent -> crimson -> orange -> bright gold heatmap color.
func heatPalette(t float64) color.NRGBA {
	alpha := uint8(math.Min(230, 45+t*205))
	switch {
	case t < 0.35:
		u := t / 0.35
		return color.NRGBA{
			R: uint8(180 + u*65),
			G: uint8(20 + u*45),
			B: uint8(90 - u*55),
			A: alpha,
		}
	case t < 0.7:
		u := (t - 0.35) / 0.35
		return color.NRGBA{
			R: uint8(245 + u*10),
			G: uint8(65 + u*120),
			B: uint8(35 - u*20),
			A: alpha,
		}
	default:
		u := (t - 0.7) / 0.3
		return color.NRGBA{
			R: 255,
			G: uint8(185 + u*65),
			B: uint8(15 + u*165),
			A: alpha,
		}
	}
}

func latLonToTileFloat(lat, lon float64, z int) (float64, float64) {
	n := math.Exp2(float64(z))
	x := (lon + 180.0) / 360.0 * n
	latRad := lat * math.Pi / 180.0
	y := (1.0 - math.Log(math.Tan(latRad)+1.0/math.Cos(latRad))/math.Pi) / 2.0 * n
	return x, y
}

func tileToBBox(z, x, y int, padFrac float64) (minLon, maxLon, minLat, maxLat float64) {
	n := math.Exp2(float64(z))
	xMin := float64(x) - padFrac
	xMax := float64(x+1) + padFrac
	yMin := float64(y) - padFrac
	yMax := float64(y+1) + padFrac

	minLon = xMin/n*360.0 - 180.0
	maxLon = xMax/n*360.0 - 180.0

	latFromY := func(yf float64) float64 {
		rad := math.Atan(math.Sinh(math.Pi * (1.0 - 2.0*yf/n)))
		return rad * 180.0 / math.Pi
	}
	maxLat = latFromY(yMin)
	minLat = latFromY(yMax)
	return
}

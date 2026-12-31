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
	"github.com/Az0res/gpx-atlas/internal/diskcache"
	"github.com/Az0res/gpx-atlas/internal/geo"
)

type inflightTile struct {
	done chan struct{}
	data []byte
	ct   string
	err  error
}

type Service struct {
	cfg      *config.Config
	pruner   *diskcache.Pruner
	client   *http.Client
	demCache *diskcache.LRU[string, image.Image]
	emptyPNG []byte

	sfMu     sync.Mutex
	inflight map[string]*inflightTile
}

func New(cfg *config.Config, pruner *diskcache.Pruner) *Service {
	empty := image.NewNRGBA(image.Rect(0, 0, 256, 256))
	var buf bytes.Buffer
	_ = png.Encode(&buf, empty)
	return &Service{
		cfg:      cfg,
		pruner:   pruner,
		client:   &http.Client{Timeout: 15 * time.Second},
		demCache: diskcache.NewLRU[string, image.Image](64),
		emptyPNG: buf.Bytes(),
		inflight: make(map[string]*inflightTile),
	}
}

// singleflight deduplicates concurrent upstream fetches for the exact same tile key.
func (s *Service) singleflight(key string, fn func() ([]byte, string, error)) ([]byte, string, error) {
	s.sfMu.Lock()
	if c, ok := s.inflight[key]; ok {
		s.sfMu.Unlock()
		<-c.done
		return c.data, c.ct, c.err
	}
	c := &inflightTile{done: make(chan struct{})}
	s.inflight[key] = c
	s.sfMu.Unlock()

	c.data, c.ct, c.err = fn()
	close(c.done)

	s.sfMu.Lock()
	delete(s.inflight, key)
	s.sfMu.Unlock()
	return c.data, c.ct, c.err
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
	if raw, err := os.ReadFile(diskPath); err == nil && len(raw) > 0 {
		return raw, "image/png", nil
	}

	sfKey := fmt.Sprintf("map:%s:%d/%d/%d", provider, z, x, y)
	return s.singleflight(sfKey, func() ([]byte, string, error) {
		if raw, err := os.ReadFile(diskPath); err == nil && len(raw) > 0 {
			return raw, "image/png", nil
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
		if err := diskcache.WriteAtomic(diskPath, raw); err == nil {
			s.pruner.NotifyWrite(int64(len(raw)))
		}
		ct := resp.Header.Get("Content-Type")
		if ct == "" {
			ct = "image/png"
		}
		return raw, ct, nil
	})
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

	sfKey := fmt.Sprintf("dem:%d/%d/%d", z, x, y)
	raw, _, err := s.singleflight(sfKey, func() ([]byte, string, error) {
		if raw, err := os.ReadFile(diskPath); err == nil && len(raw) > 0 {
			return raw, "image/png", nil
		}
		u := s.cfg.DEMTileURL
		u = strings.ReplaceAll(u, "{z}", strconv.Itoa(z))
		u = strings.ReplaceAll(u, "{x}", strconv.Itoa(x))
		u = strings.ReplaceAll(u, "{y}", strconv.Itoa(y))

		req, err := http.NewRequest("GET", u, nil)
		if err != nil {
			return nil, "", err
		}
		req.Header.Set("User-Agent", s.cfg.UserAgent)
		resp, err := s.client.Do(req)
		if err != nil {
			return nil, "", err
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return nil, "", fmt.Errorf("dem upstream status %d", resp.StatusCode)
		}
		raw, err := io.ReadAll(resp.Body)
		if err != nil {
			return nil, "", err
		}
		if err := diskcache.WriteAtomic(diskPath, raw); err == nil {
			s.pruner.NotifyWrite(int64(len(raw)))
		}
		return raw, "image/png", nil
	})
	return raw, err
}

func (s *Service) getDecodedDEMTile(z, x, y int) (image.Image, error) {
	key := fmt.Sprintf("%d/%d/%d", z, x, y)
	if img, ok := s.demCache.Get(key); ok {
		return img, nil
	}

	raw, err := s.GetDEMTileBytes(z, x, y)
	if err != nil {
		return nil, err
	}
	img, err := png.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	s.demCache.Set(key, img)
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

func latLonToTileFloat(lat, lon float64, z int) (float64, float64) {
	n := math.Exp2(float64(z))
	x := (lon + 180.0) / 360.0 * n
	latRad := lat * math.Pi / 180.0
	y := (1.0 - math.Log(math.Tan(latRad)+1.0/math.Cos(latRad))/math.Pi) / 2.0 * n
	return x, y
}

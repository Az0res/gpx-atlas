package pois

import (
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Az0res/gpx-atlas/internal/config"
	"github.com/Az0res/gpx-atlas/internal/db"
)

type POI struct {
	ID       string  `json:"id"`
	Name     string  `json:"name"`
	Desc     string  `json:"desc,omitempty"`
	Category string  `json:"category"`
	Lat      float64 `json:"lat"`
	Lon      float64 `json:"lon"`
	Ele      float64 `json:"ele,omitempty"`
	HasEle   bool    `json:"has_ele,omitempty"`
	Source   string  `json:"source"` // "osm" | "archive"
}

type Service struct {
	cfg    *config.Config
	store  *db.Store
	client *http.Client
}

func New(cfg *config.Config, store *db.Store) *Service {
	return &Service{
		cfg:    cfg,
		store:  store,
		client: &http.Client{Timeout: 25 * time.Second},
	}
}

var categoryFilters = map[string][]string{
	"water":   {`["amenity"="drinking_water"]`, `["natural"="spring"]`, `["amenity"="water_point"]`},
	"camp":    {`["tourism"="camp_site"]`, `["tourism"="camp_pitch"]`},
	"hut":     {`["tourism"="alpine_hut"]`, `["tourism"="wilderness_hut"]`, `["amenity"="shelter"]`, `["tourism"="chalet"]`},
	"food":    {`["shop"="supermarket"]`, `["shop"="bakery"]`, `["shop"="convenience"]`, `["amenity"="restaurant"]`, `["amenity"="cafe"]`},
	"peak":    {`["natural"="peak"]`, `["natural"="saddle"]`, `["mountain_pass"="yes"]`},
	"parking": {`["amenity"="parking"]`, `["railway"="station"]`, `["railway"="halt"]`},
	"bike":    {`["shop"="bicycle"]`, `["amenity"="bicycle_repair_station"]`},
}

func (s *Service) Query(categories []string, minLon, maxLon, minLat, maxLat float64, includeOSM, includeArchive bool) ([]POI, string, error) {
	var out []POI
	var notice string

	if includeArchive {
		wpts, err := s.store.ListWaypoints(categories, nil, nil, true, minLon, maxLon, minLat, maxLat)
		if err == nil {
			for _, w := range wpts {
				out = append(out, POI{
					ID:       fmt.Sprintf("wpt-%d", w.ID),
					Name:     w.Name,
					Desc:     w.Desc,
					Category: w.Category,
					Lat:      w.Lat,
					Lon:      w.Lon,
					Ele:      w.Ele,
					HasEle:   w.HasEle,
					Source:   "archive",
				})
			}
		}
	}

	if includeOSM && len(categories) > 0 {
		// Prevent huge planet-scale Overpass queries when zoomed way out
		if (maxLon-minLon) > 1.2 || (maxLat-minLat) > 0.9 {
			notice = "Zoom in further to load OpenStreetMap POIs (showing archived waypoints only)"
			return out, notice, nil
		}
		osmPOIs, err := s.queryOverpassCached(categories, minLon, maxLon, minLat, maxLat)
		if err != nil {
			notice = fmt.Sprintf("OSM Overpass unavailable: %v", err)
		} else {
			out = append(out, osmPOIs...)
		}
	}

	return out, notice, nil
}

func (s *Service) queryOverpassCached(categories []string, minLon, maxLon, minLat, maxLat float64) ([]POI, error) {
	// Snap bbox outward to 0.05 deg grid (~5km) for high cache hit rate while panning
	snapFloor := func(v float64) float64 { return math.Floor(v*20.0) / 20.0 }
	snapCeil := func(v float64) float64 { return math.Ceil(v*20.0) / 20.0 }
	sMinLat, sMaxLat := snapFloor(minLat), snapCeil(maxLat)
	sMinLon, sMaxLon := snapFloor(minLon), snapCeil(maxLon)

	sortedCats := append([]string(nil), categories...)
	sort.Strings(sortedCats)

	keyStr := fmt.Sprintf("%s|%.2f,%.2f,%.2f,%.2f", strings.Join(sortedCats, ","), sMinLat, sMinLon, sMaxLat, sMaxLon)
	h := sha1.Sum([]byte(keyStr))
	cachePath := filepath.Join(s.cfg.CacheDir, "pois", hex.EncodeToString(h[:])+".json")

	if info, err := os.Stat(cachePath); err == nil && time.Since(info.ModTime()) < 7*24*time.Hour {
		if raw, err := os.ReadFile(cachePath); err == nil {
			var cached []POI
			if json.Unmarshal(raw, &cached) == nil {
				return filterBBox(cached, minLon, maxLon, minLat, maxLat), nil
			}
		}
	}

	bbox := fmt.Sprintf("%.4f,%.4f,%.4f,%.4f", sMinLat, sMinLon, sMaxLat, sMaxLon)
	var clauses []string
	for _, cat := range sortedCats {
		for _, f := range categoryFilters[cat] {
			clauses = append(clauses, fmt.Sprintf("nwr%s(%s);", f, bbox))
		}
	}
	if len(clauses) == 0 {
		return nil, nil
	}

	query := fmt.Sprintf("[out:json][timeout:18];(%s);out center 350;", strings.Join(clauses, ""))
	form := url.Values{}
	form.Set("data", query)

	req, err := http.NewRequest("POST", s.cfg.OverpassURL, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("User-Agent", s.cfg.UserAgent)

	resp, err := s.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("status %d", resp.StatusCode)
	}
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}

	var ov struct {
		Elements []struct {
			Type   string            `json:"type"`
			ID     int64             `json:"id"`
			Lat    float64           `json:"lat"`
			Lon    float64           `json:"lon"`
			Center *struct {
				Lat float64 `json:"lat"`
				Lon float64 `json:"lon"`
			} `json:"center"`
			Tags map[string]string `json:"tags"`
		} `json:"elements"`
	}
	if err := json.Unmarshal(raw, &ov); err != nil {
		return nil, err
	}

	var pois []POI
	for _, el := range ov.Elements {
		lat, lon := el.Lat, el.Lon
		if el.Center != nil {
			lat, lon = el.Center.Lat, el.Center.Lon
		}
		if lat == 0 && lon == 0 {
			continue
		}
		cat := classifyOSMTags(el.Tags)
		name := el.Tags["name"]
		if name == "" {
			name = defaultOSMName(el.Tags, cat)
		}
		desc := buildOSMDesc(el.Tags)
		p := POI{
			ID:       fmt.Sprintf("osm-%s-%d", el.Type, el.ID),
			Name:     name,
			Desc:     desc,
			Category: cat,
			Lat:      lat,
			Lon:      lon,
			Source:   "osm",
		}
		if eleStr := el.Tags["ele"]; eleStr != "" {
			clean := strings.TrimSpace(strings.TrimSuffix(eleStr, "m"))
			if v, err := strconv.ParseFloat(clean, 64); err == nil {
				p.Ele = v
				p.HasEle = true
			}
		}
		pois = append(pois, p)
	}

	if encoded, err := json.Marshal(pois); err == nil {
		_ = os.WriteFile(cachePath, encoded, 0o644)
	}
	return filterBBox(pois, minLon, maxLon, minLat, maxLat), nil
}

func filterBBox(pois []POI, minLon, maxLon, minLat, maxLat float64) []POI {
	out := make([]POI, 0, len(pois))
	for _, p := range pois {
		if p.Lon >= minLon && p.Lon <= maxLon && p.Lat >= minLat && p.Lat <= maxLat {
			out = append(out, p)
		}
	}
	return out
}

func classifyOSMTags(tags map[string]string) string {
	switch {
	case tags["amenity"] == "drinking_water" || tags["natural"] == "spring" || tags["amenity"] == "water_point":
		return "water"
	case tags["tourism"] == "camp_site" || tags["tourism"] == "camp_pitch":
		return "camp"
	case tags["tourism"] == "alpine_hut" || tags["tourism"] == "wilderness_hut" || tags["amenity"] == "shelter" || tags["tourism"] == "chalet":
		return "hut"
	case tags["shop"] == "bicycle" || tags["amenity"] == "bicycle_repair_station":
		return "bike"
	case tags["shop"] == "supermarket" || tags["shop"] == "bakery" || tags["shop"] == "convenience" || tags["amenity"] == "restaurant" || tags["amenity"] == "cafe":
		return "food"
	case tags["natural"] == "peak" || tags["natural"] == "saddle" || tags["mountain_pass"] == "yes":
		return "peak"
	case tags["amenity"] == "parking" || tags["railway"] == "station" || tags["railway"] == "halt":
		return "parking"
	default:
		return "note"
	}
}

func defaultOSMName(tags map[string]string, cat string) string {
	for _, k := range []string{"tourism", "amenity", "natural", "shop", "railway"} {
		if v := tags[k]; v != "" {
			return strings.ReplaceAll(strings.Title(strings.ReplaceAll(v, "_", " ")), "  ", " ")
		}
	}
	return strings.Title(cat)
}

func buildOSMDesc(tags map[string]string) string {
	var parts []string
	if v := tags["opening_hours"]; v != "" {
		parts = append(parts, "Hours: "+v)
	}
	if v := tags["website"]; v != "" {
		parts = append(parts, v)
	}
	if v := tags["fee"]; v != "" {
		parts = append(parts, "Fee: "+v)
	}
	if v := tags["drinking_water"]; v != "" {
		parts = append(parts, "Drinking water: "+v)
	}
	return strings.Join(parts, " · ")
}

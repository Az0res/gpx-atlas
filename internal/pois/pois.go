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
	"unicode"

	"github.com/Az0res/gpx-atlas/internal/config"
	"github.com/Az0res/gpx-atlas/internal/db"
	"github.com/Az0res/gpx-atlas/internal/diskcache"
	"github.com/Az0res/gpx-atlas/internal/geo"
	"github.com/Az0res/gpx-atlas/internal/gpxio"
)

type POI struct {
	ID        string  `json:"id"`
	Name      string  `json:"name"`
	Desc      string  `json:"desc,omitempty"`
	Category  string  `json:"category"`
	Icon      string  `json:"icon"`
	POIType   string  `json:"poi_type,omitempty"`
	Lat       float64 `json:"lat"`
	Lon       float64 `json:"lon"`
	Ele       float64 `json:"ele,omitempty"`
	HasEle    bool    `json:"has_ele,omitempty"`
	Source    string  `json:"source"` // "osm" | "archive"
	DistanceM float64 `json:"distance_m,omitempty"`
}

type Service struct {
	cfg          *config.Config
	store        *db.Store
	pruner       *diskcache.Pruner
	client       *http.Client
	nearbyClient *http.Client
}

func New(cfg *config.Config, store *db.Store) *Service {
	return &Service{
		cfg:          cfg,
		store:        store,
		client:       &http.Client{Timeout: 25 * time.Second},
		nearbyClient: &http.Client{Timeout: 10 * time.Second},
	}
}

func (s *Service) SetPruner(p *diskcache.Pruner) {
	s.pruner = p
}

var categoryFilters = map[string][]string{
	"water":   {`["amenity"="drinking_water"]`, `["natural"="spring"]`, `["amenity"="water_point"]`},
	"camp":    {`["tourism"="camp_site"]`, `["tourism"="camp_pitch"]`},
	"hut":     {`["tourism"="alpine_hut"]`, `["tourism"="wilderness_hut"]`, `["amenity"="shelter"]`, `["tourism"="lean_to"]`, `["tourism"="chalet"]`},
	"food":    {`["shop"="supermarket"]`, `["shop"="bakery"]`, `["shop"="convenience"]`, `["amenity"="restaurant"]`, `["amenity"="cafe"]`},
	"peak":    {`["natural"="peak"]`, `["natural"="saddle"]`, `["mountain_pass"="yes"]`, `["tourism"="viewpoint"]`},
	"parking": {`["amenity"="parking"]`, `["railway"="station"]`, `["railway"="halt"]`, `["highway"="bus_stop"]`},
	"bike":    {`["shop"="bicycle"]`, `["amenity"="bicycle_repair_station"]`},
}

func (s *Service) Query(categories []string, minLon, maxLon, minLat, maxLat float64, includeOSM, includeArchive bool) ([]POI, string, error) {
	var out []POI
	var notice string

	if includeArchive {
		wpts, err := s.store.ListWaypoints(categories, nil, nil, true, minLon, maxLon, minLat, maxLat)
		if err == nil {
			for _, w := range wpts {
				icon := gpxio.NormalizeIcon(w.Icon, w.Category)
				out = append(out, POI{
					ID:       fmt.Sprintf("wpt-%d", w.ID),
					Name:     w.Name,
					Desc:     w.Desc,
					Category: gpxio.CategoryForIcon(icon),
					Icon:     icon,
					POIType:  "Saved Waypoint",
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

type cachedNearbyPOI struct {
	POI
	HasExplicitName bool `json:"has_explicit_name,omitempty"`
	IsPlaceOnly     bool `json:"is_place_only,omitempty"`
	IsAdventure     bool `json:"is_adventure,omitempty"`
}

// QueryNearby finds the closest POIs (OSM + saved archive waypoints) within radiusM meters of (lat, lon).
// When autoExpand is true and fewer than limit POIs are found within radiusM (and radiusM < 1000),
// it automatically widens the search up to 1000m (e.g. for remote wilderness trails) and returns effectiveRadiusM.
func (s *Service) QueryNearby(lat, lon, radiusM float64, limit int, excludeWptID int64, autoExpand bool) ([]POI, float64, string, error) {
	if radiusM <= 0 {
		radiusM = 500
	}
	if radiusM < 50 {
		radiusM = 50
	} else if radiusM > 2500 {
		radiusM = 2500
	}
	if limit <= 0 {
		limit = 3
	} else if limit > 10 {
		limit = 10
	}

	effectiveRadius := radiusM
	searchRadius := radiusM
	if autoExpand && radiusM < 1000 {
		// Fetch up to 1000m in one Overpass call so we can stay strict at radiusM when >=limit POIs exist,
		// or seamlessly widen up to 1000m in sparse wilderness areas without a second Overpass round-trip.
		searchRadius = 1000
	}

	var candidates []cachedNearbyPOI
	var notice string

	// 1. Saved archive waypoints within searchRadius
	dLat := searchRadius / 111000.0
	cosLat := math.Cos(lat * math.Pi / 180.0)
	if cosLat < 0.15 {
		cosLat = 0.15
	}
	dLon := searchRadius / (111000.0 * cosLat)
	if wpts, err := s.store.ListWaypoints(nil, nil, nil, true, lon-dLon, lon+dLon, lat-dLat, lat+dLat); err == nil {
		for _, w := range wpts {
			if excludeWptID > 0 && w.ID == excludeWptID {
				continue
			}
			cleanName := strings.TrimSpace(w.Name)
			if cleanName == "" || strings.EqualFold(cleanName, "(unnamed)") {
				continue
			}
			dist := geo.HaversineM(lat, lon, w.Lat, w.Lon)
			if dist > searchRadius {
				continue
			}
			icon := gpxio.NormalizeIcon(w.Icon, w.Category)
			candidates = append(candidates, cachedNearbyPOI{
				POI: POI{
					ID:        fmt.Sprintf("wpt-%d", w.ID),
					Name:      cleanName,
					Desc:      w.Desc,
					Category:  gpxio.CategoryForIcon(icon),
					Icon:      icon,
					POIType:   "Saved Waypoint",
					Lat:       w.Lat,
					Lon:       w.Lon,
					Ele:       w.Ele,
					HasEle:    w.HasEle,
					Source:    "archive",
					DistanceM: dist,
				},
				HasExplicitName: true,
				IsAdventure:     true,
			})
		}
	}

	// 2. Nearby OpenStreetMap POIs via cached Overpass `around` query (with Photon reverse fallback)
	osmItems, err := s.queryOverpassNearbyCached(lat, lon, searchRadius)
	if err != nil {
		if photonItems, pErr := s.queryPhotonNearby(lat, lon, searchRadius); pErr == nil && len(photonItems) > 0 {
			osmItems = photonItems
		} else {
			notice = "OSM POI lookup unavailable"
		}
	}
	for _, item := range osmItems {
		dist := geo.HaversineM(lat, lon, item.Lat, item.Lon)
		if dist > searchRadius {
			continue
		}
		item.DistanceM = dist
		item.Icon = gpxio.NormalizeIcon(item.Icon, item.Category)
		item.Category = gpxio.CategoryForIcon(item.Icon)
		candidates = append(candidates, item)
	}

	if len(candidates) == 0 {
		return []POI{}, effectiveRadius, notice, nil
	}

	// Strictly transitive adventure-first proximity score:
	// - Adventure POIs (huts, shelters/lean-tos, camps, firepits, water/springs, peaks/passes/viewpoints,
	//   trailheads, waterfalls, swimming/sauna, bike repair, bridges, hazards, saved waypoints): 0m penalty.
	// - Trip-support POIs (food/cafe/shops, lodging, transit/parking, landmarks): +60m preference to adventure POIs.
	// - Generic `place=locality`/`hamlet` labels: +250m penalty so they only appear when adventure POIs are scarce.
	// - Named POIs get a 15m preference over unnamed generic tags.
	score := func(c cachedNearbyPOI) float64 {
		s := c.DistanceM
		if !c.HasExplicitName {
			s += 15.0
		}
		if c.IsPlaceOnly {
			s += 250.0
		} else if !c.IsAdventure {
			s += 60.0
		}
		return s
	}
	rankAndDedupe := func(maxDist float64) []cachedNearbyPOI {
		var subset []cachedNearbyPOI
		for _, c := range candidates {
			if c.DistanceM <= maxDist {
				subset = append(subset, c)
			}
		}
		sort.Slice(subset, func(i, j int) bool {
			si, sj := score(subset[i]), score(subset[j])
			if si != sj {
				return si < sj
			}
			if subset[i].DistanceM != subset[j].DistanceM {
				return subset[i].DistanceM < subset[j].DistanceM
			}
			if subset[i].HasEle != subset[j].HasEle {
				return subset[i].HasEle
			}
			return subset[i].Name < subset[j].Name
		})
		kept := make([]cachedNearbyPOI, 0, limit)
		for _, cand := range subset {
			if isDuplicateNearby(kept, cand) {
				continue
			}
			kept = append(kept, cand)
			if len(kept) >= limit {
				break
			}
		}
		return kept
	}

	kept := rankAndDedupe(radiusM)
	nonPlaceCount := 0
	for _, k := range kept {
		if !k.IsPlaceOnly {
			nonPlaceCount++
		}
	}
	if autoExpand && searchRadius > radiusM && nonPlaceCount < limit {
		expanded := rankAndDedupe(searchRadius)
		if len(expanded) > len(kept) || (len(expanded) > 0 && nonPlaceCount == 0) {
			kept = expanded
			maxFound := radiusM
			for _, k := range kept {
				if k.DistanceM > maxFound {
					maxFound = k.DistanceM
				}
			}
			if maxFound > radiusM {
				effectiveRadius = searchRadius
			}
		}
	}

	out := make([]POI, 0, len(kept))
	for _, k := range kept {
		p := k.POI
		p.DistanceM = math.Round(p.DistanceM)
		out = append(out, p)
	}
	return out, effectiveRadius, notice, nil
}

func isDuplicateNearby(kept []cachedNearbyPOI, cand cachedNearbyPOI) bool {
	cName := strings.ToLower(strings.TrimSpace(cand.Name))
	for _, k := range kept {
		d := geo.HaversineM(k.Lat, k.Lon, cand.Lat, cand.Lon)
		kName := strings.ToLower(strings.TrimSpace(k.Name))
		if cName != "" && cName == kName && d <= 100 {
			return true
		}
		if !cand.HasExplicitName && !k.HasExplicitName && cand.Icon == k.Icon && d <= 40 {
			return true
		}
	}
	return false
}

func (s *Service) queryOverpassNearbyCached(lat, lon, radiusM float64) ([]cachedNearbyPOI, error) {
	// Snap center to 0.001 deg (~110m) grid and fetch radiusM+140m for reliable coverage + cache hits
	sLat := math.Round(lat*1000.0) / 1000.0
	sLon := math.Round(lon*1000.0) / 1000.0
	fetchRadius := int(math.Ceil(math.Min(2700, radiusM+140)))

	keyStr := fmt.Sprintf("nearby-v4|%d|%.3f,%.3f", fetchRadius, sLat, sLon)
	h := sha1.Sum([]byte(keyStr))
	cachePath := filepath.Join(s.cfg.CacheDir, "pois", "nearby_"+hex.EncodeToString(h[:])+".json")

	if raw, err := os.ReadFile(cachePath); err == nil {
		var cached []cachedNearbyPOI
		if json.Unmarshal(raw, &cached) == nil {
			return cached, nil
		}
	}

	around := fmt.Sprintf("around:%d,%.5f,%.5f", fetchRadius, sLat, sLon)
	clauses := []string{
		fmt.Sprintf(`nwr(%s)["tourism"~"^(alpine_hut|wilderness_hut|chalet|lean_to|camp_site|camp_pitch|caravan_site|picnic_site|viewpoint|hotel|hostel|guest_house|information|attraction)$"];`, around),
		fmt.Sprintf(`nwr(%s)["shelter_type"];`, around),
		fmt.Sprintf(`nwr(%s)["amenity"~"^(shelter|drinking_water|water_point|restaurant|cafe|fast_food|biergarten|parking|bus_station|ferry_terminal|bicycle_repair_station|bicycle_rental|bbq|public_bath)$"];`, around),
		fmt.Sprintf(`nwr(%s)["natural"~"^(peak|saddle|spring|hot_spring|beach|cave_entrance|glacier|hill|volcano)$"];`, around),
		fmt.Sprintf(`nwr(%s)["shop"~"^(supermarket|convenience|bakery|grocery|general|outdoor|bicycle|sports)$"];`, around),
		fmt.Sprintf(`nwr(%s)["railway"~"^(station|halt)$"];`, around),
		fmt.Sprintf(`nwr(%s)["highway"~"^(bus_stop|trailhead)$"];`, around),
		fmt.Sprintf(`nwr(%s)["waterway"="waterfall"];`, around),
		fmt.Sprintf(`nwr(%s)["mountain_pass"="yes"];`, around),
		fmt.Sprintf(`nwr(%s)["leisure"~"^(firepit|swimming_area|sauna|picnic_table)$"];`, around),
		fmt.Sprintf(`nwr(%s)["man_made"~"^(water_tap|water_well|tower|bridge|cairn)$"];`, around),
		fmt.Sprintf(`nwr(%s)["aerialway"="station"];`, around),
		fmt.Sprintf(`nwr(%s)["place"~"^(hamlet|village|locality|isolated_dwelling|island)$"]["name"];`, around),
	}

	query := fmt.Sprintf("[out:json][timeout:10];(%s);out center tags 250;", strings.Join(clauses, ""))
	form := url.Values{}
	form.Set("data", query)

	req, err := http.NewRequest("POST", s.cfg.OverpassURL, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("User-Agent", s.cfg.UserAgent)

	resp, err := s.nearbyClient.Do(req)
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

	var ov overpassResponse
	if err := json.Unmarshal(raw, &ov); err != nil {
		return nil, err
	}

	out := make([]cachedNearbyPOI, 0, len(ov.Elements))
	for _, el := range ov.Elements {
		eLat, eLon := el.Lat, el.Lon
		if el.Center != nil {
			eLat, eLon = el.Center.Lat, el.Center.Lon
		}
		if eLat == 0 && eLon == 0 {
			continue
		}
		if !shouldKeepNearbyOSM(el.Tags) {
			continue
		}
		icon := classifyOSMIcon(el.Tags)
		cat := gpxio.CategoryForIcon(icon)
		rawName := strings.TrimSpace(el.Tags["name"])
		hasExplicit := rawName != ""
		name := rawName
		if !hasExplicit {
			name = defaultOSMName(el.Tags, icon)
		}
		p := POI{
			ID:       fmt.Sprintf("osm-%s-%d", el.Type, el.ID),
			Name:     name,
			Desc:     buildOSMDesc(el.Tags),
			Category: cat,
			Icon:     icon,
			POIType:  osmTypeLabel(el.Tags, icon),
			Lat:      eLat,
			Lon:      eLon,
			Source:   "osm",
		}
		if ele, ok := parseOSMEle(el.Tags["ele"]); ok {
			p.Ele = ele
			p.HasEle = true
		}
		out = append(out, cachedNearbyPOI{
			POI:             p,
			HasExplicitName: hasExplicit,
			IsPlaceOnly:     icon == "flag" && el.Tags["place"] != "",
			IsAdventure:     isAdventureIcon(icon, el.Tags),
		})
	}

	if encoded, err := json.Marshal(out); err == nil {
		if err := diskcache.WriteAtomic(cachePath, encoded); err == nil {
			s.pruner.NotifyWrite(int64(len(encoded)))
		}
	}
	return out, nil
}

func (s *Service) queryPhotonNearby(lat, lon, radiusM float64) ([]cachedNearbyPOI, error) {
	base := strings.TrimSpace(s.cfg.PhotonURL)
	if base == "" {
		return nil, fmt.Errorf("photon disabled")
	}
	revURL := strings.TrimSuffix(base, "/")
	if strings.HasSuffix(revURL, "/api") {
		revURL = strings.TrimSuffix(revURL, "/api") + "/reverse"
	} else if !strings.HasSuffix(revURL, "/reverse") {
		revURL = revURL + "/reverse"
	}

	params := url.Values{}
	params.Set("lat", strconv.FormatFloat(lat, 'f', 6, 64))
	params.Set("lon", strconv.FormatFloat(lon, 'f', 6, 64))
	params.Set("limit", "8")
	params.Set("radius", strconv.FormatFloat(radiusM/1000.0, 'f', 3, 64))

	req, err := http.NewRequest("GET", revURL+"?"+params.Encode(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", s.cfg.UserAgent)

	resp, err := s.nearbyClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("photon status %d", resp.StatusCode)
	}

	var ph struct {
		Features []struct {
			Geometry struct {
				Coordinates [2]float64 `json:"coordinates"`
			} `json:"geometry"`
			Properties struct {
				Name     string `json:"name"`
				OSMKey   string `json:"osm_key"`
				OSMValue string `json:"osm_value"`
				OSMID    int64  `json:"osm_id"`
				OSMType  string `json:"osm_type"`
			} `json:"properties"`
		} `json:"features"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&ph); err != nil {
		return nil, err
	}

	var out []cachedNearbyPOI
	for _, f := range ph.Features {
		name := strings.TrimSpace(f.Properties.Name)
		if name == "" {
			continue
		}
		// Skip raw roads/house numbers from reverse geocode
		if f.Properties.OSMKey == "highway" && f.Properties.OSMValue != "bus_stop" && f.Properties.OSMValue != "trailhead" {
			continue
		}
		if f.Properties.OSMKey == "building" || f.Properties.OSMKey == "boundary" {
			continue
		}
		tags := map[string]string{
			"name": name,
		}
		if f.Properties.OSMKey != "" && f.Properties.OSMValue != "" {
			tags[f.Properties.OSMKey] = f.Properties.OSMValue
		}
		icon := classifyOSMIcon(tags)
		cat := gpxio.CategoryForIcon(icon)
		out = append(out, cachedNearbyPOI{
			POI: POI{
				ID:       fmt.Sprintf("photon-%s-%d", f.Properties.OSMType, f.Properties.OSMID),
				Name:     name,
				Category: cat,
				Icon:     icon,
				POIType:  osmTypeLabel(tags, icon),
				Lon:      f.Geometry.Coordinates[0],
				Lat:      f.Geometry.Coordinates[1],
				Source:   "osm",
			},
			HasExplicitName: true,
		})
	}
	return out, nil
}

type overpassResponse struct {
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

func (s *Service) queryOverpassCached(categories []string, minLon, maxLon, minLat, maxLat float64) ([]POI, error) {
	// Snap bbox outward to 0.05 deg grid (~5km) for high cache hit rate while panning
	snapFloor := func(v float64) float64 { return math.Floor(v*20.0) / 20.0 }
	snapCeil := func(v float64) float64 { return math.Ceil(v*20.0) / 20.0 }
	sMinLat, sMaxLat := snapFloor(minLat), snapCeil(maxLat)
	sMinLon, sMaxLon := snapFloor(minLon), snapCeil(maxLon)

	sortedCats := append([]string(nil), categories...)
	sort.Strings(sortedCats)

	keyStr := fmt.Sprintf("v2|%s|%.2f,%.2f,%.2f,%.2f", strings.Join(sortedCats, ","), sMinLat, sMinLon, sMaxLat, sMaxLon)
	h := sha1.Sum([]byte(keyStr))
	cachePath := filepath.Join(s.cfg.CacheDir, "pois", hex.EncodeToString(h[:])+".json")

	if raw, err := os.ReadFile(cachePath); err == nil {
		var cached []POI
		if json.Unmarshal(raw, &cached) == nil {
			for i := range cached {
				cached[i].Icon = gpxio.NormalizeIcon(cached[i].Icon, cached[i].Category)
				cached[i].Category = gpxio.CategoryForIcon(cached[i].Icon)
			}
			return filterBBox(cached, minLon, maxLon, minLat, maxLat), nil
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

	var ov overpassResponse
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
		icon := classifyOSMIcon(el.Tags)
		cat := gpxio.CategoryForIcon(icon)
		name := strings.TrimSpace(el.Tags["name"])
		if name == "" {
			name = defaultOSMName(el.Tags, icon)
		}
		desc := buildOSMDesc(el.Tags)
		p := POI{
			ID:       fmt.Sprintf("osm-%s-%d", el.Type, el.ID),
			Name:     name,
			Desc:     desc,
			Category: cat,
			Icon:     icon,
			POIType:  osmTypeLabel(el.Tags, icon),
			Lat:      lat,
			Lon:      lon,
			Source:   "osm",
		}
		if ele, ok := parseOSMEle(el.Tags["ele"]); ok {
			p.Ele = ele
			p.HasEle = true
		}
		pois = append(pois, p)
	}

	if encoded, err := json.Marshal(pois); err == nil {
		if err := diskcache.WriteAtomic(cachePath, encoded); err == nil {
			s.pruner.NotifyWrite(int64(len(encoded)))
		}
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

func shouldKeepNearbyOSM(tags map[string]string) bool {
	if len(tags) == 0 {
		return false
	}
	if tags["access"] == "private" || tags["access"] == "no" {
		return false
	}
	hasName := strings.TrimSpace(tags["name"]) != ""
	if tags["tourism"] == "information" && !hasName && tags["information"] != "office" {
		return false
	}
	if (tags["tourism"] == "artwork" || tags["tourism"] == "gallery") && !hasName {
		return false
	}
	if tags["leisure"] == "picnic_table" && !hasName {
		return false
	}
	if (tags["man_made"] == "tower" || tags["man_made"] == "bridge" || tags["man_made"] == "lighthouse" || tags["man_made"] == "cairn") && !hasName && tags["tower:type"] != "observation" {
		return false
	}
	if shop := tags["shop"]; shop != "" && !hasName {
		switch shop {
		case "supermarket", "convenience", "bakery", "bicycle", "outdoor", "general":
			// keep useful outdoor shops even if unnamed
		default:
			return false
		}
	}
	return true
}

func isAdventureIcon(icon string, tags map[string]string) bool {
	switch icon {
	case "hut", "shelter", "camp", "campfire", "water", "spring", "waterfall", "swimming",
		"peak", "pass", "viewpoint", "trailhead", "bike", "bridge", "hazard":
		return true
	case "landmark":
		return tags["natural"] == "cave_entrance" || tags["natural"] == "glacier" || tags["man_made"] == "cairn"
	default:
		return false
	}
}

func classifyOSMIcon(tags map[string]string) string {
	switch {
	// Explicit huts & shelters MUST take priority over secondary attributes like fireplace=yes or shelter_type=basic_hut
	case tags["tourism"] == "alpine_hut" || tags["tourism"] == "wilderness_hut" || tags["tourism"] == "chalet":
		return "hut"
	case tags["amenity"] == "shelter" || tags["tourism"] == "lean_to" || tags["shelter_type"] != "":
		return "shelter"
	case tags["tourism"] == "camp_site" || tags["tourism"] == "camp_pitch" || tags["tourism"] == "caravan_site":
		return "camp"
	case tags["tourism"] == "hotel" || tags["tourism"] == "hostel" || tags["tourism"] == "guest_house" || tags["tourism"] == "motel" || tags["tourism"] == "apartment":
		return "lodging"
	case tags["leisure"] == "firepit" || tags["amenity"] == "bbq" || tags["tourism"] == "picnic_site" || tags["leisure"] == "picnic_table" || tags["fireplace"] == "yes":
		return "campfire"
	case tags["waterway"] == "waterfall":
		return "waterfall"
	case tags["natural"] == "spring" || tags["natural"] == "hot_spring":
		return "spring"
	case tags["natural"] == "beach" || tags["leisure"] == "swimming_area" || tags["leisure"] == "sauna" || tags["amenity"] == "public_bath":
		return "swimming"
	case tags["amenity"] == "drinking_water" || tags["amenity"] == "water_point" || tags["man_made"] == "water_tap" || tags["man_made"] == "water_well":
		return "water"
	case tags["shop"] == "bicycle" || tags["amenity"] == "bicycle_repair_station" || tags["amenity"] == "bicycle_rental":
		return "bike"
	case tags["amenity"] == "cafe" || tags["shop"] == "bakery" || tags["shop"] == "coffee" || tags["shop"] == "pastry":
		return "cafe"
	case tags["shop"] != "" || tags["amenity"] == "marketplace":
		return "shop"
	case tags["amenity"] == "restaurant" || tags["amenity"] == "fast_food" || tags["amenity"] == "pub" || tags["amenity"] == "biergarten" || tags["amenity"] == "bar":
		return "food"
	case tags["tourism"] == "viewpoint" || (tags["man_made"] == "tower" && tags["tower:type"] == "observation"):
		return "viewpoint"
	case tags["natural"] == "saddle" || tags["mountain_pass"] == "yes":
		return "pass"
	case tags["natural"] == "peak" || tags["natural"] == "volcano" || tags["natural"] == "hill":
		return "peak"
	case tags["railway"] == "station" || tags["railway"] == "halt" || tags["railway"] == "tram_stop" || tags["aerialway"] == "station":
		return "train"
	case tags["highway"] == "bus_stop" || tags["amenity"] == "bus_station" || tags["amenity"] == "ferry_terminal":
		return "bus"
	case tags["highway"] == "trailhead" || tags["tourism"] == "information":
		return "trailhead"
	case tags["amenity"] == "parking":
		return "parking"
	case tags["man_made"] == "bridge" || tags["bridge"] == "yes" || tags["ford"] == "yes":
		return "bridge"
	case tags["historic"] != "" || tags["tourism"] == "museum" || tags["tourism"] == "attraction" || tags["amenity"] == "place_of_worship" || tags["natural"] == "cave_entrance" || tags["natural"] == "glacier" || tags["man_made"] == "lighthouse" || tags["man_made"] == "tower":
		return "landmark"
	case tags["hazard"] != "" || tags["emergency"] != "":
		return "hazard"
	default:
		return "flag"
	}
}

func osmTypeLabel(tags map[string]string, icon string) string {
	// Prefer explicit wilderness/alpine hut labels over generic shelter_type=basic_hut
	if t := tags["tourism"]; t == "wilderness_hut" || t == "alpine_hut" || t == "chalet" || t == "lean_to" {
		return humanizeTag(t)
	}
	if st := tags["shelter_type"]; st != "" {
		return humanizeTag(st)
	}
	for _, k := range []string{"tourism", "amenity", "natural", "shop", "waterway", "railway", "highway", "leisure", "historic", "man_made", "aerialway", "place"} {
		if v := tags[k]; v != "" && v != "yes" {
			return humanizeTag(v)
		}
	}
	if tags["mountain_pass"] == "yes" {
		return "Mountain Pass"
	}
	return humanizeTag(icon)
}

func defaultOSMName(tags map[string]string, icon string) string {
	return osmTypeLabel(tags, icon)
}

func humanizeTag(s string) string {
	s = strings.TrimSpace(strings.ReplaceAll(s, "_", " "))
	if s == "" {
		return "Point of Interest"
	}
	words := strings.Fields(s)
	for i, w := range words {
		runes := []rune(strings.ToLower(w))
		if len(runes) > 0 {
			runes[0] = unicode.ToUpper(runes[0])
		}
		words[i] = string(runes)
	}
	return strings.Join(words, " ")
}

func parseOSMEle(eleStr string) (float64, bool) {
	if eleStr == "" {
		return 0, false
	}
	clean := strings.TrimSpace(strings.TrimSuffix(strings.ReplaceAll(eleStr, ",", "."), "m"))
	fields := strings.Fields(clean)
	if len(fields) == 0 {
		return 0, false
	}
	v, err := strconv.ParseFloat(fields[0], 64)
	if err != nil {
		return 0, false
	}
	return v, true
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

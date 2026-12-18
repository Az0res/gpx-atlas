package geo

import (
	"bytes"
	"compress/gzip"
	_ "embed"
	"encoding/json"
	"io"
	"math"
	"strings"
	"sync"

	"github.com/paulmach/orb"
	"github.com/paulmach/orb/planar"
)

//go:embed countries.geojson.gz
var countriesGeoJSONGZ []byte

type countryEntry struct {
	name  string
	iso   string
	bound orb.Bound
	geom  orb.Geometry
}

type rawFeatureCollection struct {
	Features []struct {
		Properties struct {
			Name string `json:"name"`
			ISO  string `json:"iso"`
		} `json:"properties"`
		Geometry struct {
			Type        string          `json:"type"`
			Coordinates json.RawMessage `json:"coordinates"`
		} `json:"geometry"`
	} `json:"features"`
}

var (
	countryOnce    sync.Once
	countryEntries []countryEntry
	countryAliases map[string]string
)

func initCountries() {
	countryOnce.Do(func() {
		countryAliases = map[string]string{
			"deutschland":   "Germany",
			"österreich":    "Austria",
			"oesterreich":   "Austria",
			"schweiz":       "Switzerland",
			"suisse":        "Switzerland",
			"svizzera":      "Switzerland",
			"italia":        "Italy",
			"españa":        "Spain",
			"espana":        "Spain",
			"francia":       "France",
			"slovenija":     "Slovenia",
			"hrvatska":      "Croatia",
			"česko":         "Czech Republic",
			"czechia":       "Czech Republic",
			"nederland":     "Netherlands",
			"belgië":        "Belgium",
			"belgique":      "Belgium",
			"uk":            "United Kingdom",
			"usa":           "United States of America",
			"us":            "United States of America",
			"united states": "United States of America",
		}

		gr, err := gzip.NewReader(bytes.NewReader(countriesGeoJSONGZ))
		if err != nil {
			return
		}
		defer gr.Close()
		raw, err := io.ReadAll(gr)
		if err != nil {
			return
		}
		var fc rawFeatureCollection
		if err := json.Unmarshal(raw, &fc); err != nil {
			return
		}

		countryEntries = make([]countryEntry, 0, len(fc.Features))
		for _, f := range fc.Features {
			name := f.Properties.Name
			iso := strings.ToUpper(f.Properties.ISO)
			if name == "" {
				continue
			}
			var geom orb.Geometry
			switch f.Geometry.Type {
			case "Polygon":
				var coords [][][2]float64
				if err := json.Unmarshal(f.Geometry.Coordinates, &coords); err == nil {
					geom = toOrbPolygon(coords)
				}
			case "MultiPolygon":
				var coords [][][][2]float64
				if err := json.Unmarshal(f.Geometry.Coordinates, &coords); err == nil {
					mp := make(orb.MultiPolygon, 0, len(coords))
					for _, p := range coords {
						mp = append(mp, toOrbPolygon(p))
					}
					geom = mp
				}
			}
			if geom == nil {
				continue
			}
			countryEntries = append(countryEntries, countryEntry{
				name:  name,
				iso:   iso,
				bound: geom.Bound(),
				geom:  geom,
			})
			countryAliases[strings.ToLower(name)] = name
			if len(iso) == 2 && iso != "-99" {
				countryAliases[strings.ToLower(iso)] = name
			}
		}
	})
}

func toOrbPolygon(rings [][][2]float64) orb.Polygon {
	poly := make(orb.Polygon, len(rings))
	for i, r := range rings {
		ring := make(orb.Ring, len(r))
		for j, pt := range r {
			ring[j] = orb.Point{pt[0], pt[1]}
		}
		poly[i] = ring
	}
	return poly
}

// CountryForCoord resolves an offline country name from a WGS84 lat/lon coordinate.
func CountryForCoord(lat, lon float64) string {
	initCountries()
	pt := orb.Point{lon, lat}

	for _, c := range countryEntries {
		if !c.bound.Contains(pt) {
			continue
		}
		switch g := c.geom.(type) {
		case orb.Polygon:
			if planar.PolygonContains(g, pt) {
				return c.name
			}
		case orb.MultiPolygon:
			if planar.MultiPolygonContains(g, pt) {
				return c.name
			}
		}
	}

	// Coastal fallback: check nearest country polygon within ~0.25 degrees (~25 km).
	bestName := "Unknown"
	bestDist := 0.25
	for _, c := range countryEntries {
		padded := orb.Bound{
			Min: orb.Point{c.bound.Min[0] - bestDist, c.bound.Min[1] - bestDist},
			Max: orb.Point{c.bound.Max[0] + bestDist, c.bound.Max[1] + bestDist},
		}
		if !padded.Contains(pt) {
			continue
		}
		d := distanceToGeom(pt, c.geom)
		if d < bestDist {
			bestDist = d
			bestName = c.name
		}
	}
	return bestName
}

func distanceToGeom(pt orb.Point, geom orb.Geometry) float64 {
	best := math.MaxFloat64
	checkPoly := func(p orb.Polygon) {
		if len(p) == 0 {
			return
		}
		d := planar.DistanceFrom(p[0], pt)
		if d < best {
			best = d
		}
	}
	switch g := geom.(type) {
	case orb.Polygon:
		checkPoly(g)
	case orb.MultiPolygon:
		for _, p := range g {
			checkPoly(p)
		}
	}
	return best
}

// MatchCountryName returns the canonical country name if a folder name matches a known country or alias.
func MatchCountryName(folder string) (string, bool) {
	initCountries()
	key := strings.ToLower(strings.TrimSpace(strings.ReplaceAll(folder, "_", " ")))
	key = strings.ReplaceAll(key, "-", " ")
	if name, ok := countryAliases[key]; ok {
		return name, true
	}
	return "", false
}

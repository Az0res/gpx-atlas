package routing

import (
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"time"

	"github.com/Az0res/gpx-atlas/internal/config"
	"github.com/Az0res/gpx-atlas/internal/geo"
	"github.com/Az0res/gpx-atlas/internal/tiles"
)

type Service struct {
	cfg    *config.Config
	tiles  *tiles.Service
	client *http.Client
}

func New(cfg *config.Config, tileSvc *tiles.Service) *Service {
	return &Service{
		cfg:    cfg,
		tiles:  tileSvc,
		client: &http.Client{Timeout: 20 * time.Second},
	}
}

type SegmentRequest struct {
	FromLat float64 `json:"from_lat"`
	FromLon float64 `json:"from_lon"`
	ToLat   float64 `json:"to_lat"`
	ToLon   float64 `json:"to_lon"`
	Mode    string  `json:"mode"`    // "follow" | "direct"
	Profile string  `json:"profile"` // "hiking" | "gravel" | "cycling" | "mtb"
}

type SegmentResponse struct {
	Points []geo.Point `json:"points"`
	Stats  geo.Stats   `json:"stats"`
	Mode   string      `json:"mode"`
	Notice string      `json:"notice,omitempty"`
}

func mapBRouterProfile(profile string) string {
	switch profile {
	case "hiking":
		return "hiking-mountain"
	case "gravel":
		return "trekking"
	case "cycling":
		return "fastbike"
	case "mtb":
		return "mtb"
	default:
		return "hiking-mountain"
	}
}

func (s *Service) RouteSegment(req SegmentRequest) (*SegmentResponse, error) {
	if req.Mode == "direct" || req.Profile == "direct" {
		pts := interpolateDirect(req.FromLat, req.FromLon, req.ToLat, req.ToLon, 75.0)
		pts = s.tiles.SampleElevations(pts, false)
		return &SegmentResponse{
			Points: pts,
			Stats:  geo.ComputeStats(pts),
			Mode:   "direct",
		}, nil
	}

	brouterProfile := mapBRouterProfile(req.Profile)
	q := url.Values{}
	q.Set("lonlats", fmt.Sprintf("%.6f,%.6f|%.6f,%.6f", req.FromLon, req.FromLat, req.ToLon, req.ToLat))
	q.Set("profile", brouterProfile)
	q.Set("alternativeidx", "0")
	q.Set("format", "geojson")

	u := s.cfg.BRouterURL + "?" + q.Encode()
	httpReq, err := http.NewRequest("GET", u, nil)
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("User-Agent", s.cfg.UserAgent)

	resp, err := s.client.Do(httpReq)
	if err != nil {
		// Graceful fallback to direct line if offline/unreachable
		pts := s.tiles.SampleElevations(interpolateDirect(req.FromLat, req.FromLon, req.ToLat, req.ToLon, 75.0), false)
		return &SegmentResponse{
			Points: pts,
			Stats:  geo.ComputeStats(pts),
			Mode:   "direct",
			Notice: fmt.Sprintf("BRouter unreachable (%v) — fell back to direct line", err),
		}, nil
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		pts := s.tiles.SampleElevations(interpolateDirect(req.FromLat, req.FromLon, req.ToLat, req.ToLon, 75.0), false)
		return &SegmentResponse{
			Points: pts,
			Stats:  geo.ComputeStats(pts),
			Mode:   "direct",
			Notice: fmt.Sprintf("No routable trail found (%s) — fell back to direct line", string(body)),
		}, nil
	}

	var gj struct {
		Features []struct {
			Geometry struct {
				Coordinates [][]float64 `json:"coordinates"`
			} `json:"geometry"`
		} `json:"features"`
	}
	if err := json.Unmarshal(body, &gj); err != nil || len(gj.Features) == 0 {
		return nil, fmt.Errorf("unexpected BRouter geojson response")
	}

	coords := gj.Features[0].Geometry.Coordinates
	pts := make([]geo.Point, 0, len(coords))
	missingEle := false
	for _, c := range coords {
		if len(c) < 2 {
			continue
		}
		p := geo.Point{Lon: c[0], Lat: c[1]}
		if len(c) >= 3 && !math.IsNaN(c[2]) {
			p.Ele = c[2]
			p.HasEle = true
		} else {
			missingEle = true
		}
		pts = append(pts, p)
	}
	if missingEle {
		pts = s.tiles.SampleElevations(pts, false)
	}
	return &SegmentResponse{
		Points: pts,
		Stats:  geo.ComputeStats(pts),
		Mode:   "follow",
	}, nil
}

func interpolateDirect(lat1, lon1, lat2, lon2, stepM float64) []geo.Point {
	dist := geo.HaversineM(lat1, lon1, lat2, lon2)
	steps := int(math.Ceil(dist / stepM))
	if steps < 1 {
		steps = 1
	}
	if steps > 400 {
		steps = 400
	}
	pts := make([]geo.Point, steps+1)
	for i := 0; i <= steps; i++ {
		t := float64(i) / float64(steps)
		pts[i] = geo.Point{
			Lat: lat1 + (lat2-lat1)*t,
			Lon: lon1 + (lon2-lon1)*t,
		}
	}
	return pts
}

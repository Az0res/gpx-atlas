package pois

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/Az0res/gpx-atlas/internal/config"
	"github.com/Az0res/gpx-atlas/internal/db"
)

func newTestPOIService(t *testing.T, overpassURL, photonURL string) (*Service, *db.Store) {
	t.Helper()
	root := t.TempDir()
	cfg := &config.Config{
		GPXDir:      filepath.Join(root, "gpx"),
		DBDir:       filepath.Join(root, "db"),
		CacheDir:    filepath.Join(root, "cache"),
		OverpassURL: overpassURL,
		PhotonURL:   photonURL,
		UserAgent:   "gpx-atlas-test",
	}
	for _, d := range []string{cfg.GPXDir, cfg.DBDir, filepath.Join(cfg.CacheDir, "pois")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	store, err := db.Open(cfg.DBPath())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	return New(cfg, store), store
}

func TestQueryNearbyReturnsTop3Within500mDeduplicated(t *testing.T) {
	// Target point: 68.11378, 27.43148
	ov := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"elements": [
				{"type":"node","id":1,"lat":68.11400,"lon":27.43170,"tags":{"name":"Luirojärvi Hut","tourism":"wilderness_hut","ele":"285"}},
				{"type":"way","id":2,"center":{"lat":68.11402,"lon":27.43175},"tags":{"name":"Luirojärvi Hut","tourism":"wilderness_hut"}},
				{"type":"node","id":3,"lat":68.11460,"lon":27.43190,"tags":{"name":"Luiro Laavu","amenity":"shelter","shelter_type":"lean_to"}},
				{"type":"node","id":4,"lat":68.11550,"lon":27.43148,"tags":{"natural":"spring"}},
				{"type":"node","id":5,"lat":68.11720,"lon":27.43148,"tags":{"name":"North Viewpoint","tourism":"viewpoint"}},
				{"type":"node","id":6,"lat":68.12050,"lon":27.43148,"tags":{"name":"Too Far Peak","natural":"peak"}}
			]
		}`))
	}))
	defer ov.Close()

	svc, store := newTestPOIService(t, ov.URL, "")

	// Insert two archive waypoints: one excluded (the waypoint being edited), one kept at ~45m
	selfID, err := store.InsertWaypoint(&db.Waypoint{
		Name:     "Existing Wpt",
		Category: "note",
		Icon:     "flag",
		Lat:      68.11378,
		Lon:      27.43148,
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = store.InsertWaypoint(&db.Waypoint{
		Name:     "My Saved Camp",
		Category: "camp",
		Icon:     "camp",
		Lat:      68.11415,
		Lon:      27.43148,
	})
	if err != nil {
		t.Fatal(err)
	}

	got, notice, err := svc.QueryNearby(68.11378, 27.43148, 500, 3, selfID)
	if err != nil {
		t.Fatalf("QueryNearby failed: %v", err)
	}
	if notice != "" {
		t.Fatalf("unexpected notice: %q", notice)
	}
	if len(got) != 3 {
		t.Fatalf("expected 3 closest POIs, got %d: %+v", len(got), got)
	}

	// Closest #1: Luirojärvi Hut (~26m), deduplicated way+node, icon=hut
	if got[0].Name != "Luirojärvi Hut" || got[0].Icon != "hut" || got[0].Category != "hut" || !got[0].HasEle || got[0].Ele != 285 {
		t.Errorf("unexpected #1 POI: %+v", got[0])
	}
	// Closest #2: My Saved Camp (~41m), source=archive, icon=camp (selfID excluded)
	if got[1].Name != "My Saved Camp" || got[1].Icon != "camp" || got[1].Source != "archive" {
		t.Errorf("unexpected #2 POI: %+v", got[1])
	}
	// Closest #3: Luiro Laavu (~93m), icon=shelter, category=hut
	if got[2].Name != "Luiro Laavu" || got[2].Icon != "shelter" || got[2].Category != "hut" {
		t.Errorf("unexpected #3 POI: %+v", got[2])
	}
	// Strictly sorted ascending & <= 500m
	for i := 1; i < len(got); i++ {
		if got[i].DistanceM < got[i-1].DistanceM {
			t.Errorf("results not sorted by distance: %+v", got)
		}
		if got[i].DistanceM > 500 {
			t.Errorf("result exceeds 500m: %+v", got[i])
		}
	}
}

func TestQueryNearbyFallsBackToPhotonWhenOverpassFails(t *testing.T) {
	badOv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "busy", http.StatusTooManyRequests)
	}))
	defer badOv.Close()

	photon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/reverse" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"features": [
				{
					"geometry": {"coordinates": [11.4045, 47.2695]},
					"properties": {"name": "Alpen Cafe", "osm_key": "amenity", "osm_value": "cafe", "osm_id": 99, "osm_type": "N"}
				},
				{
					"geometry": {"coordinates": [11.4500, 47.2695]},
					"properties": {"name": "Way Too Far", "osm_key": "amenity", "osm_value": "cafe", "osm_id": 100, "osm_type": "N"}
				}
			]
		}`))
	}))
	defer photon.Close()

	svc, _ := newTestPOIService(t, badOv.URL, photon.URL+"/api")
	got, _, err := svc.QueryNearby(47.2692, 11.4041, 500, 3, 0)
	if err != nil {
		t.Fatalf("QueryNearby failed: %v", err)
	}
	if len(got) != 1 || got[0].Name != "Alpen Cafe" || got[0].Icon != "cafe" || got[0].Category != "food" {
		t.Fatalf("unexpected photon fallback result: %+v", got)
	}
}

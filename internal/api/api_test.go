package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Az0res/gpx-atlas/internal/config"
	"github.com/Az0res/gpx-atlas/internal/db"
	"github.com/Az0res/gpx-atlas/internal/gpxio"
	"github.com/Az0res/gpx-atlas/internal/importer"
	"github.com/Az0res/gpx-atlas/internal/pois"
	"github.com/Az0res/gpx-atlas/internal/routing"
	"github.com/Az0res/gpx-atlas/internal/tiles"
)

func newTestServer(t *testing.T) (*config.Config, *http.ServeMux) {
	t.Helper()
	root := t.TempDir()
	cfg := &config.Config{
		GPXDir:      filepath.Join(root, "gpx"),
		DBDir:       filepath.Join(root, "db"),
		CacheDir:    filepath.Join(root, "cache"),
		ImportDir:   filepath.Join(root, "import"),
		DEMTileURL:  "http://127.0.0.1:1/disabled/{z}/{x}/{y}.png",
		BRouterURL:  "http://127.0.0.1:1/disabled",
		OverpassURL: "http://127.0.0.1:1/disabled",
	}
	for _, d := range []string{
		cfg.GPXDir,
		filepath.Join(cfg.GPXDir, "_drafts"),
		cfg.DBDir,
		cfg.CacheDir,
		filepath.Join(cfg.CacheDir, "dem"),
		filepath.Join(cfg.CacheDir, "pois"),
		cfg.ImportDir,
	} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	store, err := db.Open(cfg.DBPath())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })

	imp := importer.New(cfg, store)
	tl := tiles.New(cfg, nil)
	rt := routing.New(cfg, tl)
	ps := pois.New(cfg, store)
	srv := New(cfg, store, imp, rt, tl, ps)

	mux := http.NewServeMux()
	srv.RegisterRoutes(mux)
	return cfg, mux
}

func doJSON(t *testing.T, mux *http.ServeMux, method, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var r *bytes.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		r = bytes.NewReader(raw)
	} else {
		r = bytes.NewReader(nil)
	}
	req := httptest.NewRequest(method, path, r)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec
}

func TestEndToEndPlanSplitWaypointsAndGeoJSON(t *testing.T) {
	cfg, mux := newTestServer(t)

	// 1. Direct-line routing segment works offline
	rec := doJSON(t, mux, "POST", "/api/route/segment", map[string]any{
		"from_lat": 47.2692,
		"from_lon": 11.4041,
		"to_lat":   47.2850,
		"to_lon":   11.4300,
		"mode":     "direct",
		"profile":  "hiking",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("direct route failed: %d %s", rec.Code, rec.Body.String())
	}

	// 2. Split a planned route directly into a dated multi-day trip under starting country (Austria)
	pts := []map[string]any{
		{"lat": 47.270, "lon": 11.400, "ele": 800, "has_ele": true},
		{"lat": 47.280, "lon": 11.410, "ele": 1100, "has_ele": true},
		{"lat": 47.290, "lon": 11.420, "ele": 1400, "has_ele": true},
		{"lat": 47.300, "lon": 11.430, "ele": 1200, "has_ele": true},
		{"lat": 47.310, "lon": 11.440, "ele": 1600, "has_ele": true},
	}
	rec = doJSON(t, mux, "POST", "/api/tracks/split-trip", map[string]any{
		"points":        pts,
		"split_indices": []int{2},
		"trip_name":     "Karwendel Loop",
		"trip_date":     "2026-07-14",
		"activity_type": "hiking",
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("split-trip failed: %d %s", rec.Code, rec.Body.String())
	}

	var splitRes struct {
		Trip   db.Trip    `json:"trip"`
		Tracks []db.Track `json:"tracks"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &splitRes); err != nil {
		t.Fatal(err)
	}
	if splitRes.Trip.Country != "Austria" || !strings.HasPrefix(splitRes.Trip.FolderRelPath, "Austria/2026-07-14_Karwendel-Loop") {
		t.Fatalf("unexpected trip folder: %+v", splitRes.Trip)
	}
	if len(splitRes.Tracks) != 2 {
		t.Fatalf("expected 2 day tracks, got %d", len(splitRes.Tracks))
	}

	// Verify actual .gpx files exist on disk under Austria/2026-07-14_Karwendel-Loop/
	for _, tr := range splitRes.Tracks {
		abs := filepath.Join(cfg.GPXDir, filepath.FromSlash(tr.FileRelPath))
		if _, err := os.Stat(abs); err != nil {
			t.Fatalf("expected GPX file on disk at %s: %v", abs, err)
		}
	}

	// 3. Import a waypoint into the trip -> must persist into the nearest day's .gpx file on disk!
	rec = doJSON(t, mux, "POST", "/api/waypoints", map[string]any{
		"trip_id":  splitRes.Trip.ID,
		"name":     "Cold Spring",
		"desc":     "Reliable water",
		"category": "water",
		"lat":      47.281,
		"lon":      11.411,
		"ele":      1120,
		"has_ele":  true,
		"source":   "osm",
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create waypoint failed: %d %s", rec.Code, rec.Body.String())
	}
	var wp db.Waypoint
	_ = json.Unmarshal(rec.Body.Bytes(), &wp)
	if wp.TrackID == nil {
		t.Fatalf("expected waypoint attached to nearest day track")
	}

	// Confirm <wpt> written into the actual GPX file on disk
	day1Abs := filepath.Join(cfg.GPXDir, filepath.FromSlash(splitRes.Tracks[0].FileRelPath))
	parsedDay1, err := gpxio.ParseFile(day1Abs)
	if err != nil {
		t.Fatal(err)
	}
	if len(parsedDay1.Waypoints) != 1 || parsedDay1.Waypoints[0].Name != "Cold Spring" || parsedDay1.Waypoints[0].Category != "water" {
		t.Fatalf("waypoint not persisted into GPX on disk: %+v", parsedDay1.Waypoints)
	}

	// 3b. Edit waypoint inline via PATCH /api/waypoints/{id} with icon + snapped coords -> persists into GPX & R-Tree!
	rec = doJSON(t, mux, "PATCH", "/api/waypoints/1", map[string]any{
		"name":    "Base Camp Firepit",
		"desc":    "Flat meadow",
		"icon":    "campfire",
		"lat":     47.2815,
		"lon":     11.4115,
		"ele":     1135,
		"has_ele": true,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("update waypoint failed: %d %s", rec.Code, rec.Body.String())
	}
	parsedDay1After, err := gpxio.ParseFile(day1Abs)
	if err != nil {
		t.Fatal(err)
	}
	if len(parsedDay1After.Waypoints) != 1 || parsedDay1After.Waypoints[0].Name != "Base Camp Firepit" || parsedDay1After.Waypoints[0].Category != "camp" || parsedDay1After.Waypoints[0].Icon != "campfire" {
		t.Fatalf("updated waypoint not persisted into GPX: %+v", parsedDay1After.Waypoints)
	}
	if parsedDay1After.Waypoints[0].Lat != 47.2815 || parsedDay1After.Waypoints[0].Lon != 11.4115 {
		t.Fatalf("snapped waypoint coordinates not persisted into GPX: %+v", parsedDay1After.Waypoints[0])
	}

	// 3c. Nearby POI lookup endpoint returns archive waypoint within 500m (and respects exclude_wpt_id)
	rec = doJSON(t, mux, "GET", "/api/pois/nearby?lat=47.2816&lon=11.4116&radius=500&limit=3", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("nearby pois failed: %d %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "Base Camp Firepit") || !strings.Contains(rec.Body.String(), `"icon":"campfire"`) {
		t.Fatalf("expected nearby archive waypoint with icon in /api/pois/nearby response: %s", rec.Body.String())
	}
	rec = doJSON(t, mux, "GET", "/api/pois/nearby?lat=47.2816&lon=11.4116&radius=500&limit=3&exclude_wpt_id=1", nil)
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "Base Camp Firepit") {
		t.Fatalf("expected exclude_wpt_id=1 to omit self waypoint: %d %s", rec.Code, rec.Body.String())
	}

	// 4. Query archived waypoints by category via /api/pois (include_osm=0)
	rec = doJSON(t, mux, "GET", "/api/pois?categories=camp&bbox=11.0,47.0,12.0,48.0&include_osm=0&include_archive=1", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("pois query failed: %d %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "Base Camp Firepit") {
		t.Fatalf("expected updated camp waypoint in /api/pois response: %s", rec.Body.String())
	}

	// 5. All-GPX GeoJSON endpoint returns both day tracks in color
	rec = doJSON(t, mux, "GET", "/api/tracks/geojson", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("geojson failed: %d", rec.Code)
	}
	var fc struct {
		Features []map[string]any `json:"features"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &fc)
	if len(fc.Features) != 2 {
		t.Fatalf("expected 2 features in GeoJSON, got %d", len(fc.Features))
	}

	// 6. Trip ZIP download returns valid ZIP content
	rec = doJSON(t, mux, "GET", "/api/trips/1/download?mode=zip", nil)
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "application/zip" {
		t.Fatalf("trip zip download failed: %d ct=%s", rec.Code, rec.Header().Get("Content-Type"))
	}

	// 7. Save a backcountry_skiing shortcut attached to the trip + copy to an external share folder
	shareDir := filepath.Join(t.TempDir(), "shared")
	origDist := splitRes.Trip.TotalDistM
	rec = doJSON(t, mux, "POST", "/api/tracks", map[string]any{
		"name":           "Valley Shortcut",
		"activity_type":  "backcountry_skiing",
		"track_role":     "shortcut",
		"trip_id":        splitRes.Trip.ID,
		"extra_save_dir": shareDir,
		"points": []map[string]any{
			{"lat": 47.280, "lon": 11.410, "ele": 1100, "has_ele": true},
			{"lat": 47.295, "lon": 11.425, "ele": 1350, "has_ele": true},
		},
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create shortcut failed: %d %s", rec.Code, rec.Body.String())
	}
	var scRes struct {
		ID             int64    `json:"id"`
		Track          db.Track `json:"track"`
		ExtraSavedPath string   `json:"extra_saved_path"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &scRes)
	if scRes.Track.ActivityType != "backcountry_skiing" || scRes.Track.TrackRole != "shortcut" {
		t.Fatalf("expected backcountry_skiing shortcut, got %+v", scRes.Track)
	}
	if !strings.Contains(scRes.Track.FileRelPath, "shortcut-") {
		t.Fatalf("expected shortcut- filename prefix, got %q", scRes.Track.FileRelPath)
	}
	if scRes.ExtraSavedPath == "" {
		t.Fatalf("expected extra_saved_path to be populated")
	}
	if _, err := os.Stat(scRes.ExtraSavedPath); err != nil {
		t.Fatalf("extra shared GPX missing at %s: %v", scRes.ExtraSavedPath, err)
	}

	// Confirm shortcut did NOT inflate main trip total distance
	rec = doJSON(t, mux, "GET", "/api/trips/1", nil)
	var tripAfter struct {
		Trip db.Trip `json:"trip"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &tripAfter)
	if tripAfter.Trip.TotalDistM != origDist {
		t.Fatalf("shortcut should not inflate trip main distance: orig=%.1f after=%.1f", origDist, tripAfter.Trip.TotalDistM)
	}

	// 8. Metadata & waypoint edits keep file_mtime synced so Archive Rescan doesn't re-index them
	rec = doJSON(t, mux, "PATCH", "/api/tracks/1", map[string]any{"name": "Day 1 Renamed"})
	if rec.Code != http.StatusOK {
		t.Fatalf("patch track failed: %d %s", rec.Code, rec.Body.String())
	}
	rec = doJSON(t, mux, "POST", "/api/archive/rescan", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("rescan failed: %d %s", rec.Code, rec.Body.String())
	}
	var rescanRep struct {
		ImportedTracks int `json:"imported_tracks"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &rescanRep)
	if rescanRep.ImportedTracks != 0 {
		t.Fatalf("expected 0 re-indexed tracks after metadata/waypoint sync, got %d", rescanRep.ImportedTracks)
	}

	// 9. GET /api/tracks/1 memoization invalidates properly after reverse
	rec = doJSON(t, mux, "GET", "/api/tracks/1", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("get track failed: %d", rec.Code)
	}
	var detBefore struct {
		Points []detailPoint `json:"points"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &detBefore)
	rec = doJSON(t, mux, "POST", "/api/tracks/1/reverse", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("reverse track failed: %d", rec.Code)
	}
	rec = doJSON(t, mux, "GET", "/api/tracks/1", nil)
	var detAfter struct {
		Points []detailPoint `json:"points"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &detAfter)
	if len(detBefore.Points) < 2 || len(detAfter.Points) < 2 || detBefore.Points[0].Lat == detAfter.Points[0].Lat {
		t.Fatalf("expected track cache invalidated after reverse: before=%v after=%v", detBefore.Points[0], detAfter.Points[0])
	}
}

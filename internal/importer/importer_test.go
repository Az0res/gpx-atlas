package importer

import (
	"archive/zip"
	"bytes"
	"compress/gzip"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Az0res/gpx-atlas/internal/config"
	"github.com/Az0res/gpx-atlas/internal/db"
	"github.com/Az0res/gpx-atlas/internal/geo"
	"github.com/Az0res/gpx-atlas/internal/gpxio"
	"github.com/Az0res/gpx-atlas/internal/tiles"
)

func newTestEnv(t *testing.T) (*config.Config, *db.Store, *Service) {
	t.Helper()
	root := t.TempDir()
	cfg := &config.Config{
		GPXDir:    filepath.Join(root, "gpx"),
		DBDir:     filepath.Join(root, "db"),
		CacheDir:  filepath.Join(root, "cache"),
		ImportDir: filepath.Join(root, "import"),
	}
	for _, d := range []string{cfg.GPXDir, filepath.Join(cfg.GPXDir, "_drafts"), cfg.DBDir, cfg.CacheDir, cfg.ImportDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	store, err := db.Open(cfg.DBPath())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	return cfg, store, New(cfg, store)
}

func TestRecursiveImportDedupeAndStravaZip(t *testing.T) {
	cfg, store, svc := newTestEnv(t)

	startT := time.Date(2026, 6, 10, 8, 0, 0, 0, time.UTC)
	doc := &gpxio.Document{
		Name:         "Innsbruck Morning Hike",
		ActivityType: "hiking",
		Time:         &startT,
		Points: []geo.Point{
			{Lat: 47.2692, Lon: 11.4041, Ele: 600, HasEle: true, Time: &startT},
			{Lat: 47.2750, Lon: 11.4120, Ele: 820, HasEle: true},
			{Lat: 47.2810, Lon: 11.4200, Ele: 1050, HasEle: true},
		},
	}

	// 1. Drop GPX inside nested import folder -> should auto-detect Austria
	srcFolder := filepath.Join(cfg.ImportDir, "nested", "sub")
	if err := os.MkdirAll(srcFolder, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := gpxio.WriteFile(filepath.Join(srcFolder, "innsbruck_hike.gpx"), doc); err != nil {
		t.Fatal(err)
	}

	rep, err := svc.ImportFolder(cfg.ImportDir)
	if err != nil {
		t.Fatalf("ImportFolder failed: %v", err)
	}
	if rep.ImportedTracks != 1 || rep.Countries["Austria"] != 1 {
		t.Fatalf("unexpected import report: %+v", rep)
	}

	// 2. Import matching TCX (higher priority 2 > GPX 1) -> should replace rather than duplicate
	tcxXML := `<?xml version="1.0" encoding="UTF-8"?>
<TrainingCenterDatabase>
  <Activities>
    <Activity Sport="Hiking">
      <Id>2026-06-10T08:00:00Z</Id>
      <Notes>Garmin Innsbruck Hike</Notes>
      <Lap>
        <Track>
          <Trackpoint><Time>2026-06-10T08:00:15Z</Time><Position><LatitudeDegrees>47.2692</LatitudeDegrees><LongitudeDegrees>11.4041</LongitudeDegrees></Position><AltitudeMeters>605</AltitudeMeters></Trackpoint>
          <Trackpoint><Time>2026-06-10T08:30:00Z</Time><Position><LatitudeDegrees>47.2750</LatitudeDegrees><LongitudeDegrees>11.4120</LongitudeDegrees></Position><AltitudeMeters>825</AltitudeMeters></Trackpoint>
          <Trackpoint><Time>2026-06-10T09:00:00Z</Time><Position><LatitudeDegrees>47.2810</LatitudeDegrees><LongitudeDegrees>11.4200</LongitudeDegrees></Position><AltitudeMeters>1055</AltitudeMeters></Trackpoint>
        </Track>
      </Lap>
    </Activity>
  </Activities>
</TrainingCenterDatabase>`
	rep2, err := svc.ImportUpload("activity.tcx", []byte(tcxXML))
	if err != nil {
		t.Fatalf("TCX upload failed: %v", err)
	}
	if rep2.ReplacedTracks != 1 || rep2.Duplicates != 0 {
		t.Fatalf("expected TCX to replace GPX, got %+v", rep2)
	}

	// 3. Re-import GPX inside a Strava ZIP -> same activity should be skipped as duplicate,
	//    plus a second distinct Swiss ride should import into Switzerland!
	otherT := time.Date(2026, 8, 2, 9, 0, 0, 0, time.UTC)
	swissDoc := &gpxio.Document{
		Name:         "Raw Name",
		ActivityType: "other",
		Time:         &otherT,
		Points: []geo.Point{
			{Lat: 47.3769, Lon: 8.5417, Ele: 410, HasEle: true, Time: &otherT},
			{Lat: 47.3900, Lon: 8.5600, Ele: 520, HasEle: true},
		},
	}
	swissRaw, _ := gpxio.Marshal(swissDoc)
	var swissGZ bytes.Buffer
	gw := gzip.NewWriter(&swissGZ)
	_, _ = gw.Write(swissRaw)
	_ = gw.Close()

	dupRaw, _ := gpxio.Marshal(doc)

	var zipBuf bytes.Buffer
	zw := zip.NewWriter(&zipBuf)
	fCSV, _ := zw.Create("activities.csv")
	_, _ = fCSV.Write([]byte("Activity ID,Activity Date,Activity Name,Activity Type,Filename\n1,\"Aug 2, 2026, 9:00:00 AM\",Zurich Gravel Spin,Gravel Ride,activities/1.gpx.gz\n"))
	f1, _ := zw.Create("activities/1.gpx.gz")
	_, _ = f1.Write(swissGZ.Bytes())
	f2, _ := zw.Create("activities/dup.gpx")
	_, _ = f2.Write(dupRaw)
	_ = zw.Close()

	rep3, err := svc.ImportUpload("strava_export.zip", zipBuf.Bytes())
	if err != nil {
		t.Fatalf("Strava ZIP failed: %v", err)
	}
	if rep3.ImportedTracks != 1 || rep3.Duplicates != 1 || rep3.Countries["Switzerland"] != 1 {
		t.Fatalf("unexpected Strava ZIP report: %+v", rep3)
	}

	tracks, err := store.ListTracks(db.TrackFilter{Country: "Switzerland"})
	if err != nil || len(tracks) != 1 {
		t.Fatalf("expected 1 Swiss track, got %d (%v)", len(tracks), err)
	}
	if tracks[0].Name != "Zurich Gravel Spin" || tracks[0].ActivityType != "gravel" || tracks[0].Source != "strava" {
		t.Fatalf("Strava CSV metadata not applied: %+v", tracks[0])
	}
}

func TestGoogleTimelineTeleportFilterAndHeatmapTile(t *testing.T) {
	cfg, store, svc := newTestEnv(t)

	// Modern on-device Timeline.json with normal movement + a transatlantic flight teleport
	modernJSON := `{
		"semanticSegments": [
			{
				"startTime": "2026-05-01T10:00:00Z",
				"timelinePath": [
					{"point": "47.2690°, 11.4000°", "time": "2026-05-01T10:00:00Z"},
					{"point": "47.2710°, 11.4040°", "time": "2026-05-01T10:05:00Z"},
					{"point": "47.2740°, 11.4090°", "time": "2026-05-01T10:10:00Z"},
					{"point": "40.7128°, -74.0060°", "time": "2026-05-01T11:00:00Z"}
				]
			}
		]
	}`

	rep, err := svc.ImportUpload("Timeline.json", []byte(modernJSON))
	if err != nil {
		t.Fatalf("Timeline import failed: %v", err)
	}
	if rep.TeleportsDropped != 1 {
		t.Fatalf("expected 1 teleport dropped, got %+v", rep)
	}
	if rep.TimelineSegments < 2 {
		t.Fatalf("expected valid segments imported, got %+v", rep)
	}

	// Also verify legacy Records.json schema
	legacyJSON := `{"locations": [
		{"latitudeE7": 472690000, "longitudeE7": 114000000, "timestamp": "2025-04-01T08:00:00Z"},
		{"latitudeE7": 472720000, "longitudeE7": 114050000, "timestamp": "2025-04-01T08:10:00Z"}
	]}`
	segs, stats, err := ParseGoogleTimeline(strings.NewReader(legacyJSON))
	if err != nil || len(segs) != 1 || stats.TeleportsDropped != 0 {
		t.Fatalf("legacy timeline parse failed: len=%d stats=%+v err=%v", len(segs), stats, err)
	}

	// Render a heatmap PNG tile covering Innsbruck (z=11, x=1088, y=717)
	tileSvc := tiles.New(cfg, store)
	pngBytes, err := tileSvc.RenderTimelineTile(11, 1088, 717)
	if err != nil {
		t.Fatalf("RenderTimelineTile failed: %v", err)
	}
	img, err := png.Decode(bytes.NewReader(pngBytes))
	if err != nil {
		t.Fatalf("tile is not a valid PNG: %v", err)
	}
	if img.Bounds().Dx() != 256 || img.Bounds().Dy() != 256 {
		t.Fatalf("expected 256x256 tile, got %v", img.Bounds())
	}
}

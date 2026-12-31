package importer

import (
	"archive/zip"
	"bytes"
	"compress/gzip"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Az0res/gpx-atlas/internal/config"
	"github.com/Az0res/gpx-atlas/internal/db"
	"github.com/Az0res/gpx-atlas/internal/geo"
	"github.com/Az0res/gpx-atlas/internal/gpxio"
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

package gpxio

import (
	"bytes"
	"math"
	"testing"
	"time"

	"github.com/Az0res/gpx-atlas/internal/geo"
)

func TestGPXMarshalParseAndSplitConservation(t *testing.T) {
	now := time.Date(2026, 7, 14, 7, 0, 0, 0, time.UTC)
	pts := []geo.Point{
		{Lat: 47.30, Lon: 11.20, Ele: 1000, HasEle: true, Time: &now},
		{Lat: 47.31, Lon: 11.22, Ele: 1200, HasEle: true},
		{Lat: 47.32, Lon: 11.24, Ele: 1450, HasEle: true},
		{Lat: 47.33, Lon: 11.26, Ele: 1300, HasEle: true},
		{Lat: 47.34, Lon: 11.28, Ele: 1600, HasEle: true},
	}
	doc := &Document{
		Name:         "Karwendel Traverse",
		ActivityType: "hiking",
		Time:         &now,
		Points:       pts,
		Waypoints: []Waypoint{
			{Lat: 47.32, Lon: 11.24, Ele: 1450, HasEle: true, Name: "Hallerangerhaus", Category: "hut", Desc: "Night 1"},
		},
	}

	raw, err := Marshal(doc)
	if err != nil {
		t.Fatalf("marshal failed: %v", err)
	}
	parsed, err := Parse(bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("parse failed: %v", err)
	}
	if parsed.Name != doc.Name || len(parsed.Points) != len(pts) || len(parsed.Waypoints) != 1 {
		t.Fatalf("roundtrip mismatch: name=%q pts=%d wpts=%d", parsed.Name, len(parsed.Points), len(parsed.Waypoints))
	}
	if parsed.Waypoints[0].Category != "hut" {
		t.Fatalf("expected waypoint category hut, got %q", parsed.Waypoints[0].Category)
	}

	// Verify lossless multi-day split distance conservation
	fullDist := geo.ComputeStats(parsed.Points).DistanceM
	days := SplitPoints(parsed.Points, []int{2})
	if len(days) != 2 {
		t.Fatalf("expected 2 days, got %d", len(days))
	}
	sumDist := geo.ComputeStats(days[0]).DistanceM + geo.ComputeStats(days[1]).DistanceM
	if math.Abs(fullDist-sumDist) > 0.01 {
		t.Fatalf("split distance drift: full=%.2f sum=%.2f", fullDist, sumDist)
	}
	// Verify boundary continuity
	if days[0][len(days[0])-1].Lat != days[1][0].Lat {
		t.Fatalf("expected shared boundary point between Day 1 and Day 2")
	}

	// Dated folder naming
	if got := FormatDatedName("2026-07-14", "Karwendel Traverse"); got != "2026-07-14_Karwendel-Traverse" {
		t.Fatalf("unexpected dated name: %q", got)
	}
	if got := FormatDatedName("2026-07", "Karwendel Traverse"); got != "2026-07_Karwendel-Traverse" {
		t.Fatalf("unexpected month dated name: %q", got)
	}
	if got := FormatDatedName("", "Karwendel Traverse"); got != "Karwendel-Traverse" {
		t.Fatalf("unexpected undated name: %q", got)
	}
}

func TestMultiTrackGPXPreservesDisjointSegments(t *testing.T) {
	multiGPX := `<?xml version="1.0" encoding="UTF-8"?>
<gpx version="1.1">
  <trk><trkseg>
    <trkpt lat="68.38" lon="27.50"><ele>300</ele></trkpt>
    <trkpt lat="68.37" lon="27.52"><ele>320</ele></trkpt>
  </trkseg></trk>
  <trk><trkseg>
    <trkpt lat="68.12" lon="27.80"><ele>250</ele></trkpt>
    <trkpt lat="68.13" lon="27.82"><ele>270</ele></trkpt>
  </trkseg></trk>
</gpx>`

	doc, err := Parse(bytes.NewReader([]byte(multiGPX)))
	if err != nil {
		t.Fatalf("parse failed: %v", err)
	}
	segs := doc.AllSegments()
	if len(segs) != 2 {
		t.Fatalf("expected 2 disjoint segments, got %d", len(segs))
	}

	// Distance must NOT include the ~30km straight jump between trk 1 and trk 2
	st := geo.ComputeStatsSegments(segs)
	if st.DistanceM > 4000 {
		t.Fatalf("disjoint segment jump leaked into distance: %.1fm", st.DistanceM)
	}

	// Marshal + re-parse must preserve both segments
	raw, err := Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	doc2, err := Parse(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	if len(doc2.AllSegments()) != 2 {
		t.Fatalf("expected 2 segments after marshal round-trip, got %d", len(doc2.AllSegments()))
	}

	// Binary segment encoding round-trip
	blob := geo.EncodeCoordsSegments(segs)
	decoded := geo.DecodeCoordsSegments(blob)
	if len(decoded) != 2 || len(decoded[0]) != 2 || len(decoded[1]) != 2 {
		t.Fatalf("unexpected decoded segments: %+v", decoded)
	}
}

func TestWaypointIconsGPXRoundTrip(t *testing.T) {
	allIcons := []string{
		"camp", "campfire", "water", "spring", "waterfall", "swimming",
		"hut", "shelter", "lodging", "food", "cafe", "shop",
		"peak", "pass", "viewpoint", "parking", "train", "bus",
		"trailhead", "bike", "bridge", "landmark", "hazard", "flag",
	}
	wpts := make([]Waypoint, 0, len(allIcons))
	for i, ic := range allIcons {
		wpts = append(wpts, Waypoint{
			Lat:  47.0 + float64(i)*0.001,
			Lon:  11.0 + float64(i)*0.001,
			Name: "Wpt " + ic,
			Icon: ic,
		})
	}
	raw, err := Marshal(&Document{Name: "Icon Test", Waypoints: wpts})
	if err != nil {
		t.Fatalf("marshal failed: %v", err)
	}
	parsed, err := Parse(bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("parse failed: %v", err)
	}
	if len(parsed.Waypoints) != len(allIcons) {
		t.Fatalf("expected %d waypoints, got %d", len(allIcons), len(parsed.Waypoints))
	}
	for i, ic := range allIcons {
		got := parsed.Waypoints[i]
		if got.Icon != ic {
			t.Errorf("icon %q round-tripped as %q (cat=%q)", ic, got.Icon, got.Category)
		}
		if got.Category != CategoryForIcon(ic) {
			t.Errorf("icon %q expected category %q, got %q", ic, CategoryForIcon(ic), got.Category)
		}
	}

	// Legacy GPX compatibility: <type>hut</type> + <sym>Lodging</sym> stays hut
	legacy := `<?xml version="1.0" encoding="UTF-8"?>
<gpx version="1.1"><wpt lat="68.1" lon="27.4"><name>Old Hut</name><sym>Lodging</sym><type>hut</type></wpt></gpx>`
	lp, err := Parse(bytes.NewReader([]byte(legacy)))
	if err != nil {
		t.Fatal(err)
	}
	if len(lp.Waypoints) != 1 || lp.Waypoints[0].Icon != "hut" || lp.Waypoints[0].Category != "hut" {
		t.Fatalf("legacy hut mismatch: %+v", lp.Waypoints)
	}
}

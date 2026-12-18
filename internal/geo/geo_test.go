package geo

import (
	"math"
	"testing"
)

func TestCountryForCoordAndAlias(t *testing.T) {
	cases := []struct {
		name string
		lat  float64
		lon  float64
		want string
	}{
		{"Innsbruck", 47.2692, 11.4041, "Austria"},
		{"Zurich", 47.3769, 8.5417, "Switzerland"},
		{"Munich", 48.1351, 11.5820, "Germany"},
		{"Cortina", 46.5405, 12.1357, "Italy"},
		{"Chamonix", 45.9237, 6.8694, "France"},
	}
	for _, tc := range cases {
		got := CountryForCoord(tc.lat, tc.lon)
		if got != tc.want {
			t.Errorf("%s (%.4f, %.4f): got %q, want %q", tc.name, tc.lat, tc.lon, got, tc.want)
		}
	}

	if c, ok := MatchCountryName("Österreich"); !ok || c != "Austria" {
		t.Fatalf("expected Österreich -> Austria, got %q (%v)", c, ok)
	}
	if c, ok := MatchCountryName("ch"); !ok || c != "Switzerland" {
		t.Fatalf("expected ch -> Switzerland, got %q (%v)", c, ok)
	}
}

func TestComputeStatsAndEncodeDecode(t *testing.T) {
	pts := []Point{
		{Lat: 47.2690, Lon: 11.4000, Ele: 600, HasEle: true},
		{Lat: 47.2700, Lon: 11.4050, Ele: 601, HasEle: true}, // <2.5m jitter ignored
		{Lat: 47.2720, Lon: 11.4100, Ele: 650, HasEle: true}, // +50m
		{Lat: 47.2750, Lon: 11.4150, Ele: 620, HasEle: true}, // -30m
	}
	st := ComputeStats(pts)
	if st.DistanceM < 1000 || st.DistanceM > 1600 {
		t.Fatalf("unexpected distance: %.1fm", st.DistanceM)
	}
	if math.Abs(st.AscentM-50.0) > 0.1 {
		t.Fatalf("expected ~50m ascent, got %.2f", st.AscentM)
	}
	if math.Abs(st.DescentM-30.0) > 0.1 {
		t.Fatalf("expected ~30m descent, got %.2f", st.DescentM)
	}

	blob := EncodeCoords(pts)
	dec := DecodeCoords(blob)
	if len(dec) != len(pts) {
		t.Fatalf("decoded len %d != %d", len(dec), len(pts))
	}
	if math.Abs(dec[0][0]-pts[0].Lon) > 1e-4 || math.Abs(dec[0][1]-pts[0].Lat) > 1e-4 {
		t.Fatalf("decode mismatch: %+v", dec[0])
	}
}

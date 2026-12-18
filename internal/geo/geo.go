package geo

import (
	"encoding/binary"
	"math"
	"time"

	"github.com/paulmach/orb"
	"github.com/paulmach/orb/simplify"
)

const earthRadiusM = 6371008.8

type Point struct {
	Lat    float64    `json:"lat"`
	Lon    float64    `json:"lon"`
	Ele    float64    `json:"ele"`
	HasEle bool       `json:"has_ele"`
	Time   *time.Time `json:"time,omitempty"`
}

type Stats struct {
	DistanceM float64 `json:"distance_m"`
	AscentM   float64 `json:"ascent_m"`
	DescentM  float64 `json:"descent_m"`
	MinEleM   float64 `json:"min_ele_m"`
	MaxEleM   float64 `json:"max_ele_m"`
	HasEle    bool    `json:"has_ele"`
	StartLat  float64 `json:"start_lat"`
	StartLon  float64 `json:"start_lon"`
	MinLat    float64 `json:"min_lat"`
	MaxLat    float64 `json:"max_lat"`
	MinLon    float64 `json:"min_lon"`
	MaxLon    float64 `json:"max_lon"`
}

func HaversineM(lat1, lon1, lat2, lon2 float64) float64 {
	dLat := (lat2 - lat1) * math.Pi / 180.0
	dLon := (lon2 - lon1) * math.Pi / 180.0
	rLat1 := lat1 * math.Pi / 180.0
	rLat2 := lat2 * math.Pi / 180.0

	sinLat := math.Sin(dLat / 2)
	sinLon := math.Sin(dLon / 2)
	a := sinLat*sinLat + math.Cos(rLat1)*math.Cos(rLat2)*sinLon*sinLon
	if a > 1 {
		a = 1
	}
	return 2 * earthRadiusM * math.Asin(math.Sqrt(a))
}

// ComputeStats calculates distance, filtered ascent/descent, elevation bounds, and geographic bbox.
// Uses a 2.5m elevation hysteresis threshold to suppress barometric/GPS jitter while remaining accurate.
func ComputeStats(pts []Point) Stats {
	var s Stats
	if len(pts) == 0 {
		return s
	}
	s.StartLat = pts[0].Lat
	s.StartLon = pts[0].Lon
	s.MinLat, s.MaxLat = pts[0].Lat, pts[0].Lat
	s.MinLon, s.MaxLon = pts[0].Lon, pts[0].Lon

	const eleThreshold = 2.5
	var refEle float64
	refInit := false

	for i, p := range pts {
		if p.Lat < s.MinLat {
			s.MinLat = p.Lat
		}
		if p.Lat > s.MaxLat {
			s.MaxLat = p.Lat
		}
		if p.Lon < s.MinLon {
			s.MinLon = p.Lon
		}
		if p.Lon > s.MaxLon {
			s.MaxLon = p.Lon
		}
		if i > 0 {
			s.DistanceM += HaversineM(pts[i-1].Lat, pts[i-1].Lon, p.Lat, p.Lon)
		}
		if p.HasEle && !math.IsNaN(p.Ele) {
			if !s.HasEle {
				s.HasEle = true
				s.MinEleM = p.Ele
				s.MaxEleM = p.Ele
				refEle = p.Ele
				refInit = true
			} else {
				if p.Ele < s.MinEleM {
					s.MinEleM = p.Ele
				}
				if p.Ele > s.MaxEleM {
					s.MaxEleM = p.Ele
				}
				if refInit {
					diff := p.Ele - refEle
					if diff >= eleThreshold {
						s.AscentM += diff
						refEle = p.Ele
					} else if diff <= -eleThreshold {
						s.DescentM += -diff
						refEle = p.Ele
					}
				}
			}
		}
	}
	return s
}

// CumulativeDistancesM returns cumulative distance in meters at each point index.
func CumulativeDistancesM(pts []Point) []float64 {
	out := make([]float64, len(pts))
	for i := 1; i < len(pts); i++ {
		out[i] = out[i-1] + HaversineM(pts[i-1].Lat, pts[i-1].Lon, pts[i].Lat, pts[i].Lon)
	}
	return out
}

// SimplifyPoints runs Douglas-Peucker simplification in degrees (e.g. 0.00012 ~ 13m).
func SimplifyPoints(pts []Point, epsilonDeg float64) []Point {
	if len(pts) <= 2 || epsilonDeg <= 0 {
		out := make([]Point, len(pts))
		copy(out, pts)
		return out
	}
	ls := make(orb.LineString, len(pts))
	for i, p := range pts {
		ls[i] = orb.Point{p.Lon, p.Lat}
	}
	simplified := simplify.DouglasPeucker(epsilonDeg).LineString(ls)
	// Map simplified vertices back to original Point metadata in order.
	out := make([]Point, 0, len(simplified))
	j := 0
	for _, sp := range simplified {
		for j < len(pts) {
			if pts[j].Lon == sp[0] && pts[j].Lat == sp[1] {
				out = append(out, pts[j])
				j++
				break
			}
			j++
		}
	}
	if len(out) < 2 {
		return []Point{pts[0], pts[len(pts)-1]}
	}
	return out
}

// ComputeStatsSegments computes combined stats over multiple disjoint segments without
// counting straight-line jumps between separate segments.
func ComputeStatsSegments(segs [][]Point) Stats {
	var total Stats
	hasAny := false
	for _, seg := range segs {
		if len(seg) == 0 {
			continue
		}
		st := ComputeStats(seg)
		if !hasAny {
			total = st
			hasAny = true
			continue
		}
		total.DistanceM += st.DistanceM
		total.AscentM += st.AscentM
		total.DescentM += st.DescentM
		if st.MinLat < total.MinLat {
			total.MinLat = st.MinLat
		}
		if st.MaxLat > total.MaxLat {
			total.MaxLat = st.MaxLat
		}
		if st.MinLon < total.MinLon {
			total.MinLon = st.MinLon
		}
		if st.MaxLon > total.MaxLon {
			total.MaxLon = st.MaxLon
		}
		if st.HasEle {
			if !total.HasEle {
				total.HasEle = true
				total.MinEleM = st.MinEleM
				total.MaxEleM = st.MaxEleM
			} else {
				if st.MinEleM < total.MinEleM {
					total.MinEleM = st.MinEleM
				}
				if st.MaxEleM > total.MaxEleM {
					total.MaxEleM = st.MaxEleM
				}
			}
		}
	}
	return total
}

// EncodeCoordsSegments packs one or more disjoint segments into a compact binary blob.
// Single-segment tracks use legacy flat format; multi-segment tracks use a "MSEG" header.
func EncodeCoordsSegments(segs [][]Point) []byte {
	nonEmpty := make([][]Point, 0, len(segs))
	for _, s := range segs {
		if len(s) >= 2 {
			nonEmpty = append(nonEmpty, s)
		}
	}
	if len(nonEmpty) == 0 {
		return nil
	}
	if len(nonEmpty) == 1 {
		return EncodeCoords(nonEmpty[0])
	}
	totalBytes := 8
	for _, s := range nonEmpty {
		totalBytes += 4 + len(s)*8
	}
	buf := make([]byte, totalBytes)
	copy(buf[:4], "MSEG")
	binary.LittleEndian.PutUint32(buf[4:8], uint32(len(nonEmpty)))
	off := 8
	for _, s := range nonEmpty {
		binary.LittleEndian.PutUint32(buf[off:off+4], uint32(len(s)))
		off += 4
		for _, p := range s {
			binary.LittleEndian.PutUint32(buf[off:], math.Float32bits(float32(p.Lon)))
			binary.LittleEndian.PutUint32(buf[off+4:], math.Float32bits(float32(p.Lat)))
			off += 8
		}
	}
	return buf
}

// DecodeCoordsSegments unpacks both legacy flat blobs and "MSEG" multi-segment blobs.
func DecodeCoordsSegments(buf []byte) [][][2]float64 {
	if len(buf) >= 8 && string(buf[:4]) == "MSEG" {
		numSegs := int(binary.LittleEndian.Uint32(buf[4:8]))
		off := 8
		out := make([][][2]float64, 0, numSegs)
		for s := 0; s < numSegs && off+4 <= len(buf); s++ {
			n := int(binary.LittleEndian.Uint32(buf[off : off+4]))
			off += 4
			if off+n*8 > len(buf) {
				break
			}
			coords := make([][2]float64, n)
			for i := 0; i < n; i++ {
				lon := float64(math.Float32frombits(binary.LittleEndian.Uint32(buf[off:])))
				lat := float64(math.Float32frombits(binary.LittleEndian.Uint32(buf[off+4:])))
				coords[i] = [2]float64{lon, lat}
				off += 8
			}
			if len(coords) >= 2 {
				out = append(out, coords)
			}
		}
		return out
	}
	single := DecodeCoords(buf)
	if len(single) < 2 {
		return nil
	}
	return [][][2]float64{single}
}

// EncodeCoords packs lon/lat pairs as little-endian float32 pairs for compact SQLite storage.
func EncodeCoords(pts []Point) []byte {
	buf := make([]byte, len(pts)*8)
	for i, p := range pts {
		binary.LittleEndian.PutUint32(buf[i*8:], math.Float32bits(float32(p.Lon)))
		binary.LittleEndian.PutUint32(buf[i*8+4:], math.Float32bits(float32(p.Lat)))
	}
	return buf
}

// DecodeCoords unpacks float32 lon/lat pairs to [][2]float64 in GeoJSON order [lon, lat].
func DecodeCoords(buf []byte) [][2]float64 {
	n := len(buf) / 8
	out := make([][2]float64, n)
	for i := 0; i < n; i++ {
		lon := float64(math.Float32frombits(binary.LittleEndian.Uint32(buf[i*8:])))
		lat := float64(math.Float32frombits(binary.LittleEndian.Uint32(buf[i*8+4:])))
		out[i] = [2]float64{lon, lat}
	}
	return out
}

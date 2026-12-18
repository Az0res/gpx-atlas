package importer

import (
	"encoding/json"
	"fmt"
	"io"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Az0res/gpx-atlas/internal/db"
	"github.com/Az0res/gpx-atlas/internal/geo"
)

type rawTimelinePt struct {
	Lat  float64
	Lon  float64
	TS   int64
	Mode string
}

type TimelineParseStats struct {
	RawPoints        int `json:"raw_points"`
	SegmentsImported int `json:"segments_imported"`
	TeleportsDropped int `json:"teleports_dropped"`
}

// ParseGoogleTimeline parses both:
// 1. Legacy Google Takeout Records.json (`locations: [{latitudeE7, longitudeE7, timestamp/timestampMs}]`)
// 2. Legacy Semantic Location History (`timelineObjects: [{activitySegment, placeVisit}]`)
// 3. Modern on-device Android/iOS Timeline.json (`semanticSegments` + `rawSignals`)
// Automatically filters teleport/flight jumps (>250 km/h, >25 km single jump, or >4h gap).
func ParseGoogleTimeline(r io.Reader) ([]db.TimelineSegment, TimelineParseStats, error) {
	raw, err := io.ReadAll(r)
	if err != nil {
		return nil, TimelineParseStats{}, err
	}

	var root map[string]json.RawMessage
	if err := json.Unmarshal(raw, &root); err != nil {
		return nil, TimelineParseStats{}, fmt.Errorf("parse timeline json: %w", err)
	}

	var pts []rawTimelinePt

	// Schema 1: Legacy Records.json
	if locRaw, ok := root["locations"]; ok {
		var locs []struct {
			LatE7       int64  `json:"latitudeE7"`
			LonE7       int64  `json:"longitudeE7"`
			Timestamp   string `json:"timestamp"`
			TimestampMs string `json:"timestampMs"`
			Activity    []struct {
				Activity []struct {
					Type       string `json:"type"`
					Confidence int    `json:"confidence"`
				} `json:"activity"`
			} `json:"activity"`
		}
		if err := json.Unmarshal(locRaw, &locs); err == nil {
			for _, l := range locs {
				lat := float64(l.LatE7) / 1e7
				lon := float64(l.LonE7) / 1e7
				if !validCoord(lat, lon) {
					continue
				}
				ts := parseTimelineTime(l.Timestamp, l.TimestampMs)
				mode := ""
				if len(l.Activity) > 0 && len(l.Activity[0].Activity) > 0 {
					mode = strings.ToLower(l.Activity[0].Activity[0].Type)
				}
				pts = append(pts, rawTimelinePt{Lat: lat, Lon: lon, TS: ts, Mode: mode})
			}
		}
	}

	// Schema 2: Legacy Semantic Location History (timelineObjects)
	if objRaw, ok := root["timelineObjects"]; ok {
		var objs []struct {
			ActivitySegment *struct {
				ActivityType string `json:"activityType"`
				Duration     struct {
					StartTimestamp string `json:"startTimestamp"`
				} `json:"duration"`
				StartLocation struct {
					LatE7 int64 `json:"latitudeE7"`
					LonE7 int64 `json:"longitudeE7"`
				} `json:"startLocation"`
				EndLocation struct {
					LatE7 int64 `json:"latitudeE7"`
					LonE7 int64 `json:"longitudeE7"`
				} `json:"endLocation"`
				WaypointPath *struct {
					Waypoints []struct {
						LatE7 int64 `json:"latE7"`
						LngE7 int64 `json:"lngE7"`
					} `json:"waypoints"`
				} `json:"waypointPath"`
				SimplifiedRawPath *struct {
					Points []struct {
						LatE7     int64  `json:"latE7"`
						LngE7     int64  `json:"lngE7"`
						Timestamp string `json:"timestamp"`
					} `json:"points"`
				} `json:"simplifiedRawPath"`
			} `json:"activitySegment"`
			PlaceVisit *struct {
				Duration struct {
					StartTimestamp string `json:"startTimestamp"`
				} `json:"duration"`
				Location struct {
					LatE7 int64 `json:"latitudeE7"`
					LonE7 int64 `json:"longitudeE7"`
				} `json:"location"`
			} `json:"placeVisit"`
		}
		if err := json.Unmarshal(objRaw, &objs); err == nil {
			for _, o := range objs {
				if o.ActivitySegment != nil {
					seg := o.ActivitySegment
					mode := strings.ToLower(seg.ActivityType)
					baseTS := parseTimelineTime(seg.Duration.StartTimestamp, "")
					if seg.SimplifiedRawPath != nil && len(seg.SimplifiedRawPath.Points) > 0 {
						for _, p := range seg.SimplifiedRawPath.Points {
							lat, lon := float64(p.LatE7)/1e7, float64(p.LngE7)/1e7
							if validCoord(lat, lon) {
								ts := parseTimelineTime(p.Timestamp, "")
								if ts == 0 {
									ts = baseTS
								}
								pts = append(pts, rawTimelinePt{Lat: lat, Lon: lon, TS: ts, Mode: mode})
							}
						}
					} else if seg.WaypointPath != nil && len(seg.WaypointPath.Waypoints) > 0 {
						for i, p := range seg.WaypointPath.Waypoints {
							lat, lon := float64(p.LatE7)/1e7, float64(p.LngE7)/1e7
							if validCoord(lat, lon) {
								pts = append(pts, rawTimelinePt{Lat: lat, Lon: lon, TS: baseTS + int64(i*60), Mode: mode})
							}
						}
					} else {
						lat1, lon1 := float64(seg.StartLocation.LatE7)/1e7, float64(seg.StartLocation.LonE7)/1e7
						lat2, lon2 := float64(seg.EndLocation.LatE7)/1e7, float64(seg.EndLocation.LonE7)/1e7
						if validCoord(lat1, lon1) {
							pts = append(pts, rawTimelinePt{Lat: lat1, Lon: lon1, TS: baseTS, Mode: mode})
						}
						if validCoord(lat2, lon2) {
							pts = append(pts, rawTimelinePt{Lat: lat2, Lon: lon2, TS: baseTS + 60, Mode: mode})
						}
					}
				}
				if o.PlaceVisit != nil {
					lat, lon := float64(o.PlaceVisit.Location.LatE7)/1e7, float64(o.PlaceVisit.Location.LonE7)/1e7
					if validCoord(lat, lon) {
						pts = append(pts, rawTimelinePt{
							Lat:  lat,
							Lon:  lon,
							TS:   parseTimelineTime(o.PlaceVisit.Duration.StartTimestamp, ""),
							Mode: "visit",
						})
					}
				}
			}
		}
	}

	// Schema 3: Modern on-device Timeline.json (`semanticSegments` + `rawSignals`)
	if segRaw, ok := root["semanticSegments"]; ok {
		var segs []struct {
			StartTime    string `json:"startTime"`
			TimelinePath []struct {
				Point string `json:"point"` // "47.2692124°, 11.4041024°" or "geo:47.26,11.40"
				Time  string `json:"time"`
			} `json:"timelinePath"`
			Activity *struct {
				Start struct {
					LatLng string `json:"latLng"`
				} `json:"start"`
				End struct {
					LatLng string `json:"latLng"`
				} `json:"end"`
				TopCandidate struct {
					Type string `json:"type"`
				} `json:"topCandidate"`
			} `json:"activity"`
			Visit *struct {
				TopCandidate struct {
					PlaceLocation struct {
						LatLng string `json:"latLng"`
					} `json:"placeLocation"`
				} `json:"topCandidate"`
			} `json:"visit"`
		}
		if err := json.Unmarshal(segRaw, &segs); err == nil {
			for _, s := range segs {
				baseTS := parseTimelineTime(s.StartTime, "")
				mode := ""
				if s.Activity != nil {
					mode = strings.ToLower(s.Activity.TopCandidate.Type)
				}
				if len(s.TimelinePath) > 0 {
					for _, tp := range s.TimelinePath {
						if lat, lon, ok := parseLatLngString(tp.Point); ok {
							ts := parseTimelineTime(tp.Time, "")
							if ts == 0 {
								ts = baseTS
							}
							pts = append(pts, rawTimelinePt{Lat: lat, Lon: lon, TS: ts, Mode: mode})
						}
					}
				} else if s.Activity != nil {
					if lat, lon, ok := parseLatLngString(s.Activity.Start.LatLng); ok {
						pts = append(pts, rawTimelinePt{Lat: lat, Lon: lon, TS: baseTS, Mode: mode})
					}
					if lat, lon, ok := parseLatLngString(s.Activity.End.LatLng); ok {
						pts = append(pts, rawTimelinePt{Lat: lat, Lon: lon, TS: baseTS + 60, Mode: mode})
					}
				}
				if s.Visit != nil {
					if lat, lon, ok := parseLatLngString(s.Visit.TopCandidate.PlaceLocation.LatLng); ok {
						pts = append(pts, rawTimelinePt{Lat: lat, Lon: lon, TS: baseTS, Mode: "visit"})
					}
				}
			}
		}
	}

	if sigRaw, ok := root["rawSignals"]; ok {
		var sigs []struct {
			Position *struct {
				LatLng    string `json:"LatLng"`
				LatLngLC  string `json:"latLng"`
				Timestamp string `json:"timestamp"`
			} `json:"position"`
		}
		if err := json.Unmarshal(sigRaw, &sigs); err == nil {
			for _, s := range sigs {
				if s.Position == nil {
					continue
				}
				str := s.Position.LatLng
				if str == "" {
					str = s.Position.LatLngLC
				}
				if lat, lon, ok := parseLatLngString(str); ok {
					pts = append(pts, rawTimelinePt{
						Lat:  lat,
						Lon:  lon,
						TS:   parseTimelineTime(s.Position.Timestamp, ""),
						Mode: "raw",
					})
				}
			}
		}
	}

	if len(pts) == 0 {
		return nil, TimelineParseStats{}, fmt.Errorf("no recognized Google Timeline points found in JSON")
	}

	sort.Slice(pts, func(i, j int) bool {
		return pts[i].TS < pts[j].TS
	})

	const (
		maxSpeedKmh    = 250.0   // Drops flights & GPS teleports
		maxSingleJumpM = 25000.0 // Drops >25 km single uninterpolated jumps
		maxGapSeconds  = 4 * 3600
		minStepM       = 15.0 // Deduplicate stationary GPS jitter
	)

	stats := TimelineParseStats{RawPoints: len(pts)}
	var segments []db.TimelineSegment

	prev := pts[0]
	for i := 1; i < len(pts); i++ {
		curr := pts[i]
		if curr.Mode == "flying" || curr.Mode == "in_plane" {
			stats.TeleportsDropped++
			prev = curr
			continue
		}
		distM := geo.HaversineM(prev.Lat, prev.Lon, curr.Lat, curr.Lon)
		if distM < minStepM {
			continue
		}

		dt := curr.TS - prev.TS
		isTeleport := false
		if distM > maxSingleJumpM {
			isTeleport = true
		} else if prev.TS > 0 && curr.TS > 0 {
			if dt > maxGapSeconds {
				isTeleport = true
			} else if dt > 0 {
				speedKmh := (distM / 1000.0) / (float64(dt) / 3600.0)
				if speedKmh > maxSpeedKmh {
					isTeleport = true
				}
			} else if distM > 5000 {
				// Same timestamp but >5 km apart -> teleport
				isTeleport = true
			}
		}

		if isTeleport {
			stats.TeleportsDropped++
			// Still record the new destination as a single point dot so visits show up
			segments = append(segments, db.TimelineSegment{
				Lat1: curr.Lat, Lon1: curr.Lon,
				Lat2: curr.Lat, Lon2: curr.Lon,
				TS: curr.TS, Mode: curr.Mode,
			})
			prev = curr
			continue
		}

		segments = append(segments, db.TimelineSegment{
			Lat1: prev.Lat, Lon1: prev.Lon,
			Lat2: curr.Lat, Lon2: curr.Lon,
			TS: curr.TS, Mode: curr.Mode,
		})
		prev = curr
	}

	stats.SegmentsImported = len(segments)
	return segments, stats, nil
}

func validCoord(lat, lon float64) bool {
	if math.IsNaN(lat) || math.IsNaN(lon) {
		return false
	}
	if lat < -90 || lat > 90 || lon < -180 || lon > 180 {
		return false
	}
	if math.Abs(lat) < 0.0001 && math.Abs(lon) < 0.0001 {
		return false
	}
	return true
}

func parseLatLngString(s string) (float64, float64, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, 0, false
	}
	s = strings.TrimPrefix(s, "geo:")
	s = strings.ReplaceAll(s, "°", "")
	parts := strings.Split(s, ",")
	if len(parts) != 2 {
		return 0, 0, false
	}
	lat, err1 := strconv.ParseFloat(strings.TrimSpace(parts[0]), 64)
	lon, err2 := strconv.ParseFloat(strings.TrimSpace(parts[1]), 64)
	if err1 != nil || err2 != nil || !validCoord(lat, lon) {
		return 0, 0, false
	}
	return lat, lon, true
}

func parseTimelineTime(iso string, msStr string) int64 {
	if iso != "" {
		for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02T15:04:05.000Z"} {
			if t, err := time.Parse(layout, strings.TrimSpace(iso)); err == nil {
				return t.Unix()
			}
		}
	}
	if msStr != "" {
		if ms, err := strconv.ParseInt(strings.TrimSpace(msStr), 10, 64); err == nil {
			return ms / 1000
		}
	}
	return 0
}

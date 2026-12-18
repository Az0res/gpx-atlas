package gpxio

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/Az0res/gpx-atlas/internal/geo"
)

type Waypoint struct {
	Lat      float64    `json:"lat"`
	Lon      float64    `json:"lon"`
	Ele      float64    `json:"ele,omitempty"`
	HasEle   bool       `json:"has_ele,omitempty"`
	Name     string     `json:"name"`
	Desc     string     `json:"desc,omitempty"`
	Category string     `json:"category"` // camp, water, food, hut, peak, parking, hazard, note
	Time     *time.Time `json:"time,omitempty"`
}

type Document struct {
	Name         string        `json:"name"`
	ActivityType string        `json:"activity_type"`
	Time         *time.Time    `json:"time,omitempty"`
	Points       []geo.Point   `json:"points"`
	Segments     [][]geo.Point `json:"segments,omitempty"`
	Waypoints    []Waypoint    `json:"waypoints"`
}

// AllSegments returns the document's disjoint track segments without merging them together.
func (d *Document) AllSegments() [][]geo.Point {
	if len(d.Segments) > 0 {
		return d.Segments
	}
	if len(d.Points) > 0 {
		return [][]geo.Point{d.Points}
	}
	return nil
}

// XML structs for GPX 1.1
type xmlGPX struct {
	XMLName  xml.Name     `xml:"gpx"`
	Version  string       `xml:"version,attr"`
	Creator  string       `xml:"creator,attr"`
	Xmlns    string       `xml:"xmlns,attr"`
	Metadata *xmlMetadata `xml:"metadata,omitempty"`
	Wpts     []xmlWpt     `xml:"wpt,omitempty"`
	Rtes     []xmlRte     `xml:"rte,omitempty"`
	Trks     []xmlTrk     `xml:"trk,omitempty"`
}

type xmlMetadata struct {
	Name string `xml:"name,omitempty"`
	Time string `xml:"time,omitempty"`
}

type xmlWpt struct {
	Lat  float64 `xml:"lat,attr"`
	Lon  float64 `xml:"lon,attr"`
	Ele  string  `xml:"ele,omitempty"`
	Time string  `xml:"time,omitempty"`
	Name string  `xml:"name,omitempty"`
	Desc string  `xml:"desc,omitempty"`
	Sym  string  `xml:"sym,omitempty"`
	Type string  `xml:"type,omitempty"`
}

type xmlRte struct {
	Name string   `xml:"name,omitempty"`
	Type string   `xml:"type,omitempty"`
	Pts  []xmlPt  `xml:"rtept,omitempty"`
}

type xmlTrk struct {
	Name string      `xml:"name,omitempty"`
	Type string      `xml:"type,omitempty"`
	Segs []xmlTrkSeg `xml:"trkseg,omitempty"`
}

type xmlTrkSeg struct {
	Pts []xmlPt `xml:"trkpt,omitempty"`
}

type xmlPt struct {
	Lat  float64 `xml:"lat,attr"`
	Lon  float64 `xml:"lon,attr"`
	Ele  string  `xml:"ele,omitempty"`
	Time string  `xml:"time,omitempty"`
}

func ParseFile(path string) (*Document, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	doc, err := Parse(f)
	if err != nil {
		return nil, err
	}
	if doc.Name == "" {
		base := filepath.Base(path)
		doc.Name = strings.TrimSuffix(base, filepath.Ext(base))
	}
	return doc, nil
}

func Parse(r io.Reader) (*Document, error) {
	raw, err := io.ReadAll(r)
	if err != nil {
		return nil, err
	}
	var gx xmlGPX
	if err := xml.Unmarshal(raw, &gx); err != nil {
		return nil, fmt.Errorf("xml parse gpx: %w", err)
	}

	doc := &Document{
		ActivityType: "other",
	}

	if gx.Metadata != nil {
		doc.Name = strings.TrimSpace(gx.Metadata.Name)
		if t := parseTime(gx.Metadata.Time); t != nil {
			doc.Time = t
		}
	}

	for _, w := range gx.Wpts {
		wp := Waypoint{
			Lat:      w.Lat,
			Lon:      w.Lon,
			Name:     strings.TrimSpace(w.Name),
			Desc:     strings.TrimSpace(w.Desc),
			Category: NormalizeCategory(w.Type, w.Sym),
			Time:     parseTime(w.Time),
		}
		if ele, ok := parseEle(w.Ele); ok {
			wp.Ele = ele
			wp.HasEle = true
		}
		doc.Waypoints = append(doc.Waypoints, wp)
	}

	for _, trk := range gx.Trks {
		if doc.Name == "" && strings.TrimSpace(trk.Name) != "" {
			doc.Name = strings.TrimSpace(trk.Name)
		}
		if doc.ActivityType == "other" && strings.TrimSpace(trk.Type) != "" {
			doc.ActivityType = NormalizeActivityType(trk.Type)
		}
		for _, seg := range trk.Segs {
			segPts := make([]geo.Point, 0, len(seg.Pts))
			for _, pt := range seg.Pts {
				p := geo.Point{
					Lat:  pt.Lat,
					Lon:  pt.Lon,
					Time: parseTime(pt.Time),
				}
				if ele, ok := parseEle(pt.Ele); ok {
					p.Ele = ele
					p.HasEle = true
				}
				segPts = append(segPts, p)
				doc.Points = append(doc.Points, p)
			}
			if len(segPts) > 0 {
				doc.Segments = append(doc.Segments, segPts)
			}
		}
	}

	// Fallback to <rte> if no track points exist
	if len(doc.Points) == 0 {
		for _, rte := range gx.Rtes {
			if doc.Name == "" && strings.TrimSpace(rte.Name) != "" {
				doc.Name = strings.TrimSpace(rte.Name)
			}
			if doc.ActivityType == "other" && strings.TrimSpace(rte.Type) != "" {
				doc.ActivityType = NormalizeActivityType(rte.Type)
			}
			segPts := make([]geo.Point, 0, len(rte.Pts))
			for _, pt := range rte.Pts {
				p := geo.Point{
					Lat:  pt.Lat,
					Lon:  pt.Lon,
					Time: parseTime(pt.Time),
				}
				if ele, ok := parseEle(pt.Ele); ok {
					p.Ele = ele
					p.HasEle = true
				}
				segPts = append(segPts, p)
				doc.Points = append(doc.Points, p)
			}
			if len(segPts) > 0 {
				doc.Segments = append(doc.Segments, segPts)
			}
		}
	}

	if doc.Time == nil {
		for _, p := range doc.Points {
			if p.Time != nil {
				t := *p.Time
				doc.Time = &t
				break
			}
		}
	}

	return doc, nil
}

func Marshal(doc *Document) ([]byte, error) {
	gx := xmlGPX{
		Version: "1.1",
		Creator: "gpx-atlas",
		Xmlns:   "http://www.topografix.com/GPX/1/1",
		Metadata: &xmlMetadata{
			Name: doc.Name,
		},
	}
	if doc.Time != nil {
		gx.Metadata.Time = doc.Time.UTC().Format(time.RFC3339)
	}

	for _, w := range doc.Waypoints {
		cat := NormalizeCategory(w.Category, "")
		xw := xmlWpt{
			Lat:  w.Lat,
			Lon:  w.Lon,
			Name: w.Name,
			Desc: w.Desc,
			Type: cat,
			Sym:  categoryToSymbol(cat),
		}
		if w.HasEle {
			xw.Ele = strconv.FormatFloat(w.Ele, 'f', -1, 64)
		}
		if w.Time != nil {
			xw.Time = w.Time.UTC().Format(time.RFC3339)
		}
		gx.Wpts = append(gx.Wpts, xw)
	}

	allSegs := doc.AllSegments()
	if len(allSegs) > 0 {
		xmlSegs := make([]xmlTrkSeg, 0, len(allSegs))
		for _, seg := range allSegs {
			if len(seg) == 0 {
				continue
			}
			pts := make([]xmlPt, len(seg))
			for i, p := range seg {
				xp := xmlPt{Lat: p.Lat, Lon: p.Lon}
				if p.HasEle {
					xp.Ele = strconv.FormatFloat(p.Ele, 'f', -1, 64)
				}
				if p.Time != nil {
					xp.Time = p.Time.UTC().Format(time.RFC3339)
				}
				pts[i] = xp
			}
			xmlSegs = append(xmlSegs, xmlTrkSeg{Pts: pts})
		}
		gx.Trks = []xmlTrk{{
			Name: doc.Name,
			Type: NormalizeActivityType(doc.ActivityType),
			Segs: xmlSegs,
		}}
	}

	var buf bytes.Buffer
	buf.WriteString(xml.Header)
	enc := xml.NewEncoder(&buf)
	enc.Indent("", "  ")
	if err := enc.Encode(gx); err != nil {
		return nil, err
	}
	buf.WriteByte('\n')
	return buf.Bytes(), nil
}

func WriteFile(path string, doc *Document) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	data, err := Marshal(doc)
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// SplitPoints splits a track at sorted point indices, duplicating the boundary point so
// adjacent days connect seamlessly and total distance/elevation is conserved.
func SplitPoints(pts []geo.Point, splitIndices []int) [][]geo.Point {
	if len(pts) == 0 {
		return nil
	}
	uniq := make([]int, 0, len(splitIndices))
	seen := make(map[int]bool)
	for _, idx := range splitIndices {
		if idx > 0 && idx < len(pts)-1 && !seen[idx] {
			seen[idx] = true
			uniq = append(uniq, idx)
		}
	}
	sort.Ints(uniq)

	var out [][]geo.Point
	start := 0
	for _, idx := range uniq {
		seg := make([]geo.Point, idx-start+1)
		copy(seg, pts[start:idx+1])
		out = append(out, seg)
		start = idx
	}
	last := make([]geo.Point, len(pts)-start)
	copy(last, pts[start:])
	out = append(out, last)
	return out
}

func ReversePoints(pts []geo.Point) []geo.Point {
	out := make([]geo.Point, len(pts))
	for i := range pts {
		out[i] = pts[len(pts)-1-i]
	}
	return out
}

func MergePoints(segments [][]geo.Point) []geo.Point {
	var out []geo.Point
	for _, seg := range segments {
		for j, p := range seg {
			if j == 0 && len(out) > 0 {
				prev := out[len(out)-1]
				if geo.HaversineM(prev.Lat, prev.Lon, p.Lat, p.Lon) < 1.0 {
					continue
				}
			}
			out = append(out, p)
		}
	}
	return out
}

func NormalizeCategory(typ, sym string) string {
	s := strings.ToLower(strings.TrimSpace(typ + " " + sym))
	switch {
	case strings.Contains(s, "camp") || strings.Contains(s, "tent") || strings.Contains(s, "bivouac"):
		return "camp"
	case strings.Contains(s, "water") || strings.Contains(s, "spring") || strings.Contains(s, "fountain"):
		return "water"
	case strings.Contains(s, "food") || strings.Contains(s, "shop") || strings.Contains(s, "market") || strings.Contains(s, "bakery") || strings.Contains(s, "restaurant") || strings.Contains(s, "cafe"):
		return "food"
	case strings.Contains(s, "hut") || strings.Contains(s, "shelter") || strings.Contains(s, "cabin") || strings.Contains(s, "lodg") || strings.Contains(s, "hostel") || strings.Contains(s, "hotel"):
		return "hut"
	case strings.Contains(s, "peak") || strings.Contains(s, "summit") || strings.Contains(s, "pass") || strings.Contains(s, "saddle") || strings.Contains(s, "view"):
		return "peak"
	case strings.Contains(s, "park") || strings.Contains(s, "trailhead") || strings.Contains(s, "bus") || strings.Contains(s, "train") || strings.Contains(s, "station") || strings.Contains(s, "transit"):
		return "parking"
	case strings.Contains(s, "hazard") || strings.Contains(s, "danger") || strings.Contains(s, "warn") || strings.Contains(s, "caution"):
		return "hazard"
	case strings.Contains(s, "bike") || strings.Contains(s, "bicycle"):
		return "bike"
	default:
		return "note"
	}
}

func categoryToSymbol(cat string) string {
	switch cat {
	case "camp":
		return "Campground"
	case "water":
		return "Drinking Water"
	case "food":
		return "Restaurant"
	case "hut":
		return "Lodging"
	case "peak":
		return "Summit"
	case "parking":
		return "Parking Area"
	case "hazard":
		return "Danger Area"
	case "bike":
		return "Bike Trail"
	default:
		return "Flag, Blue"
	}
}

func NormalizeActivityType(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	switch {
	case strings.Contains(s, "gravel"):
		return "gravel"
	case strings.Contains(s, "mtb") || strings.Contains(s, "mountain_bik") || strings.Contains(s, "mountain bik"):
		return "mtb"
	case strings.Contains(s, "bik") || strings.Contains(s, "cycl") || strings.Contains(s, "ride"):
		return "cycling"
	case strings.Contains(s, "trail_run") || strings.Contains(s, "run"):
		return "running"
	case strings.Contains(s, "hik") || strings.Contains(s, "walk") || strings.Contains(s, "trek") || strings.Contains(s, "mountaineer") || strings.Contains(s, "climb"):
		return "hiking"
	case strings.Contains(s, "backcountry") || strings.Contains(s, "ski_tour") || strings.Contains(s, "skitour") || strings.Contains(s, "skimo") || strings.Contains(s, "splitboard") || strings.Contains(s, "randonnee") || strings.Contains(s, "ski_mountaineering"):
		return "backcountry_skiing"
	case strings.Contains(s, "ski") || strings.Contains(s, "snow"):
		return "skiing"
	default:
		if s == "" {
			return "other"
		}
		return "other"
	}
}

var slugRe = regexp.MustCompile(`[^a-zA-Z0-9]+`)

func SanitizeFilename(name string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		return "unnamed"
	}
	var b strings.Builder
	for _, r := range name {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-' || r == '_' || r == ' ' {
			b.WriteRune(r)
		} else {
			b.WriteByte('-')
		}
	}
	s := slugRe.ReplaceAllString(b.String(), "-")
	s = strings.Trim(s, "-_")
	if s == "" {
		return "unnamed"
	}
	if len(s) > 80 {
		s = s[:80]
	}
	return s
}

// FormatDatedName formats a trip folder or track filename with YYYY-MM-DD or YYYY-MM prefix if date is given.
func FormatDatedName(dateStr string, name string) string {
	cleanName := SanitizeFilename(name)
	dateStr = strings.TrimSpace(dateStr)
	if dateStr == "" {
		return cleanName
	}
	// Accept YYYY-MM-DD or YYYY-MM
	if len(dateStr) >= 10 && dateStr[4] == '-' && dateStr[7] == '-' {
		prefix := dateStr[:10]
		if strings.HasPrefix(cleanName, prefix) {
			return cleanName
		}
		return prefix + "_" + cleanName
	}
	if len(dateStr) >= 7 && dateStr[4] == '-' {
		prefix := dateStr[:7]
		if strings.HasPrefix(cleanName, prefix) {
			return cleanName
		}
		return prefix + "_" + cleanName
	}
	return cleanName
}

func FormatDayFilename(dayNum int, name string) string {
	clean := SanitizeFilename(name)
	if clean == "" || clean == "unnamed" || strings.EqualFold(clean, fmt.Sprintf("day-%02d", dayNum)) {
		return fmt.Sprintf("day-%02d.gpx", dayNum)
	}
	return fmt.Sprintf("day-%02d-%s.gpx", dayNum, strings.ToLower(clean))
}

func NormalizeTrackRole(role string) string {
	switch strings.ToLower(strings.TrimSpace(role)) {
	case "shortcut":
		return "shortcut"
	case "alternative", "alt", "variant":
		return "alternative"
	case "bailout", "escape":
		return "bailout"
	default:
		return "main"
	}
}

func FormatVariantFilename(role, name string) string {
	clean := strings.ToLower(SanitizeFilename(name))
	switch NormalizeTrackRole(role) {
	case "shortcut":
		if strings.HasPrefix(clean, "shortcut-") {
			return clean + ".gpx"
		}
		return "shortcut-" + clean + ".gpx"
	case "alternative":
		if strings.HasPrefix(clean, "alt-") {
			return clean + ".gpx"
		}
		return "alt-" + clean + ".gpx"
	case "bailout":
		if strings.HasPrefix(clean, "bailout-") {
			return clean + ".gpx"
		}
		return "bailout-" + clean + ".gpx"
	default:
		return clean + ".gpx"
	}
}

func parseEle(s string) (float64, bool) {
	fields := strings.Fields(strings.ReplaceAll(s, ",", "."))
	if len(fields) == 0 {
		return 0, false
	}
	v, err := strconv.ParseFloat(fields[0], 64)
	if err != nil {
		return 0, false
	}
	return v, true
}

func parseTime(s string) *time.Time {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	formats := []string{
		time.RFC3339Nano,
		time.RFC3339,
		"2006-01-02T15:04:05",
		"2006-01-02 15:04:05",
		"2006-01-02",
	}
	for _, f := range formats {
		if t, err := time.Parse(f, s); err == nil {
			u := t.UTC()
			return &u
		}
	}
	return nil
}

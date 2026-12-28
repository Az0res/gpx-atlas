package importer

import (
	"archive/zip"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/Az0res/gpx-atlas/internal/config"
	"github.com/Az0res/gpx-atlas/internal/db"
	"github.com/Az0res/gpx-atlas/internal/geo"
	"github.com/Az0res/gpx-atlas/internal/gpxio"
)

type Report struct {
	ImportedTracks   int                 `json:"imported_tracks"`
	ReplacedTracks   int                 `json:"replaced_tracks"`
	Duplicates       int                 `json:"duplicates"`
	TimelineSegments int                 `json:"timeline_segments"`
	TeleportsDropped int                 `json:"teleports_dropped"`
	Countries        map[string]int      `json:"countries"`
	Warnings         []string            `json:"warnings,omitempty"`
}

func newReport() *Report {
	return &Report{Countries: make(map[string]int)}
}

type Service struct {
	cfg        *config.Config
	store      *db.Store
	eleSampler func([]geo.Point, bool) []geo.Point
}

func New(cfg *config.Config, store *db.Store) *Service {
	return &Service{cfg: cfg, store: store}
}

func (s *Service) SetElevationSampler(fn func([]geo.Point, bool) []geo.Point) {
	s.eleSampler = fn
}

type stravaRow struct {
	Name         string
	ActivityType string
	Date         *time.Time
}

var (
	datedPrefixRe = regexp.MustCompile(`^(\d{4}-\d{2}(?:-\d{2})?)[_\-\s]+(.+)$`)
	dayOrderRe    = regexp.MustCompile(`(?i)^day[_\-\s]*(\d+)`)
)

// RescanArchive reconciles the /data/gpx folder on disk with the SQLite database.
func (s *Service) RescanArchive() (*Report, error) {
	rep := newReport()
	existing, err := s.store.ListAllTrackRelPaths()
	if err != nil {
		return nil, err
	}
	seen := make(map[string]bool)

	err = filepath.WalkDir(s.cfg.GPXDir, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			rep.Warnings = append(rep.Warnings, fmt.Sprintf("%s: %v", path, walkErr))
			return nil
		}
		if d.IsDir() {
			return nil
		}
		if strings.ToLower(filepath.Ext(d.Name())) != ".gpx" {
			return nil
		}
		rel, err := filepath.Rel(s.cfg.GPXDir, path)
		if err != nil {
			return nil
		}
		rel = filepath.ToSlash(rel)
		seen[rel] = true

		info, err := d.Info()
		if err != nil {
			return nil
		}
		mtime := info.ModTime().Unix()
		if oldMtime, ok := existing[rel]; ok && oldMtime == mtime {
			return nil
		}

		if _, err := s.IndexGPXFile(rel, "gpx", 1, ""); err != nil {
			rep.Warnings = append(rep.Warnings, fmt.Sprintf("%s: %v", rel, err))
			return nil
		}
		rep.ImportedTracks++
		return nil
	})
	if err != nil {
		return rep, err
	}

	// Remove DB rows whose GPX files were deleted on disk
	for rel := range existing {
		if !seen[rel] {
			if tr, err := s.store.GetTrackByRelPath(rel); err == nil {
				_ = s.store.DeleteTrack(tr.ID)
			}
		}
	}
	_ = s.store.DeleteEmptyTrips()
	return rep, nil
}

// IndexGPXFile parses an existing file under GPXDir and indexes its metadata, geometry, trip link, and waypoints.
func (s *Service) IndexGPXFile(relPath, source string, priority int, statusOverride string) (*db.Track, error) {
	relPath = filepath.ToSlash(relPath)
	absPath := filepath.Join(s.cfg.GPXDir, filepath.FromSlash(relPath))
	doc, err := gpxio.ParseFile(absPath)
	if err != nil {
		return nil, err
	}
	if len(doc.Points) == 0 {
		return nil, fmt.Errorf("empty gpx track")
	}
	info, err := os.Stat(absPath)
	if err != nil {
		return nil, err
	}

	parts := strings.Split(relPath, "/")
	country := "Unknown"
	status := "archived"
	var tripID *int64
	var dayOrder *int

	if len(parts) >= 2 && parts[0] == "_drafts" {
		country = "_drafts"
		status = "draft"
	} else if len(parts) >= 2 {
		if matched, ok := geo.MatchCountryName(parts[0]); ok {
			country = matched
		} else {
			country = parts[0]
		}
		if len(parts) >= 3 {
			tripFolder := parts[1]
			tripRel := parts[0] + "/" + tripFolder
			tripDate, tripName := parseTripFolderMeta(tripFolder)
			tid, err := s.store.UpsertTrip(&db.Trip{
				Name:          tripName,
				Country:       country,
				TripDate:      tripDate,
				FolderRelPath: tripRel,
				Status:        "planned",
				ActivityType:  doc.ActivityType,
			})
			if err == nil {
				tripID = &tid
			}
			if m := dayOrderRe.FindStringSubmatch(parts[len(parts)-1]); len(m) == 2 {
				if n, err := strconv.Atoi(m[1]); err == nil {
					dayOrder = &n
				}
			}
		}
	} else {
		country = geo.CountryForCoord(doc.Points[0].Lat, doc.Points[0].Lon)
	}

	if statusOverride != "" {
		status = statusOverride
	}

	allSegs := doc.AllSegments()
	stats := geo.ComputeStatsSegments(allSegs)
	simpSegs := make([][]geo.Point, 0, len(allSegs))
	for _, seg := range allSegs {
		if len(seg) >= 2 {
			simpSegs = append(simpSegs, geo.SimplifyPoints(seg, 0.00012))
		}
	}
	geomBlob := geo.EncodeCoordsSegments(simpSegs)
	geomHash := computeGeomHash(doc.Points)

	startTimeStr := ""
	year := 0
	if doc.Time != nil {
		startTimeStr = doc.Time.UTC().Format(time.RFC3339)
		year = doc.Time.UTC().Year()
	}

	color := DefaultActivityColor(doc.ActivityType, status)
	trackRole := detectRoleFromFilename(parts[len(parts)-1])
	if trackRole != "main" {
		color = RoleColor(trackRole)
	} else if dayOrder != nil {
		color = DayColor(*dayOrder)
	}

	tr := &db.Track{
		TripID:         tripID,
		DayOrder:       dayOrder,
		Country:        country,
		FileRelPath:    relPath,
		Name:           doc.Name,
		ActivityType:   doc.ActivityType,
		TrackRole:      trackRole,
		Source:         source,
		SourcePriority: priority,
		Status:         status,
		StartTime:      startTimeStr,
		Year:           year,
		DistanceM:      stats.DistanceM,
		AscentM:        stats.AscentM,
		DescentM:       stats.DescentM,
		MinEleM:        stats.MinEleM,
		MaxEleM:        stats.MaxEleM,
		HasEle:         stats.HasEle,
		StartLat:       stats.StartLat,
		StartLon:       stats.StartLon,
		MinLat:         stats.MinLat,
		MaxLat:         stats.MaxLat,
		MinLon:         stats.MinLon,
		MaxLon:         stats.MaxLon,
		Color:          color,
		GeomHash:       geomHash,
		GeomBlob:       geomBlob,
		FileMtime:      info.ModTime().Unix(),
	}

	id, err := s.store.UpsertTrack(tr)
	if err != nil {
		return nil, err
	}
	tr.ID = id

	// Sync waypoints embedded in GPX
	wpts := make([]db.Waypoint, 0, len(doc.Waypoints))
	for _, w := range doc.Waypoints {
		icon := gpxio.NormalizeIcon(w.Icon, w.Category)
		wpts = append(wpts, db.Waypoint{
			TrackID:  &id,
			TripID:   tripID,
			Name:     w.Name,
			Desc:     w.Desc,
			Category: gpxio.CategoryForIcon(icon),
			Icon:     icon,
			Lat:      w.Lat,
			Lon:      w.Lon,
			Ele:      w.Ele,
			HasEle:   w.HasEle,
			Source:   "gpx",
		})
	}
	_ = s.store.ReplaceTrackWaypoints(id, tripID, wpts)

	return tr, nil
}

// ImportFolder recursively imports GPX, FIT(.gz), TCX(.gz), ZIP (including Strava exports), and Google Timeline JSON files.
func (s *Service) ImportFolder(rootDir string) (*Report, error) {
	rep := newReport()
	info, err := os.Stat(rootDir)
	if err != nil {
		return nil, fmt.Errorf("cannot access import folder: %w", err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("import path is not a directory")
	}

	// Pre-scan for Strava activities.csv in rootDir if someone unzipped Strava export into a folder
	stravaMeta := loadStravaCSVIfPresent(filepath.Join(rootDir, "activities.csv"))

	err = filepath.WalkDir(rootDir, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			rep.Warnings = append(rep.Warnings, fmt.Sprintf("%s: %v", path, walkErr))
			return nil
		}
		if d.IsDir() {
			if path != rootDir {
				baseLow := strings.ToLower(d.Name())
				if baseLow == "gpx-atlas" || baseLow == "gpx-shared" || baseLow == "#recycle" {
					return filepath.SkipDir
				}
			}
			return nil
		}
		rel, _ := filepath.Rel(rootDir, path)
		relSlash := filepath.ToSlash(rel)

		lower := strings.ToLower(d.Name())
		switch {
		case strings.HasSuffix(lower, ".zip"):
			f, err := os.Open(path)
			if err != nil {
				rep.Warnings = append(rep.Warnings, fmt.Sprintf("%s: %v", relSlash, err))
				return nil
			}
			raw, err := io.ReadAll(f)
			f.Close()
			if err != nil {
				rep.Warnings = append(rep.Warnings, fmt.Sprintf("%s: %v", relSlash, err))
				return nil
			}
			s.importZipBytes(raw, d.Name(), rep)
		case strings.HasSuffix(lower, ".json"):
			if err := s.importJSONFile(path, rep); err != nil {
				// Ignore non-timeline JSON files softly
				rep.Warnings = append(rep.Warnings, fmt.Sprintf("%s: %v", relSlash, err))
			}
		case isTrackFilename(lower):
			f, err := os.Open(path)
			if err != nil {
				rep.Warnings = append(rep.Warnings, fmt.Sprintf("%s: %v", relSlash, err))
				return nil
			}
			raw, err := io.ReadAll(f)
			f.Close()
			if err != nil {
				rep.Warnings = append(rep.Warnings, fmt.Sprintf("%s: %v", relSlash, err))
				return nil
			}
			var meta *stravaRow
			if m, ok := stravaMeta[relSlash]; ok {
				meta = &m
			} else if m, ok := stravaMeta[d.Name()]; ok {
				meta = &m
			}
			hintCountry, hintTrip, hintStatus := extractPathHints(relSlash)
			s.importTrackBytes(raw, d.Name(), hintCountry, hintTrip, hintStatus, meta, rep)
		}
		return nil
	})
	return rep, err
}

// ImportUpload handles a single uploaded file (GPX, FIT, TCX, .gz, ZIP, or Google Timeline JSON).
func (s *Service) ImportUpload(filename string, raw []byte) (*Report, error) {
	rep := newReport()
	lower := strings.ToLower(filename)
	switch {
	case strings.HasSuffix(lower, ".zip"):
		s.importZipBytes(raw, filename, rep)
	case strings.HasSuffix(lower, ".json"):
		segs, stats, err := ParseGoogleTimeline(bytes.NewReader(raw))
		if err != nil {
			return rep, err
		}
		n, err := s.store.InsertTimelineSegments(segs)
		if err != nil {
			return rep, err
		}
		rep.TimelineSegments += n
		rep.TeleportsDropped += stats.TeleportsDropped
	case isTrackFilename(lower):
		s.importTrackBytes(raw, filename, "", "", "", nil, rep)
	default:
		return rep, fmt.Errorf("unsupported file type: %s", filename)
	}
	return rep, nil
}

func (s *Service) importJSONFile(path string, rep *Report) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	segs, stats, err := ParseGoogleTimeline(f)
	if err != nil {
		return err
	}
	n, err := s.store.InsertTimelineSegments(segs)
	if err != nil {
		return err
	}
	rep.TimelineSegments += n
	rep.TeleportsDropped += stats.TeleportsDropped
	return nil
}

func (s *Service) importZipBytes(raw []byte, zipName string, rep *Report) {
	zr, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		rep.Warnings = append(rep.Warnings, fmt.Sprintf("%s: invalid zip: %v", zipName, err))
		return
	}

	// Pass 1: find Strava activities.csv if present
	stravaMeta := make(map[string]stravaRow)
	for _, zf := range zr.File {
		if strings.EqualFold(filepath.Base(zf.Name), "activities.csv") {
			if rc, err := zf.Open(); err == nil {
				stravaMeta = parseStravaCSV(rc)
				rc.Close()
			}
			break
		}
	}

	// Pass 2: process entries
	for _, zf := range zr.File {
		if zf.FileInfo().IsDir() {
			continue
		}
		name := filepath.ToSlash(zf.Name)
		base := filepath.Base(name)
		if strings.HasPrefix(base, "._") || strings.Contains(name, "__MACOSX/") {
			continue
		}
		lower := strings.ToLower(base)

		if strings.HasSuffix(lower, ".json") {
			rc, err := zf.Open()
			if err != nil {
				continue
			}
			segs, stats, err := ParseGoogleTimeline(rc)
			rc.Close()
			if err == nil && len(segs) > 0 {
				if n, err := s.store.InsertTimelineSegments(segs); err == nil {
					rep.TimelineSegments += n
					rep.TeleportsDropped += stats.TeleportsDropped
				}
			}
			continue
		}

		if !isTrackFilename(lower) {
			continue
		}
		rc, err := zf.Open()
		if err != nil {
			rep.Warnings = append(rep.Warnings, fmt.Sprintf("%s: %v", name, err))
			continue
		}
		data, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			rep.Warnings = append(rep.Warnings, fmt.Sprintf("%s: %v", name, err))
			continue
		}

		var meta *stravaRow
		if m, ok := stravaMeta[name]; ok {
			meta = &m
		} else if m, ok := stravaMeta[base]; ok {
			meta = &m
		}
		hintCountry, hintTrip, hintStatus := extractPathHints(name)
		s.importTrackBytes(data, base, hintCountry, hintTrip, hintStatus, meta, rep)
	}
}

func (s *Service) importTrackBytes(raw []byte, filename, hintCountry, hintTrip, hintStatus string, strava *stravaRow, rep *Report) {
	lower := strings.ToLower(filename)
	data := raw
	if strings.HasSuffix(lower, ".gz") {
		gr, err := gzip.NewReader(bytes.NewReader(raw))
		if err != nil {
			rep.Warnings = append(rep.Warnings, fmt.Sprintf("%s: gunzip failed: %v", filename, err))
			return
		}
		data, err = io.ReadAll(gr)
		gr.Close()
		if err != nil {
			rep.Warnings = append(rep.Warnings, fmt.Sprintf("%s: gunzip read failed: %v", filename, err))
			return
		}
		lower = strings.TrimSuffix(lower, ".gz")
		filename = strings.TrimSuffix(filename, ".gz")
		filename = strings.TrimSuffix(filename, ".GZ")
	}

	baseNoExt := strings.TrimSuffix(filepath.Base(filename), filepath.Ext(filename))
	var (
		doc      *gpxio.Document
		err      error
		source   = "gpx"
		priority = 1
		isGPX    = false
	)

	switch {
	case strings.HasSuffix(lower, ".fit"):
		doc, err = ParseFIT(bytes.NewReader(data), baseNoExt)
		source = "garmin"
		priority = 3
	case strings.HasSuffix(lower, ".tcx"):
		doc, err = ParseTCX(bytes.NewReader(data), baseNoExt)
		source = "garmin"
		priority = 2
	case strings.HasSuffix(lower, ".gpx"):
		doc, err = gpxio.Parse(bytes.NewReader(data))
		source = "gpx"
		priority = 1
		isGPX = true
	default:
		return
	}

	if err != nil {
		rep.Warnings = append(rep.Warnings, fmt.Sprintf("%s: %v", filename, err))
		return
	}
	if len(doc.Points) < 2 {
		rep.Warnings = append(rep.Warnings, fmt.Sprintf("%s: skipped (fewer than 2 GPS points)", filename))
		return
	}

	if strava != nil {
		source = "strava"
		if strava.Name != "" {
			doc.Name = strava.Name
		}
		if strava.ActivityType != "" {
			doc.ActivityType = strava.ActivityType
		}
		if doc.Time == nil && strava.Date != nil {
			t := *strava.Date
			doc.Time = &t
		}
	}
	if doc.Name == "" {
		doc.Name = baseNoExt
	}

	stats := geo.ComputeStatsSegments(doc.AllSegments())
	geomHash := computeGeomHash(doc.Points)

	// Deduplication check
	dup, err := s.store.FindDuplicateTrack(doc.Time, stats.StartLat, stats.StartLon, stats.DistanceM, geomHash)
	if err == nil && dup != nil {
		if priority > dup.SourcePriority {
			// Replace existing lower-priority file with richer conversion
			targetAbs := filepath.Join(s.cfg.GPXDir, filepath.FromSlash(dup.FileRelPath))
			if err := gpxio.WriteFile(targetAbs, doc); err != nil {
				rep.Warnings = append(rep.Warnings, fmt.Sprintf("%s: write replacement failed: %v", filename, err))
				return
			}
			if _, err := s.IndexGPXFile(dup.FileRelPath, source, priority, dup.Status); err != nil {
				rep.Warnings = append(rep.Warnings, fmt.Sprintf("%s: index replacement failed: %v", filename, err))
				return
			}
			rep.ReplacedTracks++
			rep.Countries[dup.Country]++
			return
		}
		rep.Duplicates++
		return
	}

	// Determine starting country
	country := hintCountry
	if country == "" {
		country = geo.CountryForCoord(stats.StartLat, stats.StartLon)
	}
	countryDir := gpxio.SanitizeFilename(country)
	if country == "United States of America" || country == "United Kingdom" || strings.Contains(country, " ") {
		// Keep readable country names (spaces are fine on Linux/Synology, strip only unsafe chars)
		countryDir = sanitizeDirName(country)
	}

	// Build destination relative path inside /data/gpx/<Country>/...
	var targetRel string
	if hintTrip != "" {
		tripDir := sanitizeDirName(hintTrip)
		fname := filepath.Base(filename)
		if !isGPX {
			fname = gpxio.SanitizeFilename(doc.Name) + ".gpx"
		}
		targetRel = countryDir + "/" + tripDir + "/" + fname
	} else {
		var fname string
		if isGPX {
			// Preserve original GPX filename when importing existing GPX files
			fname = sanitizeFileNameKeepExt(filepath.Base(filename))
		} else {
			datePrefix := ""
			if doc.Time != nil {
				datePrefix = doc.Time.UTC().Format("2006-01-02")
			}
			fname = gpxio.FormatDatedName(datePrefix, doc.Name) + ".gpx"
		}
		targetRel = countryDir + "/" + fname
	}

	allSegs := doc.AllSegments()
	filledEle := false
	if s.eleSampler != nil {
		needEle := false
		for _, seg := range allSegs {
			for _, p := range seg {
				if !p.HasEle {
					needEle = true
					break
				}
			}
			if needEle {
				break
			}
		}
		if needEle {
			newSegs := make([][]geo.Point, len(allSegs))
			var flat []geo.Point
			for i, seg := range allSegs {
				sampled := s.eleSampler(seg, false)
				for _, p := range sampled {
					if p.HasEle {
						filledEle = true
					}
				}
				newSegs[i] = sampled
				flat = append(flat, sampled...)
			}
			if filledEle {
				doc.Segments = newSegs
				doc.Points = flat
			}
		}
	}

	targetRel = s.ensureUniqueRelPath(targetRel)
	targetAbs := filepath.Join(s.cfg.GPXDir, filepath.FromSlash(targetRel))
	if isGPX && strava == nil && !filledEle {
		// Preserve exact original GPX XML untouched when elevation already present
		if err := os.MkdirAll(filepath.Dir(targetAbs), 0o755); err != nil {
			rep.Warnings = append(rep.Warnings, fmt.Sprintf("%s: mkdir failed: %v", filename, err))
			return
		}
		if err := os.WriteFile(targetAbs, data, 0o644); err != nil {
			rep.Warnings = append(rep.Warnings, fmt.Sprintf("%s: write gpx failed: %v", filename, err))
			return
		}
	} else {
		if err := gpxio.WriteFile(targetAbs, doc); err != nil {
			rep.Warnings = append(rep.Warnings, fmt.Sprintf("%s: write gpx failed: %v", filename, err))
			return
		}
	}

	trackStatus := "archived"
	if hintStatus != "" {
		trackStatus = hintStatus
	}
	if _, err := s.IndexGPXFile(targetRel, source, priority, trackStatus); err != nil {
		rep.Warnings = append(rep.Warnings, fmt.Sprintf("%s: index failed: %v", filename, err))
		return
	}
	rep.ImportedTracks++
	rep.Countries[country]++
}

func (s *Service) ensureUniqueRelPath(rel string) string {
	abs := filepath.Join(s.cfg.GPXDir, filepath.FromSlash(rel))
	if _, err := os.Stat(abs); os.IsNotExist(err) {
		return rel
	}
	ext := filepath.Ext(rel)
	base := strings.TrimSuffix(rel, ext)
	for i := 2; i < 10000; i++ {
		cand := fmt.Sprintf("%s-%d%s", base, i, ext)
		if _, err := os.Stat(filepath.Join(s.cfg.GPXDir, filepath.FromSlash(cand))); os.IsNotExist(err) {
			return cand
		}
	}
	return rel
}

func isTrackFilename(lower string) bool {
	lower = strings.TrimSuffix(lower, ".gz")
	return strings.HasSuffix(lower, ".gpx") || strings.HasSuffix(lower, ".fit") || strings.HasSuffix(lower, ".tcx")
}

func extractPathHints(relSlash string) (country string, trip string, status string) {
	parts := strings.Split(relSlash, "/")
	if len(parts) < 2 {
		return "", "", ""
	}
	for _, p := range parts[:len(parts)-1] {
		low := strings.ToLower(strings.TrimSpace(p))
		if low == "to do" || low == "todo" || low == "to-do" || low == "planned" {
			status = "planned"
		}
	}
	// Walk directory components looking for a recognizable country folder
	for i := 0; i < len(parts)-1; i++ {
		if matched, ok := geo.MatchCountryName(parts[i]); ok {
			country = matched
			if i+1 < len(parts)-1 {
				trip = parts[i+1]
			}
			return country, trip, status
		}
	}
	return "", "", status
}

func parseTripFolderMeta(folder string) (tripDate, name string) {
	if m := datedPrefixRe.FindStringSubmatch(folder); len(m) == 3 {
		return m[1], strings.ReplaceAll(strings.ReplaceAll(m[2], "_", " "), "-", " ")
	}
	return "", strings.ReplaceAll(strings.ReplaceAll(folder, "_", " "), "-", " ")
}

func computeGeomHash(pts []geo.Point) string {
	h := sha256.New()
	step := 1
	if len(pts) > 200 {
		step = len(pts) / 200
	}
	for i := 0; i < len(pts); i += step {
		fmt.Fprintf(h, "%.4f,%.4f;", pts[i].Lat, pts[i].Lon)
	}
	last := pts[len(pts)-1]
	fmt.Fprintf(h, "%.4f,%.4f", last.Lat, last.Lon)
	return hex.EncodeToString(h.Sum(nil))[:16]
}

func loadStravaCSVIfPresent(path string) map[string]stravaRow {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	return parseStravaCSV(f)
}

func parseStravaCSV(r io.Reader) map[string]stravaRow {
	out := make(map[string]stravaRow)
	cr := csv.NewReader(r)
	cr.FieldsPerRecord = -1
	header, err := cr.Read()
	if err != nil {
		return out
	}
	colIdx := make(map[string]int)
	for i, h := range header {
		colIdx[strings.ToLower(strings.TrimSpace(h))] = i
	}
	fileCol, okFile := colIdx["filename"]
	if !okFile {
		return out
	}
	nameCol := colIdx["activity name"]
	typeCol := colIdx["activity type"]
	dateCol := colIdx["activity date"]

	for {
		rec, err := cr.Read()
		if err != nil {
			break
		}
		if fileCol >= len(rec) {
			continue
		}
		fn := strings.TrimSpace(rec[fileCol])
		if fn == "" {
			continue
		}
		row := stravaRow{}
		if nameCol < len(rec) {
			row.Name = strings.TrimSpace(rec[nameCol])
		}
		if typeCol < len(rec) {
			row.ActivityType = gpxio.NormalizeActivityType(rec[typeCol])
		}
		if dateCol < len(rec) {
			if t := parseStravaDate(rec[dateCol]); t != nil {
				row.Date = t
			}
		}
		out[filepath.ToSlash(fn)] = row
		out[filepath.Base(fn)] = row
	}
	return out
}

func parseStravaDate(s string) *time.Time {
	s = strings.TrimSpace(s)
	layouts := []string{
		"Jan 2, 2006, 3:04:05 PM",
		"Jan 2, 2006 3:04:05 PM",
		"2006-01-02 15:04:05",
		time.RFC3339,
	}
	for _, l := range layouts {
		if t, err := time.Parse(l, s); err == nil {
			u := t.UTC()
			return &u
		}
	}
	return nil
}

func sanitizeDirName(s string) string {
	s = strings.TrimSpace(s)
	replacer := strings.NewReplacer("/", "-", "\\", "-", ":", "-", "*", "", "?", "", "\"", "", "<", "", ">", "", "|", "")
	s = replacer.Replace(s)
	if s == "" || s == "." || s == ".." {
		return "Unknown"
	}
	return s
}

func sanitizeFileNameKeepExt(name string) string {
	ext := filepath.Ext(name)
	stem := strings.TrimSuffix(name, ext)
	return sanitizeDirName(stem) + ".gpx"
}

func DefaultActivityColor(activityType, status string) string {
	if status == "planned" || status == "draft" {
		return "#a855f7" // Purple for planned/drafts
	}
	switch activityType {
	case "hiking":
		return "#16a34a" // Green
	case "cycling":
		return "#2563eb" // Blue
	case "gravel":
		return "#ea580c" // Orange
	case "mtb":
		return "#dc2626" // Red
	case "running":
		return "#0891b2" // Cyan
	case "backcountry_skiing":
		return "#6366f1" // Indigo (ski touring / backcountry)
	case "skiing":
		return "#0284c7" // Sky
	default:
		return "#e11d48" // Rose
	}
}

func detectRoleFromFilename(filename string) string {
	low := strings.ToLower(filename)
	switch {
	case strings.HasPrefix(low, "shortcut-") || strings.HasPrefix(low, "shortcut_"):
		return "shortcut"
	case strings.HasPrefix(low, "alt-") || strings.HasPrefix(low, "alt_") || strings.HasPrefix(low, "alternative-"):
		return "alternative"
	case strings.HasPrefix(low, "bailout-") || strings.HasPrefix(low, "bailout_"):
		return "bailout"
	default:
		return "main"
	}
}

func RoleColor(role string) string {
	switch role {
	case "shortcut":
		return "#22c55e" // Green
	case "alternative":
		return "#f97316" // Orange
	case "bailout":
		return "#ef4444" // Red
	default:
		return "#2563eb" // Blue
	}
}

var dayPalette = []string{
	"#2563eb", "#ea580c", "#16a34a", "#9333ea", "#e11d48",
	"#0891b2", "#ca8a04", "#4f46e5", "#db2777", "#059669",
}

func DayColor(dayNum int) string {
	if dayNum <= 0 {
		return dayPalette[0]
	}
	return dayPalette[(dayNum-1)%len(dayPalette)]
}

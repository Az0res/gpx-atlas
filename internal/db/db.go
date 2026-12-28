package db

import (
	"database/sql"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/Az0res/gpx-atlas/internal/geo"
	_ "modernc.org/sqlite"
)

type Store struct {
	db *sql.DB
}

type Trip struct {
	ID            int64   `json:"id"`
	Name          string  `json:"name"`
	Country       string  `json:"country"`
	TripDate      string  `json:"trip_date"`
	FolderRelPath string  `json:"folder_relpath"`
	Status        string  `json:"status"`
	ActivityType  string  `json:"activity_type"`
	CreatedAt     string  `json:"created_at"`
	TrackCount    int     `json:"track_count,omitempty"`
	TotalDistM    float64 `json:"total_distance_m,omitempty"`
	TotalAscentM  float64 `json:"total_ascent_m,omitempty"`
	TotalDescentM float64 `json:"total_descent_m,omitempty"`
}

type Track struct {
	ID             int64   `json:"id"`
	TripID         *int64  `json:"trip_id,omitempty"`
	DayOrder       *int    `json:"day_order,omitempty"`
	Country        string  `json:"country"`
	FileRelPath    string  `json:"file_relpath"`
	Name           string  `json:"name"`
	ActivityType   string  `json:"activity_type"`
	TrackRole      string  `json:"track_role"` // main | shortcut | alternative | bailout
	Source         string  `json:"source"`
	SourcePriority int     `json:"source_priority"`
	Status         string  `json:"status"`
	StartTime      string  `json:"start_time"`
	Year           int     `json:"year"`
	DistanceM      float64 `json:"distance_m"`
	AscentM        float64 `json:"ascent_m"`
	DescentM       float64 `json:"descent_m"`
	MinEleM        float64 `json:"min_ele_m"`
	MaxEleM        float64 `json:"max_ele_m"`
	HasEle         bool    `json:"has_ele"`
	StartLat       float64 `json:"start_lat"`
	StartLon       float64 `json:"start_lon"`
	MinLat         float64 `json:"min_lat"`
	MaxLat         float64 `json:"max_lat"`
	MinLon         float64 `json:"min_lon"`
	MaxLon         float64 `json:"max_lon"`
	Color          string  `json:"color"`
	GeomHash       string  `json:"-"`
	GeomBlob       []byte  `json:"-"`
	FileMtime      int64   `json:"file_mtime"`
	CreatedAt      string  `json:"created_at"`
}

type Waypoint struct {
	ID        int64   `json:"id"`
	TrackID   *int64  `json:"track_id,omitempty"`
	TripID    *int64  `json:"trip_id,omitempty"`
	Name      string  `json:"name"`
	Desc      string  `json:"desc"`
	Category  string  `json:"category"`
	Icon      string  `json:"icon"`
	Lat       float64 `json:"lat"`
	Lon       float64 `json:"lon"`
	Ele       float64 `json:"ele"`
	HasEle    bool    `json:"has_ele"`
	Source    string  `json:"source"`
	CreatedAt string  `json:"created_at"`
}

type TimelineSegment struct {
	ID   int64
	Lat1 float64
	Lon1 float64
	Lat2 float64
	Lon2 float64
	TS   int64
	Mode string
}

type TrackFilter struct {
	Country      string
	ActivityType string
	Source       string
	Status       string
	Year         int
	TripID       *int64
	Query        string
	HasBBox      bool
	MinLon       float64
	MaxLon       float64
	MinLat       float64
	MaxLat       float64
}

func Open(path string) (*Store, error) {
	dsn := fmt.Sprintf("file:%s?_pragma=journal_mode(WAL)&_pragma=foreign_keys(ON)&_pragma=busy_timeout(5000)&_pragma=synchronous(NORMAL)", path)
	sqldb, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	sqldb.SetMaxOpenConns(1)
	if err := sqldb.Ping(); err != nil {
		sqldb.Close()
		return nil, err
	}
	s := &Store{db: sqldb}
	if err := s.migrate(); err != nil {
		sqldb.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) Close() error {
	return s.db.Close()
}

func (s *Store) migrate() error {
	schema := `
CREATE TABLE IF NOT EXISTS trips (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	name TEXT NOT NULL,
	country TEXT NOT NULL,
	trip_date TEXT NOT NULL DEFAULT '',
	folder_relpath TEXT NOT NULL UNIQUE,
	status TEXT NOT NULL DEFAULT 'planned',
	activity_type TEXT NOT NULL DEFAULT 'hiking',
	created_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS tracks (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	trip_id INTEGER REFERENCES trips(id) ON DELETE SET NULL,
	day_order INTEGER,
	country TEXT NOT NULL,
	file_relpath TEXT NOT NULL UNIQUE,
	name TEXT NOT NULL,
	activity_type TEXT NOT NULL DEFAULT 'other',
	track_role TEXT NOT NULL DEFAULT 'main',
	source TEXT NOT NULL DEFAULT 'gpx',
	source_priority INTEGER NOT NULL DEFAULT 1,
	status TEXT NOT NULL DEFAULT 'archived',
	start_time TEXT NOT NULL DEFAULT '',
	year INTEGER NOT NULL DEFAULT 0,
	distance_m REAL NOT NULL DEFAULT 0,
	ascent_m REAL NOT NULL DEFAULT 0,
	descent_m REAL NOT NULL DEFAULT 0,
	min_ele_m REAL NOT NULL DEFAULT 0,
	max_ele_m REAL NOT NULL DEFAULT 0,
	has_ele INTEGER NOT NULL DEFAULT 0,
	start_lat REAL NOT NULL DEFAULT 0,
	start_lon REAL NOT NULL DEFAULT 0,
	min_lat REAL NOT NULL DEFAULT 0,
	max_lat REAL NOT NULL DEFAULT 0,
	min_lon REAL NOT NULL DEFAULT 0,
	max_lon REAL NOT NULL DEFAULT 0,
	color TEXT NOT NULL DEFAULT '',
	geom_hash TEXT NOT NULL DEFAULT '',
	geom_blob BLOB,
	file_mtime INTEGER NOT NULL DEFAULT 0,
	created_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_tracks_country ON tracks(country);
CREATE INDEX IF NOT EXISTS idx_tracks_trip ON tracks(trip_id);
CREATE INDEX IF NOT EXISTS idx_tracks_activity ON tracks(activity_type);
CREATE INDEX IF NOT EXISTS idx_tracks_year ON tracks(year);
CREATE INDEX IF NOT EXISTS idx_tracks_start_time ON tracks(start_time);
CREATE INDEX IF NOT EXISTS idx_tracks_geom_hash ON tracks(geom_hash);

CREATE VIRTUAL TABLE IF NOT EXISTS tracks_rtree USING rtree(
	id, min_lon, max_lon, min_lat, max_lat
);

CREATE TABLE IF NOT EXISTS waypoints (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	track_id INTEGER REFERENCES tracks(id) ON DELETE CASCADE,
	trip_id INTEGER REFERENCES trips(id) ON DELETE CASCADE,
	name TEXT NOT NULL,
	desc TEXT NOT NULL DEFAULT '',
	category TEXT NOT NULL DEFAULT 'note',
	icon TEXT NOT NULL DEFAULT '',
	lat REAL NOT NULL,
	lon REAL NOT NULL,
	ele REAL NOT NULL DEFAULT 0,
	has_ele INTEGER NOT NULL DEFAULT 0,
	source TEXT NOT NULL DEFAULT 'user',
	created_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_waypoints_category ON waypoints(category);
CREATE INDEX IF NOT EXISTS idx_waypoints_trip ON waypoints(trip_id);
CREATE INDEX IF NOT EXISTS idx_waypoints_track ON waypoints(track_id);

CREATE VIRTUAL TABLE IF NOT EXISTS waypoints_rtree USING rtree(
	id, min_lon, max_lon, min_lat, max_lat
);

CREATE TABLE IF NOT EXISTS timeline_segments (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	lat1 REAL NOT NULL,
	lon1 REAL NOT NULL,
	lat2 REAL NOT NULL,
	lon2 REAL NOT NULL,
	ts INTEGER NOT NULL,
	mode TEXT NOT NULL DEFAULT ''
);

CREATE INDEX IF NOT EXISTS idx_timeline_ts ON timeline_segments(ts);

CREATE VIRTUAL TABLE IF NOT EXISTS timeline_rtree USING rtree(
	id, min_lon, max_lon, min_lat, max_lat
);
`
	_, err := s.db.Exec(schema)
	if err != nil {
		return err
	}
	// Non-destructive migrations for existing SQLite databases
	_, _ = s.db.Exec(`ALTER TABLE tracks ADD COLUMN track_role TEXT NOT NULL DEFAULT 'main'`)
	_, _ = s.db.Exec(`ALTER TABLE waypoints ADD COLUMN icon TEXT NOT NULL DEFAULT ''`)
	_, _ = s.db.Exec(`UPDATE tracks SET color = '#22c55e' WHERE track_role = 'shortcut' AND color IN ('#f59e0b', '')`)
	_, _ = s.db.Exec(`UPDATE tracks SET color = '#f97316' WHERE track_role = 'alternative' AND color IN ('#ec4899', '')`)
	_, _ = s.db.Exec(`UPDATE tracks SET color = '#ef4444' WHERE track_role = 'bailout' AND color IN ('#14b8a6', '')`)
	return nil
}

// --- Trips ---

func (s *Store) UpsertTrip(t *Trip) (int64, error) {
	if t.CreatedAt == "" {
		t.CreatedAt = time.Now().UTC().Format(time.RFC3339)
	}
	var existingID int64
	err := s.db.QueryRow(`SELECT id FROM trips WHERE folder_relpath = ?`, t.FolderRelPath).Scan(&existingID)
	if err == nil {
		_, err = s.db.Exec(`
			UPDATE trips SET name=?, country=?, trip_date=?, status=?, activity_type=?
			WHERE id=?`,
			t.Name, t.Country, t.TripDate, t.Status, t.ActivityType, existingID)
		return existingID, err
	}
	res, err := s.db.Exec(`
		INSERT INTO trips (name, country, trip_date, folder_relpath, status, activity_type, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)`,
		t.Name, t.Country, t.TripDate, t.FolderRelPath, t.Status, t.ActivityType, t.CreatedAt)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func (s *Store) GetTrip(id int64) (*Trip, error) {
	row := s.db.QueryRow(`
		SELECT t.id, t.name, t.country, t.trip_date, t.folder_relpath, t.status, t.activity_type, t.created_at,
		       COUNT(tr.id),
		       COALESCE(SUM(CASE WHEN tr.track_role = 'main' THEN tr.distance_m ELSE 0 END), 0),
		       COALESCE(SUM(CASE WHEN tr.track_role = 'main' THEN tr.ascent_m ELSE 0 END), 0),
		       COALESCE(SUM(CASE WHEN tr.track_role = 'main' THEN tr.descent_m ELSE 0 END), 0)
		FROM trips t
		LEFT JOIN tracks tr ON tr.trip_id = t.id
		WHERE t.id = ?
		GROUP BY t.id`, id)
	var t Trip
	if err := row.Scan(&t.ID, &t.Name, &t.Country, &t.TripDate, &t.FolderRelPath, &t.Status, &t.ActivityType, &t.CreatedAt,
		&t.TrackCount, &t.TotalDistM, &t.TotalAscentM, &t.TotalDescentM); err != nil {
		return nil, err
	}
	return &t, nil
}

func (s *Store) ListTrips() ([]Trip, error) {
	rows, err := s.db.Query(`
		SELECT t.id, t.name, t.country, t.trip_date, t.folder_relpath, t.status, t.activity_type, t.created_at,
		       COUNT(tr.id),
		       COALESCE(SUM(CASE WHEN tr.track_role = 'main' THEN tr.distance_m ELSE 0 END), 0),
		       COALESCE(SUM(CASE WHEN tr.track_role = 'main' THEN tr.ascent_m ELSE 0 END), 0),
		       COALESCE(SUM(CASE WHEN tr.track_role = 'main' THEN tr.descent_m ELSE 0 END), 0)
		FROM trips t
		LEFT JOIN tracks tr ON tr.trip_id = t.id
		GROUP BY t.id
		ORDER BY t.country ASC, t.trip_date DESC, t.name ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Trip
	for rows.Next() {
		var t Trip
		if err := rows.Scan(&t.ID, &t.Name, &t.Country, &t.TripDate, &t.FolderRelPath, &t.Status, &t.ActivityType, &t.CreatedAt,
			&t.TrackCount, &t.TotalDistM, &t.TotalAscentM, &t.TotalDescentM); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func (s *Store) DeleteTrip(id int64) error {
	_, err := s.db.Exec(`DELETE FROM trips WHERE id = ?`, id)
	return err
}

func (s *Store) DeleteEmptyTrips() error {
	_, err := s.db.Exec(`DELETE FROM trips WHERE id NOT IN (SELECT DISTINCT trip_id FROM tracks WHERE trip_id IS NOT NULL)`)
	return err
}

// --- Tracks ---

func (s *Store) UpsertTrack(tr *Track) (int64, error) {
	if tr.CreatedAt == "" {
		tr.CreatedAt = time.Now().UTC().Format(time.RFC3339)
	}
	if tr.TrackRole == "" {
		tr.TrackRole = "main"
	}
	hasEle := 0
	if tr.HasEle {
		hasEle = 1
	}

	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()

	var id int64
	err = tx.QueryRow(`SELECT id FROM tracks WHERE file_relpath = ?`, tr.FileRelPath).Scan(&id)
	if err == nil {
		_, err = tx.Exec(`
			UPDATE tracks SET
				trip_id=?, day_order=?, country=?, name=?, activity_type=?, track_role=?, source=?, source_priority=?,
				status=?, start_time=?, year=?, distance_m=?, ascent_m=?, descent_m=?, min_ele_m=?, max_ele_m=?,
				has_ele=?, start_lat=?, start_lon=?, min_lat=?, max_lat=?, min_lon=?, max_lon=?,
				color=?, geom_hash=?, geom_blob=?, file_mtime=?
			WHERE id=?`,
			tr.TripID, tr.DayOrder, tr.Country, tr.Name, tr.ActivityType, tr.TrackRole, tr.Source, tr.SourcePriority,
			tr.Status, tr.StartTime, tr.Year, tr.DistanceM, tr.AscentM, tr.DescentM, tr.MinEleM, tr.MaxEleM,
			hasEle, tr.StartLat, tr.StartLon, tr.MinLat, tr.MaxLat, tr.MinLon, tr.MaxLon,
			tr.Color, tr.GeomHash, tr.GeomBlob, tr.FileMtime, id)
		if err != nil {
			return 0, err
		}
		_, _ = tx.Exec(`DELETE FROM tracks_rtree WHERE id = ?`, id)
	} else {
		res, err := tx.Exec(`
			INSERT INTO tracks (
				trip_id, day_order, country, file_relpath, name, activity_type, track_role, source, source_priority,
				status, start_time, year, distance_m, ascent_m, descent_m, min_ele_m, max_ele_m,
				has_ele, start_lat, start_lon, min_lat, max_lat, min_lon, max_lon,
				color, geom_hash, geom_blob, file_mtime, created_at
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			tr.TripID, tr.DayOrder, tr.Country, tr.FileRelPath, tr.Name, tr.ActivityType, tr.TrackRole, tr.Source, tr.SourcePriority,
			tr.Status, tr.StartTime, tr.Year, tr.DistanceM, tr.AscentM, tr.DescentM, tr.MinEleM, tr.MaxEleM,
			hasEle, tr.StartLat, tr.StartLon, tr.MinLat, tr.MaxLat, tr.MinLon, tr.MaxLon,
			tr.Color, tr.GeomHash, tr.GeomBlob, tr.FileMtime, tr.CreatedAt)
		if err != nil {
			return 0, err
		}
		id, err = res.LastInsertId()
		if err != nil {
			return 0, err
		}
	}

	if tr.MinLon != 0 || tr.MaxLon != 0 || tr.MinLat != 0 || tr.MaxLat != 0 {
		if _, err := tx.Exec(`INSERT INTO tracks_rtree (id, min_lon, max_lon, min_lat, max_lat) VALUES (?, ?, ?, ?, ?)`,
			id, tr.MinLon, tr.MaxLon, tr.MinLat, tr.MaxLat); err != nil {
			return 0, err
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	tr.ID = id
	return id, nil
}

func (s *Store) GetTrack(id int64) (*Track, error) {
	row := s.db.QueryRow(`SELECT `+trackCols+` FROM tracks WHERE id = ?`, id)
	return scanTrack(row)
}

func (s *Store) GetTrackByRelPath(rel string) (*Track, error) {
	row := s.db.QueryRow(`SELECT `+trackCols+` FROM tracks WHERE file_relpath = ?`, rel)
	return scanTrack(row)
}

func (s *Store) DeleteTrack(id int64) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`DELETE FROM waypoints_rtree WHERE id IN (SELECT id FROM waypoints WHERE track_id = ?)`, id); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM tracks_rtree WHERE id = ?`, id); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM tracks WHERE id = ?`, id); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) UpdateTrackMeta(id int64, name, activityType, trackRole, status, color string) error {
	_, err := s.db.Exec(`UPDATE tracks SET name=?, activity_type=?, track_role=?, status=?, color=? WHERE id=?`,
		name, activityType, trackRole, status, color, id)
	return err
}

const trackCols = `id, trip_id, day_order, country, file_relpath, name, activity_type, track_role, source, source_priority,
status, start_time, year, distance_m, ascent_m, descent_m, min_ele_m, max_ele_m, has_ele,
start_lat, start_lon, min_lat, max_lat, min_lon, max_lon, color, geom_hash, geom_blob, file_mtime, created_at`

type scanner interface {
	Scan(dest ...any) error
}

func scanTrack(sc scanner) (*Track, error) {
	var tr Track
	var tripID sql.NullInt64
	var dayOrder sql.NullInt64
	var hasEle int
	err := sc.Scan(
		&tr.ID, &tripID, &dayOrder, &tr.Country, &tr.FileRelPath, &tr.Name, &tr.ActivityType, &tr.TrackRole,
		&tr.Source, &tr.SourcePriority, &tr.Status, &tr.StartTime, &tr.Year,
		&tr.DistanceM, &tr.AscentM, &tr.DescentM, &tr.MinEleM, &tr.MaxEleM, &hasEle,
		&tr.StartLat, &tr.StartLon, &tr.MinLat, &tr.MaxLat, &tr.MinLon, &tr.MaxLon,
		&tr.Color, &tr.GeomHash, &tr.GeomBlob, &tr.FileMtime, &tr.CreatedAt,
	)
	if err != nil {
		return nil, err
	}
	if tripID.Valid {
		v := tripID.Int64
		tr.TripID = &v
	}
	if dayOrder.Valid {
		v := int(dayOrder.Int64)
		tr.DayOrder = &v
	}
	tr.HasEle = hasEle != 0
	return &tr, nil
}

func (s *Store) CountStats() (tracks int, trips int, timeline int64) {
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM tracks`).Scan(&tracks)
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM trips`).Scan(&trips)
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM timeline_segments`).Scan(&timeline)
	return
}

func (s *Store) ListTracks(f TrackFilter) ([]Track, error) {
	return s.listTracksInternal(f, false)
}

func (s *Store) ListTracksWithGeom(f TrackFilter) ([]Track, error) {
	return s.listTracksInternal(f, true)
}

func (s *Store) listTracksInternal(f TrackFilter, includeGeom bool) ([]Track, error) {
	var where []string
	var args []any

	from := "tracks t"
	if f.HasBBox {
		from = "tracks t JOIN tracks_rtree r ON r.id = t.id"
		where = append(where, "r.max_lon >= ? AND r.min_lon <= ? AND r.max_lat >= ? AND r.min_lat <= ?")
		args = append(args, f.MinLon, f.MaxLon, f.MinLat, f.MaxLat)
	}
	if f.Country != "" {
		where = append(where, "t.country = ?")
		args = append(args, f.Country)
	}
	if f.ActivityType != "" {
		where = append(where, "t.activity_type = ?")
		args = append(args, f.ActivityType)
	}
	if f.Source != "" {
		where = append(where, "t.source = ?")
		args = append(args, f.Source)
	}
	if f.Status != "" {
		where = append(where, "t.status = ?")
		args = append(args, f.Status)
	}
	if f.Year > 0 {
		where = append(where, "t.year = ?")
		args = append(args, f.Year)
	}
	if f.TripID != nil {
		where = append(where, "t.trip_id = ?")
		args = append(args, *f.TripID)
	}
	if f.Query != "" {
		where = append(where, "(LOWER(t.name) LIKE ? OR LOWER(t.country) LIKE ?)")
		q := "%" + strings.ToLower(f.Query) + "%"
		args = append(args, q, q)
	}

	cols := strings.ReplaceAll(trackCols, "\n", " ")
	parts := strings.Split(cols, ",")
	for i := range parts {
		c := strings.TrimSpace(parts[i])
		if !includeGeom && c == "geom_blob" {
			parts[i] = "NULL"
		} else {
			parts[i] = "t." + c
		}
	}
	q := "SELECT " + strings.Join(parts, ", ") + " FROM " + from
	if len(where) > 0 {
		q += " WHERE " + strings.Join(where, " AND ")
	}
	q += " ORDER BY COALESCE(t.day_order, 9999) ASC, t.start_time DESC, t.created_at DESC"

	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []Track
	for rows.Next() {
		tr, err := scanTrack(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *tr)
	}
	return out, rows.Err()
}

// FindDuplicateTrack checks whether an incoming track matches an existing one by either
// exact geometry hash (for undated/identical tracks) or start time (±120s) + start coord (≤250m) + distance (±5%).
func (s *Store) FindDuplicateTrack(startTime *time.Time, startLat, startLon, distM float64, geomHash string) (*Track, error) {
	if geomHash != "" {
		row := s.db.QueryRow(`SELECT `+trackCols+` FROM tracks WHERE geom_hash = ? LIMIT 1`, geomHash)
		if tr, err := scanTrack(row); err == nil {
			return tr, nil
		}
	}
	if startTime == nil {
		return nil, nil
	}
	lo := startTime.Add(-125 * time.Second).UTC().Format(time.RFC3339)
	hi := startTime.Add(125 * time.Second).UTC().Format(time.RFC3339)
	rows, err := s.db.Query(`SELECT `+trackCols+` FROM tracks WHERE start_time >= ? AND start_time <= ?`, lo, hi)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		tr, err := scanTrack(rows)
		if err != nil {
			return nil, err
		}
		if tr.StartTime == "" {
			continue
		}
		existingT, err := time.Parse(time.RFC3339, tr.StartTime)
		if err != nil {
			continue
		}
		if math.Abs(existingT.Sub(*startTime).Seconds()) > 120 {
			continue
		}
		if geo.HaversineM(startLat, startLon, tr.StartLat, tr.StartLon) > 250 {
			continue
		}
		maxD := math.Max(distM, tr.DistanceM)
		if maxD < 1 {
			return tr, nil
		}
		if math.Abs(distM-tr.DistanceM)/maxD <= 0.05 {
			return tr, nil
		}
	}
	return nil, rows.Err()
}

func (s *Store) ListAllTrackRelPaths() (map[string]int64, error) {
	rows, err := s.db.Query(`SELECT file_relpath, file_mtime FROM tracks`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	res := make(map[string]int64)
	for rows.Next() {
		var p string
		var m int64
		if err := rows.Scan(&p, &m); err != nil {
			return nil, err
		}
		res[p] = m
	}
	return res, rows.Err()
}

func (s *Store) ListFilterFacets() (countries []string, activities []string, years []int, sources []string, err error) {
	cRows, err := s.db.Query(`SELECT DISTINCT country FROM tracks WHERE country != '' ORDER BY country`)
	if err != nil {
		return
	}
	defer cRows.Close()
	for cRows.Next() {
		var v string
		if err = cRows.Scan(&v); err != nil {
			return
		}
		countries = append(countries, v)
	}

	aRows, err := s.db.Query(`SELECT DISTINCT activity_type FROM tracks WHERE activity_type != '' ORDER BY activity_type`)
	if err != nil {
		return
	}
	defer aRows.Close()
	for aRows.Next() {
		var v string
		if err = aRows.Scan(&v); err != nil {
			return
		}
		activities = append(activities, v)
	}

	yRows, err := s.db.Query(`SELECT DISTINCT year FROM tracks WHERE year > 0 ORDER BY year DESC`)
	if err != nil {
		return
	}
	defer yRows.Close()
	for yRows.Next() {
		var v int
		if err = yRows.Scan(&v); err != nil {
			return
		}
		years = append(years, v)
	}

	sRows, err := s.db.Query(`SELECT DISTINCT source FROM tracks WHERE source != '' ORDER BY source`)
	if err != nil {
		return
	}
	defer sRows.Close()
	for sRows.Next() {
		var v string
		if err = sRows.Scan(&v); err != nil {
			return
		}
		sources = append(sources, v)
	}
	return
}

// --- Waypoints ---

func defaultIconForCategory(cat string) string {
	switch cat {
	case "camp", "water", "hut", "food", "peak", "parking", "bike", "hazard":
		return cat
	default:
		return "flag"
	}
}

func (s *Store) InsertWaypoint(w *Waypoint) (int64, error) {
	if w.CreatedAt == "" {
		w.CreatedAt = time.Now().UTC().Format(time.RFC3339)
	}
	if w.Source == "" {
		w.Source = "user"
	}
	if w.Icon == "" {
		w.Icon = defaultIconForCategory(w.Category)
	}
	hasEle := 0
	if w.HasEle {
		hasEle = 1
	}
	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	res, err := tx.Exec(`
		INSERT INTO waypoints (track_id, trip_id, name, desc, category, icon, lat, lon, ele, has_ele, source, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		w.TrackID, w.TripID, w.Name, w.Desc, w.Category, w.Icon, w.Lat, w.Lon, w.Ele, hasEle, w.Source, w.CreatedAt)
	if err != nil {
		return 0, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, err
	}
	if _, err := tx.Exec(`INSERT INTO waypoints_rtree (id, min_lon, max_lon, min_lat, max_lat) VALUES (?, ?, ?, ?, ?)`,
		id, w.Lon, w.Lon, w.Lat, w.Lat); err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	w.ID = id
	return id, nil
}

func (s *Store) ReplaceTrackWaypoints(trackID int64, tripID *int64, wpts []Waypoint) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`DELETE FROM waypoints_rtree WHERE id IN (SELECT id FROM waypoints WHERE track_id = ?)`, trackID); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM waypoints WHERE track_id = ?`, trackID); err != nil {
		return err
	}
	now := time.Now().UTC().Format(time.RFC3339)
	for _, w := range wpts {
		hasEle := 0
		if w.HasEle {
			hasEle = 1
		}
		src := w.Source
		if src == "" {
			src = "gpx"
		}
		icon := w.Icon
		if icon == "" {
			icon = defaultIconForCategory(w.Category)
		}
		res, err := tx.Exec(`
			INSERT INTO waypoints (track_id, trip_id, name, desc, category, icon, lat, lon, ele, has_ele, source, created_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			trackID, tripID, w.Name, w.Desc, w.Category, icon, w.Lat, w.Lon, w.Ele, hasEle, src, now)
		if err != nil {
			return err
		}
		id, err := res.LastInsertId()
		if err != nil {
			return err
		}
		if _, err := tx.Exec(`INSERT INTO waypoints_rtree (id, min_lon, max_lon, min_lat, max_lat) VALUES (?, ?, ?, ?, ?)`,
			id, w.Lon, w.Lon, w.Lat, w.Lat); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Store) UpdateWaypoint(id int64, name, desc, category, icon string, lat, lon, ele float64, hasEle bool) (*Waypoint, error) {
	if icon == "" {
		icon = defaultIconForCategory(category)
	}
	hasEleInt := 0
	if hasEle {
		hasEleInt = 1
	}
	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`UPDATE waypoints SET name=?, desc=?, category=?, icon=?, lat=?, lon=?, ele=?, has_ele=? WHERE id=?`,
		name, desc, category, icon, lat, lon, ele, hasEleInt, id); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(`DELETE FROM waypoints_rtree WHERE id = ?`, id); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(`INSERT INTO waypoints_rtree (id, min_lon, max_lon, min_lat, max_lat) VALUES (?, ?, ?, ?, ?)`,
		id, lon, lon, lat, lat); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return s.GetWaypoint(id)
}

func (s *Store) DeleteWaypoint(id int64) (*Waypoint, error) {
	w, err := s.GetWaypoint(id)
	if err != nil {
		return nil, err
	}
	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`DELETE FROM waypoints_rtree WHERE id = ?`, id); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(`DELETE FROM waypoints WHERE id = ?`, id); err != nil {
		return nil, err
	}
	return w, tx.Commit()
}

func (s *Store) GetWaypoint(id int64) (*Waypoint, error) {
	row := s.db.QueryRow(`SELECT id, track_id, trip_id, name, desc, category, icon, lat, lon, ele, has_ele, source, created_at FROM waypoints WHERE id = ?`, id)
	return scanWaypoint(row)
}

func scanWaypoint(sc scanner) (*Waypoint, error) {
	var w Waypoint
	var trackID, tripID sql.NullInt64
	var hasEle int
	err := sc.Scan(&w.ID, &trackID, &tripID, &w.Name, &w.Desc, &w.Category, &w.Icon, &w.Lat, &w.Lon, &w.Ele, &hasEle, &w.Source, &w.CreatedAt)
	if err != nil {
		return nil, err
	}
	if trackID.Valid {
		v := trackID.Int64
		w.TrackID = &v
	}
	if tripID.Valid {
		v := tripID.Int64
		w.TripID = &v
	}
	if w.Icon == "" {
		w.Icon = defaultIconForCategory(w.Category)
	}
	w.HasEle = hasEle != 0
	return &w, nil
}

func (s *Store) ListWaypoints(categories []string, tripID *int64, trackID *int64, hasBBox bool, minLon, maxLon, minLat, maxLat float64) ([]Waypoint, error) {
	var where []string
	var args []any

	from := "waypoints w"
	if hasBBox {
		from = "waypoints w JOIN waypoints_rtree r ON r.id = w.id"
		where = append(where, "r.max_lon >= ? AND r.min_lon <= ? AND r.max_lat >= ? AND r.min_lat <= ?")
		args = append(args, minLon, maxLon, minLat, maxLat)
	}
	if len(categories) > 0 {
		ph := make([]string, len(categories))
		for i, c := range categories {
			ph[i] = "?"
			args = append(args, c)
		}
		where = append(where, "w.category IN ("+strings.Join(ph, ",")+")")
	}
	if tripID != nil {
		where = append(where, "(w.trip_id = ? OR w.track_id IN (SELECT id FROM tracks WHERE trip_id = ?))")
		args = append(args, *tripID, *tripID)
	}
	if trackID != nil {
		where = append(where, "w.track_id = ?")
		args = append(args, *trackID)
	}

	q := `SELECT w.id, w.track_id, w.trip_id, w.name, w.desc, w.category, w.icon, w.lat, w.lon, w.ele, w.has_ele, w.source, w.created_at FROM ` + from
	if len(where) > 0 {
		q += " WHERE " + strings.Join(where, " AND ")
	}
	q += " ORDER BY w.category ASC, w.name ASC LIMIT 2000"

	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Waypoint
	for rows.Next() {
		w, err := scanWaypoint(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *w)
	}
	return out, rows.Err()
}

// --- Google Timeline Segments ---

func (s *Store) InsertTimelineSegments(segs []TimelineSegment) (int, error) {
	if len(segs) == 0 {
		return 0, nil
	}
	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()

	stmtSeg, err := tx.Prepare(`INSERT INTO timeline_segments (lat1, lon1, lat2, lon2, ts, mode) VALUES (?, ?, ?, ?, ?, ?)`)
	if err != nil {
		return 0, err
	}
	defer stmtSeg.Close()

	stmtTree, err := tx.Prepare(`INSERT INTO timeline_rtree (id, min_lon, max_lon, min_lat, max_lat) VALUES (?, ?, ?, ?, ?)`)
	if err != nil {
		return 0, err
	}
	defer stmtTree.Close()

	count := 0
	for _, seg := range segs {
		res, err := stmtSeg.Exec(seg.Lat1, seg.Lon1, seg.Lat2, seg.Lon2, seg.TS, seg.Mode)
		if err != nil {
			return count, err
		}
		id, err := res.LastInsertId()
		if err != nil {
			return count, err
		}
		minLon, maxLon := math.Min(seg.Lon1, seg.Lon2), math.Max(seg.Lon1, seg.Lon2)
		minLat, maxLat := math.Min(seg.Lat1, seg.Lat2), math.Max(seg.Lat1, seg.Lat2)
		if _, err := stmtTree.Exec(id, minLon, maxLon, minLat, maxLat); err != nil {
			return count, err
		}
		count++
	}
	return count, tx.Commit()
}

func (s *Store) ClearTimeline() error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`DELETE FROM timeline_rtree`); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM timeline_segments`); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) QueryTimelineBBox(minLon, maxLon, minLat, maxLat float64, limit int) ([]TimelineSegment, error) {
	if limit <= 0 {
		limit = 200000
	}
	rows, err := s.db.Query(`
		SELECT s.id, s.lat1, s.lon1, s.lat2, s.lon2, s.ts, s.mode
		FROM timeline_segments s
		JOIN timeline_rtree r ON r.id = s.id
		WHERE r.max_lon >= ? AND r.min_lon <= ? AND r.max_lat >= ? AND r.min_lat <= ?
		LIMIT ?`, minLon, maxLon, minLat, maxLat, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []TimelineSegment
	for rows.Next() {
		var seg TimelineSegment
		if err := rows.Scan(&seg.ID, &seg.Lat1, &seg.Lon1, &seg.Lat2, &seg.Lon2, &seg.TS, &seg.Mode); err != nil {
			return nil, err
		}
		out = append(out, seg)
	}
	return out, rows.Err()
}

func (s *Store) TimelineCount() (int64, error) {
	var n int64
	err := s.db.QueryRow(`SELECT COUNT(*) FROM timeline_segments`).Scan(&n)
	return n, err
}

package api

import (
	"archive/zip"
	"bytes"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Az0res/gpx-atlas/internal/config"
	"github.com/Az0res/gpx-atlas/internal/db"
	"github.com/Az0res/gpx-atlas/internal/diskcache"
	"github.com/Az0res/gpx-atlas/internal/geo"
	"github.com/Az0res/gpx-atlas/internal/gpxio"
	"github.com/Az0res/gpx-atlas/internal/importer"
	"github.com/Az0res/gpx-atlas/internal/pois"
	"github.com/Az0res/gpx-atlas/internal/routing"
	"github.com/Az0res/gpx-atlas/internal/tiles"
)

type geoJSONCacheEntry struct {
	raw  []byte
	etag string
}

type cachedTrackPoints struct {
	fileMtime int64
	points    []detailPoint
}

type Server struct {
	cfg        *config.Config
	store      *db.Store
	importer   *importer.Service
	routing    *routing.Service
	tiles      *tiles.Service
	pois       *pois.Service
	httpClient *http.Client

	gjCache    *diskcache.LRU[string, geoJSONCacheEntry]
	trackCache *diskcache.LRU[int64, cachedTrackPoints]

	eleMu      sync.Mutex
	eleChecked map[int64]int64 // trackID -> file_mtime where DEM auto-fill already ran
}

func New(cfg *config.Config, store *db.Store, imp *importer.Service, rt *routing.Service, tl *tiles.Service, ps *pois.Service) *Server {
	return &Server{
		cfg:        cfg,
		store:      store,
		importer:   imp,
		routing:    rt,
		tiles:      tl,
		pois:       ps,
		httpClient: &http.Client{Timeout: 8 * time.Second},
		gjCache:    diskcache.NewLRU[string, geoJSONCacheEntry](24),
		trackCache: diskcache.NewLRU[int64, cachedTrackPoints](32),
		eleChecked: make(map[int64]int64),
	}
}

func (s *Server) invalidateGeoJSONCache() {
	s.gjCache.Clear()
}

func (s *Server) invalidateTrackCache(id int64) {
	if id > 0 {
		s.trackCache.Delete(id)
		s.eleMu.Lock()
		delete(s.eleChecked, id)
		s.eleMu.Unlock()
	} else {
		s.trackCache.Clear()
		s.eleMu.Lock()
		s.eleChecked = make(map[int64]int64)
		s.eleMu.Unlock()
	}
}

func (s *Server) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/health", s.handleHealth)
	mux.HandleFunc("GET /api/facets", s.handleFacets)

	mux.HandleFunc("GET /api/tracks", s.handleListTracks)
	mux.HandleFunc("GET /api/tracks/geojson", s.handleTracksGeoJSON)
	mux.HandleFunc("POST /api/tracks", s.handleCreateTrack)
	mux.HandleFunc("POST /api/tracks/merge", s.handleMergeTracks)
	mux.HandleFunc("POST /api/tracks/split-trip", s.handleSplitTrip)
	mux.HandleFunc("GET /api/tracks/{id}", s.handleGetTrack)
	mux.HandleFunc("PATCH /api/tracks/{id}", s.handleUpdateTrack)
	mux.HandleFunc("DELETE /api/tracks/{id}", s.handleDeleteTrack)
	mux.HandleFunc("GET /api/tracks/{id}/download", s.handleDownloadTrack)
	mux.HandleFunc("POST /api/tracks/{id}/copy", s.handleCopyTrack)
	mux.HandleFunc("POST /api/tracks/{id}/reverse", s.handleReverseTrack)
	mux.HandleFunc("POST /api/tracks/{id}/simplify", s.handleSimplifyTrack)

	mux.HandleFunc("GET /api/trips", s.handleListTrips)
	mux.HandleFunc("GET /api/trips/{id}", s.handleGetTrip)
	mux.HandleFunc("DELETE /api/trips/{id}", s.handleDeleteTrip)
	mux.HandleFunc("GET /api/trips/{id}/download", s.handleDownloadTrip)
	mux.HandleFunc("POST /api/trips/{id}/copy", s.handleCopyTrip)

	mux.HandleFunc("GET /api/waypoints", s.handleListWaypoints)
	mux.HandleFunc("POST /api/waypoints", s.handleCreateWaypoint)
	mux.HandleFunc("PATCH /api/waypoints/{id}", s.handleUpdateWaypoint)
	mux.HandleFunc("DELETE /api/waypoints/{id}", s.handleDeleteWaypoint)

	mux.HandleFunc("GET /api/pois", s.handleQueryPOIs)
	mux.HandleFunc("GET /api/pois/nearby", s.handleNearbyPOIs)
	mux.HandleFunc("GET /api/geocode", s.handleGeocode)

	mux.HandleFunc("POST /api/route/segment", s.handleRouteSegment)
	mux.HandleFunc("POST /api/elevation/fill", s.handleElevationFill)

	mux.HandleFunc("POST /api/import/upload", s.handleImportUpload)
	mux.HandleFunc("POST /api/import/folder", s.handleImportFolder)
	mux.HandleFunc("POST /api/archive/rescan", s.handleRescanArchive)

	mux.HandleFunc("GET /api/tiles/dem/{z}/{x}/{y}", s.handleDEMTile)
	mux.HandleFunc("GET /api/tiles/map/{provider}/{z}/{x}/{y}", s.handleRegionalMapTile)
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}

func parseID(r *http.Request) (int64, error) {
	return strconv.ParseInt(r.PathValue("id"), 10, 64)
}

func parseTrackFilter(r *http.Request) db.TrackFilter {
	q := r.URL.Query()
	f := db.TrackFilter{
		Country:      q.Get("country"),
		ActivityType: q.Get("activity_type"),
		Source:       q.Get("source"),
		Status:       q.Get("status"),
		Query:        q.Get("q"),
	}
	if y, err := strconv.Atoi(q.Get("year")); err == nil && y > 0 {
		f.Year = y
	}
	if tid, err := strconv.ParseInt(q.Get("trip_id"), 10, 64); err == nil && tid > 0 {
		f.TripID = &tid
	}
	if bbox := q.Get("bbox"); bbox != "" {
		if minLon, minLat, maxLon, maxLat, ok := parseBBox(bbox); ok {
			f.HasBBox = true
			f.MinLon, f.MinLat, f.MaxLon, f.MaxLat = minLon, minLat, maxLon, maxLat
		}
	}
	return f
}

func parseBBox(s string) (minLon, minLat, maxLon, maxLat float64, ok bool) {
	parts := strings.Split(s, ",")
	if len(parts) != 4 {
		return 0, 0, 0, 0, false
	}
	var vals [4]float64
	for i := 0; i < 4; i++ {
		v, err := strconv.ParseFloat(strings.TrimSpace(parts[i]), 64)
		if err != nil {
			return 0, 0, 0, 0, false
		}
		vals[i] = v
	}
	return vals[0], vals[1], vals[2], vals[3], true
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	trackCount, tripCount := s.store.CountStats()
	writeJSON(w, http.StatusOK, map[string]any{
		"status":           "ok",
		"tracks":           trackCount,
		"trips":            tripCount,
		"gpx_dir":          s.cfg.GPXDir,
		"import_dir":       s.cfg.ImportDir,
		"share_dir":        s.cfg.ShareDir,
		"cache_max_mb":     s.cfg.CacheMaxMB,
		"has_finland_topo": s.cfg.MMLAPIKey != "",
	})
}

func (s *Server) handleFacets(w http.ResponseWriter, r *http.Request) {
	countries, activities, years, sources, err := s.store.ListFilterFacets()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if countries == nil {
		countries = []string{}
	}
	if activities == nil {
		activities = []string{}
	}
	if years == nil {
		years = []int{}
	}
	if sources == nil {
		sources = []string{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"countries":  countries,
		"activities": activities,
		"years":      years,
		"sources":    sources,
	})
}

func (s *Server) handleListTracks(w http.ResponseWriter, r *http.Request) {
	tracks, err := s.store.ListTracks(parseTrackFilter(r))
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if tracks == nil {
		tracks = []db.Track{}
	}
	writeJSON(w, http.StatusOK, tracks)
}

// compactCoord formats [lon, lat] rounded to 5 decimal places (~1.1m) instead of 17-digit float32 artifacts.
type compactCoord [2]float64

func (c compactCoord) MarshalJSON() ([]byte, error) {
	var buf [40]byte
	b := buf[:0]
	b = append(b, '[')
	b = strconv.AppendFloat(b, c[0], 'f', 5, 64)
	b = append(b, ',')
	b = strconv.AppendFloat(b, c[1], 'f', 5, 64)
	b = append(b, ']')
	return b, nil
}

func toCompactSegs(segs [][][2]float64) [][]compactCoord {
	out := make([][]compactCoord, len(segs))
	for i, seg := range segs {
		cs := make([]compactCoord, len(seg))
		for j, pt := range seg {
			cs[j] = compactCoord(pt)
		}
		out[i] = cs
	}
	return out
}

func (s *Server) handleTracksGeoJSON(w http.ResponseWriter, r *http.Request) {
	cacheKey := r.URL.RawQuery
	cached, ok := s.gjCache.Get(cacheKey)

	if !ok {
		tracks, err := s.store.ListTracksWithGeom(parseTrackFilter(r))
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		type feature struct {
			Type       string         `json:"type"`
			ID         int64          `json:"id"`
			Properties map[string]any `json:"properties"`
			Geometry   map[string]any `json:"geometry"`
		}
		features := make([]feature, 0, len(tracks))
		for _, tr := range tracks {
			segs := geo.DecodeCoordsSegments(tr.GeomBlob)
			if len(segs) == 0 {
				continue
			}
			compact := toCompactSegs(segs)
			var geom map[string]any
			if len(compact) == 1 {
				geom = map[string]any{
					"type":        "LineString",
					"coordinates": compact[0],
				}
			} else {
				geom = map[string]any{
					"type":        "MultiLineString",
					"coordinates": compact,
				}
			}
			features = append(features, feature{
				Type: "Feature",
				ID:   tr.ID,
				Properties: map[string]any{
					"id":            tr.ID,
					"trip_id":       tr.TripID,
					"day_order":     tr.DayOrder,
					"name":          tr.Name,
					"country":       tr.Country,
					"activity_type": tr.ActivityType,
					"track_role":    tr.TrackRole,
					"source":        tr.Source,
					"status":        tr.Status,
					"year":          tr.Year,
					"start_time":    tr.StartTime,
					"distance_m":    math.Round(tr.DistanceM),
					"ascent_m":      math.Round(tr.AscentM),
					"descent_m":     math.Round(tr.DescentM),
					"color":         tr.Color,
				},
				Geometry: geom,
			})
		}
		raw, err := json.Marshal(map[string]any{
			"type":     "FeatureCollection",
			"features": features,
		})
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		sum := sha1.Sum(raw)
		cached = geoJSONCacheEntry{
			raw:  raw,
			etag: `"` + hex.EncodeToString(sum[:8]) + `"`,
		}
		s.gjCache.Set(cacheKey, cached)
	}

	w.Header().Set("ETag", cached.etag)
	w.Header().Set("Cache-Control", "no-cache")
	if r.Header.Get("If-None-Match") == cached.etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(cached.raw)
}

type detailPoint struct {
	Lat      float64 `json:"lat"`
	Lon      float64 `json:"lon"`
	Ele      float64 `json:"ele"`
	HasEle   bool    `json:"has_ele"`
	CumDistM float64 `json:"cum_dist_m"`
	GradePct float64 `json:"grade_pct"`
	SegIdx   int     `json:"seg_idx"`
}

func enrichDetailPoints(pts []geo.Point) []detailPoint {
	return enrichDetailPointsSegments([][]geo.Point{pts})
}

func enrichDetailPointsSegments(segs [][]geo.Point) []detailPoint {
	total := 0
	for _, s := range segs {
		total += len(s)
	}
	out := make([]detailPoint, 0, total)
	cumOffset := 0.0
	for segIdx, pts := range segs {
		if len(pts) == 0 {
			continue
		}
		cum := geo.CumulativeDistancesM(pts)
		for i, p := range pts {
			grade := 0.0
			if i > 0 && p.HasEle {
				j := i - 1
				for j > 0 && cum[i]-cum[j] < 40.0 {
					j--
				}
				dd := cum[i] - cum[j]
				if dd >= 5.0 && pts[j].HasEle {
					grade = ((p.Ele - pts[j].Ele) / dd) * 100.0
					if grade > 60 {
						grade = 60
					} else if grade < -60 {
						grade = -60
					}
				}
			}
			out = append(out, detailPoint{
				Lat:      p.Lat,
				Lon:      p.Lon,
				Ele:      p.Ele,
				HasEle:   p.HasEle,
				CumDistM: math.Round((cumOffset+cum[i])*10) / 10,
				GradePct: math.Round(grade*10) / 10,
				SegIdx:   segIdx,
			})
		}
		if len(cum) > 0 {
			cumOffset += cum[len(cum)-1]
		}
	}
	return out
}

func (s *Server) handleGetTrack(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid track id")
		return
	}
	tr, err := s.store.GetTrack(id)
	if err != nil {
		writeErr(w, http.StatusNotFound, "track not found")
		return
	}

	var pts []detailPoint
	if cached, ok := s.trackCache.Get(id); ok && cached.fileMtime == tr.FileMtime {
		pts = cached.points
	} else {
		abs := filepath.Join(s.cfg.GPXDir, filepath.FromSlash(tr.FileRelPath))
		doc, err := gpxio.ParseFile(abs)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, fmt.Sprintf("read gpx: %v", err))
			return
		}

		// Auto-fill missing elevation from cached Terrarium DEM tiles once per file_mtime
		allSegs := doc.AllSegments()
		s.eleMu.Lock()
		alreadyChecked := s.eleChecked[id] == tr.FileMtime && tr.FileMtime > 0
		s.eleMu.Unlock()

		needEle := false
		if !alreadyChecked {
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
		}
		if needEle && len(allSegs) > 0 {
			newSegs := make([][]geo.Point, len(allSegs))
			filledAny := false
			for i, seg := range allSegs {
				sampled := s.tiles.SampleElevations(seg, false)
				for j := range sampled {
					if sampled[j].HasEle && !seg[j].HasEle {
						filledAny = true
					}
				}
				newSegs[i] = sampled
			}
			if filledAny {
				doc.Segments = newSegs
				doc.Points = nil
				allSegs = newSegs
				if err := gpxio.WriteFile(abs, doc); err == nil {
					if updated, err := s.importer.IndexGPXFile(tr.FileRelPath, tr.Source, tr.SourcePriority, tr.Status); err == nil {
						if tr.TrackRole != "" && tr.TrackRole != "main" && updated.TrackRole != tr.TrackRole {
							_ = s.store.UpdateTrackMeta(updated.ID, updated.Name, updated.ActivityType, tr.TrackRole, updated.Status, tr.Color)
							updated, _ = s.store.GetTrack(updated.ID)
						}
						tr = updated
						s.invalidateGeoJSONCache()
					}
				}
			}
			s.eleMu.Lock()
			s.eleChecked[id] = tr.FileMtime
			s.eleMu.Unlock()
		}

		pts = enrichDetailPointsSegments(allSegs)
		s.trackCache.Set(id, cachedTrackPoints{
			fileMtime: tr.FileMtime,
			points:    pts,
		})
	}

	wpts, _ := s.store.ListWaypoints(nil, nil, &id, false, 0, 0, 0, 0)
	if wpts == nil {
		wpts = []db.Waypoint{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"track":     tr,
		"points":    pts,
		"waypoints": wpts,
	})
}

func (s *Server) handleCreateTrack(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name         string           `json:"name"`
		ActivityType string           `json:"activity_type"`
		TrackRole    string           `json:"track_role"` // main | shortcut | alternative | bailout
		TripID       *int64           `json:"trip_id"`    // optional: attach directly into an existing trip folder
		Country      string           `json:"country"`
		Date         string           `json:"date"` // YYYY-MM-DD or YYYY-MM or empty
		IsDraft      bool             `json:"is_draft"`
		Status       string           `json:"status"`
		ExtraSaveDir string           `json:"extra_save_dir"` // optional second folder to copy GPX for sharing
		Points       []geo.Point      `json:"points"`
		Waypoints    []gpxio.Waypoint `json:"waypoints"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	if len(req.Points) < 2 {
		writeErr(w, http.StatusBadRequest, "track needs at least 2 points")
		return
	}
	if strings.TrimSpace(req.Name) == "" {
		req.Name = "Untitled Route"
	}
	req.ActivityType = gpxio.NormalizeActivityType(req.ActivityType)
	role := gpxio.NormalizeTrackRole(req.TrackRole)

	// Fill missing elevation via cached DEM
	pts := s.tiles.SampleElevations(req.Points, false)

	var docTime *time.Time
	if req.Date != "" {
		if len(req.Date) == 10 {
			if t, err := time.Parse("2006-01-02", req.Date); err == nil {
				docTime = &t
			}
		} else if len(req.Date) == 7 {
			if t, err := time.Parse("2006-01", req.Date); err == nil {
				docTime = &t
			}
		}
	}

	doc := &gpxio.Document{
		Name:         req.Name,
		ActivityType: req.ActivityType,
		Time:         docTime,
		Points:       pts,
		Waypoints:    req.Waypoints,
	}

	var relPath, status string
	if req.TripID != nil && *req.TripID > 0 {
		trip, err := s.store.GetTrip(*req.TripID)
		if err != nil {
			writeErr(w, http.StatusNotFound, "target trip not found")
			return
		}
		var fname string
		if role != "main" {
			fname = gpxio.FormatVariantFilename(role, req.Name)
		} else {
			fname = gpxio.FormatDayFilename(trip.TrackCount+1, req.Name)
		}
		relPath = trip.FolderRelPath + "/" + fname
		status = trip.Status
		if status == "" {
			status = "planned"
		}
	} else if req.IsDraft {
		var fname string
		if role != "main" {
			fname = gpxio.FormatVariantFilename(role, req.Name)
		} else {
			fname = gpxio.FormatDatedName(req.Date, req.Name) + ".gpx"
		}
		relPath = "_drafts/" + fname
		status = "draft"
	} else {
		country := strings.TrimSpace(req.Country)
		if country == "" {
			country = geo.CountryForCoord(pts[0].Lat, pts[0].Lon)
		}
		var fname string
		if role != "main" {
			fname = gpxio.FormatVariantFilename(role, req.Name)
		} else {
			fname = gpxio.FormatDatedName(req.Date, req.Name) + ".gpx"
		}
		relPath = safePathSeg(country) + "/" + fname
		status = req.Status
		if status == "" {
			status = "planned"
		}
	}

	relPath = uniqueGPXRelPath(s.cfg.GPXDir, relPath)
	abs := filepath.Join(s.cfg.GPXDir, filepath.FromSlash(relPath))
	if err := gpxio.WriteFile(abs, doc); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	tr, err := s.importer.IndexGPXFile(relPath, "planned", 1, status)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if role != "main" && tr.TrackRole != role {
		_ = s.store.UpdateTrackMeta(tr.ID, tr.Name, tr.ActivityType, role, tr.Status, importer.RoleColor(role))
		tr, _ = s.store.GetTrack(tr.ID)
	}

	// Optional secondary copy to a share folder
	var extraSavedPath string
	if extraDir := strings.TrimSpace(req.ExtraSaveDir); extraDir != "" {
		dest, err := copyGPXToShareDir(doc, extraDir, filepath.Base(abs))
		if err != nil {
			writeErr(w, http.StatusBadRequest, fmt.Sprintf("saved to archive, but extra share copy failed: %v", err))
			return
		}
		extraSavedPath = dest
	}

	s.invalidateGeoJSONCache()
	writeJSON(w, http.StatusCreated, map[string]any{
		"id":               tr.ID,
		"track":            tr,
		"file_relpath":     tr.FileRelPath,
		"extra_saved_path": extraSavedPath,
	})
}

func (s *Server) handleUpdateTrack(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid track id")
		return
	}
	tr, err := s.store.GetTrack(id)
	if err != nil {
		writeErr(w, http.StatusNotFound, "track not found")
		return
	}
	var req struct {
		Name         *string `json:"name"`
		ActivityType *string `json:"activity_type"`
		TrackRole    *string `json:"track_role"`
		Status       *string `json:"status"`
		Color        *string `json:"color"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	name := tr.Name
	if req.Name != nil && strings.TrimSpace(*req.Name) != "" {
		name = strings.TrimSpace(*req.Name)
	}
	actType := tr.ActivityType
	if req.ActivityType != nil {
		actType = gpxio.NormalizeActivityType(*req.ActivityType)
	}
	trackRole := tr.TrackRole
	if trackRole == "" {
		trackRole = "main"
	}
	if req.TrackRole != nil {
		trackRole = gpxio.NormalizeTrackRole(*req.TrackRole)
	}
	status := tr.Status
	if req.Status != nil && (*req.Status == "planned" || *req.Status == "archived" || *req.Status == "draft") {
		status = *req.Status
	}
	color := tr.Color
	if req.Color != nil && *req.Color != "" {
		color = *req.Color
	} else if req.TrackRole != nil {
		if trackRole != "main" {
			color = importer.RoleColor(trackRole)
		} else if tr.DayOrder != nil {
			color = importer.DayColor(*tr.DayOrder)
		} else {
			color = importer.DefaultActivityColor(actType, status)
		}
	}

	// Update GPX XML metadata on disk too and sync file_mtime so startup rescan doesn't re-index
	abs := filepath.Join(s.cfg.GPXDir, filepath.FromSlash(tr.FileRelPath))
	if doc, err := gpxio.ParseFile(abs); err == nil {
		doc.Name = name
		doc.ActivityType = actType
		if err := gpxio.WriteFile(abs, doc); err == nil {
			if info, err := os.Stat(abs); err == nil {
				_ = s.store.UpdateTrackMtime(id, info.ModTime().Unix())
			}
		}
	}

	if err := s.store.UpdateTrackMeta(id, name, actType, trackRole, status, color); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.invalidateGeoJSONCache()
	s.invalidateTrackCache(id)
	updated, _ := s.store.GetTrack(id)
	writeJSON(w, http.StatusOK, updated)
}

func (s *Server) handleDeleteTrack(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid track id")
		return
	}
	tr, err := s.store.GetTrack(id)
	if err != nil {
		writeErr(w, http.StatusNotFound, "track not found")
		return
	}
	abs := filepath.Join(s.cfg.GPXDir, filepath.FromSlash(tr.FileRelPath))
	_ = os.Remove(abs)
	if err := s.store.DeleteTrack(id); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	_ = s.store.DeleteEmptyTrips()
	s.invalidateGeoJSONCache()
	s.invalidateTrackCache(id)
	writeJSON(w, http.StatusOK, map[string]string{"deleted": tr.FileRelPath})
}

func (s *Server) handleDownloadTrack(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid track id")
		return
	}
	tr, err := s.store.GetTrack(id)
	if err != nil {
		writeErr(w, http.StatusNotFound, "track not found")
		return
	}
	abs := filepath.Join(s.cfg.GPXDir, filepath.FromSlash(tr.FileRelPath))
	raw, err := os.ReadFile(abs)
	if err != nil {
		writeErr(w, http.StatusNotFound, "gpx file missing")
		return
	}
	w.Header().Set("Content-Type", "application/gpx+xml")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filepath.Base(abs)))
	_, _ = w.Write(raw)
}

func (s *Server) handleReverseTrack(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid track id")
		return
	}
	tr, err := s.store.GetTrack(id)
	if err != nil {
		writeErr(w, http.StatusNotFound, "track not found")
		return
	}
	abs := filepath.Join(s.cfg.GPXDir, filepath.FromSlash(tr.FileRelPath))
	doc, err := gpxio.ParseFile(abs)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	allSegs := doc.AllSegments()
	revSegs := make([][]geo.Point, len(allSegs))
	for i := range allSegs {
		revSegs[len(allSegs)-1-i] = gpxio.ReversePoints(allSegs[i])
	}
	doc.Segments = revSegs
	doc.Points = nil
	if err := gpxio.WriteFile(abs, doc); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	updated, err := s.importer.IndexGPXFile(tr.FileRelPath, tr.Source, tr.SourcePriority, tr.Status)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.invalidateGeoJSONCache()
	s.invalidateTrackCache(id)
	writeJSON(w, http.StatusOK, updated)
}

func (s *Server) handleSimplifyTrack(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid track id")
		return
	}
	tr, err := s.store.GetTrack(id)
	if err != nil {
		writeErr(w, http.StatusNotFound, "track not found")
		return
	}
	var req struct {
		EpsilonDeg float64 `json:"epsilon_deg"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	if req.EpsilonDeg <= 0 {
		req.EpsilonDeg = 0.00008 // ~9m
	}
	abs := filepath.Join(s.cfg.GPXDir, filepath.FromSlash(tr.FileRelPath))
	doc, err := gpxio.ParseFile(abs)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	allSegs := doc.AllSegments()
	before := len(doc.Points)
	simpSegs := make([][]geo.Point, len(allSegs))
	after := 0
	for i, seg := range allSegs {
		simpSegs[i] = geo.SimplifyPoints(seg, req.EpsilonDeg)
		after += len(simpSegs[i])
	}
	doc.Segments = simpSegs
	doc.Points = nil
	if err := gpxio.WriteFile(abs, doc); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	updated, err := s.importer.IndexGPXFile(tr.FileRelPath, tr.Source, tr.SourcePriority, tr.Status)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.invalidateGeoJSONCache()
	s.invalidateTrackCache(id)
	writeJSON(w, http.StatusOK, map[string]any{
		"track":         updated,
		"points_before": before,
		"points_after":  after,
	})
}

func (s *Server) handleMergeTracks(w http.ResponseWriter, r *http.Request) {
	var req struct {
		TrackIDs     []int64 `json:"track_ids"`
		Name         string  `json:"name"`
		Date         string  `json:"date"`
		ActivityType string  `json:"activity_type"`
		IsDraft      bool    `json:"is_draft"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || len(req.TrackIDs) < 2 {
		writeErr(w, http.StatusBadRequest, "provide at least 2 track_ids")
		return
	}
	var segs [][]geo.Point
	var allWpts []gpxio.Waypoint
	country := ""
	for _, tid := range req.TrackIDs {
		tr, err := s.store.GetTrack(tid)
		if err != nil {
			writeErr(w, http.StatusNotFound, fmt.Sprintf("track %d not found", tid))
			return
		}
		if country == "" && tr.Country != "_drafts" {
			country = tr.Country
		}
		abs := filepath.Join(s.cfg.GPXDir, filepath.FromSlash(tr.FileRelPath))
		doc, err := gpxio.ParseFile(abs)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		segs = append(segs, doc.Points)
		allWpts = append(allWpts, doc.Waypoints...)
	}
	merged := gpxio.MergePoints(segs)
	if len(merged) < 2 {
		writeErr(w, http.StatusBadRequest, "merged track has too few points")
		return
	}
	if req.Name == "" {
		req.Name = "Merged Track"
	}
	if country == "" {
		country = geo.CountryForCoord(merged[0].Lat, merged[0].Lon)
	}
	doc := &gpxio.Document{
		Name:         req.Name,
		ActivityType: gpxio.NormalizeActivityType(req.ActivityType),
		Points:       merged,
		Waypoints:    allWpts,
	}
	rel := safePathSeg(country) + "/" + gpxio.FormatDatedName(req.Date, req.Name) + ".gpx"
	status := "planned"
	if req.IsDraft {
		rel = "_drafts/" + gpxio.FormatDatedName(req.Date, req.Name) + ".gpx"
		status = "draft"
	}
	rel = uniqueGPXRelPath(s.cfg.GPXDir, rel)
	if err := gpxio.WriteFile(filepath.Join(s.cfg.GPXDir, filepath.FromSlash(rel)), doc); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	tr, err := s.importer.IndexGPXFile(rel, "planned", 1, status)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.invalidateGeoJSONCache()
	writeJSON(w, http.StatusCreated, tr)
}

func (s *Server) handleSplitTrip(w http.ResponseWriter, r *http.Request) {
	var req struct {
		TrackID      *int64           `json:"track_id"`
		Points       []geo.Point      `json:"points"`
		Waypoints    []gpxio.Waypoint `json:"waypoints"`
		SplitIndices []int            `json:"split_indices"`
		TripName     string           `json:"trip_name"`
		TripDate     string           `json:"trip_date"` // YYYY-MM-DD or YYYY-MM or empty
		Country      string           `json:"country"`
		ActivityType string           `json:"activity_type"`
		Status       string           `json:"status"`
		DayNames     []string         `json:"day_names"`
		ExtraSaveDir string           `json:"extra_save_dir"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}

	pts := req.Points
	wpts := req.Waypoints
	if req.TrackID != nil && len(pts) == 0 {
		tr, err := s.store.GetTrack(*req.TrackID)
		if err != nil {
			writeErr(w, http.StatusNotFound, "source track not found")
			return
		}
		abs := filepath.Join(s.cfg.GPXDir, filepath.FromSlash(tr.FileRelPath))
		doc, err := gpxio.ParseFile(abs)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		pts = doc.Points
		if len(wpts) == 0 {
			wpts = doc.Waypoints
		}
		if req.ActivityType == "" {
			req.ActivityType = tr.ActivityType
		}
		if req.Country == "" && tr.Country != "_drafts" {
			req.Country = tr.Country
		}
		if req.TripName == "" {
			req.TripName = tr.Name
		}
	}

	if len(pts) < 2 {
		writeErr(w, http.StatusBadRequest, "need at least 2 points to split")
		return
	}
	if strings.TrimSpace(req.TripName) == "" {
		req.TripName = "Multi-Day Trip"
	}
	pts = s.tiles.SampleElevations(pts, false)
	days := gpxio.SplitPoints(pts, req.SplitIndices)
	if len(days) == 0 {
		writeErr(w, http.StatusBadRequest, "no segments produced")
		return
	}

	country := strings.TrimSpace(req.Country)
	if country == "" {
		country = geo.CountryForCoord(pts[0].Lat, pts[0].Lon)
	}
	actType := gpxio.NormalizeActivityType(req.ActivityType)
	status := req.Status
	if status == "" {
		status = "planned"
	}

	tripFolderName := gpxio.FormatDatedName(req.TripDate, req.TripName)
	tripFolderRel := safePathSeg(country) + "/" + tripFolderName
	// Avoid overwriting an existing folder with same name
	baseRel := tripFolderRel
	for i := 2; i < 1000; i++ {
		if _, err := os.Stat(filepath.Join(s.cfg.GPXDir, filepath.FromSlash(tripFolderRel))); os.IsNotExist(err) {
			break
		}
		tripFolderRel = fmt.Sprintf("%s-%d", baseRel, i)
	}

	tripID, err := s.store.UpsertTrip(&db.Trip{
		Name:          req.TripName,
		Country:       country,
		TripDate:      req.TripDate,
		FolderRelPath: tripFolderRel,
		Status:        status,
		ActivityType:  actType,
	})
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}

	// Assign each waypoint to the closest day segment
	dayWpts := make([][]gpxio.Waypoint, len(days))
	for _, wp := range wpts {
		bestDay := 0
		bestDist := math.MaxFloat64
		for di, seg := range days {
			step := 1
			if len(seg) > 100 {
				step = len(seg) / 100
			}
			for k := 0; k < len(seg); k += step {
				d := geo.HaversineM(wp.Lat, wp.Lon, seg[k].Lat, seg[k].Lon)
				if d < bestDist {
					bestDist = d
					bestDay = di
				}
			}
		}
		dayWpts[bestDay] = append(dayWpts[bestDay], wp)
	}

	createdTracks := make([]*db.Track, 0, len(days))
	for i, seg := range days {
		dayNum := i + 1
		dayName := fmt.Sprintf("Day %d", dayNum)
		if i < len(req.DayNames) && strings.TrimSpace(req.DayNames[i]) != "" {
			dayName = strings.TrimSpace(req.DayNames[i])
		}
		fname := gpxio.FormatDayFilename(dayNum, dayName)
		relPath := tripFolderRel + "/" + fname
		abs := filepath.Join(s.cfg.GPXDir, filepath.FromSlash(relPath))

		var dayTime *time.Time
		if len(req.TripDate) == 10 {
			if baseT, err := time.Parse("2006-01-02", req.TripDate); err == nil {
				t := baseT.AddDate(0, 0, i)
				dayTime = &t
			}
		}

		doc := &gpxio.Document{
			Name:         dayName,
			ActivityType: actType,
			Time:         dayTime,
			Points:       seg,
			Waypoints:    dayWpts[i],
		}
		if err := gpxio.WriteFile(abs, doc); err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		tr, err := s.importer.IndexGPXFile(relPath, "planned", 1, status)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		createdTracks = append(createdTracks, tr)
	}

	var extraSavedPaths []string
	if extraDir := strings.TrimSpace(req.ExtraSaveDir); extraDir != "" {
		targetSub := filepath.Join(extraDir, filepath.Base(tripFolderRel))
		for _, tr := range createdTracks {
			srcAbs := filepath.Join(s.cfg.GPXDir, filepath.FromSlash(tr.FileRelPath))
			if doc, err := gpxio.ParseFile(srcAbs); err == nil {
				if dest, err := copyGPXToShareDir(doc, targetSub, filepath.Base(srcAbs)); err == nil {
					extraSavedPaths = append(extraSavedPaths, dest)
				}
			}
		}
	}

	s.invalidateGeoJSONCache()
	trip, _ := s.store.GetTrip(tripID)
	writeJSON(w, http.StatusCreated, map[string]any{
		"trip":              trip,
		"tracks":            createdTracks,
		"extra_saved_paths": extraSavedPaths,
	})
}

func (s *Server) handleCopyTrack(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid track id")
		return
	}
	tr, err := s.store.GetTrack(id)
	if err != nil {
		writeErr(w, http.StatusNotFound, "track not found")
		return
	}
	var req struct {
		DestDir string `json:"dest_dir"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	destDir := strings.TrimSpace(req.DestDir)
	if destDir == "" {
		destDir = s.cfg.ShareDir
	}
	abs := filepath.Join(s.cfg.GPXDir, filepath.FromSlash(tr.FileRelPath))
	doc, err := gpxio.ParseFile(abs)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	dest, err := copyGPXToShareDir(doc, destDir, filepath.Base(abs))
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"saved_path": dest})
}

func (s *Server) handleCopyTrip(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid trip id")
		return
	}
	trip, err := s.store.GetTrip(id)
	if err != nil {
		writeErr(w, http.StatusNotFound, "trip not found")
		return
	}
	var req struct {
		DestDir string `json:"dest_dir"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	destDir := strings.TrimSpace(req.DestDir)
	if destDir == "" {
		destDir = s.cfg.ShareDir
	}
	tracks, err := s.store.ListTracks(db.TrackFilter{TripID: &id})
	if err != nil || len(tracks) == 0 {
		writeErr(w, http.StatusNotFound, "trip has no tracks")
		return
	}
	targetSub := filepath.Join(destDir, filepath.Base(trip.FolderRelPath))
	var saved []string
	for _, tr := range tracks {
		abs := filepath.Join(s.cfg.GPXDir, filepath.FromSlash(tr.FileRelPath))
		doc, err := gpxio.ParseFile(abs)
		if err != nil {
			continue
		}
		dest, err := copyGPXToShareDir(doc, targetSub, filepath.Base(abs))
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		saved = append(saved, dest)
	}
	writeJSON(w, http.StatusOK, map[string]any{"saved_dir": targetSub, "files": saved})
}

func copyGPXToShareDir(doc *gpxio.Document, destDir, filename string) (string, error) {
	if strings.HasPrefix(destDir, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			destDir = filepath.Join(home, destDir[2:])
		}
	}
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return "", fmt.Errorf("cannot create share directory %q: %w", destDir, err)
	}
	safeName := safePathSeg(strings.TrimSuffix(filepath.Base(filename), filepath.Ext(filename))) + ".gpx"
	target := filepath.Join(destDir, safeName)
	if _, err := os.Stat(target); err == nil {
		stem := strings.TrimSuffix(safeName, ".gpx")
		for i := 2; i < 1000; i++ {
			cand := filepath.Join(destDir, fmt.Sprintf("%s-%d.gpx", stem, i))
			if _, err := os.Stat(cand); os.IsNotExist(err) {
				target = cand
				break
			}
		}
	}
	if err := gpxio.WriteFile(target, doc); err != nil {
		return "", err
	}
	return target, nil
}

func (s *Server) handleListTrips(w http.ResponseWriter, r *http.Request) {
	trips, err := s.store.ListTrips()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if trips == nil {
		trips = []db.Trip{}
	}
	writeJSON(w, http.StatusOK, trips)
}

func (s *Server) handleGetTrip(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid trip id")
		return
	}
	trip, err := s.store.GetTrip(id)
	if err != nil {
		writeErr(w, http.StatusNotFound, "trip not found")
		return
	}
	tracks, _ := s.store.ListTracks(db.TrackFilter{TripID: &id})
	if tracks == nil {
		tracks = []db.Track{}
	}
	wpts, _ := s.store.ListWaypoints(nil, &id, nil, false, 0, 0, 0, 0)
	if wpts == nil {
		wpts = []db.Waypoint{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"trip":      trip,
		"tracks":    tracks,
		"waypoints": wpts,
	})
}

func (s *Server) handleDeleteTrip(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid trip id")
		return
	}
	trip, err := s.store.GetTrip(id)
	if err != nil {
		writeErr(w, http.StatusNotFound, "trip not found")
		return
	}
	tracks, _ := s.store.ListTracks(db.TrackFilter{TripID: &id})
	for _, tr := range tracks {
		_ = os.Remove(filepath.Join(s.cfg.GPXDir, filepath.FromSlash(tr.FileRelPath)))
		_ = s.store.DeleteTrack(tr.ID)
		s.invalidateTrackCache(tr.ID)
	}
	_ = os.Remove(filepath.Join(s.cfg.GPXDir, filepath.FromSlash(trip.FolderRelPath)))
	_ = s.store.DeleteTrip(id)
	s.invalidateGeoJSONCache()
	writeJSON(w, http.StatusOK, map[string]string{"deleted": trip.FolderRelPath})
}

func (s *Server) handleDownloadTrip(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid trip id")
		return
	}
	trip, err := s.store.GetTrip(id)
	if err != nil {
		writeErr(w, http.StatusNotFound, "trip not found")
		return
	}
	tracks, err := s.store.ListTracks(db.TrackFilter{TripID: &id})
	if err != nil || len(tracks) == 0 {
		writeErr(w, http.StatusNotFound, "trip has no tracks")
		return
	}

	mode := r.URL.Query().Get("mode")
	if mode == "combined" {
		var segs [][]geo.Point
		var allWpts []gpxio.Waypoint
		for _, tr := range tracks {
			abs := filepath.Join(s.cfg.GPXDir, filepath.FromSlash(tr.FileRelPath))
			if doc, err := gpxio.ParseFile(abs); err == nil {
				segs = append(segs, doc.Points)
				allWpts = append(allWpts, doc.Waypoints...)
			}
		}
		raw, err := gpxio.Marshal(&gpxio.Document{
			Name:         trip.Name,
			ActivityType: trip.ActivityType,
			Points:       gpxio.MergePoints(segs),
			Waypoints:    allWpts,
		})
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		w.Header().Set("Content-Type", "application/gpx+xml")
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s.gpx"`, gpxio.SanitizeFilename(trip.Name)))
		_, _ = w.Write(raw)
		return
	}

	// Default: ZIP of daily GPX files
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, tr := range tracks {
		abs := filepath.Join(s.cfg.GPXDir, filepath.FromSlash(tr.FileRelPath))
		raw, err := os.ReadFile(abs)
		if err != nil {
			continue
		}
		fw, err := zw.Create(filepath.Base(abs))
		if err == nil {
			_, _ = fw.Write(raw)
		}
	}
	_ = zw.Close()
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s.zip"`, gpxio.SanitizeFilename(trip.Name)))
	_, _ = w.Write(buf.Bytes())
}

// --- Waypoints & POIs ---

func (s *Server) handleListWaypoints(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	var cats []string
	if c := strings.TrimSpace(q.Get("categories")); c != "" {
		for _, p := range strings.Split(c, ",") {
			if p = strings.TrimSpace(p); p != "" {
				cats = append(cats, p)
			}
		}
	}
	var tripID, trackID *int64
	if v, err := strconv.ParseInt(q.Get("trip_id"), 10, 64); err == nil && v > 0 {
		tripID = &v
	}
	if v, err := strconv.ParseInt(q.Get("track_id"), 10, 64); err == nil && v > 0 {
		trackID = &v
	}
	hasBBox := false
	minLon, minLat, maxLon, maxLat := 0.0, 0.0, 0.0, 0.0
	if b := q.Get("bbox"); b != "" {
		if a, b1, c, d, ok := parseBBox(b); ok {
			hasBBox = true
			minLon, minLat, maxLon, maxLat = a, b1, c, d
		}
	}
	wpts, err := s.store.ListWaypoints(cats, tripID, trackID, hasBBox, minLon, maxLon, minLat, maxLat)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if wpts == nil {
		wpts = []db.Waypoint{}
	}
	writeJSON(w, http.StatusOK, wpts)
}

func (s *Server) handleCreateWaypoint(w http.ResponseWriter, r *http.Request) {
	var req struct {
		TrackID  *int64  `json:"track_id"`
		TripID   *int64  `json:"trip_id"`
		Name     string  `json:"name"`
		Desc     string  `json:"desc"`
		Category string  `json:"category"`
		Icon     string  `json:"icon"`
		Lat      float64 `json:"lat"`
		Lon      float64 `json:"lon"`
		Ele      float64 `json:"ele"`
		HasEle   bool    `json:"has_ele"`
		Source   string  `json:"source"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	if strings.TrimSpace(req.Name) == "" {
		req.Name = "Waypoint"
	}
	icon := gpxio.NormalizeIcon(req.Icon, req.Category)
	cat := gpxio.CategoryForIcon(icon)
	if req.Source == "" {
		req.Source = "user"
	}

	// Auto-sample elevation if missing
	if !req.HasEle {
		sampled := s.tiles.SampleElevations([]geo.Point{{Lat: req.Lat, Lon: req.Lon}}, false)
		if len(sampled) == 1 && sampled[0].HasEle {
			req.Ele = sampled[0].Ele
			req.HasEle = true
		}
	}

	// If trip_id is provided without track_id, attach to nearest day track in that trip so <wpt> lives in GPX on disk
	targetTrackID := req.TrackID
	targetTripID := req.TripID
	if targetTrackID == nil && targetTripID != nil {
		if tracks, err := s.store.ListTracksWithGeom(db.TrackFilter{TripID: targetTripID}); err == nil && len(tracks) > 0 {
			bestID := tracks[0].ID
			bestDist := math.MaxFloat64
			for _, tr := range tracks {
				for _, seg := range geo.DecodeCoordsSegments(tr.GeomBlob) {
					for _, c := range seg {
						d := geo.HaversineM(req.Lat, req.Lon, c[1], c[0])
						if d < bestDist {
							bestDist = d
							bestID = tr.ID
						}
					}
				}
			}
			targetTrackID = &bestID
		}
	} else if targetTrackID != nil && targetTripID == nil {
		if tr, err := s.store.GetTrack(*targetTrackID); err == nil {
			targetTripID = tr.TripID
		}
	}

	wp := &db.Waypoint{
		TrackID:  targetTrackID,
		TripID:   targetTripID,
		Name:     strings.TrimSpace(req.Name),
		Desc:     strings.TrimSpace(req.Desc),
		Category: cat,
		Icon:     icon,
		Lat:      req.Lat,
		Lon:      req.Lon,
		Ele:      req.Ele,
		HasEle:   req.HasEle,
		Source:   req.Source,
	}
	if _, err := s.store.InsertWaypoint(wp); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}

	// Persist waypoint inside the track's .gpx file on disk
	if targetTrackID != nil {
		_ = s.syncTrackWaypointsToGPX(*targetTrackID)
	}

	writeJSON(w, http.StatusCreated, wp)
}

func (s *Server) handleUpdateWaypoint(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid waypoint id")
		return
	}
	existing, err := s.store.GetWaypoint(id)
	if err != nil {
		writeErr(w, http.StatusNotFound, "waypoint not found")
		return
	}
	var req struct {
		Name     *string  `json:"name"`
		Desc     *string  `json:"desc"`
		Category *string  `json:"category"`
		Icon     *string  `json:"icon"`
		Lat      *float64 `json:"lat"`
		Lon      *float64 `json:"lon"`
		Ele      *float64 `json:"ele"`
		HasEle   *bool    `json:"has_ele"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	name := existing.Name
	if req.Name != nil {
		name = strings.TrimSpace(*req.Name)
	}
	desc := existing.Desc
	if req.Desc != nil {
		desc = strings.TrimSpace(*req.Desc)
	}
	cat := existing.Category
	icon := gpxio.NormalizeIcon(existing.Icon, existing.Category)
	if req.Icon != nil && strings.TrimSpace(*req.Icon) != "" {
		icon = gpxio.NormalizeIcon(*req.Icon, cat)
		cat = gpxio.CategoryForIcon(icon)
	} else if req.Category != nil {
		cat = gpxio.NormalizeCategory(*req.Category, "")
		icon = gpxio.DefaultIconForCategory(cat)
	}

	lat, lon := existing.Lat, existing.Lon
	ele, hasEle := existing.Ele, existing.HasEle
	coordsChanged := false
	if req.Lat != nil && req.Lon != nil && (*req.Lat >= -90 && *req.Lat <= 90) && (*req.Lon >= -180 && *req.Lon <= 180) {
		if math.Abs(*req.Lat-lat) > 1e-7 || math.Abs(*req.Lon-lon) > 1e-7 {
			lat, lon = *req.Lat, *req.Lon
			coordsChanged = true
		}
	}
	if req.HasEle != nil {
		hasEle = *req.HasEle
		if req.Ele != nil {
			ele = *req.Ele
		}
	} else if coordsChanged {
		sampled := s.tiles.SampleElevations([]geo.Point{{Lat: lat, Lon: lon}}, false)
		if len(sampled) == 1 && sampled[0].HasEle {
			ele = sampled[0].Ele
			hasEle = true
		}
	}

	updated, err := s.store.UpdateWaypoint(id, name, desc, cat, icon, lat, lon, ele, hasEle)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if updated.TrackID != nil {
		_ = s.syncTrackWaypointsToGPX(*updated.TrackID)
	}
	writeJSON(w, http.StatusOK, updated)
}

func (s *Server) handleDeleteWaypoint(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid waypoint id")
		return
	}
	deleted, err := s.store.DeleteWaypoint(id)
	if err != nil {
		writeErr(w, http.StatusNotFound, "waypoint not found")
		return
	}
	if deleted.TrackID != nil {
		_ = s.syncTrackWaypointsToGPX(*deleted.TrackID)
	}
	writeJSON(w, http.StatusOK, map[string]int64{"deleted": id})
}

func (s *Server) syncTrackWaypointsToGPX(trackID int64) error {
	tr, err := s.store.GetTrack(trackID)
	if err != nil {
		return err
	}
	abs := filepath.Join(s.cfg.GPXDir, filepath.FromSlash(tr.FileRelPath))
	doc, err := gpxio.ParseFile(abs)
	if err != nil {
		return err
	}
	dbWpts, err := s.store.ListWaypoints(nil, nil, &trackID, false, 0, 0, 0, 0)
	if err != nil {
		return err
	}
	doc.Waypoints = make([]gpxio.Waypoint, 0, len(dbWpts))
	for _, w := range dbWpts {
		icon := gpxio.NormalizeIcon(w.Icon, w.Category)
		doc.Waypoints = append(doc.Waypoints, gpxio.Waypoint{
			Lat:      w.Lat,
			Lon:      w.Lon,
			Ele:      w.Ele,
			HasEle:   w.HasEle,
			Name:     w.Name,
			Desc:     w.Desc,
			Category: gpxio.CategoryForIcon(icon),
			Icon:     icon,
		})
	}
	if err := gpxio.WriteFile(abs, doc); err != nil {
		return err
	}
	if info, err := os.Stat(abs); err == nil {
		_ = s.store.UpdateTrackMtime(trackID, info.ModTime().Unix())
	}
	s.invalidateTrackCache(trackID)
	return nil
}

func (s *Server) handleQueryPOIs(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	var cats []string
	if raw := strings.TrimSpace(q.Get("categories")); raw != "" {
		for _, c := range strings.Split(raw, ",") {
			if c = strings.TrimSpace(c); c != "" {
				cats = append(cats, c)
			}
		}
	}
	minLon, minLat, maxLon, maxLat, ok := parseBBox(q.Get("bbox"))
	if !ok {
		writeErr(w, http.StatusBadRequest, "bbox=minLon,minLat,maxLon,maxLat is required")
		return
	}
	includeOSM := q.Get("include_osm") != "0"
	includeArchive := q.Get("include_archive") != "0"

	items, notice, err := s.pois.Query(cats, minLon, maxLon, minLat, maxLat, includeOSM, includeArchive)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if items == nil {
		items = []pois.POI{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"pois":   items,
		"notice": notice,
	})
}

func (s *Server) handleNearbyPOIs(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	lat, err1 := strconv.ParseFloat(strings.TrimSpace(q.Get("lat")), 64)
	lon, err2 := strconv.ParseFloat(strings.TrimSpace(q.Get("lon")), 64)
	if err1 != nil || err2 != nil || math.IsNaN(lat) || math.IsNaN(lon) || lat < -90 || lat > 90 || lon < -180 || lon > 180 {
		writeErr(w, http.StatusBadRequest, "valid lat and lon query params are required")
		return
	}
	radius := 500.0
	if raw := strings.TrimSpace(q.Get("radius")); raw != "" {
		if v, err := strconv.ParseFloat(raw, 64); err == nil && v > 0 {
			radius = v
		}
	}
	limit := 3
	if raw := strings.TrimSpace(q.Get("limit")); raw != "" {
		if v, err := strconv.Atoi(raw); err == nil && v > 0 {
			limit = v
		}
	}
	var excludeWptID int64
	if raw := strings.TrimSpace(q.Get("exclude_wpt_id")); raw != "" {
		if v, err := strconv.ParseInt(raw, 10, 64); err == nil && v > 0 {
			excludeWptID = v
		}
	}
	autoExpand := q.Get("auto_expand") != "0"

	items, effectiveRadius, notice, err := s.pois.QueryNearby(lat, lon, radius, limit, excludeWptID, autoExpand)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if items == nil {
		items = []pois.POI{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"pois":     items,
		"radius_m": effectiveRadius,
		"notice":   notice,
	})
}

// --- Routing & Elevation ---

func (s *Server) handleRouteSegment(w http.ResponseWriter, r *http.Request) {
	var req routing.SegmentRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	res, err := s.routing.RouteSegment(req)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleElevationFill(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Points []geo.Point `json:"points"`
		Force  bool        `json:"force"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	pts := s.tiles.SampleElevations(req.Points, req.Force)
	writeJSON(w, http.StatusOK, map[string]any{
		"points": enrichDetailPoints(pts),
		"stats":  geo.ComputeStats(pts),
	})
}

// --- Importers ---

func (s *Server) handleImportUpload(w http.ResponseWriter, r *http.Request) {
	// Allow large Strava ZIP / GPX / FIT / TCX uploads (up to 512 MB)
	r.Body = http.MaxBytesReader(w, r.Body, 512<<20)
	if err := r.ParseMultipartForm(64 << 20); err != nil {
		writeErr(w, http.StatusBadRequest, fmt.Sprintf("multipart parse failed: %v", err))
		return
	}
	files := r.MultipartForm.File["files"]
	if len(files) == 0 {
		files = r.MultipartForm.File["file"]
	}
	if len(files) == 0 {
		writeErr(w, http.StatusBadRequest, "no files uploaded")
		return
	}

	merged := &importer.Report{Countries: make(map[string]int)}
	for _, fh := range files {
		f, err := fh.Open()
		if err != nil {
			merged.Warnings = append(merged.Warnings, fmt.Sprintf("%s: %v", fh.Filename, err))
			continue
		}
		raw, err := io.ReadAll(f)
		f.Close()
		if err != nil {
			merged.Warnings = append(merged.Warnings, fmt.Sprintf("%s: %v", fh.Filename, err))
			continue
		}
		rep, err := s.importer.ImportUpload(fh.Filename, raw)
		if err != nil {
			merged.Warnings = append(merged.Warnings, fmt.Sprintf("%s: %v", fh.Filename, err))
			continue
		}
		mergeReports(merged, rep)
	}
	s.invalidateGeoJSONCache()
	writeJSON(w, http.StatusOK, merged)
}

func (s *Server) handleImportFolder(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Path string `json:"path"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	target := strings.TrimSpace(req.Path)
	if target == "" {
		target = s.cfg.ImportDir
	}
	rep, err := s.importer.ImportFolder(target)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.invalidateGeoJSONCache()
	writeJSON(w, http.StatusOK, rep)
}

func (s *Server) handleRescanArchive(w http.ResponseWriter, r *http.Request) {
	rep, err := s.importer.RescanArchive()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.invalidateGeoJSONCache()
	s.invalidateTrackCache(0)
	writeJSON(w, http.StatusOK, rep)
}

// --- Tiles & Geocoding ---

type geocodeResult struct {
	Name    string    `json:"name"`
	Label   string    `json:"label"`
	Type    string    `json:"type"`
	Country string    `json:"country"`
	Lat     float64   `json:"lat"`
	Lon     float64   `json:"lon"`
	Extent  []float64 `json:"extent,omitempty"` // [minLon, maxLat, maxLon, minLat] from Photon
}

func (s *Server) handleGeocode(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if len(q) < 2 {
		writeJSON(w, http.StatusOK, []geocodeResult{})
		return
	}

	params := url.Values{}
	params.Set("q", q)
	params.Set("limit", "7")
	if lat := r.URL.Query().Get("lat"); lat != "" {
		if lon := r.URL.Query().Get("lon"); lon != "" {
			params.Set("lat", lat)
			params.Set("lon", lon)
		}
	}

	photonBase := s.cfg.PhotonURL
	if photonBase == "" {
		photonBase = "https://photon.komoot.io/api"
	}
	req, err := http.NewRequest("GET", photonBase+"?"+params.Encode(), nil)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	req.Header.Set("User-Agent", s.cfg.UserAgent)

	resp, err := s.httpClient.Do(req)
	if err == nil && resp.StatusCode == http.StatusOK {
		defer resp.Body.Close()
		var ph struct {
			Features []struct {
				Geometry struct {
					Coordinates [2]float64 `json:"coordinates"`
				} `json:"geometry"`
				Properties struct {
					Name       string    `json:"name"`
					City       string    `json:"city"`
					State      string    `json:"state"`
					Country    string    `json:"country"`
					OSMValue   string    `json:"osm_value"`
					Type       string    `json:"type"`
					Extent     []float64 `json:"extent"`
				} `json:"properties"`
			} `json:"features"`
		}
		if json.NewDecoder(resp.Body).Decode(&ph) == nil {
			out := make([]geocodeResult, 0, len(ph.Features))
			for _, f := range ph.Features {
				name := f.Properties.Name
				if name == "" {
					name = f.Properties.City
				}
				if name == "" {
					continue
				}
				var parts []string
				if f.Properties.City != "" && f.Properties.City != name {
					parts = append(parts, f.Properties.City)
				}
				if f.Properties.State != "" && f.Properties.State != name {
					parts = append(parts, f.Properties.State)
				}
				if f.Properties.Country != "" {
					parts = append(parts, f.Properties.Country)
				}
				typ := f.Properties.OSMValue
				if typ == "" {
					typ = f.Properties.Type
				}
				out = append(out, geocodeResult{
					Name:    name,
					Label:   strings.Join(parts, ", "),
					Type:    typ,
					Country: f.Properties.Country,
					Lon:     f.Geometry.Coordinates[0],
					Lat:     f.Geometry.Coordinates[1],
					Extent:  f.Properties.Extent,
				})
			}
			writeJSON(w, http.StatusOK, out)
			return
		}
	}
	if resp != nil {
		resp.Body.Close()
	}

	// Fallback to Nominatim if Photon is unavailable
	nomParams := url.Values{}
	nomParams.Set("q", q)
	nomParams.Set("format", "jsonv2")
	nomParams.Set("limit", "6")
	nomReq, _ := http.NewRequest("GET", "https://nominatim.openstreetmap.org/search?"+nomParams.Encode(), nil)
	nomReq.Header.Set("User-Agent", s.cfg.UserAgent)
	nomResp, err := s.httpClient.Do(nomReq)
	if err != nil {
		writeErr(w, http.StatusBadGateway, "geocoder unavailable")
		return
	}
	defer nomResp.Body.Close()
	var noms []struct {
		Name        string `json:"name"`
		DisplayName string `json:"display_name"`
		Type        string `json:"type"`
		Lat         string `json:"lat"`
		Lon         string `json:"lon"`
	}
	if err := json.NewDecoder(nomResp.Body).Decode(&noms); err != nil {
		writeErr(w, http.StatusBadGateway, "invalid geocoder response")
		return
	}
	out := make([]geocodeResult, 0, len(noms))
	for _, n := range noms {
		lat, err1 := strconv.ParseFloat(n.Lat, 64)
		lon, err2 := strconv.ParseFloat(n.Lon, 64)
		if err1 != nil || err2 != nil {
			continue
		}
		name := n.Name
		if name == "" {
			name = strings.Split(n.DisplayName, ",")[0]
		}
		out = append(out, geocodeResult{
			Name:  name,
			Label: n.DisplayName,
			Type:  n.Type,
			Lat:   lat,
			Lon:   lon,
		})
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleRegionalMapTile(w http.ResponseWriter, r *http.Request) {
	provider := r.PathValue("provider")
	z, x, y, ok := parseTileCoords(r)
	if !ok {
		http.NotFound(w, r)
		return
	}
	raw, ct, err := s.tiles.GetRegionalMapTile(provider, z, x, y)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	w.Header().Set("Content-Type", ct)
	w.Header().Set("Cache-Control", "public, max-age=604800")
	_, _ = w.Write(raw)
}

func (s *Server) handleDEMTile(w http.ResponseWriter, r *http.Request) {
	z, x, y, ok := parseTileCoords(r)
	if !ok {
		http.NotFound(w, r)
		return
	}
	raw, err := s.tiles.GetDEMTileBytes(z, x, y)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "public, max-age=604800")
	_, _ = w.Write(raw)
}

func parseTileCoords(r *http.Request) (z, x, y int, ok bool) {
	zStr := r.PathValue("z")
	xStr := r.PathValue("x")
	yStr := strings.TrimSuffix(r.PathValue("y"), ".png")
	var err1, err2, err3 error
	z, err1 = strconv.Atoi(zStr)
	x, err2 = strconv.Atoi(xStr)
	y, err3 = strconv.Atoi(yStr)
	return z, x, y, err1 == nil && err2 == nil && err3 == nil
}

func mergeReports(dst, src *importer.Report) {
	dst.ImportedTracks += src.ImportedTracks
	dst.ReplacedTracks += src.ReplacedTracks
	dst.Duplicates += src.Duplicates
	for k, v := range src.Countries {
		dst.Countries[k] += v
	}
	dst.Warnings = append(dst.Warnings, src.Warnings...)
}

func safePathSeg(s string) string {
	s = strings.TrimSpace(s)
	replacer := strings.NewReplacer("/", "-", "\\", "-", ":", "-", "*", "", "?", "", "\"", "", "<", "", ">", "", "|", "")
	s = replacer.Replace(s)
	if s == "" || s == "." || s == ".." {
		return "Unknown"
	}
	return s
}

func uniqueGPXRelPath(gpxDir, rel string) string {
	abs := filepath.Join(gpxDir, filepath.FromSlash(rel))
	if _, err := os.Stat(abs); os.IsNotExist(err) {
		return rel
	}
	ext := filepath.Ext(rel)
	base := strings.TrimSuffix(rel, ext)
	for i := 2; i < 10000; i++ {
		cand := fmt.Sprintf("%s-%d%s", base, i, ext)
		if _, err := os.Stat(filepath.Join(gpxDir, filepath.FromSlash(cand))); os.IsNotExist(err) {
			return cand
		}
	}
	return rel
}

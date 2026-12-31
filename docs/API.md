# gpx-atlas REST API

The Svelte frontend communicates with the Go backend strictly over HTTP under `/api/*`. The backend can be consumed directly by scripts, CLI tools, or external clients without the bundled web UI.

## Conventions

- **Base URL:** `http://<host>:8080` (or your reverse-proxy origin, e.g. `https://maps.letsgosomewhe.re`).
- **Content-Type:** JSON requests and responses use `application/json; charset=utf-8` unless noted otherwise (`multipart/form-data`, `application/gpx+xml`, `application/zip`, `image/png`).
- **Errors:** Non-2xx JSON endpoints return `{"error": "<message>"}` with standard HTTP status codes (`400`, `404`, `500`, `502`).
- **Compression & CORS:** Responses (except `/api/tiles/*`, `.png`, `.zip`) are gzip-compressed when `Accept-Encoding: gzip` is sent. CORS allows `GET, POST, PATCH, PUT, DELETE, OPTIONS`.
- **Caching:**
  - `GET /api/tracks/geojson` sets `ETag` and supports `If-None-Match` (`304 Not Modified`).
  - `GET /api/tiles/*` sets `Cache-Control: public, max-age=604800` and caches tiles on disk under `CACHE_DIR` with size-based pruning (`CACHE_MAX_MB`, default `500` MB; no time-based expiry).

---

## Core Data Models

### Track
```json
{
  "id": 236,
  "trip_id": 6,
  "day_order": 1,
  "country": "Finland",
  "file_relpath": "Finland/Vuotso-Saariselka/day-01-main-route.gpx",
  "name": "Main Route",
  "activity_type": "hiking",
  "track_role": "main",
  "source": "gpx",
  "source_priority": 1,
  "status": "planned",
  "start_time": "",
  "year": 0,
  "distance_m": 87505.6,
  "ascent_m": 1162.7,
  "descent_m": 1109.5,
  "min_ele_m": 211.0,
  "max_ele_m": 462.5,
  "has_ele": true,
  "start_lat": 68.105,
  "start_lon": 27.131,
  "min_lat": 68.09,
  "max_lat": 68.42,
  "min_lon": 27.12,
  "max_lon": 27.85,
  "color": "#2563eb",
  "file_mtime": 1798461706,
  "created_at": "2026-12-28T12:41:46Z"
}
```
- `activity_type`: `hiking` | `backcountry_skiing` | `cycling` | `gravel` | `mtb` | `running` | `skiing` | `other`
- `track_role`: `main` (`#2563eb`) | `shortcut` (`#22c55e`) | `alternative` (`#f97316`) | `bailout` (`#ef4444`)
- `status`: `archived` | `planned` | `draft`

### DetailPoint
```json
{
  "lat": 68.105,
  "lon": 27.131,
  "ele": 284.2,
  "has_ele": true,
  "cum_dist_m": 1245.3,
  "grade_pct": 6.4,
  "seg_idx": 0
}
```

### Trip (Project)
```json
{
  "id": 6,
  "name": "Vuotso Saariselka",
  "country": "Finland",
  "trip_date": "",
  "folder_relpath": "Finland/Vuotso-Saariselka",
  "status": "planned",
  "activity_type": "hiking",
  "created_at": "2026-12-28T12:41:46Z",
  "track_count": 4,
  "total_distance_m": 87505.6,
  "total_ascent_m": 1162.7,
  "total_descent_m": 1109.5
}
```
Totals (`total_distance_m`, `total_ascent_m`, `total_descent_m`) aggregate `track_role = "main"` tracks only.

### Waypoint
```json
{
  "id": 108,
  "track_id": 236,
  "trip_id": 6,
  "name": "Sompiolaavu",
  "desc": "",
  "category": "hut",
  "icon": "shelter",
  "lat": 68.109,
  "lon": 27.381,
  "ele": 304.2,
  "has_ele": true,
  "source": "gpx",
  "created_at": "2026-12-28T12:41:46Z"
}
```
- `category`: `camp` | `water` | `hut` | `food` | `peak` | `parking` | `bike` | `hazard` | `note`
- `icon`: `camp` | `campfire` | `water` | `spring` | `waterfall` | `swimming` | `hut` | `shelter` | `lodging` | `food` | `cafe` | `shop` | `peak` | `pass` | `viewpoint` | `parking` | `train` | `bus` | `trailhead` | `bike` | `bridge` | `landmark` | `hazard` | `flag`

---

## System

### `GET /api/health`
Returns service status, archive counts, and configured paths.
```json
{
  "status": "ok",
  "tracks": 42,
  "trips": 6,
  "gpx_dir": "/data/gpx",
  "import_dir": "/data/import",
  "share_dir": "/data/shared",
  "cache_max_mb": 500,
  "has_finland_topo": true
}
```

### `GET /api/facets`
Returns distinct filter values present in the archive.
```json
{
  "countries": ["Austria", "Finland"],
  "activities": ["gravel", "hiking"],
  "years": [2026, 2025],
  "sources": ["gpx", "planned", "strava"]
}
```

---

## Tracks

Common filter query parameters accepted by `GET /api/tracks` and `GET /api/tracks/geojson`:
- `country` — exact country name (or `_drafts`)
- `activity_type` — activity filter
- `year` — 4-digit year integer
- `source` — track source (`gpx`, `planned`, `strava`, `fit`, `tcx`)
- `status` — `archived` | `planned` | `draft`
- `trip_id` — project/trip ID
- `q` — substring search on track name, country, or relative path
- `bbox` — `minLon,minLat,maxLon,maxLat` (uses SQLite R-Tree)

### `GET /api/tracks`
Returns `Track[]` matching the optional filters.

### `GET /api/tracks/geojson`
Returns a GeoJSON `FeatureCollection` of simplified track geometries (5-decimal compact coordinates) with `ETag` caching. Each feature `id` is the track ID, and `properties` include `id`, `trip_id`, `day_order`, `name`, `country`, `activity_type`, `track_role`, `source`, `status`, `year`, `start_time`, `distance_m`, `ascent_m`, `descent_m`, `color`.

### `GET /api/tracks/{id}`
Returns full track metadata, point-by-point geometry with cumulative distance and smoothed `grade_pct` (memoized in an in-memory LRU keyed by `file_mtime`), and attached waypoints. If a track has missing elevation values, the server samples DEM tiles once per `file_mtime`.
```json
{
  "track": { "...": "..." },
  "points": [ { "lat": 0, "lon": 0, "ele": 0, "has_ele": true, "cum_dist_m": 0, "grade_pct": 0, "seg_idx": 0 } ],
  "waypoints": [ { "...": "..." } ]
}
```

### `POST /api/tracks`
Creates a new GPX file on disk and indexes it in SQLite (`201 Created`).
- Request body:
  ```json
  {
    "name": "Valley Shortcut",
    "activity_type": "hiking",
    "track_role": "shortcut",
    "trip_id": 6,
    "country": "Finland",
    "date": "2026-07-14",
    "is_draft": false,
    "status": "planned",
    "extra_save_dir": "",
    "points": [{ "lat": 68.23, "lon": 27.48, "ele": 356.8, "has_ele": true }],
    "waypoints": []
  }
  ```
- Response (`201`): `{ "id": 237, "track": { ... }, "file_relpath": "...", "extra_saved_path": "..." }`

### `PATCH /api/tracks/{id}`
Updates track metadata in both SQLite and the `.gpx` file on disk (keeping `file_mtime` in sync).
- Request body (all fields optional):
  ```json
  { "name": "New Name", "activity_type": "gravel", "track_role": "alternative", "status": "planned", "color": "#f97316" }
  ```
- Response (`200`): updated `Track`.

### `DELETE /api/tracks/{id}`
Deletes the `.gpx` file from disk, removes the SQLite row and cascades waypoints, and cleans up empty parent trips.
- Response (`200`): `{ "deleted": "<file_relpath>" }`

### `GET /api/tracks/{id}/download`
Downloads the raw `.gpx` file (`application/gpx+xml`, `Content-Disposition: attachment`).

### `POST /api/tracks/{id}/copy`
Copies the `.gpx` file to another server directory (defaults to `SHARE_DIR`).
- Request body: `{ "dest_dir": "/data/shared" }`
- Response (`200`): `{ "saved_path": "<abs_path>" }`

### `POST /api/tracks/{id}/reverse`
Reverses track point order on disk and re-indexes (`200`, updated `Track`).

### `POST /api/tracks/{id}/simplify`
Simplifies track geometry using Douglas-Peucker and re-indexes.
- Request body (optional): `{ "epsilon_deg": 0.00008 }` (~9 m default)
- Response (`200`): `{ "track": { ... }, "points_before": 2201, "points_after": 612 }`

### `POST /api/tracks/merge`
Merges 2+ existing tracks into a single new GPX file (`201`, created `Track`).
- Request body: `{ "track_ids": [1, 2], "name": "Combined", "date": "", "activity_type": "hiking", "is_draft": false }`

### `POST /api/tracks/split-trip`
Splits either an existing `track_id` or raw `points` at `split_indices` into a multi-day Project folder (`day-01-...gpx`, `day-02-...gpx`, etc.) (`201`).
- Request body:
  ```json
  {
    "track_id": 236,
    "points": [],
    "waypoints": [],
    "split_indices": [450, 920],
    "trip_name": "Karwendel Loop",
    "trip_date": "2026-07-14",
    "country": "Austria",
    "activity_type": "hiking",
    "status": "planned",
    "day_names": ["Day 1", "Day 2", "Day 3"],
    "extra_save_dir": ""
  }
  ```
- Response (`201`): `{ "trip": { ... }, "tracks": [ ... ], "extra_saved_paths": [ ... ] }`

---

## Projects (Trips)

### `GET /api/trips`
Returns `Trip[]` ordered by date/name with aggregated main-track totals.

### `GET /api/trips/{id}`
Returns the project metadata, all its member tracks (main + shortcuts + alternatives + bailouts), and all waypoints attached to the project or its tracks.
```json
{
  "trip": { "...": "..." },
  "tracks": [ { "...": "..." } ],
  "waypoints": [ { "...": "..." } ]
}
```

### `DELETE /api/trips/{id}`
Deletes the project, all member `.gpx` files on disk, and the empty project folder (`200`: `{ "deleted": "<folder_relpath>" }`).

### `GET /api/trips/{id}/download`
- `?mode=zip` (default): downloads a `.zip` containing every `.gpx` file in the project (`application/zip`).
- `?mode=combined`: merges all project tracks and waypoints into one `.gpx` (`application/gpx+xml`).

### `POST /api/trips/{id}/copy`
Copies all project `.gpx` files into `dest_dir/<trip-folder>` (defaults to `SHARE_DIR`).
- Request body: `{ "dest_dir": "/data/shared" }`
- Response (`200`): `{ "saved_dir": "...", "files": ["..."] }`

---

## Waypoints

### `GET /api/waypoints`
Lists waypoints. Optional query params: `categories` (comma-separated), `trip_id`, `track_id`, `bbox=minLon,minLat,maxLon,maxLat`.

### `POST /api/waypoints`
Creates a waypoint, auto-samples DEM elevation if missing, links it to the nearest track when `trip_id` is supplied without `track_id`, and syncs `<wpt>` back into the track's `.gpx` file (`201`, created `Waypoint`).
- Request body:
  ```json
  {
    "track_id": 236,
    "trip_id": 6,
    "name": "Rautulampi Tupa",
    "desc": "Wilderness hut",
    "category": "hut",
    "icon": "hut",
    "lat": 68.316,
    "lon": 27.638,
    "ele": 388.0,
    "has_ele": true,
    "source": "user"
  }
  ```

### `PATCH /api/waypoints/{id}`
Updates any subset of `name`, `desc`, `category`, `icon`, `lat`, `lon`, `ele`, `has_ele`, re-sampling elevation when coordinates change without an explicit `ele`, and syncs the parent `.gpx` file (`200`, updated `Waypoint`).

### `DELETE /api/waypoints/{id}`
Deletes the waypoint from SQLite and removes it from the parent `.gpx` file (`200`: `{ "deleted": 108 }`).

---

## POIs & Geocoding

### `GET /api/pois`
Queries category POIs within a bounding box from saved archive waypoints and/or cached OSM Overpass results.
- Query params:
  - `bbox=minLon,minLat,maxLon,maxLat` *(required)*
  - `categories` — comma-separated list (`water,camp,hut,food,peak,parking,bike`)
  - `include_osm` — `1` (default) or `0`
  - `include_archive` — `1` (default) or `0`
- Response (`200`): `{ "pois": [ ... ], "notice": "" }`

### `GET /api/pois/nearby`
Finds the closest adventure-prioritized POIs (saved waypoints + cached OSM Overpass, Photon reverse fallback) near a coordinate for waypoint naming/snapping.
- Query params:
  - `lat`, `lon` *(required)*
  - `radius` — meters (`50`–`2500`, default `500`)
  - `limit` — max results (`1`–`10`, default `3`)
  - `exclude_wpt_id` — omit a specific saved waypoint ID when editing
  - `auto_expand` — `1` (default) widens sparse wilderness searches up to `1000` m
- Response (`200`): `{ "pois": [ ... ], "radius_m": 500, "notice": "" }`

### `GET /api/geocode`
Proxies place search via Photon (with Nominatim fallback).
- Query params: `q` (min 2 chars), optional bias `lat`, `lon`.
- Response (`200`): `[{ "name", "label", "type", "country", "lat", "lon", "extent" }]`

---

## Routing & Elevation

### `POST /api/route/segment`
Computes a route segment between two coordinates via BRouter (`follow`) or great-circle interpolation (`direct`), with automatic fallback to `direct` if BRouter is unreachable and DEM elevation sampling for missing heights.
- Request body:
  ```json
  {
    "from_lat": 68.105,
    "from_lon": 27.131,
    "to_lat": 68.120,
    "to_lon": 27.160,
    "mode": "follow",
    "profile": "hiking"
  }
  ```
  `profile`: `hiking` | `gravel` | `cycling` | `mtb`
- Response (`200`): `{ "points": [...], "stats": {...}, "mode": "follow", "notice": "" }`

### `POST /api/elevation/fill`
Samples Terrarium DEM elevations for an arbitrary list of coordinates.
- Request body: `{ "points": [{ "lat": 68.1, "lon": 27.1, "ele": 0, "has_ele": false }], "force": false }`
- Response (`200`): `{ "points": [DetailPoint...], "stats": {...} }`

---

## Imports & Archive

### `POST /api/import/upload`
Uploads one or more `.gpx`, `.fit`, `.tcx`, `.gz`, or `.zip` (including Strava exports with `activities.csv`) files via `multipart/form-data` (`files` or `file` field, up to 512 MB).
- Response (`200`):
  ```json
  {
    "imported_tracks": 3,
    "replaced_tracks": 0,
    "duplicates": 1,
    "countries": { "Finland": 3 },
    "warnings": []
  }
  ```

### `POST /api/import/folder`
Recursively scans a server folder (defaults to `IMPORT_DIR`) for `.gpx`, `.fit`, `.tcx`, and `.zip` files, deduplicating and organizing them under `GPX_DIR/<Country>/`.
- Request body (optional): `{ "path": "/data/import" }`
- Response (`200`): `ImportReport`

### `POST /api/archive/rescan`
Reconciles `GPX_DIR` on disk with the SQLite index (skips unchanged files via `file_mtime`, removes rows for deleted files, and prunes empty trips).
- Response (`200`): `ImportReport`

---

## Cached Map & DEM Tiles

### `GET /api/tiles/map/{provider}/{z}/{x}/{y}`
Proxies and disk-caches Nordic high-res topo PNG tiles (`image/png`, `Cache-Control: public, max-age=604800`, singleflight-deduplicated).
- `provider`: `norway-topo` | `norway-raster` | `sweden-topo` | `finland-topo` (requires `MML_API_KEY`)
- `z`: `0`–`18`

### `GET /api/tiles/dem/{z}/{x}/{y}`
Proxies and disk-caches AWS/Mapzen Terrarium RGB elevation PNG tiles (`image/png`, `z`: `0`–`15`, singleflight-deduplicated). Used by both the backend elevation sampler and the browser Web Worker for terrain inclination `%` and avalanche slope-angle rendering.

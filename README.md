# gpx-atlas

Self-hosted GPX route planner, multi-day project & variant composer, waypoint/POI manager, and personal map archive.

- **Backend:** Go (`net/http`, pure-Go SQLite + R-Tree, Garmin FIT/TCX/GPX/Strava ZIP parsers, BRouter proxy, Terrarium DEM elevation sampler, size-capped disk tile/POI cache)
- **Frontend:** Svelte 5 + TypeScript + MapLibre GL JS (2D topo/Nordic layers, client-side terrain inclination `%` & avalanche slope-angle overlays, Route Composer for splicing shortcuts/alternatives with live net deltas, interactive elevation profile & multi-day splitter)
- **Storage:** Plain `.gpx` files organized by country and date (`<Country>/YYYY-MM-DD_<Trip>/day-01.gpx` + `_drafts/`), kept separate from SQLite (`/data/db`) so `/data/gpx` can safely be synced via Synology Drive.
- **REST API:** See [docs/API.md](docs/API.md) for the complete HTTP API reference.

## Quick Start (Local)

### Build single binary (embedded frontend) & run
```bash
cd web && npm install && npm run build && cd ..
CGO_ENABLED=0 go build -o bin/gpx-atlas ./cmd/gpx-atlas
./bin/gpx-atlas
```
Then open `http://localhost:8080`.

### Development mode (hot reload frontend)
Terminal 1 (Go API on `:8080`):
```bash
go run ./cmd/gpx-atlas
```
Terminal 2 (Vite dev server on `:5173`, proxies `/api` to `:8080`):
```bash
cd web && npm run dev
```

### Tests
```bash
go test ./...
cd web && npm run check && npm run build
```

## Environment Variables
| Variable | Default | Description |
|---|---|---|
| `ADDR` | `0.0.0.0:8080` | HTTP listen address |
| `GPX_DIR` | `./data/gpx` | Unified GPX archive organized by country (`_drafts/` + `<Country>/...`) |
| `DB_DIR` | `./data/db` | SQLite index directory (keep outside Synology Drive sync) |
| `CACHE_DIR` | `./data/cache` | Cached Nordic topo tiles, Terrarium DEM tiles, and OSM Overpass POI responses |
| `CACHE_MAX_MB` | `500` | Size cap (MB) for `CACHE_DIR` — oldest-written files are pruned down to 80% when exceeded (`0` disables pruning; no time-based expiry) |
| `IMPORT_DIR` | `./data/import` | Default directory for manual recursive imports |
| `SHARE_DIR` | `./data/shared` | Default secondary folder for saving shareable GPX copies |
| `BROUTER_URL` | `https://brouter.de/brouter` | Routing backend (swappable to local BRouter container) |
| `OVERPASS_URL` | `https://overpass-api.de/api/interpreter` | OSM POI Overpass endpoint |
| `MML_API_KEY` | *(optional)* | Free personal API key from `asiointi.maanmittauslaitos.fi` to unlock official Finland Maastokartta topo tiles |

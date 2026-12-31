package config

import (
	"os"
	"path/filepath"
	"strconv"
)

type Config struct {
	Addr        string
	GPXDir      string
	DBDir       string
	CacheDir    string
	CacheMaxMB  int
	ImportDir   string
	ShareDir    string
	BRouterURL  string
	OverpassURL string
	DEMTileURL  string
	PhotonURL   string
	MMLAPIKey   string
	UserAgent   string
}

func Load() (*Config, error) {
	cacheMaxMB := 500
	if raw := os.Getenv("CACHE_MAX_MB"); raw != "" {
		if v, err := strconv.Atoi(raw); err == nil && v >= 0 {
			cacheMaxMB = v
		}
	}

	cfg := &Config{
		Addr:        envOr("ADDR", "0.0.0.0:8080"),
		GPXDir:      envOr("GPX_DIR", "./data/gpx"),
		DBDir:       envOr("DB_DIR", "./data/db"),
		CacheDir:    envOr("CACHE_DIR", "./data/cache"),
		CacheMaxMB:  cacheMaxMB,
		ImportDir:   envOr("IMPORT_DIR", "./data/import"),
		ShareDir:    envOr("SHARE_DIR", "./data/shared"),
		BRouterURL:  envOr("BROUTER_URL", "https://brouter.de/brouter"),
		OverpassURL: envOr("OVERPASS_URL", "https://overpass-api.de/api/interpreter"),
		DEMTileURL:  envOr("DEM_TILE_URL", "https://s3.amazonaws.com/elevation-tiles-prod/terrarium/{z}/{x}/{y}.png"),
		PhotonURL:   envOr("PHOTON_URL", "https://photon.komoot.io/api"),
		MMLAPIKey:   os.Getenv("MML_API_KEY"),
		UserAgent:   envOr("USER_AGENT", "gpx-atlas/0.1 (self-hosted personal GPX planner)"),
	}

	dirs := []string{
		cfg.GPXDir,
		filepath.Join(cfg.GPXDir, "_drafts"),
		cfg.DBDir,
		cfg.CacheDir,
		filepath.Join(cfg.CacheDir, "dem"),
		filepath.Join(cfg.CacheDir, "maps"),
		filepath.Join(cfg.CacheDir, "pois"),
		cfg.ImportDir,
		cfg.ShareDir,
	}
	for _, d := range dirs {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return nil, err
		}
	}
	return cfg, nil
}

func (c *Config) DBPath() string {
	return filepath.Join(c.DBDir, "gpx-atlas.db")
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

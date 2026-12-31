package main

import (
	"compress/gzip"
	"embed"
	"io"
	"io/fs"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/Az0res/gpx-atlas/internal/api"
	"github.com/Az0res/gpx-atlas/internal/config"
	"github.com/Az0res/gpx-atlas/internal/db"
	"github.com/Az0res/gpx-atlas/internal/diskcache"
	"github.com/Az0res/gpx-atlas/internal/importer"
	"github.com/Az0res/gpx-atlas/internal/pois"
	"github.com/Az0res/gpx-atlas/internal/routing"
	"github.com/Az0res/gpx-atlas/internal/tiles"
)

//go:embed all:dist
var embeddedWeb embed.FS

func main() {
	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("config load failed: %v", err)
	}

	store, err := db.Open(cfg.DBPath())
	if err != nil {
		log.Fatalf("db open failed: %v", err)
	}
	defer store.Close()

	var pruner *diskcache.Pruner
	if cfg.CacheMaxMB > 0 {
		pruner = diskcache.NewPruner(cfg.CacheDir, int64(cfg.CacheMaxMB)*1024*1024)
		go func() {
			if st, err := pruner.Prune(); err == nil && st.FilesRemoved > 0 {
				log.Printf("disk cache pruned %d old file(s) (%.1f MB freed)", st.FilesRemoved, float64(st.BytesRemoved)/(1024*1024))
			}
		}()
	}

	impSvc := importer.New(cfg, store)
	tileSvc := tiles.New(cfg, pruner)
	impSvc.SetElevationSampler(tileSvc.SampleElevations)
	routeSvc := routing.New(cfg, tileSvc)
	poiSvc := pois.New(cfg, store)
	poiSvc.SetPruner(pruner)

	// Reconcile any existing GPX files on startup
	if rep, err := impSvc.RescanArchive(); err != nil {
		log.Printf("startup rescan warning: %v", err)
	} else if rep.ImportedTracks > 0 {
		log.Printf("indexed %d GPX track(s) from %s", rep.ImportedTracks, cfg.GPXDir)
	}

	mux := http.NewServeMux()
	apiSrv := api.New(cfg, store, impSvc, routeSvc, tileSvc, poiSvc)
	apiSrv.RegisterRoutes(mux)

	// Serve embedded Svelte/Vite frontend with SPA fallback
	distFS, err := fs.Sub(embeddedWeb, "dist")
	if err != nil {
		log.Fatalf("embedded dist error: %v", err)
	}
	fileServer := http.FileServer(http.FS(distFS))
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") {
			http.NotFound(w, r)
			return
		}
		clean := strings.TrimPrefix(r.URL.Path, "/")
		if clean == "" || clean == "index.html" {
			w.Header().Set("Cache-Control", "no-cache")
			clean = "index.html"
		} else if strings.HasPrefix(clean, "assets/") {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		}
		if _, err := fs.Stat(distFS, clean); err == nil {
			fileServer.ServeHTTP(w, r)
			return
		}
		// SPA fallback
		w.Header().Set("Cache-Control", "no-cache")
		r2 := r.Clone(r.Context())
		r2.URL.Path = "/"
		fileServer.ServeHTTP(w, r2)
	})

	srv := &http.Server{
		Addr:              cfg.Addr,
		Handler:           withCORS(withGzip(mux)),
		ReadHeaderTimeout: 15 * time.Second,
	}
	log.Printf("gpx-atlas listening on http://%s (GPX_DIR=%s)", cfg.Addr, cfg.GPXDir)
	if err := srv.ListenAndServe(); err != nil {
		log.Fatalf("server failed: %v", err)
	}
}

var gzipPool = sync.Pool{
	New: func() any {
		gw, _ := gzip.NewWriterLevel(io.Discard, gzip.BestSpeed)
		return gw
	},
}

type gzipResponseWriter struct {
	http.ResponseWriter
	gw          *gzip.Writer
	wroteHeader bool
	skipGzip    bool
}

func (w *gzipResponseWriter) WriteHeader(code int) {
	if w.wroteHeader {
		return
	}
	w.wroteHeader = true
	if code == http.StatusNoContent || code == http.StatusNotModified {
		w.skipGzip = true
		w.ResponseWriter.WriteHeader(code)
		return
	}
	w.Header().Set("Content-Encoding", "gzip")
	w.Header().Add("Vary", "Accept-Encoding")
	w.Header().Del("Content-Length")
	w.ResponseWriter.WriteHeader(code)
}

func (w *gzipResponseWriter) Write(b []byte) (int, error) {
	if !w.wroteHeader {
		w.WriteHeader(http.StatusOK)
	}
	if w.skipGzip {
		return 0, nil
	}
	if w.gw == nil {
		w.gw = gzipPool.Get().(*gzip.Writer)
		w.gw.Reset(w.ResponseWriter)
	}
	return w.gw.Write(b)
}

func withGzip(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") ||
			strings.HasPrefix(r.URL.Path, "/api/tiles/") ||
			strings.HasSuffix(r.URL.Path, ".png") ||
			strings.HasSuffix(r.URL.Path, ".zip") {
			next.ServeHTTP(w, r)
			return
		}
		grw := &gzipResponseWriter{ResponseWriter: w}
		defer func() {
			if grw.gw != nil {
				_ = grw.gw.Close()
				gzipPool.Put(grw.gw)
			}
		}()
		next.ServeHTTP(grw, r)
	})
}

func withCORS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PATCH, PUT, DELETE, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

package diskcache

import (
	"container/list"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
)

// WriteAtomic writes data to a sibling temp file and renames it into place so concurrent readers
// never observe partial files.
func WriteAtomic(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := fmt.Sprintf("%s.%d.tmp", path, os.Getpid())
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// PruneStats reports what a size-based Prune pass inspected and removed.
type PruneStats struct {
	FilesBefore  int
	BytesBefore  int64
	FilesRemoved int
	BytesRemoved int64
}

// Pruner enforces a pure size-based disk cache cap (no time-based TTL expiry).
// Reads never update file mtimes, avoiding extra disk writes; when total size exceeds maxBytes,
// oldest-written files are removed down to an 80% watermark so pruning runs infrequently.
type Pruner struct {
	dir         string
	maxBytes    int64
	targetBytes int64

	writesSinceCheck atomic.Int64
	bytesSinceCheck  atomic.Int64
	pruning          atomic.Bool
}

const (
	pruneCheckWriteThreshold = 128
	pruneCheckByteThreshold  = 8 * 1024 * 1024 // 8 MiB
)

func NewPruner(dir string, maxBytes int64) *Pruner {
	target := (maxBytes * 80) / 100
	if target <= 0 && maxBytes > 0 {
		target = maxBytes
	}
	return &Pruner{
		dir:         dir,
		maxBytes:    maxBytes,
		targetBytes: target,
	}
}

// NotifyWrite records a cache write and triggers an asynchronous prune pass periodically.
func (p *Pruner) NotifyWrite(n int64) {
	if p == nil || p.maxBytes <= 0 {
		return
	}
	w := p.writesSinceCheck.Add(1)
	b := p.bytesSinceCheck.Add(n)
	if w >= pruneCheckWriteThreshold || b >= pruneCheckByteThreshold {
		p.writesSinceCheck.Store(0)
		p.bytesSinceCheck.Store(0)
		go func() {
			_, _ = p.Prune()
		}()
	}
}

// Prune walks the cache directory and deletes the oldest-written files if total size > maxBytes.
// Concurrent calls are coalesced (if a prune is already running, returns immediately).
func (p *Pruner) Prune() (PruneStats, error) {
	var stats PruneStats
	if p == nil || p.maxBytes <= 0 || p.dir == "" {
		return stats, nil
	}
	if !p.pruning.CompareAndSwap(false, true) {
		return stats, nil
	}
	defer p.pruning.Store(false)

	type fileEntry struct {
		path    string
		size    int64
		modUnix int64
	}

	var files []fileEntry
	var dirs []string
	var totalBytes int64

	err := filepath.WalkDir(p.dir, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return nil
		}
		if d.IsDir() {
			if path != p.dir {
				dirs = append(dirs, path)
			}
			return nil
		}
		if strings.HasSuffix(d.Name(), ".tmp") {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		sz := info.Size()
		totalBytes += sz
		files = append(files, fileEntry{
			path:    path,
			size:    sz,
			modUnix: info.ModTime().UnixNano(),
		})
		return nil
	})
	if err != nil {
		return stats, err
	}

	stats.FilesBefore = len(files)
	stats.BytesBefore = totalBytes

	if totalBytes <= p.maxBytes {
		return stats, nil
	}

	// Evict oldest-written files first until we reach the 80% watermark
	sort.Slice(files, func(i, j int) bool {
		if files[i].modUnix != files[j].modUnix {
			return files[i].modUnix < files[j].modUnix
		}
		return files[i].path < files[j].path
	})

	for _, f := range files {
		if totalBytes <= p.targetBytes {
			break
		}
		if err := os.Remove(f.path); err == nil {
			totalBytes -= f.size
			stats.FilesRemoved++
			stats.BytesRemoved += f.size
		}
	}

	// Best-effort cleanup of empty nested tile subdirectories (deepest first), preserving top-level buckets
	if stats.FilesRemoved > 0 {
		sort.Slice(dirs, func(i, j int) bool {
			return len(dirs[i]) > len(dirs[j])
		})
		for _, d := range dirs {
			if filepath.Dir(d) == p.dir {
				continue // keep top-level dem/maps/pois buckets
			}
			_ = os.Remove(d) // fails harmlessly if non-empty
		}
	}

	return stats, nil
}

// --- Thread-safe bounded LRU cache for in-memory memoization ---

type lruItem[K comparable, V any] struct {
	key K
	val V
}

type LRU[K comparable, V any] struct {
	mu   sync.Mutex
	cap  int
	list *list.List
	m    map[K]*list.Element
}

func NewLRU[K comparable, V any](capacity int) *LRU[K, V] {
	if capacity < 1 {
		capacity = 1
	}
	return &LRU[K, V]{
		cap:  capacity,
		list: list.New(),
		m:    make(map[K]*list.Element, capacity),
	}
}

func (c *LRU[K, V]) Get(key K) (V, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if el, ok := c.m[key]; ok {
		c.list.MoveToFront(el)
		return el.Value.(*lruItem[K, V]).val, true
	}
	var zero V
	return zero, false
}

func (c *LRU[K, V]) Set(key K, val V) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if el, ok := c.m[key]; ok {
		el.Value.(*lruItem[K, V]).val = val
		c.list.MoveToFront(el)
		return
	}
	el := c.list.PushFront(&lruItem[K, V]{key: key, val: val})
	c.m[key] = el
	if c.list.Len() > c.cap {
		back := c.list.Back()
		if back != nil {
			c.list.Remove(back)
			delete(c.m, back.Value.(*lruItem[K, V]).key)
		}
	}
}

func (c *LRU[K, V]) Delete(key K) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if el, ok := c.m[key]; ok {
		c.list.Remove(el)
		delete(c.m, key)
	}
}

func (c *LRU[K, V]) Clear() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.list.Init()
	c.m = make(map[K]*list.Element, c.cap)
}

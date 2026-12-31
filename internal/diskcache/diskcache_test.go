package diskcache

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestPrunerSizeOnlyEvictsOldestToWatermark(t *testing.T) {
	dir := t.TempDir()
	demDir := filepath.Join(dir, "dem", "12", "100")
	poiDir := filepath.Join(dir, "pois")

	// Write 5 files of 100 bytes each (500 bytes total), with staggered mtimes (even very old!)
	oldBase := time.Now().Add(-365 * 24 * time.Hour)
	paths := []string{
		filepath.Join(demDir, "1.png"),
		filepath.Join(demDir, "2.png"),
		filepath.Join(poiDir, "3.json"),
		filepath.Join(poiDir, "4.json"),
		filepath.Join(poiDir, "5.json"),
	}
	payload := bytes.Repeat([]byte("a"), 100)
	for i, p := range paths {
		if err := WriteAtomic(p, payload); err != nil {
			t.Fatalf("WriteAtomic(%s): %v", p, err)
		}
		mt := oldBase.Add(time.Duration(i) * time.Hour)
		if err := os.Chtimes(p, mt, mt); err != nil {
			t.Fatal(err)
		}
	}

	// Under cap (600 bytes): nothing removed, even though files are 1 year old (size-only!)
	pUnder := NewPruner(dir, 600)
	st, err := pUnder.Prune()
	if err != nil {
		t.Fatalf("prune under cap: %v", err)
	}
	if st.FilesRemoved != 0 {
		t.Fatalf("expected 0 removed when under size cap, got %+v", st)
	}

	// Cap at 350 bytes -> target watermark 280 bytes -> must remove oldest 3 files (leaving 200 bytes)
	pOver := NewPruner(dir, 350)
	st, err = pOver.Prune()
	if err != nil {
		t.Fatalf("prune over cap: %v", err)
	}
	if st.FilesRemoved != 3 || st.BytesRemoved != 300 {
		t.Fatalf("expected 3 files (300 bytes) removed, got %+v", st)
	}
	for i, p := range paths {
		_, err := os.Stat(p)
		if i < 3 && !os.IsNotExist(err) {
			t.Fatalf("expected oldest file %s to be pruned", p)
		}
		if i >= 3 && err != nil {
			t.Fatalf("expected newer file %s to remain: %v", p, err)
		}
	}
	// Top-level pois dir should remain, empty nested dem/12/100 should be cleaned up
	if _, err := os.Stat(poiDir); err != nil {
		t.Fatalf("expected top-level pois dir preserved: %v", err)
	}
	if _, err := os.Stat(demDir); !os.IsNotExist(err) {
		t.Fatalf("expected empty nested tile dir %s removed", demDir)
	}
}

func TestLRUEvictionAndRefresh(t *testing.T) {
	c := NewLRU[string, int](2)
	c.Set("a", 1)
	c.Set("b", 2)
	if v, ok := c.Get("a"); !ok || v != 1 {
		t.Fatalf("expected a=1, got %v %v", v, ok)
	}
	// "a" was just refreshed, so inserting "c" must evict "b"
	c.Set("c", 3)
	if _, ok := c.Get("b"); ok {
		t.Fatalf("expected b evicted")
	}
	if v, ok := c.Get("a"); !ok || v != 1 {
		t.Fatalf("expected a still present")
	}
	if v, ok := c.Get("c"); !ok || v != 3 {
		t.Fatalf("expected c present")
	}
	c.Delete("a")
	if _, ok := c.Get("a"); ok {
		t.Fatalf("expected a deleted")
	}
}

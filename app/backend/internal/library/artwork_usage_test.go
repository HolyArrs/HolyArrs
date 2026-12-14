package library

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestArtworkUsageAndClear(t *testing.T) {
	dir := t.TempDir()
	c := &ArtworkCache{Dir: dir}
	name := func(c string) string { return strings.Repeat(c, 40) + ".jpg" }
	write := func(n string, age time.Duration) {
		p := filepath.Join(dir, n)
		if err := os.WriteFile(p, make([]byte, 100), 0o600); err != nil {
			t.Fatal(err)
		}
		at := time.Now().Add(-age)
		_ = os.Chtimes(p, at, at)
	}
	write(name("a"), 10*24*time.Hour)
	write(name("b"), time.Hour)
	write(name("p"), time.Hour)
	write(keepName(name("p")), time.Hour)
	if f, b := c.Usage(); f != 2 || b != 200 {
		t.Fatalf("usage = %d files %d bytes", f, b)
	}
	if f, _ := c.Clear(time.Now().Add(-24 * time.Hour)); f != 1 {
		t.Fatalf("cleared %d of the last day", f)
	}
	if _, err := os.Stat(filepath.Join(dir, name("a"))); err != nil {
		t.Fatal("the older picture must stay")
	}
	if f, _ := c.Clear(time.Time{}); f != 1 {
		t.Fatalf("wipe cleared %d", f)
	}
	if _, err := os.Stat(filepath.Join(dir, name("p"))); err != nil {
		t.Fatal("a plugin's picture must never be wiped")
	}
}

func TestArtworkUsageCacheUpdatesAcrossWritesClearAndTrim(t *testing.T) {
	dir := t.TempDir()
	c := &ArtworkCache{Dir: dir, Cap: 250}
	write := func(name string, n int) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), make([]byte, n), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("a.jpg", 100)
	write("p.jpg", 80)
	write(keepName("p.jpg"), 0)

	// Cold scan counts only non-kept files and caches the result.
	if f, b := c.Usage(); f != 1 || b != 100 {
		t.Fatalf("cold usage = (%d, %d), want (1, 100)", f, b)
	}
	// New write updates cached usage in place.
	write("b.jpg", 120)
	c.noteUsageWrite("b.jpg", false, 0, 120)
	if f, b := c.Usage(); f != 2 || b != 220 {
		t.Fatalf("after add usage = (%d, %d), want (2, 220)", f, b)
	}
	// Overwrite updates byte delta without incrementing file count.
	write("b.jpg", 150)
	c.noteUsageWrite("b.jpg", true, 120, 150)
	if f, b := c.Usage(); f != 2 || b != 250 {
		t.Fatalf("after overwrite usage = (%d, %d), want (2, 250)", f, b)
	}
	// Trim evicts LRU files and updates cached usage directly.
	write("c.jpg", 100)
	c.noteUsageWrite("c.jpg", false, 0, 100)
	c.trim()
	f, b := c.Usage()
	if b > 250 || f < 1 {
		t.Fatalf("after trim usage = (%d, %d), want bytes <= 250", f, b)
	}
	// Clear invalidates cached usage so next Usage() reflects empty cache.
	c.Clear(time.Time{})
	if f, b := c.Usage(); f != 0 || b != 0 {
		t.Fatalf("after clear usage = (%d, %d), want (0, 0)", f, b)
	}
}

func TestArtworkUsageConcurrentSmallerOverwriteAndTrim(t *testing.T) {
	dir := t.TempDir()
	big := ArtworkName("https://api.example.test/v1/img/album/concurrent/500.jpg")
	if err := os.WriteFile(filepath.Join(dir, big), jpegBytes(t, 500, 400), 0o640); err != nil {
		t.Fatal(err)
	}
	c := &ArtworkCache{Dir: dir, Cap: 1 << 20}
	if f, b := c.Usage(); f != 1 || b == 0 {
		t.Fatalf("initial usage = (%d, %d), want 1 non-empty file", f, b)
	}

	var wg sync.WaitGroup
	// Concurrent Smaller calls on the same thumbnail must not double-count.
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, _, err := c.Smaller(big, 250); err != nil {
				t.Errorf("Smaller: %v", err)
			}
		}()
	}
	// Concurrent overwrites, trims, and Usage reads exercise generation checks.
	target := ArtworkName("https://api.example.test/v1/img/album/overwrite/500.jpg")
	for i := 0; i < 6; i++ {
		wg.Add(1)
		size := 100 + i*17
		go func(n int) {
			defer wg.Done()
			tmp, err := os.CreateTemp(dir, ".part-*")
			if err != nil {
				t.Errorf("CreateTemp: %v", err)
				return
			}
			_, _ = tmp.Write(make([]byte, n))
			_ = tmp.Close()
			_, delta, err := c.commitWrite(tmp.Name(), target, int64(n), false)
			if err != nil {
				_ = os.Remove(tmp.Name())
				t.Errorf("commitWrite: %v", err)
				return
			}
			c.added(delta)
		}(size)
	}
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c.trim()
			c.Usage()
		}()
	}
	wg.Wait()

	gotFiles, gotBytes := c.Usage()
	wantFiles, wantBytes := (&ArtworkCache{Dir: dir}).Usage()
	if gotFiles != wantFiles || gotBytes != wantBytes {
		t.Fatalf("cached usage = (%d, %d), want cold scan (%d, %d)", gotFiles, gotBytes, wantFiles, wantBytes)
	}
}

func BenchmarkArtworkUsage(b *testing.B) {
	dir := b.TempDir()
	for i := 0; i < 2000; i++ {
		name := fmt.Sprintf("img-%05d.jpg", i)
		if err := os.WriteFile(filepath.Join(dir, name), []byte("jpeg"), 0o600); err != nil {
			b.Fatal(err)
		}
		if i%50 == 0 {
			if err := os.WriteFile(filepath.Join(dir, keepName(name)), nil, 0o600); err != nil {
				b.Fatal(err)
			}
		}
	}

	b.Run("cold", func(b *testing.B) {
		c := &ArtworkCache{Dir: dir}
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			c.invalidateUsage()
			if f, _ := c.Usage(); f != 1960 {
				b.Fatalf("files=%d, want 1960", f)
			}
		}
	})

	b.Run("warm", func(b *testing.B) {
		c := &ArtworkCache{Dir: dir}
		if f, _ := c.Usage(); f != 1960 {
			b.Fatalf("files=%d, want 1960", f)
		}
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			if f, _ := c.Usage(); f != 1960 {
				b.Fatalf("files=%d, want 1960", f)
			}
		}
	})
}

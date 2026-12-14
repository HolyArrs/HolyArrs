package library

import (
	"os"
	"path/filepath"
	"strings"
	"time"
)

// keptSet indexes every .keep-<name> marker already returned by os.ReadDir
// so callers do not issue an extra os.Stat syscall per cached picture.
func keptSet(es []os.DirEntry) map[string]bool {
	var kept map[string]bool
	for _, e := range es {
		if name, ok := strings.CutPrefix(e.Name(), ".keep-"); ok {
			if kept == nil {
				kept = map[string]bool{}
			}
			kept[name] = true
		}
	}
	return kept
}

func (c *ArtworkCache) invalidateUsage() {
	if c == nil {
		return
	}
	c.mu.Lock()
	c.usageValid = false
	c.usageGen++
	c.mu.Unlock()
}

func validCacheEntry(name string) bool {
	return name != "" && name == filepath.Base(name) && filepath.IsLocal(name)
}

// commitWrite serializes stat, rooted rename, and usage accounting inside c.Dir
// so concurrent writers and evictions cannot escape the cache root or drift.
func (c *ArtworkCache) commitWrite(tmpPath, name string, newBytes int64, keepIfExists bool) (wrote bool, delta int64, err error) {
	tmpName := filepath.Base(tmpPath)
	if c.Dir == "" || !validCacheEntry(name) || !validCacheEntry(tmpName) {
		return false, 0, os.ErrInvalid
	}
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	root, err := os.OpenRoot(c.Dir)
	if err != nil {
		return false, 0, err
	}
	defer root.Close()
	var oldBytes int64
	existed := false
	if st, serr := root.Stat(name); serr == nil && !st.IsDir() {
		existed, oldBytes = true, st.Size()
	}
	if keepIfExists && existed {
		return false, 0, nil
	}
	if err := root.Rename(tmpName, name); err != nil {
		return false, 0, err
	}
	_, keptErr := root.Stat(keepName(name))
	c.noteUsageDelta(keptErr == nil, existed, oldBytes, newBytes)
	return true, newBytes - oldBytes, nil
}

func (c *ArtworkCache) noteUsageWrite(name string, existed bool, oldBytes, newBytes int64) {
	c.noteUsageDelta(c.isKept(name), existed, oldBytes, newBytes)
}

func (c *ArtworkCache) noteUsageDelta(kept, existed bool, oldBytes, newBytes int64) {
	c.mu.Lock()
	c.usageGen++
	if c.usageValid && !kept {
		if !existed {
			c.usageFiles++
		}
		c.usageBytes += newBytes - oldBytes
		if c.usageBytes < 0 {
			c.usageValid = false
		}
	}
	c.mu.Unlock()
}

// Usage counts the pictures the cache holds that it may drop, and their bytes.
// A plugin's picture (it can't be fetched again) is not counted.
func (c *ArtworkCache) Usage() (files int, bytes int64) {
	if c == nil {
		return 0, 0
	}
	c.mu.Lock()
	if c.usageValid {
		f, b := c.usageFiles, c.usageBytes
		c.mu.Unlock()
		return f, b
	}
	gen := c.usageGen
	c.mu.Unlock()

	es, err := os.ReadDir(c.Dir)
	if err != nil {
		return 0, 0
	}
	kept := keptSet(es)
	for _, e := range es {
		name := e.Name()
		if e.IsDir() || strings.HasPrefix(name, ".") || kept[name] {
			continue
		}
		if in, err := e.Info(); err == nil {
			files++
			bytes += in.Size()
		}
	}
	c.mu.Lock()
	if c.usageGen == gen {
		c.usageFiles, c.usageBytes, c.usageValid = files, bytes, true
	}
	c.mu.Unlock()
	return files, bytes
}

// Clear drops every picture last shown since the given time (zero: every
// picture) and returns how many went and their bytes. Pictures come back
// from their source the next time a page asks. A plugin's picture stays.
func (c *ArtworkCache) Clear(since time.Time) (files int, bytes int64) {
	c.trimMu.Lock()
	defer c.trimMu.Unlock()
	es, err := os.ReadDir(c.Dir)
	if err != nil {
		return 0, 0
	}
	kept := keptSet(es)
	for _, e := range es {
		name := e.Name()
		if e.IsDir() || strings.HasPrefix(name, ".") || kept[name] {
			continue
		}
		in, err := e.Info()
		if err != nil || (!since.IsZero() && in.ModTime().Before(since)) {
			continue
		}
		c.writeMu.Lock()
		removed := os.Remove(filepath.Join(c.Dir, name)) == nil
		if removed {
			_ = os.Remove(filepath.Join(c.Dir, checkName(name)))
			_ = os.Remove(filepath.Join(c.Dir, tmdbName(name)))
		}
		c.writeMu.Unlock()
		if removed {
			files++
			bytes += in.Size()
		}
	}
	c.mu.Lock()
	c.counted = false // count again at the next download
	c.usageValid = false
	c.usageGen++
	c.mu.Unlock()
	return files, bytes
}

func (c *ArtworkCache) statEntry(name string) (os.FileInfo, error) {
	if c.Dir == "" || !validCacheEntry(name) {
		return nil, os.ErrInvalid
	}
	root, err := os.OpenRoot(c.Dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	return root.Stat(name)
}

func (c *ArtworkCache) isKept(name string) bool {
	_, err := c.statEntry(keepName(name))
	return err == nil
}

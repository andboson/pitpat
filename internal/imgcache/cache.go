// Package imgcache keeps Mapillary images on disk under a size cap, evicting the least recently used first.
package imgcache

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	ext             = ".jpg"
	prefetchWorkers = 4
)

// ErrBadID means the id can't be a file name.
var ErrBadID = errors.New("invalid image id")

var validID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// Fetch downloads one image's bytes from Mapillary.
type Fetch func(ctx context.Context, id string) ([]byte, error)

type entry struct {
	size int64
	used uint64 // position in the recency order; higher is more recent
}

// Cache is an on-disk image cache capped at maxBytes. It is safe for concurrent use.
type Cache struct {
	dir      string
	maxBytes int64
	fetch    Fetch

	mu      sync.Mutex
	entries map[string]*entry
	total   int64
	clock   uint64
}

// New opens the cache in dir (created if missing), rebuilding its size and recency index from the files there.
func New(dir string, maxBytes int64, fetch Fetch) (*Cache, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("create cache dir: %w", err)
	}

	all, err := scan(dir)
	if err != nil {
		return nil, err
	}

	c := &Cache{dir: dir, maxBytes: maxBytes, fetch: fetch, entries: make(map[string]*entry, len(all))}
	for _, f := range all {
		c.clock++
		c.entries[f.id] = &entry{size: f.size, used: c.clock}
		c.total += f.size
	}

	c.evict("")

	return c, nil
}

type found struct {
	id   string
	size int64
	mod  time.Time
}

// scan lists the cached images in dir, oldest first, and removes writes that never finished.
func scan(dir string) ([]found, error) {
	files, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("read cache dir: %w", err)
	}

	var all []found

	for _, f := range files {
		id, ok := strings.CutSuffix(f.Name(), ext)
		info, err := f.Info()

		switch {
		case err != nil || f.IsDir():
		case !ok || !validID.MatchString(id):
			if strings.HasSuffix(f.Name(), ".tmp") {
				_ = os.Remove(filepath.Join(dir, f.Name()))
			}
		default:
			all = append(all, found{id, info.Size(), info.ModTime()})
		}
	}

	slices.SortFunc(all, func(a, b found) int { return a.mod.Compare(b.mod) })

	return all, nil
}

// Get returns the image's bytes from disk, fetching and storing them on a miss. A hit counts as a use.
func (c *Cache) Get(ctx context.Context, id string) ([]byte, error) {
	if !validID.MatchString(id) {
		return nil, ErrBadID
	}

	if data, ok := c.read(id); ok {
		return data, nil
	}

	data, err := c.fetch(ctx, id)
	if err != nil {
		return nil, err
	}

	if err := c.store(id, data); err != nil {
		// serving beats caching: the image is good, only the disk failed
		slog.Warn("couldn't cache image", "err", err)
	}

	return data, nil
}

// Prefetch fetches the ids that aren't cached, in the background and a few at a time. The returned channel closes
// when it is done or ctx ends; callers may ignore it. Failures are logged and skipped: Get will retry.
func (c *Cache) Prefetch(ctx context.Context, ids []string) <-chan struct{} {
	done := make(chan struct{})

	go func() {
		defer close(done)

		var wg sync.WaitGroup

		sem := make(chan struct{}, prefetchWorkers)

	feed:
		for _, id := range ids {
			if !validID.MatchString(id) || c.has(id) {
				continue
			}

			select {
			case sem <- struct{}{}:
			case <-ctx.Done():
				break feed
			}

			wg.Go(func() {
				defer func() { <-sem }()

				if _, err := c.Get(ctx, id); err != nil && ctx.Err() == nil {
					slog.Debug("prefetch failed", "id", id, "err", err)
				}
			})
		}

		wg.Wait()
	}()

	return done
}

func (c *Cache) has(id string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()

	_, ok := c.entries[id]

	return ok
}

func (c *Cache) path(id string) string { return filepath.Join(c.dir, id+ext) }

// read returns a cached image and marks it used; a file that has gone from disk is forgotten.
func (c *Cache) read(id string) ([]byte, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()

	e, ok := c.entries[id]
	if !ok {
		return nil, false
	}

	data, err := os.ReadFile(c.path(id))
	if err != nil {
		c.total -= e.size
		delete(c.entries, id)

		return nil, false
	}

	c.clock++
	e.used = c.clock
	now := time.Now()
	_ = os.Chtimes(c.path(id), now, now) // keeps the recency across restarts

	return data, true
}

// store writes the image atomically, then evicts the least recently used others while over the cap.
func (c *Cache) store(id string, data []byte) error {
	tmp, err := os.CreateTemp(c.dir, "*.tmp")
	if err != nil {
		return fmt.Errorf("create temp file: %w", err)
	}

	_, werr := tmp.Write(data)
	cerr := tmp.Close()

	if err := errors.Join(werr, cerr); err != nil {
		_ = os.Remove(tmp.Name())

		return fmt.Errorf("write image: %w", err)
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	if err := os.Rename(tmp.Name(), c.path(id)); err != nil {
		_ = os.Remove(tmp.Name())

		return fmt.Errorf("save image: %w", err)
	}

	if old, ok := c.entries[id]; ok {
		c.total -= old.size
	}

	c.clock++
	c.entries[id] = &entry{size: int64(len(data)), used: c.clock}
	c.total += int64(len(data))
	c.evict(id)

	return nil
}

// evict deletes least recently used files, never keep, until the cache fits. The caller holds c.mu (or is New).
func (c *Cache) evict(keep string) {
	for c.total > c.maxBytes {
		oldest, found := "", false

		for id, e := range c.entries {
			if id != keep && (!found || e.used < c.entries[oldest].used) {
				oldest, found = id, true
			}
		}

		if !found {
			return
		}

		if err := os.Remove(c.path(oldest)); err != nil && !errors.Is(err, os.ErrNotExist) {
			slog.Warn("couldn't evict image", "id", oldest, "err", err)
		}

		c.total -= c.entries[oldest].size
		delete(c.entries, oldest)
	}
}

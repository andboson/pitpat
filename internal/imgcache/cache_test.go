package imgcache

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// img is a 10-byte image whose content names its id.
func img(id string) []byte { return bytes.Repeat([]byte(id[:1]), 10) }

type fakeNet struct{ calls atomic.Int32 }

func (f *fakeNet) fetch(_ context.Context, id string) ([]byte, error) {
	f.calls.Add(1)

	if id == "missing" {
		return nil, errors.New("not found")
	}

	return img(id), nil
}

func newCache(t *testing.T, dir string, maxBytes int64) (*Cache, *fakeNet) {
	t.Helper()

	n := &fakeNet{}
	c, err := New(dir, maxBytes, n.fetch)
	require.NoError(t, err)

	return c, n
}

func (c *Cache) has(id string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()

	_, ok := c.entries[id]

	return ok
}

func Test_Cache_hitUpdatesMtime(t *testing.T) {
	c, _ := newCache(t, t.TempDir(), 100)

	_, err := c.Get(t.Context(), "a")
	require.NoError(t, err)

	old := time.Now().Add(-time.Hour)
	require.NoError(t, os.Chtimes(c.path("a"), old, old))

	_, err = c.Get(t.Context(), "a")
	require.NoError(t, err)

	info, err := os.Stat(c.path("a"))
	require.NoError(t, err)
	require.WithinDuration(t, time.Now(), info.ModTime(), time.Minute)
}

func Test_Cache_storeReplacingAnEntryKeepsTotalRight(t *testing.T) {
	c, _ := newCache(t, t.TempDir(), 100)

	require.NoError(t, c.store("a", make([]byte, 10)))
	require.NoError(t, c.store("a", make([]byte, 25)))

	require.Equal(t, int64(25), c.total)
	require.Len(t, c.entries, 1)
}

func Test_Cache_evictsLeastRecentlyUsed(t *testing.T) {
	c, _ := newCache(t, t.TempDir(), 30)

	for _, id := range []string{"a", "b", "c"} {
		_, err := c.Get(t.Context(), id)
		require.NoError(t, err)
	}

	_, err := c.Get(t.Context(), "a") // a hit protects a: b is now the oldest
	require.NoError(t, err)

	_, err = c.Get(t.Context(), "d")
	require.NoError(t, err)

	require.False(t, c.has("b"))
	require.True(t, c.has("a"))
	require.True(t, c.has("c"))
	require.True(t, c.has("d"))
	require.LessOrEqual(t, c.total, int64(30))
	require.NoFileExists(t, filepath.Join(c.dir, "b.jpg"))
}

func Test_Cache_keepsTheImageJustWritten(t *testing.T) {
	c, _ := newCache(t, t.TempDir(), 5) // smaller than one image

	data, err := c.Get(t.Context(), "a")
	require.NoError(t, err)
	require.Equal(t, img("a"), data)
	require.True(t, c.has("a"))
}

func Test_Cache_secondWalkMakesNoRequests(t *testing.T) {
	c, n := newCache(t, t.TempDir(), 1000)
	ids := []string{"a", "b", "c"}

	for range 2 {
		for _, id := range ids {
			data, err := c.Get(t.Context(), id)
			require.NoError(t, err)
			require.Equal(t, img(id), data)
		}
	}

	require.EqualValues(t, 3, n.calls.Load())
}

func Test_Cache_rebuildsIndexOnStart(t *testing.T) {
	dir := t.TempDir()
	c, _ := newCache(t, dir, 1000)

	for _, id := range []string{"a", "b"} {
		_, err := c.Get(t.Context(), id)
		require.NoError(t, err)
	}

	// a was written first, so it is the oldest, whatever the clock says
	old := time.Now().Add(-time.Hour)
	require.NoError(t, os.Chtimes(filepath.Join(dir, "a.jpg"), old, old))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "x.tmp"), []byte("half"), 0o600))

	c2, n := newCache(t, dir, 20)
	require.EqualValues(t, 20, c2.total)
	require.NoFileExists(t, filepath.Join(dir, "x.tmp"))

	_, err := c2.Get(t.Context(), "c") // over the cap: the older file, a, goes
	require.NoError(t, err)
	require.False(t, c2.has("a"))
	require.True(t, c2.has("b"))

	_, err = c2.Get(t.Context(), "b")
	require.NoError(t, err)
	require.EqualValues(t, 1, n.calls.Load()) // only c came from the network
}

func Test_Cache_startShrinksToTheCap(t *testing.T) {
	dir := t.TempDir()
	c, _ := newCache(t, dir, 1000)

	for _, id := range []string{"a", "b", "c"} {
		_, err := c.Get(t.Context(), id)
		require.NoError(t, err)
	}

	c2, _ := newCache(t, dir, 20)
	require.LessOrEqual(t, c2.total, int64(20))
}

func Test_Cache_rejectsUnsafeIDs(t *testing.T) {
	c, n := newCache(t, t.TempDir(), 1000)

	for _, id := range []string{"", "../x", "a/b", `a\b`, "a.b", "a b", string(bytes.Repeat([]byte("1"), 65))} {
		_, err := c.Get(t.Context(), id)
		require.ErrorIs(t, err, ErrBadID, id)
	}

	require.Zero(t, n.calls.Load())
}

func Test_Cache_fetchFailureCachesNothing(t *testing.T) {
	c, _ := newCache(t, t.TempDir(), 1000)

	_, err := c.Get(t.Context(), "missing")
	require.Error(t, err)
	require.False(t, c.has("missing"))
}

func Test_Cache_prefetch(t *testing.T) {
	c, n := newCache(t, t.TempDir(), 1000)

	_, err := c.Get(t.Context(), "a")
	require.NoError(t, err)

	<-c.Prefetch(t.Context(), []string{"a", "b", "c", "missing", "../x"})

	require.True(t, c.has("b"))
	require.True(t, c.has("c"))
	require.EqualValues(t, 4, n.calls.Load()) // a was cached; ../x never left; missing was tried

	t.Run("doesn't block the caller", func(t *testing.T) {
		release := make(chan struct{})
		slow, err := New(t.TempDir(), 1000, func(context.Context, string) ([]byte, error) {
			<-release

			return img("z"), nil
		})
		require.NoError(t, err)

		done := slow.Prefetch(t.Context(), []string{"z"}) // returns while the fetch is stuck

		close(release)
		<-done
		require.True(t, slow.has("z"))
	})

	t.Run("stops on cancel", func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())

		var fetched atomic.Int32

		slow, err := New(t.TempDir(), 1000, func(ctx context.Context, _ string) ([]byte, error) {
			fetched.Add(1)
			cancel()
			<-ctx.Done()

			return nil, ctx.Err()
		})
		require.NoError(t, err)

		ids := make([]string, 50)
		for i := range ids {
			ids[i] = "i" + string(rune('a'+i%26)) + string(rune('a'+i/26))
		}

		<-slow.Prefetch(ctx, ids)
		require.Less(t, fetched.Load(), int32(len(ids)))
	})
}

package nominatim

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/require"
)

func newTestClient(t *testing.T, h http.HandlerFunc) *Client {
	t.Helper()

	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)

	return &Client{HTTP: srv.Client(), BaseURL: srv.URL, UserAgent: "pitpat/test (+https://example.test)"}
}

func Test_Client_Search(t *testing.T) {
	t.Run("sends the identifying User-Agent and maps results", func(t *testing.T) {
		var gotUA, gotQuery string

		c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
			gotUA, gotQuery = r.Header.Get("User-Agent"), r.URL.Query().Get("q")

			_, _ = w.Write([]byte(`[
				{"display_name":"Paris, France","lat":"48.8588","lon":"2.3200","boundingbox":["48.81","48.90","2.22","2.47"]},
				{"display_name":"A point","lat":"1.5","lon":"-2.5"},
				{"display_name":"Broken","lat":"x","lon":"1"}]`))
		})

		places, err := c.Search(t.Context(), "paris & co")

		require.NoError(t, err)
		require.Equal(t, "pitpat/test (+https://example.test)", gotUA)
		require.Equal(t, "paris & co", gotQuery)
		require.Equal(t, []Place{
			{Name: "Paris, France", Lat: 48.8588, Lon: 2.32, BBox: []float64{48.81, 48.90, 2.22, 2.47}},
			{Name: "A point", Lat: 1.5, Lon: -2.5},
		}, places)
	})

	t.Run("no results is an empty list, not an error", func(t *testing.T) {
		c := newTestClient(t, func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(`[]`)) })

		places, err := c.Search(t.Context(), "nowhere")

		require.NoError(t, err)
		require.NotNil(t, places)
		require.Empty(t, places)
	})

	t.Run("a failing or unreachable Nominatim is ErrUnreachable", func(t *testing.T) {
		c := newTestClient(t, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusServiceUnavailable) })

		_, err := c.Search(t.Context(), "x")
		require.ErrorIs(t, err, ErrUnreachable)

		_, err = (&Client{HTTP: &http.Client{}, BaseURL: "http://127.0.0.1:1"}).Search(t.Context(), "x")
		require.ErrorIs(t, err, ErrUnreachable)
	})

	t.Run("garbage is ErrUnreachable", func(t *testing.T) {
		c := newTestClient(t, func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(`<html>`)) })

		_, err := c.Search(t.Context(), "x")

		require.ErrorIs(t, err, ErrUnreachable)
	})
}

func Test_Client_Reverse(t *testing.T) {
	t.Run("returns the place name and sends the User-Agent", func(t *testing.T) {
		var ua, path, lat, lon, zoom, format string

		c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
			ua, path, lat, lon = r.Header.Get("User-Agent"), r.URL.Path, r.URL.Query().Get("lat"), r.URL.Query().Get("lon")
			zoom, format = r.URL.Query().Get("zoom"), r.URL.Query().Get("format")

			_, _ = w.Write([]byte(`{"display_name":"Rua Augusta, Lisbon"}`))
		})

		name, err := c.Reverse(t.Context(), 38.7, -9.1)

		require.NoError(t, err)
		require.Equal(t, "Rua Augusta, Lisbon", name)
		require.Equal(t, []string{"pitpat/test (+https://example.test)", "/reverse", "38.7", "-9.1"}, []string{ua, path, lat, lon})
		require.Equal(t, []string{"16", "jsonv2"}, []string{zoom, format})
	})

	t.Run("nowhere is an empty name, not an error", func(t *testing.T) {
		c := newTestClient(t, func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(`{"error":"Unable to geocode"}`)) })

		name, err := c.Reverse(t.Context(), 0, 0)

		require.NoError(t, err)
		require.Empty(t, name)
	})

	t.Run("a bad status is ErrUnreachable", func(t *testing.T) {
		c := newTestClient(t, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusServiceUnavailable) })

		_, err := c.Reverse(t.Context(), 1, 1)

		require.ErrorIs(t, err, ErrUnreachable)
	})

	t.Run("shares the spacing with Search and is refused when the wait is too long", func(t *testing.T) {
		c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/reverse" {
				_, _ = w.Write([]byte(`{"display_name":"x"}`))

				return
			}

			_, _ = w.Write([]byte(`[]`))
		})

		// Search takes the slot now, Reverse the next one a second later (real time: the fake server needs it).
		_, err := c.Search(t.Context(), "a")
		require.NoError(t, err)

		start := time.Now()
		_, err = c.Reverse(t.Context(), 1, 1)

		require.NoError(t, err)
		require.GreaterOrEqual(t, time.Since(start), 900*time.Millisecond)

		// Abandoned lookups still hold slots: fill the queue past maxWait.
		gone, cancel := context.WithCancel(t.Context())
		cancel()

		for range 4 {
			_, _ = c.Reverse(gone, 1, 1)
		}

		_, err = c.Reverse(t.Context(), 1, 1)
		require.ErrorIs(t, err, ErrBusy)
	})
}

// Test_Client_wait runs on the fake clock, so the one-second spacing is checked without sleeping.
func Test_Client_wait(t *testing.T) {
	t.Run("concurrent callers get slots one second apart", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			offsets, busy := runWaiters(t, &Client{}, 5)

			// Five at once: slots at 0..4s, and the one that would wait over 3s is refused.
			require.Equal(t, []time.Duration{0, time.Second, 2 * time.Second, 3 * time.Second}, offsets)
			require.Equal(t, 1, busy)
		})
	})

	t.Run("a later call after the interval isn't delayed", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			c := &Client{}

			require.NoError(t, c.wait(t.Context()))
			time.Sleep(time.Second)

			before := time.Now()

			require.NoError(t, c.wait(t.Context()))
			require.Zero(t, time.Since(before))
		})
	})

	t.Run("a cancelled context stops the wait", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			c := &Client{}

			require.NoError(t, c.wait(t.Context()))

			ctx, cancel := context.WithTimeout(t.Context(), time.Millisecond)
			defer cancel()

			require.ErrorIs(t, c.wait(ctx), context.DeadlineExceeded)
		})
	})
}

// runWaiters starts n concurrent wait calls and returns when each granted one ran, sorted, and how many were refused.
func runWaiters(t *testing.T, c *Client, n int) ([]time.Duration, int) {
	t.Helper()

	var (
		mu      sync.Mutex
		wg      sync.WaitGroup
		offsets []time.Duration
		busy    int
	)

	start := time.Now()

	for range n {
		wg.Go(func() {
			err := c.wait(t.Context())

			mu.Lock()
			defer mu.Unlock()

			if err != nil {
				busy++

				return
			}

			offsets = append(offsets, time.Since(start))
		})
	}

	wg.Wait()
	slices.Sort(offsets)

	return offsets, busy
}

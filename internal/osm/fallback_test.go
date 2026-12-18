package osm_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"testing/iotest"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/andboson/pitpat/internal/mapillary"
	"github.com/andboson/pitpat/internal/osm"
	"github.com/andboson/pitpat/internal/osm/osmtest"
)

const (
	mainHost   = "overpass-api.de"
	backupHost = "overpass.private.coffee"
	regionHost = "ovp.dresel.systems"
)

// servers is a client of the main server and its backup, faked in process.
func servers(t *testing.T, main, backup http.HandlerFunc) *osm.Client {
	t.Helper()

	c := allServers(t, main, backup, func(http.ResponseWriter, *http.Request) {})
	c.Servers = c.Servers[:2]

	return c
}

// threeServers is a client of all the fixed servers, faked in process.
func allServers(t *testing.T, main, backup, region http.HandlerFunc) *osm.Client {
	t.Helper()

	c := osmtest.MemoryClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Host {
		case regionHost:
			region(w, r)
		case mainHost:
			main(w, r)
		case backupHost:
			backup(w, r)
		default:
			t.Errorf("unknown server %s", r.URL.Host)
		}
	})
	c.Servers = osm.NewClient("test", "").Servers

	return c
}

// counted runs h, noting when each request came.
func counted(at *[]time.Time, h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		*at = append(*at, time.Now())

		h(w, r)
	}
}

func status(code int) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(code) }
}

func ok() http.HandlerFunc { return osmtest.Handler(road).ServeHTTP }

func Test_Client_fallback(t *testing.T) {
	for name, main := range map[string]http.HandlerFunc{
		"a 502":   status(http.StatusBadGateway),
		"a 429":   status(http.StatusTooManyRequests),
		"garbage": func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "<html>") },
		"a query cut short": func(w http.ResponseWriter, _ *http.Request) {
			_, _ = io.WriteString(w, `{"elements":[],"remark":"runtime error: Query timed out"}`)
		},
	} {
		t.Run("starts from the backup's data after "+name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var asked []time.Time

				c := servers(t, main, counted(&asked, func(w http.ResponseWriter, r *http.Request) {
					assert.Equal(t, "test", r.UserAgent())
					ok()(w, r)
				}))

				_, err := c.Start(t.Context(), osmtest.At(50, 0), 25)

				require.NoError(t, err)
				require.Len(t, asked, 1)
			})
		})
	}

	t.Run("after 30 s without an answer", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			c := servers(t, func(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() }, ok())
			before := time.Now()

			_, err := c.Start(t.Context(), osmtest.At(50, 0), 25)

			require.NoError(t, err)
			require.Equal(t, 30*time.Second, time.Since(before))
		})
	})

	t.Run("for ways, land cover, buildings and trees", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			var asked []time.Time

			c := servers(t, status(http.StatusBadGateway), counted(&asked, ok()))
			origin := osmtest.At(0, 0)

			_, partial, err := c.Nearby(t.Context(), origin, 100)
			require.NoError(t, err)
			require.False(t, partial)

			_, partial, err = c.Cover(t.Context(), origin, 100)
			require.NoError(t, err)
			require.False(t, partial)

			_, partial, err = c.Buildings(t.Context(), origin, 100)
			require.NoError(t, err)
			require.False(t, partial)

			_, partial, err = c.Trees(t.Context(), origin, 100)
			require.NoError(t, err)
			require.False(t, partial)

			require.Len(t, asked, 7) // the ways, the land cover, the buildings' four half cells and the trees
		})
	})

	t.Run("skips the paused main server without waiting, then tries it first again", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			var main, backup []time.Time

			c := servers(t, counted(&main, status(http.StatusBadGateway)), counted(&backup, ok()))
			begin := time.Now()

			for _, north := range []float64{0, 2000} { // two cells
				_, _, err := c.Nearby(t.Context(), osmtest.At(north, 0), 25)
				require.NoError(t, err)
			}

			require.Len(t, main, 1)
			require.Len(t, backup, 2)
			require.Equal(t, time.Second, time.Since(begin), "only the backup's own spacing")

			time.Sleep(10 * time.Second)

			_, _, err := c.Nearby(t.Context(), osmtest.At(4000, 0), 25)
			require.NoError(t, err)
			require.Len(t, main, 2)
			require.Len(t, backup, 3)
			require.False(t, backup[2].Before(main[1]))
		})
	})
}

func Test_Client_regionServers(t *testing.T) {
	// what overpass.private.coffee answered, with status 200, on 2026-12-17
	page, err := os.ReadFile("testdata/dispatcher_down.html")
	require.NoError(t, err)

	broken := func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(page) }

	for name, tc := range map[string]struct {
		lat, lon float64
		path     string // empty: no region has it
	}{
		"Kyiv":         {50.45, 30.52, "/api/interpreter"},
		"Seville":      {37.39, -5.99, "/api/interpreter"},
		"New York":     {40.71, -74.0, "/api-na/interpreter"},
		"Mexico City":  {19.43, -99.13, "/api-na/interpreter"},
		"Havana":       {23.11, -82.37, "/api-ca/interpreter"},
		"Sao Paulo":    {-23.55, -46.63, "/api-sa/interpreter"},
		"Tokyo":        {35.68, 139.69, "/api-as/interpreter"},
		"Dubai":        {25.2, 55.27, "/api-as/interpreter"},
		"Cairo":        {30.04, 31.24, "/api-af/interpreter"},
		"Sydney":       {-33.87, 151.21, "/api-oc/interpreter"},
		"mid-Atlantic": {45, -35, ""},
	} {
		t.Run("when both others fail in "+name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var paths []string

				c := allServers(t, status(http.StatusBadGateway), broken, func(w http.ResponseWriter, r *http.Request) {
					paths = append(paths, r.URL.Path)
					osmtest.Handler(way(point{tc.lat, tc.lon}, point{tc.lat + 0.001, tc.lon})).ServeHTTP(w, r)
				})

				_, err := c.Start(t.Context(), mapillary.Point{Lat: tc.lat, Lon: tc.lon}, 25)

				if tc.path == "" {
					require.ErrorIs(t, err, osm.ErrServer)
					require.Empty(t, paths)

					return
				}

				require.NoError(t, err)
				require.NotEmpty(t, paths) // one for each cell the start loads
				assert.Subset(t, []string{tc.path}, paths)
			})
		})
	}
}

type point struct{ lat, lon float64 }

func way(from, to point) osmtest.Way {
	node := func(id int64, p point) osmtest.Node {
		return osmtest.Node{ID: id, At: mapillary.Point{Lat: p.lat, Lon: p.lon}}
	}

	return osmtest.Way{Nodes: []osmtest.Node{node(1, from), node(2, to)}}
}

func Test_Client_hungServer(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var main []time.Time

		c := servers(t, counted(&main, func(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() }), ok())
		near := func(north float64) {
			_, _, err := c.Nearby(t.Context(), osmtest.At(north, 0), 25) // a cell of its own
			require.NoError(t, err)
		}

		near(0)
		time.Sleep(29 * time.Second)
		near(2000)
		require.Len(t, main, 1, "paused longer than the 30 s it held the download")

		time.Sleep(32 * time.Second)
		near(4000)
		require.Len(t, main, 2)
	})
}

func Test_Client_bothHung(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var main, backup []time.Time

		hung := func(at *[]time.Time) http.HandlerFunc {
			return counted(at, func(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() })
		}

		c := servers(t, hung(&main), hung(&backup))
		begin := time.Now()

		_, _, err := c.Nearby(t.Context(), osmtest.At(0, 0), 600) // several cells, none cached

		require.ErrorIs(t, err, osm.ErrUnavailable)
		require.Equal(t, 60*time.Second, time.Since(begin), "one pass through both hung servers, then the pauses hold")
		require.Len(t, main, 1)
		require.Len(t, backup, 1)
	})
}

func Test_Client_bothFail(t *testing.T) {
	unreachable := errors.New("connection refused")

	t.Run("uses a stale cached copy", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			var main, backup []time.Time

			code := http.StatusOK
			answer := func(w http.ResponseWriter, r *http.Request) {
				if code != http.StatusOK {
					w.WriteHeader(code)

					return
				}

				ok()(w, r)
			}
			dir := t.TempDir()
			c := osm.NewClient("test", dir)
			fake := servers(t, counted(&main, answer), counted(&backup, answer))
			c.HTTP, c.Servers = fake.HTTP, fake.Servers

			_, _, err := c.Nearby(t.Context(), osmtest.At(0, 0), 25)
			require.NoError(t, err)

			files, err := filepath.Glob(filepath.Join(dir, "*.json"))
			require.NoError(t, err)
			require.Len(t, files, 1)

			then := time.Now().Add(-31 * 24 * time.Hour)
			require.NoError(t, os.Chtimes(files[0], then, then))

			code = http.StatusBadGateway
			ways, partial, err := c.Nearby(t.Context(), osmtest.At(0, 0), 25)

			require.NoError(t, err)
			require.False(t, partial)
			require.Len(t, ways, 1)
			require.Len(t, main, 2)
			require.Len(t, backup, 1)
		})
	})

	down := func(http.ResponseWriter, *http.Request) {}
	says := func(body string) http.HandlerFunc {
		return func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, body) }
	}

	for name, tc := range map[string]struct {
		main, backup http.HandlerFunc
		silent       []string // hosts that don't answer
		answered     bool
	}{
		"both answer with an error": {status(http.StatusBadGateway), status(http.StatusBadGateway), nil, true},
		"only the main answers":     {status(http.StatusBadGateway), down, []string{backupHost}, true},
		"only the backup answers":   {down, status(http.StatusBadGateway), []string{mainHost}, true},
		"neither answers":           {down, down, []string{mainHost, backupHost}, false},
		"an unreadable answer":      {says("<html>"), down, []string{backupHost}, true},
		"a query cut short":         {says(`{"remark":"runtime error"}`), down, []string{backupHost}, true},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				c := silence(servers(t, tc.main, tc.backup), unreachable, tc.silent...)

				for _, during := range []string{"asking", "the pause"} {
					_, err := c.Start(t.Context(), osmtest.At(50, 0), 25)

					require.ErrorIs(t, err, osm.ErrUnavailable, during)
					require.Equal(t, tc.answered, errors.Is(err, osm.ErrServer), during)
				}
			})
		})
	}
}

func Test_Client_latestFailure(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		silent := errors.New("connection refused")
		answering := false
		c := servers(t, status(http.StatusBadGateway), ok())
		next := c.HTTP.Transport
		c.HTTP = &http.Client{Transport: transport(func(r *http.Request) (*http.Response, error) {
			if answering && r.URL.Host == mainHost {
				return next.RoundTrip(r)
			}

			return nil, silent
		})}

		_, err := c.Start(t.Context(), osmtest.At(50, 0), 25)
		require.NotErrorIs(t, err, osm.ErrServer)

		time.Sleep(11 * time.Second)

		answering = true

		for _, during := range []string{"asking", "the pause"} {
			_, err = c.Start(t.Context(), osmtest.At(50, 0), 25)

			require.ErrorIs(t, err, osm.ErrServer, during)
		}
	})
}

func Test_Client_brokenAnswer(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := silence(servers(t, ok(), ok()), errors.New("connection refused"), backupHost)
		next := c.HTTP.Transport
		c.HTTP = &http.Client{Transport: transport(func(r *http.Request) (*http.Response, error) {
			resp, err := next.RoundTrip(r)
			if err == nil {
				resp.Body = io.NopCloser(iotest.ErrReader(io.ErrUnexpectedEOF))
			}

			return resp, err
		})}

		for _, during := range []string{"asking", "the pause"} {
			_, err := c.Start(t.Context(), osmtest.At(50, 0), 25)

			require.ErrorIs(t, err, osm.ErrServer, during)
		}
	})
}

// cancelOnAnswer makes the caller give up as soon as a server has answered.
func cancelOnAnswer(c *osm.Client, cancel context.CancelFunc) {
	next := c.HTTP.Transport
	c.HTTP = &http.Client{Transport: transport(func(r *http.Request) (*http.Response, error) {
		resp, err := next.RoundTrip(r)

		cancel()

		return resp, err
	})}
}

func Test_Client_cancelled(t *testing.T) {
	t.Run("asks no other server and doesn't mark the cell failed", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			var asked []string // the main server's queries

			ctx, cancel := context.WithCancel(t.Context())
			c := servers(t, func(w http.ResponseWriter, r *http.Request) {
				asked = append(asked, r.FormValue("data"))

				cancel() // the caller gives up while the first query is being answered
				ok()(w, r)
			}, func(http.ResponseWriter, *http.Request) { t.Error("the backup was asked") })

			_, _, err := c.Nearby(ctx, osmtest.At(0, 0), 600) // several cells
			require.ErrorIs(t, err, context.Canceled)
			require.Len(t, asked, 1)

			_, _, err = c.Nearby(t.Context(), osmtest.At(0, 0), 600)

			require.NoError(t, err)
			require.Equal(t, asked[0], asked[1], "a failed cell would have waited behind the others")
		})
	})

	t.Run("the pause after a 429 still says the server answered", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			c := silence(servers(t, status(http.StatusTooManyRequests), ok()), errors.New("connection refused"), backupHost)
			ctx, cancel := context.WithCancel(t.Context())
			cancelOnAnswer(c, cancel)

			_, err := c.Start(ctx, osmtest.At(50, 0), 25)
			require.Error(t, err)

			_, err = c.Start(t.Context(), osmtest.At(50, 0), 25)

			require.ErrorIs(t, err, osm.ErrServer)
		})
	})
}

type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// silence makes requests to the hosts fail with no answer.
func silence(c *osm.Client, failure error, hosts ...string) *osm.Client {
	next := c.HTTP.Transport
	c.HTTP = &http.Client{Transport: transport(func(r *http.Request) (*http.Response, error) {
		if slices.Contains(hosts, r.URL.Host) {
			return nil, failure
		}

		return next.RoundTrip(r)
	})}

	return c
}

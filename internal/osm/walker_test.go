package osm_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/andboson/pitpat/internal/mapillary"
	"github.com/andboson/pitpat/internal/osm"
	"github.com/andboson/pitpat/internal/osm/osmtest"
)

func node(id int64, north, east float64) osmtest.Node {
	return osmtest.Node{ID: id, At: osmtest.At(north, east)}
}

// road goes north from node 1 to 5, 40 m apart; branch goes east from node 3 (80 m up).
var (
	road   = osmtest.Way{Nodes: []osmtest.Node{node(1, 0, 0), node(2, 40, 0), node(3, 80, 0), node(4, 120, 0), node(5, 160, 0)}}
	branch = osmtest.Way{Nodes: []osmtest.Node{node(3, 80, 0), node(6, 80, 40), node(7, 80, 80)}}
)

// northM is how far north of the origin the walker's n-th point is.
func northM(w *osm.Walker, n int) float64 {
	return (w.Points()[n].Lat - osmtest.Lat0) * osmtest.MetersPerDeg
}

func start(t *testing.T, p mapillary.Point, ways ...osmtest.Way) *osm.Walker {
	t.Helper()

	w, err := osmtest.Client(t, osmtest.Handler(ways...)).Start(t.Context(), p, 25)
	require.NoError(t, err)

	return w
}

// walk takes n default steps and returns how far north each point of the path is, rounded.
func walk(t *testing.T, w *osm.Walker, n int) []int {
	t.Helper()

	for range n {
		require.NoError(t, w.Next(t.Context(), ""))
	}

	out := make([]int, len(w.Points()))
	for i := range out {
		out[i] = int(northM(w, i) + 0.5)
	}

	return out
}

func Test_Start(t *testing.T) {
	t.Run("snaps the click to the way and heads the longer way", func(t *testing.T) {
		w := start(t, osmtest.At(50, 10), road)
		require.Equal(t, []int{50, 80}, walk(t, w, 0))
		require.InDelta(t, osmtest.Lon0, w.Points()[0].Lon, 1e-7)
		require.InDelta(t, 30, w.Points()[1].CumM, 0.5)
	})

	t.Run("the longer way can be backwards along the way", func(t *testing.T) {
		require.Equal(t, []int{110, 80}, walk(t, start(t, osmtest.At(110, 0), road), 0))
	})

	t.Run("the longer way is judged past its first segment", func(t *testing.T) {
		fork := osmtest.Way{Nodes: []osmtest.Node{node(1, -25, 0), node(2, 0, 0), node(3, 5, 0), node(4, 405, 0)}}
		require.Equal(t, []int{0, 5}, walk(t, start(t, osmtest.At(0, 0), fork), 0))
	})

	t.Run("no way near the click", func(t *testing.T) {
		_, err := osmtest.Client(t, osmtest.Handler(road)).Start(t.Context(), osmtest.At(50, 100), 25)
		require.ErrorIs(t, err, osm.ErrNoWay)
	})

	t.Run("motorways are never walked", func(t *testing.T) {
		for _, highway := range []string{"motorway", "motorway_link"} {
			m := road
			m.Highway = highway

			_, err := osmtest.Client(t, osmtest.Handler(m)).Start(t.Context(), osmtest.At(50, 0), 25)
			require.ErrorIs(t, err, osm.ErrNoWay, highway)
		}

		motorway := osmtest.Way{Highway: "motorway", Nodes: branch.Nodes}
		w := start(t, osmtest.At(10, 0), road, motorway)
		require.Equal(t, []int{10, 40, 80, 120}, walk(t, w, 2), "a motorway crossing makes no junction")
		require.InDelta(t, osmtest.Lon0, w.Points()[3].Lon, 1e-7)
	})

	t.Run("map data unavailable", func(t *testing.T) {
		down := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusGatewayTimeout) })

		_, err := osmtest.Client(t, down).Start(t.Context(), osmtest.At(50, 0), 25)
		require.ErrorIs(t, err, osm.ErrUnavailable)
	})

	t.Run("a query cut short is unavailable, not empty", func(t *testing.T) {
		cut := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(`{"elements":[],"remark":"runtime error: Query timed out"}`))
		})

		_, err := osmtest.Client(t, cut).Start(t.Context(), osmtest.At(50, 0), 25)
		require.ErrorIs(t, err, osm.ErrUnavailable)
	})
}

func Test_StartToward_heading(t *testing.T) {
	// From 50 m up the road, north is the longer way (110 m) and south the shorter (50 m).
	for name, tc := range map[string]struct {
		heading float64
		want    []int
	}{
		"the shorter way, when it is the way the walker was going": {170, []int{50, 40}},
		"the longer way, when that is":                             {10, []int{50, 80}},
	} {
		t.Run(name, func(t *testing.T) {
			w, err := osmtest.Client(t, osmtest.Handler(road)).StartToward(t.Context(), osmtest.At(50, 0), 25, tc.heading)
			require.NoError(t, err)
			require.Equal(t, tc.want, walk(t, w, 0))
		})
	}

	t.Run("a heading just west of north is nearer north than south", func(t *testing.T) {
		// From 110 m up, north is the shorter way, and 350 is only 10 degrees off it across 0.
		w, err := osmtest.Client(t, osmtest.Handler(road)).StartToward(t.Context(), osmtest.At(110, 0), 25, 350)
		require.NoError(t, err)
		require.Equal(t, []int{110, 120}, walk(t, w, 0))
	})

	_, err := osmtest.Client(t, osmtest.Handler(road)).StartToward(t.Context(), osmtest.At(50, 100), 25, 0)
	require.ErrorIs(t, err, osm.ErrNoWay)
}

func Test_Walker(t *testing.T) {
	t.Run("a junction offers the branches, straight on by default", func(t *testing.T) {
		w := start(t, osmtest.At(10, 0), road, branch)
		walk(t, w, 1) // to node 3

		bs, err := w.Branches(t.Context())
		require.NoError(t, err)
		require.Len(t, bs, 2)
		require.Equal(t, []string{"4", "6"}, []string{bs[0].Sequence, bs[1].Sequence})
		require.True(t, bs[0].Default)
		require.InDelta(t, 90, bs[1].TurnDeg, 1)

		require.ErrorIs(t, w.Next(t.Context(), "99"), mapillary.ErrNoBranch)
		require.NoError(t, w.Next(t.Context(), bs[1].Sequence))
		require.Greater(t, w.Points()[3].Lon, w.Points()[2].Lon)
	})

	t.Run("no branches between junctions", func(t *testing.T) {
		bs, err := start(t, osmtest.At(10, 0), road, branch).Branches(t.Context())
		require.NoError(t, err)
		require.Empty(t, bs)
	})

	t.Run("a dead end turns around to the last junction, then the other way from the start, then ends", func(t *testing.T) {
		w := start(t, osmtest.At(10, 0), road, branch)

		// up the road to its end, back to the junction, out the branch, then back past the start to node 1
		for w.Next(t.Context(), "") == nil {
			require.Less(t, len(w.Points()), 40, "the walk must end")
		}

		require.ErrorIs(t, w.Next(t.Context(), ""), mapillary.ErrEndOfPath)

		var got []string

		for i, p := range w.Points() {
			east := (p.Lon - osmtest.Lon0) * osmtest.MetersPerDeg * 0.6224
			got = append(got, strconv.Itoa(int(northM(w, i)+0.5))+","+strconv.Itoa(int(east+0.5)))
		}

		require.Equal(t, []string{
			"10,0", "40,0", "80,0", "120,0", "160,0", // to the dead end
			"120,0", "80,0", "80,40", "80,80", // back, out the branch
			"80,40", "80,0", "40,0", "10,0", "0,0", // back to the start, not up the first dead end again, and on
		}, got)
	})
}

func Test_Start_nearNode(t *testing.T) {
	w := start(t, osmtest.At(40.5, 10), road) // half a meter past node 2
	require.InDelta(t, 40, northM(w, 0), 0.01)
}

func Test_Walker_sidePaths(t *testing.T) {
	const sides, spacingM, sideM = 6, 40.0, 20.0

	trunk := osmtest.Way{Nodes: []osmtest.Node{node(1, 0, 0)}}
	ways := []osmtest.Way{}
	mappedM := 0.0

	for i := range sides {
		at, north := int64(i+2), float64(i+1)*spacingM
		trunk.Nodes = append(trunk.Nodes, node(at, north, 0))
		ways = append(ways, osmtest.Way{Nodes: []osmtest.Node{node(at, north, 0), node(at+100, north, sideM)}})
		mappedM += spacingM + sideM
	}

	w := start(t, osmtest.At(10, 0), append(ways, trunk)...)

	for w.Next(t.Context(), "") == nil {
		require.Less(t, len(w.Points()), 200, "the walk must end")
	}

	ps := w.Points()
	require.LessOrEqual(t, ps[len(ps)-1].CumM, 2*mappedM, "each path is walked at most out and back")
}

func Test_Walker_cells(t *testing.T) {
	// The cells meet 556 m north of the origin; the way from node 2 to 3 is in both.
	south := osmtest.Way{Nodes: []osmtest.Node{node(2, 500, 0), node(3, 600, 0)}}
	north := osmtest.Way{Nodes: []osmtest.Node{node(3, 600, 0), node(4, 700, 0)}}
	below, above := osmtest.Handler(south), osmtest.Handler(south, north)
	c := osmtest.Client(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.FormValue("data"), "(51.51,") {
			above.ServeHTTP(w, r)
		} else {
			below.ServeHTTP(w, r)
		}
	}))

	w, err := c.Start(t.Context(), osmtest.At(520, 0), 25)
	require.NoError(t, err)
	require.Equal(t, []int{520, 600}, walk(t, w, 0))

	bs, err := w.Branches(t.Context())
	require.NoError(t, err)
	require.Empty(t, bs, "loading the next cell must not join the divided segment again")
	require.Equal(t, []int{520, 600, 700}, walk(t, w, 1))
}

func Test_Start_nextCellEastWest(t *testing.T) {
	// The click is 0.0003 degrees of longitude inside its cell and the way 0.00001 past the edge: 21 m, but more
	// degrees than 25 m of latitude.
	for name, tc := range map[string]struct {
		clickLon, wayLon float64
		bbox             string
	}{
		"east": {0.0097, 0.01001, "(51.50,0.01,"},
		"west": {0.0003, -0.00001, "(51.50,-0.01,"},
	} {
		t.Run(name, func(t *testing.T) {
			near := osmtest.Handler(osmtest.Way{Nodes: []osmtest.Node{
				{ID: 1, At: mapillary.Point{Lat: osmtest.Lat0, Lon: tc.wayLon}},
				{ID: 2, At: mapillary.Point{Lat: osmtest.Lat0 + 0.001, Lon: tc.wayLon}},
			}})
			empty := osmtest.Handler()
			c := osmtest.Client(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if strings.Contains(r.FormValue("data"), tc.bbox) {
					near.ServeHTTP(w, r)
				} else {
					empty.ServeHTTP(w, r)
				}
			}))

			_, err := c.Start(t.Context(), mapillary.Point{Lat: osmtest.Lat0, Lon: tc.clickLon}, 25)
			require.NoError(t, err)
		})
	}
}

func Test_Start_walkable(t *testing.T) {
	for name, tc := range map[string]struct {
		tags   map[string]string
		walked bool
	}{
		"highway empty":               {map[string]string{"highway": ""}, false},
		"highway=motorway":            {map[string]string{"highway": "motorway"}, false},
		"highway=motorway_link":       {map[string]string{"highway": "motorway_link"}, false},
		"highway=proposed":            {map[string]string{"highway": "proposed"}, false},
		"highway=construction":        {map[string]string{"highway": "construction"}, false},
		"highway=abandoned":           {map[string]string{"highway": "abandoned"}, false},
		"highway=disused":             {map[string]string{"highway": "disused"}, false},
		"highway=razed":               {map[string]string{"highway": "razed"}, false},
		"highway=raceway":             {map[string]string{"highway": "raceway"}, false},
		"highway=bus_guideway":        {map[string]string{"highway": "bus_guideway"}, false},
		"highway=trunk":               {map[string]string{"highway": "trunk"}, true},
		"motorroad=yes":               {map[string]string{"motorroad": "yes"}, false},
		"motorroad=yes, foot=yes":     {map[string]string{"motorroad": "yes", "foot": "yes"}, false},
		"construction, foot=yes":      {map[string]string{"highway": "construction", "foot": "yes"}, false},
		"motorroad=no":                {map[string]string{"motorroad": "no"}, true},
		"access=no":                   {map[string]string{"access": "no"}, false},
		"access=private":              {map[string]string{"access": "private"}, false},
		"access=private, foot=no":     {map[string]string{"access": "private", "foot": "no"}, false},
		"access=no, foot=yes":         {map[string]string{"access": "no", "foot": "yes"}, true},
		"access=private, foot=yes":    {map[string]string{"access": "private", "foot": "yes"}, true},
		"access=no, foot=designated":  {map[string]string{"access": "no", "foot": "designated"}, true},
		"access=no, foot=permissive":  {map[string]string{"access": "no", "foot": "permissive"}, true},
		"foot=no":                     {map[string]string{"foot": "no"}, false},
		"foot=private":                {map[string]string{"foot": "private"}, false},
		"access=yes, foot not tagged": {map[string]string{"access": "yes"}, true},
	} {
		t.Run(name, func(t *testing.T) {
			way := road
			way.Tags = tc.tags

			_, err := osmtest.Client(t, osmtest.Handler(way)).Start(t.Context(), osmtest.At(50, 0), 25)
			if tc.walked {
				require.NoError(t, err)
			} else {
				require.ErrorIs(t, err, osm.ErrNoWay)
			}
		})
	}
}

func Test_Start_oddData(t *testing.T) {
	t.Run("a node listed twice in a row is not a way on to itself", func(t *testing.T) {
		twice := osmtest.Way{Nodes: []osmtest.Node{node(1, 0, 0), node(2, 40, 0), node(2, 40, 0), node(3, 80, 0)}}
		w := start(t, osmtest.At(10, 0), twice)
		require.Equal(t, []int{10, 40}, walk(t, w, 0))

		bs, err := w.Branches(t.Context())
		require.NoError(t, err)
		require.Empty(t, bs)
	})

	t.Run("a way of no length can still be started on", func(t *testing.T) {
		start(t, osmtest.At(0, 0), osmtest.Way{Nodes: []osmtest.Node{node(1, 0, 0), node(2, 0, 0)}})
	})

	t.Run("a node the answer leaves out is skipped", func(t *testing.T) {
		gap := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = fmt.Fprintf(w, `{"elements":[{"type":"node","id":1,"lat":%[1]f,"lon":%[3]f},`+
				`{"type":"node","id":3,"lat":%[2]f,"lon":%[3]f},`+
				`{"type":"way","id":9,"nodes":[1,2,3],"tags":{"highway":"path"}}]}`,
				osmtest.At(0, 0).Lat, osmtest.At(80, 0).Lat, osmtest.Lon0)
		})

		w, err := osmtest.Client(t, gap).Start(t.Context(), osmtest.At(10, 0), 25)
		require.NoError(t, err)
		require.Equal(t, []int{10, 80}, walk(t, w, 0))
	})

	t.Run("two ways as close to the click always snap to the same one", func(t *testing.T) {
		north := osmtest.Way{Nodes: []osmtest.Node{node(1, 0, 0), node(2, 100, 0)}}
		east := osmtest.Way{Nodes: []osmtest.Node{node(3, 0, 0), node(4, 0, 100)}} // meets it unjoined
		c := osmtest.Client(t, osmtest.Handler(east, north))

		for range 20 { // map order is random
			w, err := c.Start(t.Context(), osmtest.At(0, 0), 25)
			require.NoError(t, err)
			require.InDelta(t, 100, northM(w, 1), 0.01)
		}
	})
}

func Test_Walker_nextCellUnavailable(t *testing.T) {
	// the way ends in the next cell north, which the server refuses
	long := osmtest.Way{Nodes: []osmtest.Node{node(1, 0, 0), node(2, 600, 0), node(3, 700, 0)}}
	ok := osmtest.Handler(long)
	c := osmtest.Client(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.FormValue("data"), "(51.51,") {
			w.WriteHeader(http.StatusBadGateway)

			return
		}

		ok.ServeHTTP(w, r)
	}))

	w, err := c.Start(t.Context(), osmtest.At(10, 0), 25)
	require.NoError(t, err, "an unexplored way is still a way")

	_, err = w.Branches(t.Context())
	require.ErrorIs(t, err, osm.ErrUnavailable)
	require.ErrorIs(t, w.Next(t.Context(), ""), osm.ErrUnavailable)
	require.Len(t, w.Points(), 2)
}

// held is a handler that serves the road once gate is closed, counting the requests.
func held(gate <-chan struct{}, calls *atomic.Int64) http.HandlerFunc {
	h := osmtest.Handler(road)

	return func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		<-gate
		h.ServeHTTP(w, r)
	}
}

func Test_Client_cancelledWhileWaiting(t *testing.T) {
	t.Run("for another download", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			var calls atomic.Int64

			gate := make(chan struct{})
			c := osmtest.MemoryClient(t, held(gate, &calls))
			ctx, cancel := context.WithCancel(t.Context())

			var first, second error

			var wg sync.WaitGroup

			wg.Go(func() { _, first = c.Start(t.Context(), osmtest.At(50, 0), 25) })
			synctest.Wait()

			done := make(chan struct{})
			go func() {
				defer close(done)

				_, second = c.Start(ctx, osmtest.At(50, 0), 25)
			}()

			synctest.Wait()
			cancel()
			synctest.Wait()

			select {
			case <-done:
			default:
				t.Error("still waiting for the other download")
			}

			close(gate)
			wg.Wait()
			<-done

			require.NoError(t, first)
			require.ErrorIs(t, second, context.Canceled)
			require.Equal(t, int64(1), calls.Load())
		})
	})

	t.Run("for the next request's turn", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			var calls atomic.Int64

			gate := make(chan struct{})
			close(gate)

			c := osmtest.MemoryClient(t, held(gate, &calls))
			c.Interval = time.Hour

			_, err := c.Start(t.Context(), osmtest.At(50, 0), 25)
			require.NoError(t, err)

			ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
			defer cancel()

			before := time.Now()
			_, err = c.Start(ctx, osmtest.At(2000, 0), 25) // another cell
			require.ErrorIs(t, err, context.DeadlineExceeded)
			require.Equal(t, time.Minute, time.Since(before))
			require.Equal(t, int64(1), calls.Load())
		})
	})
}

func Test_Client_brokenCache(t *testing.T) {
	for name, breakIt := range map[string]func(t *testing.T, dir string, files []string){
		"the cache dir can't be made": func(t *testing.T, dir string, _ []string) {
			require.NoError(t, os.RemoveAll(dir))
			require.NoError(t, os.WriteFile(dir, nil, 0o600))
		},
		"the file can't be written": func(t *testing.T, _ string, files []string) {
			for _, f := range files {
				require.NoError(t, os.Remove(f))
				require.NoError(t, os.Mkdir(f+".tmp", 0o700))
			}
		},
		"the file can't be read or replaced": func(t *testing.T, _ string, files []string) {
			for _, f := range files {
				require.NoError(t, os.Remove(f))
				require.NoError(t, os.Mkdir(f, 0o700))
			}
		},
		"a fresh file is garbage": func(t *testing.T, _ string, files []string) {
			for _, f := range files {
				require.NoError(t, os.WriteFile(f, []byte("{"), 0o600))
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			c, calls, dir := cached(t, 0, http.StatusOK)
			files, err := filepath.Glob(filepath.Join(dir, "*.json"))
			require.NoError(t, err)

			breakIt(t, dir, files)

			_, err = c.Start(t.Context(), osmtest.At(50, 0), 25)
			require.NoError(t, err)
			require.Equal(t, int64(2), calls.Load(), "downloaded again")
		})
	}
}

func Test_Client_brokenServer(t *testing.T) {
	t.Run("a bad address", func(t *testing.T) {
		c := osm.NewClient("test", t.TempDir())
		c.Servers = []osm.Server{{URL: "://"}}

		_, err := c.Start(t.Context(), osmtest.At(50, 0), 25)
		require.ErrorIs(t, err, osm.ErrUnavailable)
	})

	t.Run("an answer cut off", func(t *testing.T) {
		cut := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Length", "100")
			_, _ = w.Write([]byte(`{`))
		})

		_, err := osmtest.Client(t, cut).Start(t.Context(), osmtest.At(50, 0), 25)
		require.ErrorIs(t, err, osm.ErrUnavailable)
	})
}

func Test_Client_spacing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var at []time.Time

		h := osmtest.Handler(road)
		c := osmtest.MemoryClient(t, func(w http.ResponseWriter, r *http.Request) {
			at = append(at, time.Now())

			h.ServeHTTP(w, r)
		})

		_, err := c.Start(t.Context(), osmtest.At(550, 0), 25) // by the edge, so two cells
		require.ErrorIs(t, err, osm.ErrNoWay)
		require.Len(t, at, 2)
		require.GreaterOrEqual(t, at[1].Sub(at[0]), time.Second)
	})
}

func Test_Client_busyPause(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		calls := 0
		c := osmtest.MemoryClient(t, func(w http.ResponseWriter, _ *http.Request) {
			calls++

			w.WriteHeader(http.StatusTooManyRequests)
		})

		// 11 s is past the pause after a failure, 31 s past the one after a 429
		for _, step := range []struct {
			after time.Duration
			calls int
		}{{0, 1}, {11 * time.Second, 1}, {20 * time.Second, 2}} {
			time.Sleep(step.after)

			_, err := c.Start(t.Context(), osmtest.At(50, 0), 25)
			require.ErrorIs(t, err, osm.ErrUnavailable)
			require.Equal(t, step.calls, calls)
		}
	})
}

func Test_Client_cancelledDownload(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		h := osmtest.Handler(road)
		c := osmtest.MemoryClient(t, func(w http.ResponseWriter, r *http.Request) {
			cancel() // the walker gives up while the first request is in flight

			h.ServeHTTP(w, r)
		})

		_, err := c.Start(ctx, osmtest.At(50, 0), 25)
		require.ErrorIs(t, err, context.Canceled)

		_, err = c.Start(t.Context(), osmtest.At(50, 0), 25)
		require.NoError(t, err, "giving up must not pause downloads")
	})
}

func Test_Client_sameCellAtOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var calls atomic.Int64

		gate := make(chan struct{})
		h := osmtest.Handler(road)
		c := osmtest.MemoryClient(t, func(w http.ResponseWriter, r *http.Request) {
			calls.Add(1)
			<-gate
			h.ServeHTTP(w, r)
		})

		var wg sync.WaitGroup

		for range 2 {
			wg.Go(func() {
				_, err := c.Start(t.Context(), osmtest.At(50, 0), 25)
				assert.NoError(t, err)
			})
		}

		synctest.Wait() // one is downloading, the other waits for it
		close(gate)
		wg.Wait()
		require.Equal(t, int64(1), calls.Load())
	})
}

// cached is a client that has cached the road's cell age ago, against a server that then answers with status.
func cached(t *testing.T, age time.Duration, status int) (*osm.Client, *atomic.Int64, string) {
	t.Helper()

	var calls atomic.Int64

	h := osmtest.Handler(road)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) > 1 && status != http.StatusOK {
			w.WriteHeader(status)

			return
		}

		h.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)

	dir := t.TempDir()
	c := osm.NewClient("test", dir)
	c.Servers, c.Interval = []osm.Server{{URL: srv.URL}}, 0

	_, err := c.Start(t.Context(), osmtest.At(50, 0), 25)
	require.NoError(t, err)

	files, err := filepath.Glob(filepath.Join(dir, "*.json"))
	require.NoError(t, err)
	require.NotEmpty(t, files)

	then := time.Now().Add(-age)
	for _, f := range files {
		require.NoError(t, os.Chtimes(f, then, then))
	}

	return c, &calls, dir
}

func Test_Client_cacheAge(t *testing.T) {
	const day = 24 * time.Hour

	for name, tc := range map[string]struct {
		age    time.Duration
		status int
		calls  int64
	}{
		"younger than 30 days is not asked again":      {29 * day, http.StatusOK, 1},
		"older than 30 days is downloaded again":       {31 * day, http.StatusOK, 2},
		"a stale copy is used when the download fails": {31 * day, http.StatusBadGateway, 2},
	} {
		t.Run(name, func(t *testing.T) {
			c, calls, _ := cached(t, tc.age, tc.status)

			_, err := c.Start(t.Context(), osmtest.At(50, 0), 25)
			require.NoError(t, err)
			require.Equal(t, tc.calls, calls.Load())
		})
	}
}

func Test_Client_cancelledWithStaleCopy(t *testing.T) {
	c, _, _ := cached(t, 31*24*time.Hour, http.StatusOK)
	ctx, cancel := context.WithCancel(t.Context())
	c.HTTP = &http.Client{Transport: cancelling(cancel)}

	_, err := c.Start(ctx, osmtest.At(50, 0), 25)
	require.ErrorIs(t, err, context.Canceled, "a start given up on doesn't fall back to the old copy")
}

// cancelling is a transport whose request is given up on while in flight.
type cancelling context.CancelFunc

func (cancel cancelling) RoundTrip(r *http.Request) (*http.Response, error) {
	cancel()

	return nil, r.Context().Err()
}

func Test_Client(t *testing.T) {
	t.Run("a second walk reads the cache, and requests identify the app", func(t *testing.T) {
		var calls atomic.Int64

		h := osmtest.Handler(road)
		c := osmtest.Client(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			calls.Add(1)

			if r.UserAgent() != "test" || r.URL.Path != "/interpreter" {
				w.WriteHeader(http.StatusForbidden)

				return
			}

			h.ServeHTTP(w, r)
		}))

		for range 2 {
			_, err := c.Start(t.Context(), osmtest.At(50, 0), 25)
			require.NoError(t, err)
		}

		require.Equal(t, int64(1), calls.Load())
	})

	t.Run("a refusal or a failure is not retried at once", func(t *testing.T) {
		for _, status := range []int{http.StatusTooManyRequests, http.StatusBadGateway} {
			var calls atomic.Int64

			c := osmtest.Client(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				calls.Add(1)
				w.WriteHeader(status)
			}))

			for range 3 {
				_, err := c.Start(t.Context(), osmtest.At(50, 0), 25)
				require.ErrorIs(t, err, osm.ErrUnavailable)
			}

			require.Equal(t, int64(1), calls.Load(), status)
		}
	})
}

func Test_Client_Nearby(t *testing.T) {
	origin := osmtest.At(0, 0)

	t.Run("lists the walkable ways passing within the radius", func(t *testing.T) {
		far := osmtest.Way{Nodes: []osmtest.Node{node(10, 0, 250), node(11, 80, 250)}}
		motorway := osmtest.Way{Highway: "motorway", Nodes: []osmtest.Node{node(20, 0, 20), node(21, 80, 20)}}
		// both ends are far off, the middle passes 30 m north
		long := osmtest.Way{Nodes: []osmtest.Node{node(30, 30, -300), node(31, 30, 300)}}
		c := osmtest.Client(t, osmtest.Handler(road, far, motorway, long))

		ways, partial, err := c.Nearby(t.Context(), origin, 100)

		require.NoError(t, err)
		require.False(t, partial)
		require.Len(t, ways, 2)
		require.Len(t, ways[0].Points, 5)
		require.InDelta(t, osmtest.At(40, 0).Lat, ways[0].Points[1].Lat, 1e-9)
		require.Len(t, ways[1].Points, 2)
	})

	t.Run("says which ways are tunnels", func(t *testing.T) {
		tunnel := osmtest.Way{Tags: map[string]string{"tunnel": "yes"}, Nodes: []osmtest.Node{node(10, 0, 20), node(11, 80, 20)}}
		open := osmtest.Way{Tags: map[string]string{"tunnel": "no"}, Nodes: []osmtest.Node{node(20, 0, 40), node(21, 80, 40)}}
		plain := osmtest.Way{Nodes: []osmtest.Node{node(30, 0, 60), node(31, 80, 60)}}
		c := osmtest.Client(t, osmtest.Handler(tunnel, open, plain))

		ways, _, err := c.Nearby(t.Context(), origin, 100)

		require.NoError(t, err)
		require.Len(t, ways, 3)
		require.True(t, ways[0].Tunnel)
		require.False(t, ways[1].Tunnel)
		require.False(t, ways[2].Tunnel)
	})

	t.Run("loads the neighbouring cell only when the radius reaches into it", func(t *testing.T) {
		var calls atomic.Int64

		ways := osmtest.Handler(road)
		c := osmtest.Client(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			calls.Add(1)
			ways.ServeHTTP(w, r)
		}))

		_, _, err := c.Nearby(t.Context(), origin, 100)
		require.NoError(t, err)
		require.Equal(t, int64(1), calls.Load())

		_, _, err = c.Nearby(t.Context(), osmtest.At(500, 0), 100) // the cell ends about 555 m north
		require.NoError(t, err)
		require.Equal(t, int64(2), calls.Load())
	})

	t.Run("lists a way crossing several cells once", func(t *testing.T) {
		c := osmtest.Client(t, osmtest.Handler(road)) // answers every cell with the same way

		ways, _, err := c.Nearby(t.Context(), osmtest.At(400, 0), 500)

		require.NoError(t, err)
		require.Len(t, ways, 1)
	})

	t.Run("fails with no map data", func(t *testing.T) {
		c := osmtest.Client(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusBadGateway)
		}))

		_, _, err := c.Nearby(t.Context(), origin, 400) // several cells: the pause refuses all after the first

		require.ErrorIs(t, err, osm.ErrUnavailable)
		require.ErrorContains(t, err, "status 502")
	})

	t.Run("lists what it has when one cell fails", func(t *testing.T) {
		var calls atomic.Int64

		ok := osmtest.Handler(road)
		c := osmtest.Client(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			calls.Add(1)

			if strings.Contains(r.FormValue("data"), "(51.51,") {
				w.WriteHeader(http.StatusBadGateway)

				return
			}

			ok.ServeHTTP(w, r)
		}))

		ways, partial, err := c.Nearby(t.Context(), osmtest.At(400, 0), 300) // two cells, the north one refused

		require.NoError(t, err)
		require.True(t, partial)
		require.Len(t, ways, 1)
		require.Equal(t, int64(2), calls.Load())
	})

	t.Run("a cell that keeps failing doesn't keep the others from loading", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			north := 0
			ok := osmtest.Handler(osmtest.Way{Nodes: []osmtest.Node{node(1, 400, 0), node(2, 400, 80)}})
			// the south cell, first in line, always fails; the north one fails once
			c := osmtest.MemoryClient(t, func(w http.ResponseWriter, r *http.Request) {
				if !strings.Contains(r.FormValue("data"), "(51.51,") {
					w.WriteHeader(http.StatusBadGateway)

					return
				}

				if north++; north == 1 {
					w.WriteHeader(http.StatusBadGateway)

					return
				}

				ok.ServeHTTP(w, r)
			})

			var (
				ways    []osm.Line
				partial bool
				err     error
			)

			for range 4 { // the view asks again once the pause is over
				ways, partial, err = c.Nearby(t.Context(), osmtest.At(400, 0), 300)

				time.Sleep(11 * time.Second)
			}

			require.NoError(t, err)
			require.True(t, partial)
			require.Len(t, ways, 1)
		})
	})

	t.Run("gives up with the caller, cached cells or not", func(t *testing.T) {
		c := osmtest.Client(t, osmtest.Handler(road))
		_, _, err := c.Nearby(t.Context(), origin, 100) // caches the south cell only
		require.NoError(t, err)

		ctx, cancel := context.WithCancel(t.Context())
		cancel()

		_, _, err = c.Nearby(ctx, osmtest.At(500, 0), 400)

		require.ErrorIs(t, err, context.Canceled)
	})
}

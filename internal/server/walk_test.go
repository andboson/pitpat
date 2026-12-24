package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/andboson/pitpat/internal/config"
	"github.com/andboson/pitpat/internal/elevation"
	"github.com/andboson/pitpat/internal/gpx"
	"github.com/andboson/pitpat/internal/imgcache"
	"github.com/andboson/pitpat/internal/mapillary"
	"github.com/andboson/pitpat/internal/mapillary/mapillarytest"
	"github.com/andboson/pitpat/internal/nominatim"
	"github.com/andboson/pitpat/internal/osm"
	"github.com/andboson/pitpat/internal/osm/osmtest"
	"github.com/andboson/pitpat/internal/walk"
)

// walkEnv is a handler over a road going north (A0-A5, 20 m apart) with a fork east at A2 when branch is set.
type walkEnv struct {
	h          http.Handler
	events     *Events
	dir        string // the saved walks
	geoDown    *atomic.Bool
	groundDown *atomic.Bool
	closeWalks func() // waits for walks being saved
}

func newWalkEnv(t *testing.T, branch bool) walkEnv {
	t.Helper()

	return newEnv(t, branch, "tok", osmtest.Handler(park))
}

// park is a mapped footway going north, 200 m long.
var park = osmtest.Way{Nodes: []osmtest.Node{
	{ID: 1, At: osmtest.At(0, 0)}, {ID: 2, At: osmtest.At(100, 0)}, {ID: 3, At: osmtest.At(200, 0)},
}}

func newEnv(t *testing.T, branch bool, token string, overpass http.Handler) walkEnv {
	t.Helper()

	road := mapillarytest.Line(mapillarytest.Road{Seq: "seqA", Lat: 51.5, North: 1, StepM: 20, N: 6})
	net := [][]mapillary.Image{road}

	if branch {
		net = append(net, mapillarytest.Line(mapillarytest.Road{Seq: "seqB", Lat: road[2].Lat, Lon: road[2].Lon + 5/mapillarytest.MetersPerDeg*1.6, East: 1, StepM: 20, N: 5}))
	}

	images, err := imgcache.New(t.TempDir(), 1<<20, func(context.Context, string) ([]byte, error) { return []byte("jpeg"), nil })
	require.NoError(t, err)

	down := new(atomic.Bool)
	geoSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if down.Load() {
			http.Error(w, "down", http.StatusServiceUnavailable)

			return
		}

		_, _ = w.Write([]byte(`{"display_name":"Test Park"}`))
	}))
	t.Cleanup(geoSrv.Close)

	geo := nominatim.NewClient("test")
	geo.BaseURL = geoSrv.URL
	dir := filepath.Join(t.TempDir(), "walks")

	groundDown := new(atomic.Bool)

	ev := NewEvents()
	h, closeWalks := Handler(ev, config.NewStore("", config.Config{MapillaryToken: token}), mapillarytest.Client(t, net...),
		geo, images, walk.NewHistory(dir), osmtest.Client(t, overpass), slopingGround(t, groundDown))

	t.Cleanup(closeWalks) // before the cache's temp dir goes: prefetching writes there

	return walkEnv{h: h, events: ev, dir: dir, geoDown: down, groundDown: groundDown, closeWalks: closeWalks}
}

// doFrom is a GET from a LAN peer at host.
func (e walkEnv) doFrom(t *testing.T, host, target string) *httptest.ResponseRecorder {
	t.Helper()

	return remoteDo(t, e.h, hostReq{http.MethodGet, target, host, ""})
}

// call is one request to the handler.
type call struct {
	method, target, body string
	mutate               func(*http.Request)
}

func (e walkEnv) do(t *testing.T, c call) *httptest.ResponseRecorder {
	t.Helper()

	req := httptest.NewRequestWithContext(t.Context(), c.method, c.target, strings.NewReader(c.body))
	req.Host = localHost
	req.RemoteAddr = "127.0.0.1:50000"

	if c.mutate != nil {
		c.mutate(req)
	}

	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, req)

	return rec
}

type walkView struct {
	Images []struct {
		ID  string  `json:"id"`
		Lat float64 `json:"lat"`
		Lon float64 `json:"lon"`
	} `json:"images"`
	Junction *struct {
		Index    int `json:"index"`
		Branches []struct {
			Sequence string `json:"sequence"`
		} `json:"branches"`
	} `json:"junction"`
	End bool `json:"end"`
}

func decodeView(t *testing.T, rec *httptest.ResponseRecorder) walkView {
	t.Helper()
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())

	var v walkView
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &v))

	return v
}

func Test_Walk(t *testing.T) {
	t.Run("start reports the junction with its options and a choice before arrival is taken", func(t *testing.T) {
		e := newWalkEnv(t, true)

		v := decodeView(t, e.do(t, call{method: http.MethodPost, target: "/api/walk", body: `{"imageId":"A0"}`}))
		require.NotNil(t, v.Junction)
		require.Equal(t, 2, v.Junction.Index)
		require.Len(t, v.Junction.Branches, 2)

		rec := e.do(t, call{method: http.MethodPost, target: "/api/walk/choice", body: `{"index":2,"branch":"seqB"}`})
		require.Equal(t, http.StatusNoContent, rec.Code)

		v = decodeView(t, e.do(t, call{method: http.MethodGet, target: "/api/walk/path?from=3", body: ""}))
		require.Nil(t, v.Junction)
		require.Equal(t, "B1", v.Images[0].ID)
	})

	t.Run("a choice after arrival is refused", func(t *testing.T) {
		e := newWalkEnv(t, true)
		e.do(t, call{method: http.MethodPost, target: "/api/walk", body: `{"imageId":"A0"}`})
		e.events.setDistance(45)

		rec := e.do(t, call{method: http.MethodPost, target: "/api/walk/choice", body: `{"index":2,"branch":"seqB"}`})
		require.Equal(t, http.StatusConflict, rec.Code)
		require.JSONEq(t, `{"error":"too_late"}`, rec.Body.String())
	})

	t.Run("the end of the road is its own result, not an error", func(t *testing.T) {
		e := newWalkEnv(t, false)
		e.do(t, call{method: http.MethodPost, target: "/api/walk", body: `{"imageId":"A0"}`})
		e.events.setDistance(500)

		v := decodeView(t, e.do(t, call{method: http.MethodGet, target: "/api/walk/path", body: ""}))
		require.True(t, v.End)
		require.Equal(t, "A5", v.Images[len(v.Images)-1].ID)
	})

	t.Run("errors", func(t *testing.T) {
		e := newWalkEnv(t, false)

		for name, tc := range map[string]struct {
			method, target, body string
			code                 int
			errKey               string
		}{
			"no walk yet":      {http.MethodGet, "/api/walk/path", "", http.StatusNotFound, "no_walk"},
			"unknown image":    {http.MethodPost, "/api/walk", `{"imageId":"nope"}`, http.StatusNotFound, "no_imagery"},
			"start needs id":   {http.MethodPost, "/api/walk", `{}`, http.StatusBadRequest, "bad_request"},
			"bad from":         {http.MethodGet, "/api/walk/path?from=-1", "", http.StatusBadRequest, "bad_request"},
			"bad speedup":      {http.MethodGet, "/api/walk/path?speedup=5", "", http.StatusBadRequest, "bad_request"},
			"choice needs one": {http.MethodPost, "/api/walk/choice", `{"index":0}`, http.StatusBadRequest, "bad_request"},
		} {
			t.Run(name, func(t *testing.T) {
				rec := e.do(t, call{method: tc.method, target: tc.target, body: tc.body})
				require.Equal(t, tc.code, rec.Code)
				require.JSONEq(t, `{"error":"`+tc.errKey+`"}`, rec.Body.String())
			})
		}
	})

	t.Run("only loopback hosts and same-origin requests", func(t *testing.T) {
		e := newWalkEnv(t, false)

		for name, mutate := range map[string]func(*http.Request){
			"foreign Origin": func(r *http.Request) { r.Header.Set("Origin", "https://evil.example") },
			"foreign Host": func(r *http.Request) {
				r.Host = "evil.example:8080"
				r.Header.Set("Origin", "http://evil.example:8080")
			},
		} {
			for _, rt := range []struct{ method, target, body string }{
				{http.MethodPost, "/api/walk", `{"imageId":"A0"}`},
				{http.MethodGet, "/api/walk/path", ""},
				{http.MethodPost, "/api/walk/choice", `{"index":2,"branch":"seqB"}`},
				{http.MethodGet, "/api/walks", ""},
				{http.MethodGet, "/api/walks/20261215-100000", ""},
			} {
				t.Run(name+" "+rt.target, func(t *testing.T) {
					require.Equal(t, http.StatusForbidden, e.do(t, call{rt.method, rt.target, rt.body, mutate}).Code)
				})
			}
		}
	})
}

func Test_Walk_lifecycle(t *testing.T) {
	begin := call{method: http.MethodPost, target: "/api/walk", body: `{"imageId":"A0"}`}
	end := call{method: http.MethodPost, target: "/api/walk/end"}
	path := call{method: http.MethodGet, target: "/api/walk/path"}

	t.Run("End ends the walk, and a second End finds none", func(t *testing.T) {
		e := newWalkEnv(t, false)
		require.Equal(t, http.StatusNotFound, e.do(t, end).Code)

		e.do(t, begin)
		require.Equal(t, http.StatusNoContent, e.do(t, end).Code)
		require.Equal(t, http.StatusNotFound, e.do(t, path).Code)
		require.Equal(t, http.StatusNotFound, e.do(t, end).Code)
	})

	t.Run("a walk stopped for the timeout ends, and browsers are told", func(t *testing.T) {
		now := time.Unix(1000, 0)
		clock = func() time.Time { return now }

		t.Cleanup(func() { clock = time.Now })

		e := newWalkEnv(t, false)
		e.do(t, begin)

		e.events.onSpeed(1.5, 0)

		for range int(walk.StopTimeout/time.Second) + 1 { // readings a second apart, as the treadmill sends them
			now = now.Add(time.Second)

			e.events.onSpeed(0, 0)
		}

		require.Equal(t, http.StatusNotFound, e.do(t, path).Code)

		_, snapshot := e.events.subscribe()
		require.Contains(t, string(snapshot[len(snapshot)-1]), `"ended"`)
	})

	t.Run("treadmill readings pause a live walk without ending it, and are ignored with no walk", func(t *testing.T) {
		e := newWalkEnv(t, false)
		e.events.onSpeed(1.5, 0) // no walk yet

		e.do(t, begin)
		e.events.onSpeed(1.5, 0)
		e.events.onSpeed(0, 0)
		require.Equal(t, http.StatusOK, e.do(t, path).Code, "paused, still live")

		e.events.onSpeed(0, 0) // not 5 minutes later
		require.Equal(t, http.StatusOK, e.do(t, path).Code)
	})
}

// walked has the treadmill walk m metres in 20 s of its own time, starting at start.
func (e walkEnv) walked(m uint32, start time.Time) {
	base := e.events.Distance()
	clock = func() time.Time { return start }

	e.events.onSpeed(1.5, 0)
	e.events.setDistance(base + m)

	clock = func() time.Time { return start.Add(20 * time.Second) }

	e.events.onSpeed(1.5, 20*time.Second)
}

type savedWalks struct {
	Walks []walk.Summary `json:"walks"`
}

func (e walkEnv) saved(t *testing.T) []walk.Summary {
	t.Helper()
	e.closeWalks() // saving runs in the background

	rec := e.do(t, call{method: http.MethodGet, target: "/api/walks"})
	require.Equal(t, http.StatusOK, rec.Code)

	var got savedWalks
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &got))

	return got.Walks
}

func Test_Walk_saving(t *testing.T) {
	t0 := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	begin := call{method: http.MethodPost, target: "/api/walk", body: `{"imageId":"A0"}`}
	end := call{method: http.MethodPost, target: "/api/walk/end"}

	t.Cleanup(func() { clock = time.Now })

	t.Run("a walk that moved is saved as GPX and listed, and the file downloads", func(t *testing.T) {
		e := newWalkEnv(t, false)
		e.do(t, begin)
		e.walked(30, t0)
		require.Equal(t, http.StatusNoContent, e.do(t, end).Code)

		all := e.saved(t)
		require.Len(t, all, 1)
		require.Equal(t, "Test Park", all[0].Place)
		require.InDelta(t, 30, all[0].DistanceM, 0)
		require.InDelta(t, 20, all[0].MovingS, 0)
		require.InDelta(t, 5.4, all[0].AvgKmh, 1e-9)

		rec := e.do(t, call{method: http.MethodGet, target: "/api/walks/" + all[0].ID})
		require.Equal(t, http.StatusOK, rec.Code)
		require.Contains(t, rec.Header().Get("Content-Disposition"), all[0].ID+".gpx")
		require.Equal(t, 2, strings.Count(rec.Body.String(), "<trkpt"))
		require.FileExists(t, filepath.Join(e.dir, all[0].ID+".gpx"))
	})

	t.Run("a walk that ended at 0 m writes nothing", func(t *testing.T) {
		e := newWalkEnv(t, false)
		e.do(t, begin)
		e.walked(0, t0)
		e.do(t, end)

		require.Equal(t, http.StatusOK, e.do(t, call{method: http.MethodGet, target: "/api/walks"}).Code)
		require.JSONEq(t, `{"walks":[],"units":""}`, e.do(t, call{method: http.MethodGet, target: "/api/walks"}).Body.String())
		require.Empty(t, e.saved(t))
		require.NoDirExists(t, e.dir)
	})

	t.Run("two walks on one day make two files", func(t *testing.T) {
		e := newWalkEnv(t, false)

		for _, start := range []time.Time{t0, t0.Add(3 * time.Hour)} {
			e.do(t, begin)
			e.walked(30, start)
			e.do(t, end)
		}

		all := e.saved(t)
		require.Len(t, all, 2)
		require.NotEqual(t, all[0].ID, all[1].ID)
		require.True(t, all[0].Start.After(all[1].Start), "newest first")
	})

	t.Run("a start place lookup that fails still saves the walk", func(t *testing.T) {
		e := newWalkEnv(t, false)
		e.geoDown.Store(true)
		e.do(t, begin)
		e.walked(30, t0)
		e.do(t, end)

		all := e.saved(t)
		require.Len(t, all, 1)
		require.Empty(t, all[0].Place)
		require.NotZero(t, all[0].Lat)
	})

	t.Run("a failed save is told to the browsers", func(t *testing.T) {
		e := newWalkEnv(t, false)
		require.NoError(t, os.WriteFile(e.dir, []byte("in the way"), 0o600))

		ch, _ := e.events.subscribe()

		e.do(t, begin)
		e.walked(30, t0)
		e.do(t, end)
		e.closeWalks()

		var got []string
		for len(ch) > 0 {
			got = append(got, string(<-ch))
		}

		require.Contains(t, strings.Join(got, ""), "event: walksave\ndata: \"failed\"")
	})

	t.Run("the GPX route refuses ids that are not saved walks", func(t *testing.T) {
		e := newWalkEnv(t, false)
		e.do(t, begin)
		e.walked(30, t0)
		e.do(t, end)
		e.saved(t)

		for _, id := range []string{"nope", "..%2Findex", "..%2F..%2Fconfig", "index"} {
			rec := e.do(t, call{method: http.MethodGet, target: "/api/walks/" + id})
			require.Equal(t, http.StatusNotFound, rec.Code, id)
		}
	})
}

// A Trail needs no token or map data, goes round lap after lap without an end or a junction at any speed-up and, being
// nowhere on Earth, leaves nothing in the History.
func Test_Walk_trail(t *testing.T) {
	t.Cleanup(func() { clock = time.Now })

	down := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { http.Error(w, "down", http.StatusBadGateway) })
	e := newEnv(t, false, "", down)
	e.geoDown.Store(true)

	rec := e.do(t, call{method: http.MethodPost, target: "/api/walk", body: `{"trail":"lake"}`})
	require.Equal(t, http.StatusOK, rec.Code)

	path := call{method: http.MethodGet, target: "/api/walk/path?from=0&speedup=4"}
	require.Equal(t, http.StatusOK, e.do(t, path).Code)

	// 3900 m along: so near the end of the fourth lap, a junction there would be reported.
	e.walked(975, time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC))

	rec = e.do(t, path)
	require.Equal(t, http.StatusOK, rec.Code)

	var view struct {
		Images   []walk.Step      `json:"images"`
		Junction *json.RawMessage `json:"junction"`
		End      bool             `json:"end"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &view))
	require.Greater(t, view.Images[len(view.Images)-1].CumM, 4000.0, "the path goes on past the walker")
	require.InDelta(t, walk.TrailM(walk.Lake), view.Images[1].CumM, 0, "a step is a lap")
	require.Nil(t, view.Junction)
	require.False(t, view.End)

	require.Equal(t, http.StatusNoContent, e.do(t, call{method: http.MethodPost, target: "/api/walk/end"}).Code)
	require.Empty(t, e.saved(t))
	require.NoDirExists(t, e.dir)
}

// Every trail starts by its name, and an unknown name starts nothing.
func Test_Walk_trailNames(t *testing.T) {
	down := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { http.Error(w, "down", http.StatusBadGateway) })
	e := newEnv(t, false, "", down)
	e.geoDown.Store(true)

	for _, name := range []string{"lake", "canyon"} {
		rec := e.do(t, call{method: http.MethodPost, target: "/api/walk", body: `{"trail":"` + name + `"}`})
		require.Equal(t, http.StatusOK, rec.Code, name)
		require.Contains(t, rec.Body.String(), `"cumM":1000`, name) // a lap of that trail
	}

	rec := e.do(t, call{method: http.MethodPost, target: "/api/walk", body: `{"trail":"moon"}`})
	require.Equal(t, http.StatusBadRequest, rec.Code)
	require.Contains(t, rec.Body.String(), "bad_request")
}

// eastOfPark is a start request 10 m east of the footway, with extra fields.
func eastOfPark(extra string) string {
	p := osmtest.At(20, 10)

	return fmt.Sprintf(`{"lat":%f,"lon":%f%s}`, p.Lat, p.Lon, extra)
}

func Test_Walk_generated_starts(t *testing.T) {
	begin := call{method: http.MethodPost, target: "/api/walk", body: eastOfPark("")}
	end := call{method: http.MethodPost, target: "/api/walk/end"}
	path := call{method: http.MethodGet, target: "/api/walk/path"}

	t.Cleanup(func() { clock = time.Now })

	t.Run("no radius means the default one", func(t *testing.T) {
		e := newWalkEnv(t, false)
		decodeView(t, e.do(t, begin))
	})

	t.Run("an image id wins over a point", func(t *testing.T) {
		e := newWalkEnv(t, false)
		v := decodeView(t, e.do(t, call{
			method: http.MethodPost, target: "/api/walk", body: eastOfPark(`,"imageId":"A0"`),
		}))
		require.Equal(t, "A0", v.Images[0].ID)
	})

	t.Run("a new start saves the walk it replaces", func(t *testing.T) {
		e := newWalkEnv(t, false)
		e.do(t, begin)
		e.walked(30, time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC))
		decodeView(t, e.do(t, begin))
		e.do(t, end)

		require.Len(t, e.saved(t), 1)
	})

	t.Run("map data lost mid-walk is reported, and the walk stays live", func(t *testing.T) {
		long := osmtest.Way{Nodes: []osmtest.Node{
			{ID: 1, At: osmtest.At(0, 0)},
			{ID: 2, At: osmtest.At(300, 0)},
			{ID: 3, At: osmtest.At(600, 0)},
			{ID: 4, At: osmtest.At(700, 0)},
		}}
		ways := osmtest.Handler(long)
		e := newEnv(t, false, "", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if strings.Contains(r.FormValue("data"), "(51.51,") {
				w.WriteHeader(http.StatusBadGateway)

				return
			}

			ways.ServeHTTP(w, r)
		}))
		decodeView(t, e.do(t, begin))
		e.events.setDistance(500)

		rec := e.do(t, path)
		require.Equal(t, http.StatusBadGateway, rec.Code)
		require.JSONEq(t, `{"error":"map_unavailable"}`, rec.Body.String())
		require.Equal(t, http.StatusNoContent, e.do(t, end).Code)
	})

	t.Run("a Photo start given up on is not a Mapillary failure", func(t *testing.T) {
		e := newWalkEnv(t, false)
		ctx, cancel := context.WithCancel(t.Context())
		cancel()

		rec := e.do(t, call{
			method: http.MethodPost, target: "/api/walk", body: `{"imageId":"A0"}`,
			mutate: func(r *http.Request) { *r = *r.WithContext(ctx) },
		})
		require.Equal(t, statusClientClosed, rec.Code)
		require.Equal(t, http.StatusNotFound, e.do(t, path).Code, "no walk")
	})
}

func Test_pathFailed_cancelled(t *testing.T) {
	// a download given up on is both unavailable and cancelled: nothing failed
	k := &walks{}

	for name, answer := range map[string]func(http.ResponseWriter){
		"a path load": func(w http.ResponseWriter) {
			k.pathFailed(w, "walk start failed", fmt.Errorf("%w: %w", osm.ErrUnavailable, context.Canceled))
		},
		"a start after a server's error": func(w http.ResponseWriter) {
			k.startFailed(w, errors.Join(osm.ErrServer, context.Canceled))
		},
	} {
		t.Run(name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			answer(rec)

			require.Equal(t, statusClientClosed, rec.Code)
			require.Empty(t, rec.Body.String())
		})
	}
}

func Test_Walk_generated(t *testing.T) {
	// 20 m north of the footway's south end, so the longer way is north
	begin := call{method: http.MethodPost, target: "/api/walk", body: fmt.Sprintf(`{"lat":%f,"lon":%f}`, osmtest.At(20, 0).Lat, osmtest.Lon0)}
	noToken := func(t *testing.T) walkEnv {
		t.Helper()

		return newEnv(t, false, "", osmtest.Handler(park))
	}

	t.Cleanup(func() { clock = time.Now })

	t.Run("starts without a token and is saved as a Generated walk", func(t *testing.T) {
		e := noToken(t)

		v := decodeView(t, e.do(t, begin))
		require.Len(t, v.Images, 3) // the start, then north to the end
		require.Greater(t, v.Images[1].Lat, v.Images[0].Lat)

		e.walked(30, time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC))
		require.Equal(t, http.StatusNoContent, e.do(t, call{method: http.MethodPost, target: "/api/walk/end"}).Code)

		all := e.saved(t)
		require.Len(t, all, 1)
		require.Equal(t, walk.Generated, all[0].Kind)
		require.InDelta(t, 30, all[0].DistanceM, 0)

		rec := e.do(t, call{method: http.MethodGet, target: "/api/walks/" + all[0].ID})
		require.Contains(t, rec.Body.String(), "<trkpt")
	})

	t.Run("distance moves the walker to a junction with branches, and a dead end turns around", func(t *testing.T) {
		side := osmtest.Way{Nodes: []osmtest.Node{park.Nodes[1], {ID: 4, At: osmtest.At(100, 80)}}}
		e := newEnv(t, false, "", osmtest.Handler(park, side))

		v := decodeView(t, e.do(t, begin))
		require.NotNil(t, v.Junction)
		require.Equal(t, 1, v.Junction.Index)
		require.Len(t, v.Junction.Branches, 2)

		choice := fmt.Sprintf(`{"index":1,"branch":%q}`, "4")
		require.Equal(t, http.StatusNoContent, e.do(t, call{method: http.MethodPost, target: "/api/walk/choice", body: choice}).Code)

		e.events.setDistance(100) // past the junction: up the side path to its end, and back

		v = decodeView(t, e.do(t, call{method: http.MethodGet, target: "/api/walk/path"}))
		require.Greater(t, v.Images[2].Lon, v.Images[1].Lon, "took the picked branch")
		require.InDelta(t, v.Images[1].Lon, v.Images[3].Lon, 1e-9, "turned around at its end")
	})

	t.Run("a Photo walk is saved as one", func(t *testing.T) {
		e := newWalkEnv(t, false)
		e.do(t, call{method: http.MethodPost, target: "/api/walk", body: `{"imageId":"A0"}`})
		e.walked(30, time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC))
		e.do(t, call{method: http.MethodPost, target: "/api/walk/end"})

		all := e.saved(t)
		require.Len(t, all, 1)
		require.Equal(t, walk.Photo, all[0].Kind)
	})

	t.Run("a start the browser gave up on leaves no walk", func(t *testing.T) {
		// the way runs into the next cell, which is only fetched to tell which way is longer
		long := osmtest.Way{Nodes: []osmtest.Node{{ID: 1, At: osmtest.At(300, 0)}, {ID: 2, At: osmtest.At(500, 0)}, {ID: 3, At: osmtest.At(600, 0)}}}
		ways := osmtest.Handler(long)
		ctx, cancel := context.WithCancel(t.Context())

		var calls atomic.Int64

		e := newEnv(t, false, "", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if calls.Add(1) > 1 {
				cancel()
			}

			ways.ServeHTTP(w, r)
		}))

		e.do(t, call{
			method: http.MethodPost, target: "/api/walk",
			body:   fmt.Sprintf(`{"lat":%f,"lon":%f}`, osmtest.At(310, 0).Lat, osmtest.Lon0),
			mutate: func(r *http.Request) { *r = *r.WithContext(ctx) },
		})

		require.Equal(t, int64(2), calls.Load())
		require.Equal(t, http.StatusNotFound, e.do(t, call{method: http.MethodGet, target: "/api/walk/path"}).Code, "no walk")
	})

	down := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusBadGateway) })

	t.Run("a server error while the first path is built leaves no walk", func(t *testing.T) {
		// 120 m of path ahead of the start (30 m behind), into the next cell, which the server answers with an error
		long := osmtest.Way{Nodes: []osmtest.Node{{ID: 1, At: osmtest.At(450, 0)}, {ID: 2, At: osmtest.At(500, 0)}, {ID: 3, At: osmtest.At(600, 0)}}}
		ways := osmtest.Handler(long)

		var calls atomic.Int64

		e := newEnv(t, false, "", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if calls.Add(1) > 1 {
				down(w, r)

				return
			}

			ways.ServeHTTP(w, r)
		}))

		rec := e.do(t, call{
			method: http.MethodPost, target: "/api/walk",
			body: fmt.Sprintf(`{"lat":%f,"lon":%f,"radius":25}`, osmtest.At(480, 0).Lat, osmtest.Lon0),
		})

		require.Equal(t, http.StatusBadGateway, rec.Code)
		require.JSONEq(t, `{"error":"map_server_error"}`, rec.Body.String())
		require.Equal(t, http.StatusNotFound, e.do(t, call{method: http.MethodGet, target: "/api/walk/path"}).Code, "no walk")
	})

	for name, tc := range map[string]struct {
		overpass http.Handler
		body     string
		code     int
		errKey   string
	}{
		"no way near the click": {
			osmtest.Handler(park), `{"lat":51.505,"lon":0.008}`, http.StatusNotFound, "no_way",
		},
		"map server error": {down, begin.body, http.StatusBadGateway, "map_server_error"},
		"no map server answers": {
			http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) }),
			begin.body, http.StatusBadGateway, "map_unavailable",
		},
		"latitude out of range": {down, `{"lat":91,"lon":0}`, http.StatusBadRequest, "bad_request"},
		"half a point":          {down, `{"lat":51}`, http.StatusBadRequest, "bad_request"},
		"radius too wide":       {down, `{"lat":51,"lon":0,"radius":5000}`, http.StatusBadRequest, "bad_request"},
		"radius negative":       {down, `{"lat":51,"lon":0,"radius":-1}`, http.StatusBadRequest, "bad_request"},
		"longitude only":        {down, `{"lon":0}`, http.StatusBadRequest, "bad_request"},
		"longitude off the map": {down, `{"lat":0,"lon":181}`, http.StatusBadRequest, "bad_request"},
		"radius too short to reach": {
			osmtest.Handler(park), eastOfPark(`,"radius":5`), http.StatusNotFound, "no_way",
		},
		"photo without a token": {down, `{"imageId":"A0"}`, http.StatusConflict, "no_token"},
	} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t, false, "", tc.overpass)

			rec := e.do(t, call{method: http.MethodPost, target: "/api/walk", body: tc.body})
			require.Equal(t, tc.code, rec.Code)
			require.JSONEq(t, `{"error":"`+tc.errKey+`"}`, rec.Body.String())
			require.Equal(t, http.StatusNotFound, e.do(t, call{method: http.MethodGet, target: "/api/walk/path"}).Code, "no walk")
		})
	}
}

func Test_Walk_generated_pausedServers(t *testing.T) {
	var calls atomic.Int64

	e := newEnv(t, false, "", http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusBadGateway)
	}))
	begin := call{method: http.MethodPost, target: "/api/walk", body: `{"lat":51.505,"lon":0.005}`}

	require.JSONEq(t, `{"error":"map_server_error"}`, e.do(t, begin).Body.String())

	asked := calls.Load()
	require.Positive(t, asked)

	require.JSONEq(t, `{"error":"map_server_error"}`, e.do(t, begin).Body.String())
	require.Equal(t, asked, calls.Load(), "the paused server is not asked again")
}

func Test_Walk_stalledPathLoad(t *testing.T) {
	t.Cleanup(func() { clock = time.Now })

	for name, end := range map[string]bool{"End saves the walk": true, "Close on shutdown": false} {
		t.Run(name, func(t *testing.T) {
			long := osmtest.Way{Nodes: []osmtest.Node{
				{ID: 1, At: osmtest.At(0, 0)},
				{ID: 2, At: osmtest.At(300, 0)},
				{ID: 3, At: osmtest.At(600, 0)},
				{ID: 4, At: osmtest.At(700, 0)},
			}}
			ways := osmtest.Handler(long)
			stalled := make(chan struct{}, 1)
			e := newEnv(t, false, "", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if strings.Contains(r.FormValue("data"), "(51.51,") {
					stalled <- struct{}{}

					<-r.Context().Done() // never answers: only the walk giving up ends this

					return
				}

				ways.ServeHTTP(w, r)
			}))
			decodeView(t, e.do(t, call{method: http.MethodPost, target: "/api/walk", body: eastOfPark("")}))
			e.walked(500, time.Now()) // past the loaded path, and moved, so End saves it

			loaded := make(chan int, 1)

			go func() { loaded <- e.do(t, call{method: http.MethodGet, target: "/api/walk/path"}).Code }()

			<-stalled

			if end {
				require.Equal(t, http.StatusNoContent, e.do(t, call{method: http.MethodPost, target: "/api/walk/end"}).Code)
			}

			closed := make(chan struct{})

			go func() {
				e.closeWalks()
				close(closed)
			}()

			select {
			case <-closed:
			case <-time.After(10 * time.Second):
				require.Fail(t, "closing waits for the stalled path load")
			}

			require.Equal(t, statusClientClosed, <-loaded)

			if end {
				require.Len(t, e.saved(t), 1)
			}
		})
	}
}

func Test_Walk_ways(t *testing.T) {
	get := func(p mapillary.Point) call {
		return call{method: http.MethodGet, target: fmt.Sprintf("/api/walk/ways?lat=%f&lon=%f", p.Lat, p.Lon)}
	}
	at := osmtest.At(0, 0)

	t.Run("lists the ways around the point, without a token", func(t *testing.T) {
		far := osmtest.Way{Nodes: []osmtest.Node{{ID: 8, At: osmtest.At(0, 400)}, {ID: 9, At: osmtest.At(100, 400)}}}
		near := osmtest.Way{Nodes: []osmtest.Node{{ID: 6, At: osmtest.At(0, 200)}, {ID: 7, At: osmtest.At(100, 200)}}}
		e := newEnv(t, false, "", osmtest.Handler(park, near, far))

		rec := e.do(t, get(at))

		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())

		var body struct {
			Ways []struct {
				Points []struct{ Lat, Lon float64 }
				Paved  bool
			}
			Partial bool
		}
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
		require.False(t, body.Partial)
		require.Len(t, body.Ways, 2) // the one 200 m off is within reach, the one 400 m off is not
		require.Len(t, body.Ways[0].Points, 3)
		require.True(t, body.Ways[0].Paved) // a footway
		require.InDelta(t, osmtest.At(200, 0).Lat, body.Ways[0].Points[2].Lat, 1e-6)
		require.Contains(t, rec.Body.String(), `"lat":`) // the names the player reads
	})

	t.Run("no ways there is an empty list", func(t *testing.T) {
		e := newEnv(t, false, "", osmtest.Handler(park))

		rec := e.do(t, get(osmtest.At(0, 500)))

		require.JSONEq(t, `{"ways":[],"partial":false}`, rec.Body.String())
	})

	down := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusBadGateway) })

	t.Run("says when part of the map is missing", func(t *testing.T) {
		ok := osmtest.Handler(park)
		e := newEnv(t, false, "", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if strings.Contains(r.FormValue("data"), "(51.51,") {
				down(w, r)

				return
			}

			ok.ServeHTTP(w, r)
		}))

		rec := e.do(t, get(osmtest.At(400, 0))) // the cell ends about 555 m north

		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		require.Contains(t, rec.Body.String(), `"partial":true`)
	})

	for name, tc := range map[string]struct {
		req    call
		code   int
		errKey string
	}{
		"map data unavailable":  {get(at), http.StatusBadGateway, "map_unavailable"},
		"no point":              {call{method: http.MethodGet, target: "/api/walk/ways"}, http.StatusBadRequest, "bad_request"},
		"latitude out of range": {call{method: http.MethodGet, target: "/api/walk/ways?lat=91&lon=0"}, http.StatusBadRequest, "bad_request"},
		"longitude not a number": {
			call{method: http.MethodGet, target: "/api/walk/ways?lat=0&lon=NaN"}, http.StatusBadRequest, "bad_request",
		},
	} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t, false, "", down)

			rec := e.do(t, tc.req)

			require.Equal(t, tc.code, rec.Code)
			require.JSONEq(t, `{"error":"`+tc.errKey+`"}`, rec.Body.String())
		})
	}

	t.Run("refuses another site", func(t *testing.T) {
		e := newEnv(t, false, "", osmtest.Handler(park))

		for _, mutate := range []func(*http.Request){
			func(r *http.Request) { r.Host = "evil.example" },
			func(r *http.Request) { r.Header.Set("Origin", "https://evil.example") },
		} {
			req := get(at)
			req.mutate = mutate

			require.Equal(t, http.StatusForbidden, e.do(t, req).Code)
		}
	})
}

// slopingGround is an elevation client of a service where the ground rises 10 m a pixel northwards, unless down.
func slopingGround(t *testing.T, down *atomic.Bool) *elevation.Client {
	t.Helper()

	img := image.NewNRGBA(image.Rect(0, 0, 256, 256))
	for i := 0; i < len(img.Pix); i += 4 {
		h := 32768 + 1000 - 10*(i/img.Stride)
		copy(img.Pix[i:], []byte{byte(h / 256), byte(h % 256), 0, 255})
	}

	var tile bytes.Buffer
	require.NoError(t, png.Encode(&tile, img))

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if down.Load() {
			w.WriteHeader(http.StatusServiceUnavailable)

			return
		}

		_, _ = w.Write(tile.Bytes())
	}))
	t.Cleanup(srv.Close)

	c := elevation.NewClient("test", t.TempDir())
	c.BaseURL = srv.URL

	return c
}

// keep saves a walk to the history as one already walked, with its track going through at.
func (e walkEnv) keep(t *testing.T, kind walk.Kind, at ...mapillary.Point) (id string, file []byte) {
	t.Helper()

	start := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)

	pts := make([]gpx.Point, len(at))
	for i, p := range at {
		pts[i] = gpx.Point{Lat: p.Lat, Lon: p.Lon, Time: start.Add(time.Duration(i) * time.Second)}
	}

	require.NoError(t, walk.NewHistory(e.dir).Add(walk.Summary{ID: "old", Kind: kind, Start: start}, pts))

	file, err := os.ReadFile(filepath.Join(e.dir, "old.gpx"))
	require.NoError(t, err)

	return "old", file
}

func Test_Walk_continue(t *testing.T) {
	begin := call{method: http.MethodPost, target: "/api/walk", body: `{"continue":"old"}`}
	end := call{method: http.MethodPost, target: "/api/walk/end"}
	path := call{method: http.MethodGet, target: "/api/walk/path"}
	// north is where the i-th image of newEnv's road is.
	north := func(i float64) mapillary.Point {
		return mapillary.Point{Lat: 51.5 + i*20/mapillarytest.MetersPerDeg}
	}

	t.Cleanup(func() { clock = time.Now })

	for name, tc := range map[string]struct {
		track  []mapillary.Point
		images []string
	}{
		"an old Photo walk going north carries on north":       {[]mapillary.Point{north(1), north(2.1)}, []string{"A2", "A3"}},
		"one going south carries on south":                     {[]mapillary.Point{north(3), north(1.9)}, []string{"A2", "A1"}},
		"one that never left a spot starts as a new walk does": {[]mapillary.Point{north(2), north(2)}, []string{"A2", "A1"}},
		"an end between photos looks further":                  {[]mapillary.Point{north(7), north(8)}, []string{"A5", "A4"}},
	} {
		t.Run(name, func(t *testing.T) {
			e := newWalkEnv(t, false)
			e.keep(t, "", tc.track...)

			v := decodeView(t, e.do(t, begin))
			require.GreaterOrEqual(t, len(v.Images), 2)
			got := []string{v.Images[0].ID, v.Images[1].ID}
			require.Equal(t, tc.images, got)
		})
	}

	// The way runs 200 m north; 50 m up it, south is the shorter way.
	for name, tc := range map[string]struct {
		track []mapillary.Point
		next  float64
	}{
		"a Generated walk going south carries on south": {[]mapillary.Point{osmtest.At(60, 0), osmtest.At(50, 0)}, 0},
		"one going north carries on north":              {[]mapillary.Point{osmtest.At(40, 0), osmtest.At(50, 0)}, 100},
		"one with no direction takes the longer way":    {[]mapillary.Point{osmtest.At(50, 0)}, 100},
	} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t, false, "", osmtest.Handler(park))
			e.keep(t, walk.Generated, tc.track...)

			v := decodeView(t, e.do(t, begin))
			require.InDelta(t, osmtest.At(50, 0).Lat, v.Images[0].Lat, 1e-6)
			require.InDelta(t, osmtest.At(tc.next, 0).Lat, v.Images[1].Lat, 1e-6)
		})
	}

	t.Run("the continued walk is saved as its own entry and the old one is unchanged", func(t *testing.T) {
		e := newWalkEnv(t, false)
		id, file := e.keep(t, "", north(1), north(2))

		decodeView(t, e.do(t, begin))
		e.walked(30, time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC))
		require.Equal(t, http.StatusNoContent, e.do(t, end).Code)

		all := e.saved(t)
		require.Len(t, all, 2)
		require.Equal(t, walk.Photo, all[0].Kind)
		require.Equal(t, id, all[1].ID)
		require.Empty(t, all[1].Kind)
		require.Zero(t, all[1].DistanceM)

		now, err := os.ReadFile(filepath.Join(e.dir, id+".gpx"))
		require.NoError(t, err)
		require.Equal(t, file, now)
	})

	down := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusBadGateway) })

	for name, tc := range map[string]struct {
		kind     walk.Kind
		at       mapillary.Point
		token    string
		overpass http.Handler
		body     string
		code     int
		errKey   string
	}{
		"no token":         {walk.Photo, north(1), "", down, begin.body, http.StatusConflict, "no_token"},
		"no imagery":       {walk.Photo, mapillary.Point{Lat: 10}, "tok", down, begin.body, http.StatusNotFound, "no_imagery"},
		"no way":           {walk.Generated, osmtest.At(20, 500), "", osmtest.Handler(park), begin.body, http.StatusNotFound, "no_way"},
		"map server error": {walk.Generated, osmtest.At(20, 0), "", down, begin.body, http.StatusBadGateway, "map_server_error"},
		"no such walk":     {walk.Photo, north(1), "tok", down, `{"continue":"../old"}`, http.StatusNotFound, "no_walk"},
	} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t, false, tc.token, tc.overpass)
			e.keep(t, tc.kind, tc.at)

			rec := e.do(t, call{method: http.MethodPost, target: "/api/walk", body: tc.body})
			require.Equal(t, tc.code, rec.Code, rec.Body.String())
			require.JSONEq(t, `{"error":"`+tc.errKey+`"}`, rec.Body.String())
			require.Equal(t, http.StatusNotFound, e.do(t, path).Code, "no walk")
		})
	}
}

func Test_Walk_continueFails(t *testing.T) {
	begin := call{method: http.MethodPost, target: "/api/walk", body: `{"continue":"old"}`}
	path := call{method: http.MethodGet, target: "/api/walk/path"}
	at := mapillary.Point{Lat: 51.5}
	noWalk := func(t *testing.T, e walkEnv, code int, errKey string) {
		t.Helper()

		rec := e.do(t, begin)
		require.Equal(t, code, rec.Code, rec.Body.String())
		require.JSONEq(t, `{"error":"`+errKey+`"}`, rec.Body.String())
		require.Equal(t, http.StatusNotFound, e.do(t, path).Code, "no walk")
	}

	for name, tc := range map[string]struct {
		mapillary int
		code      int
		errKey    string
	}{
		"a rejected token":      {http.StatusUnauthorized, http.StatusUnauthorized, "invalid_token"},
		"unreachable Mapillary": {http.StatusBadGateway, http.StatusBadGateway, "unreachable"},
	} {
		t.Run(name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tc.mapillary)
			}))
			t.Cleanup(srv.Close)

			dir := t.TempDir()
			h, closeWalks := Handler(NewEvents(), config.NewStore("", config.Config{MapillaryToken: "tok"}),
				&mapillary.Client{HTTP: srv.Client(), BaseURL: srv.URL}, nil, nil, walk.NewHistory(dir), nil, nil)
			t.Cleanup(closeWalks)

			e := walkEnv{h: h, dir: dir}
			e.keep(t, walk.Photo, at)
			noWalk(t, e, tc.code, tc.errKey)
		})
	}

	t.Run("a Photo walk looks within 50 m first, then 300 m", func(t *testing.T) {
		var radii []float64

		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var west, south, east, north float64

			_, err := fmt.Sscanf(r.URL.Query().Get("bbox"), "%f,%f,%f,%f", &west, &south, &east, &north)
			assert.NoError(t, err)

			radii = append(radii, (north-south)/2*mapillarytest.MetersPerDeg)
			_, _ = w.Write([]byte(`{"data":[]}`))
		}))
		t.Cleanup(srv.Close)

		dir := t.TempDir()
		h, closeWalks := Handler(NewEvents(), config.NewStore("", config.Config{MapillaryToken: "tok"}),
			&mapillary.Client{HTTP: srv.Client(), BaseURL: srv.URL}, nil, nil, walk.NewHistory(dir), nil, nil)
		t.Cleanup(closeWalks)

		e := walkEnv{h: h, dir: dir}
		e.keep(t, walk.Photo, at)
		noWalk(t, e, http.StatusNotFound, "no_imagery")
		require.InDeltaSlice(t, []float64{defaultRadiusM, maxRadiusM}, radii, 1)
	})

	for name, damage := range map[string]func(file string) error{
		"a broken GPX file":  func(file string) error { return os.WriteFile(file, []byte("<gpx"), 0o600) },
		"a missing GPX file": os.Remove,
	} {
		t.Run(name, func(t *testing.T) {
			e := newWalkEnv(t, false)
			id, _ := e.keep(t, walk.Photo, at)
			require.NoError(t, damage(filepath.Join(e.dir, id+".gpx")))
			noWalk(t, e, http.StatusInternalServerError, "internal")
		})
	}
}

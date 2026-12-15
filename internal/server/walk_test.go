package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/andboson/pitpat/internal/config"
	"github.com/andboson/pitpat/internal/imgcache"
	"github.com/andboson/pitpat/internal/mapillary"
	"github.com/andboson/pitpat/internal/mapillary/mapillarytest"
	"github.com/andboson/pitpat/internal/nominatim"
	"github.com/andboson/pitpat/internal/walk"
)

// walkEnv is a handler over a road going north (A0-A5, 20 m apart) with a fork east at A2 when branch is set.
type walkEnv struct {
	h      http.Handler
	events *Events
}

func newWalkEnv(t *testing.T, branch bool) walkEnv {
	t.Helper()

	road := mapillarytest.Line(mapillarytest.Road{Seq: "seqA", Lat: 51.5, North: 1, StepM: 20, N: 6})
	net := [][]mapillary.Image{road}

	if branch {
		net = append(net, mapillarytest.Line(mapillarytest.Road{Seq: "seqB", Lat: road[2].Lat, Lon: road[2].Lon + 5/mapillarytest.MetersPerDeg*1.6, East: 1, StepM: 20, N: 5}))
	}

	images, err := imgcache.New(t.TempDir(), 1<<20, func(context.Context, string) ([]byte, error) { return []byte("jpeg"), nil })
	require.NoError(t, err)

	ev := NewEvents()
	h, closeWalks := Handler(ev, config.NewStore("", config.Config{MapillaryToken: "tok"}), mapillarytest.Client(t, net...),
		nominatim.NewClient("test"), images)

	t.Cleanup(closeWalks) // before the cache's temp dir goes: prefetching writes there

	return walkEnv{h: h, events: ev}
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

	if c.mutate != nil {
		c.mutate(req)
	}

	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, req)

	return rec
}

type walkView struct {
	Images []struct {
		ID string `json:"id"`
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

		e.events.onSpeed(1.5)

		for range int(walk.StopTimeout/time.Second) + 1 { // readings a second apart, as the treadmill sends them
			now = now.Add(time.Second)

			e.events.onSpeed(0)
		}

		require.Equal(t, http.StatusNotFound, e.do(t, path).Code)

		_, snapshot := e.events.subscribe()
		require.Contains(t, string(snapshot[len(snapshot)-1]), `"ended"`)
	})

	t.Run("treadmill readings pause a live walk without ending it, and are ignored with no walk", func(t *testing.T) {
		e := newWalkEnv(t, false)
		e.events.onSpeed(1.5) // no walk yet

		e.do(t, begin)
		e.events.onSpeed(1.5)
		e.events.onSpeed(0)
		require.Equal(t, http.StatusOK, e.do(t, path).Code, "paused, still live")

		e.events.onSpeed(0) // not 5 minutes later
		require.Equal(t, http.StatusOK, e.do(t, path).Code)
	})
}

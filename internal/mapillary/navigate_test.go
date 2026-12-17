package mapillary

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"
)

const testToken = "MLY|secret|token"

// network.json is a hand-made, API-shaped network: seqA runs north (A0-A4) then bends north-east (A5-A7); at A4
// seqB (B0-B8) carries straight on north and seqC (C0-C3) forks north-west and dead-ends at C3.
func newNetworkClient(t *testing.T) *Client {
	t.Helper()

	raw, err := os.ReadFile("testdata/network.json")
	require.NoError(t, err)

	var all struct{ Data []apiImage }
	require.NoError(t, json.Unmarshal(raw, &all))

	return newTestClient(t, networkHandler(all.Data))
}

func networkHandler(all []apiImage) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "OAuth "+testToken || r.URL.Query().Has("access_token") {
			w.WriteHeader(http.StatusForbidden)

			return
		}

		out := serveNetwork(all, r)
		if out == nil {
			w.WriteHeader(http.StatusNotFound)

			return
		}

		_ = json.NewEncoder(w).Encode(out)
	}
}

func serveNetwork(all []apiImage, r *http.Request) any {
	q := r.URL.Query()

	switch {
	case r.URL.Path == "/image_ids":
		return map[string]any{"data": sequenceIDs(all, q.Get("sequence_id"))}
	case r.URL.Path == "/images" && q.Has("image_ids"):
		return map[string]any{"data": imagesWithIDs(all, strings.Split(q.Get("image_ids"), ","))}
	case r.URL.Path == "/images":
		return map[string]any{"data": all} // like a bbox that holds the whole network
	}

	for _, a := range all {
		if "/"+a.ID == r.URL.Path {
			return a
		}
	}

	return nil
}

func sequenceIDs(all []apiImage, seq string) []map[string]string {
	ids := []map[string]string{}

	for _, a := range all {
		if a.Sequence == seq {
			ids = append(ids, map[string]string{"id": a.ID})
		}
	}

	return ids
}

// imagesWithIDs answers in reverse fixture order: callers must restore sequence order themselves.
func imagesWithIDs(all []apiImage, want []string) []apiImage {
	sel := []apiImage{}

	for _, a := range slices.Backward(all) {
		if slices.Contains(want, a.ID) {
			sel = append(sel, a)
		}
	}

	return sel
}

func ids(p *Path) []string {
	out := make([]string, len(p.Images))
	for i, im := range p.Images {
		out[i] = im.ID
	}

	return out
}

// walk drives a Walker over a Path, failing the test on any error.
type walk struct {
	t *testing.T
	w *Walker
	p *Path
}

// to takes steps Next calls; branch applies to the first one only.
func (k walk) to(steps int, branch string) {
	k.t.Helper()

	for range steps {
		_, err := k.w.Next(k.t.Context(), k.p, branch)
		require.NoError(k.t, err)

		branch = ""
	}
}

func Test_Path_Head_firstStep(t *testing.T) {
	// A2 is mid-road: A3 is north of it, A1 south. The camera faces south, and with no heading at all the tie goes to A1.
	for name, tc := range map[string]struct {
		heading float64
		want    string
	}{"north": {0, "A3"}, "south": {180, "A1"}, "nearly north": {30, "A3"}} {
		t.Run(name, func(t *testing.T) {
			w := newNetworkClient(t).NewWalker(testToken)
			p, err := w.Start(t.Context(), "A2")
			require.NoError(t, err)

			p.Head(tc.heading)
			walk{t, w, p}.to(1, "")
			require.Equal(t, []string{"A2", tc.want}, ids(p))
		})
	}
}

func Test_Path_Head_onlyFirstStep(t *testing.T) {
	w := newNetworkClient(t).NewWalker(testToken)
	p, err := w.Start(t.Context(), "A3")
	require.NoError(t, err)

	// 60 is nearer A4, to the north, than A2. At A4 it would take A5, north-east; the way walked goes on to B1.
	p.Head(60)
	walk{t, w, p}.to(2, "")

	require.Equal(t, []string{"A3", "A4", "B1"}, ids(p))
}

func Test_Path_Head_noCompass(t *testing.T) {
	w := newNetworkClient(t).NewWalker(testToken)
	p, err := w.Start(t.Context(), "A2")
	require.NoError(t, err)

	p.Images[0].CompassAngle = nil
	p.Head(0) // with no direction at all the tie goes to A1
	walk{t, w, p}.to(1, "")

	require.Equal(t, []string{"A2", "A3"}, ids(p))
}

func Test_Walker(t *testing.T) {
	ctx := t.Context()

	t.Run("a junction takes the branch closest to straight ahead", func(t *testing.T) {
		w := newNetworkClient(t).NewWalker(testToken)
		p, err := w.Start(ctx, "A0")
		require.NoError(t, err)

		walk{t, w, p}.to(5, "")

		require.Equal(t, []string{"A0", "A1", "A2", "A3", "A4", "B1"}, ids(p))
	})

	t.Run("an explicit branch overrides the straightest one", func(t *testing.T) {
		for branch, want := range map[string]string{"seqC": "C1", "seqA": "A5"} {
			w := newNetworkClient(t).NewWalker(testToken)
			p, err := w.Start(ctx, "A4")
			require.NoError(t, err)

			// A4 is a junction from the start; the previous image is unknown, so heading comes from the camera.
			next, err := w.Next(ctx, p, branch)

			require.NoError(t, err)
			require.Equal(t, want, next.ID)
		}
	})

	t.Run("an unknown branch is ErrNoBranch and leaves the path alone", func(t *testing.T) {
		w := newNetworkClient(t).NewWalker(testToken)
		p, _ := w.Start(ctx, "A0")

		_, err := w.Next(ctx, p, "nope")

		require.ErrorIs(t, err, ErrNoBranch)
		require.Len(t, p.Images, 1)
	})

	t.Run("a dead end turns around and takes another branch at the last junction", func(t *testing.T) {
		w := newNetworkClient(t).NewWalker(testToken)
		p, _ := w.Start(ctx, "A0")

		walk{t, w, p}.to(4, "")     // A1..A4
		walk{t, w, p}.to(1, "seqC") // C1
		walk{t, w, p}.to(2, "")     // C2, C3: the dead end
		walk{t, w, p}.to(3, "")     // turn around: C2, C1, then C0, the unvisited way behind where seqC was entered

		require.Equal(t, []string{"A0", "A1", "A2", "A3", "A4", "C1", "C2", "C3", "C2", "C1", "C0"}, ids(p))

		walk{t, w, p}.to(1, "")

		require.Equal(t, "A5", p.Images[len(p.Images)-1].ID, "an unvisited branch from C0, not seqC again")
	})

	t.Run("reversed marks images walked against capture order", func(t *testing.T) {
		w := newNetworkClient(t).NewWalker(testToken)
		p, _ := w.Start(ctx, "A0")

		walk{t, w, p}.to(4, "")
		walk{t, w, p}.to(1, "seqC")
		walk{t, w, p}.to(2, "")
		walk{t, w, p}.to(3, "")

		var got []bool
		for _, im := range p.Images {
			got = append(got, im.Reversed)
		}

		require.Equal(t, []bool{false, false, false, false, false, false, false, false, true, true, true}, got)
		require.InDelta(t, 307, *p.Images[5].CompassAngle, 0.001)
	})

	t.Run("no other branch anywhere is ErrEndOfPath, and it does not loop", func(t *testing.T) {
		w := newNetworkClient(t).NewWalker(testToken)
		p, _ := w.Start(ctx, "A4")

		// seqA runs into its end at A7; seqB and seqC are never taken, so make them all visited by walking them.
		walk{t, w, p}.to(1, "seqC")
		walk{t, w, p}.to(2, "")
		walk{t, w, p}.to(3, "") // back at A4
		walk{t, w, p}.to(1, "seqB")
		walk{t, w, p}.to(7, "") // B1..: to B8

		// every step visits a new image or retraces a finite path, so this ends; the test timeout catches a loop
		var err error
		for err == nil {
			_, err = w.Next(ctx, p, "")
		}

		require.ErrorIs(t, err, ErrEndOfPath)
	})

	t.Run("a fixture start image gives 200 m of path with cumulative distance", func(t *testing.T) {
		w := newNetworkClient(t).NewWalker(testToken)
		p, _ := w.Start(ctx, "A0")

		require.NoError(t, w.Extend(ctx, p, 200))

		require.GreaterOrEqual(t, p.LengthM(), 200.0)
		require.Zero(t, p.Images[0].CumM)
		require.InDelta(t, 25, p.Images[1].CumM, 0.5)

		for i := 1; i < len(p.Images); i++ {
			require.Greater(t, p.Images[i].CumM, p.Images[i-1].CumM)
		}
	})

	t.Run("the token goes only in the Authorization header and never into errors", func(t *testing.T) {
		var seen []*url.URL

		c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
			seen = append(seen, r.URL)

			w.WriteHeader(http.StatusInternalServerError)
		})

		_, err := c.NewWalker(testToken).Start(ctx, "A0")

		require.ErrorIs(t, err, ErrUnreachable)
		require.NotContains(t, err.Error(), "secret")

		for _, u := range seen {
			require.NotContains(t, u.String(), "secret")
		}
	})
}

func Test_Walker_Fixtures(t *testing.T) {
	ctx := t.Context()

	t.Run("a branch only wins when clearly straighter than the current sequence", func(t *testing.T) {
		// seqS bends off north by 5 or 20 degrees at S1; seqT carries straight on from T0, next to S1.
		for _, tc := range []struct {
			name       string
			bendM, upM float64
			want       string
		}{
			{"5 degrees straighter stays", 2.18, 24.9, "S2"},
			{"20 degrees straighter switches", 8.55, 23.5, "T1"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				at := func(id, seq string, eastM, northM float64) apiImage {
					a := apiImage{ID: id, Sequence: seq}
					a.Geometry.Coordinates = [2]float64{eastM * 1.442e-5, 51.5 + northM*8.993e-6}

					return a
				}
				net := []apiImage{
					at("S0", "seqS", 0, 0), at("S1", "seqS", 0, 25), at("S2", "seqS", tc.bendM, 25+tc.upM),
					at("T0", "seqT", 0.7, 25), at("T1", "seqT", 0, 50),
				}
				w := newTestClient(t, networkHandler(net)).NewWalker(testToken)
				p, _ := w.Start(ctx, "S0")

				walk{t, w, p}.to(2, "")

				require.Equal(t, tc.want, p.Images[2].ID)
			})
		}
	})

	t.Run("a start mid-sequence offers the way behind it at a later dead end", func(t *testing.T) {
		var net []apiImage

		for i := range 5 {
			heading := 0.0
			a := apiImage{ID: fmt.Sprintf("M%d", i), Sequence: "seqM", CompassAngle: &heading}
			a.Geometry.Coordinates = [2]float64{0, 51.5 + float64(i)*2e-4}
			net = append(net, a)
		}

		var near int

		h := networkHandler(net)
		w := newTestClient(t, func(rw http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/images" && !r.URL.Query().Has("image_ids") {
				near++
			}

			h(rw, r)
		}).NewWalker(testToken)
		p, _ := w.Start(ctx, "M2")

		walk{t, w, p}.to(5, "")

		require.Equal(t, 3, near, "one ImagesNear per distinct image: M2, M3, M4")

		require.Equal(t, []string{"M2", "M3", "M4", "M3", "M2", "M1"}, ids(p))
		require.True(t, p.Images[5].Reversed)
	})

	t.Run("a missing heading is not sent as north", func(t *testing.T) {
		b, err := json.Marshal(Image{ID: "x"})

		require.NoError(t, err)
		require.NotContains(t, string(b), "compass_angle")
	})

	t.Run("image ids are escaped in the query", func(t *testing.T) {
		var raw string

		c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
			raw = r.URL.RawQuery

			_, _ = w.Write([]byte(`{"data":[]}`))
		})

		_, err := c.imagesByID(ctx, testToken, []string{"a&b", "c"})

		require.NoError(t, err)
		require.Contains(t, raw, "image_ids=a%26b%2Cc")
	})

	t.Run("a long sequence is fetched in batches and kept in capture order", func(t *testing.T) {
		var long []apiImage

		for i := range 250 {
			a := apiImage{ID: fmt.Sprintf("L%03d", i), Sequence: "seqL"}
			a.Geometry.Coordinates = [2]float64{0, 51.5 + float64(i)*1e-5}
			long = append(long, a)
		}

		var batches []int

		h := networkHandler(long)
		c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
			if q := r.URL.Query(); r.URL.Path == "/images" && q.Has("image_ids") {
				batches = append(batches, len(strings.Split(q.Get("image_ids"), ",")))
			}

			h(w, r)
		})

		got, err := c.SequenceImages(ctx, testToken, "seqL")

		require.NoError(t, err)
		require.Len(t, got, 250)
		require.Equal(t, long[0].ID, got[0].ID)
		require.Equal(t, long[249].ID, got[249].ID)
		require.Equal(t, []int{100, 100, 50}, batches)
	})
}

func Test_ImageBytes(t *testing.T) {
	var cdnAuth atomic.Value

	var srv *httptest.Server

	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/42":
			if r.Header.Get("Authorization") != "OAuth "+testToken || r.URL.Query().Get("fields") != "thumb_2048_url" {
				w.WriteHeader(http.StatusForbidden)

				return
			}

			_, _ = w.Write([]byte(`{"thumb_2048_url":"` + srv.URL + `/cdn/42.jpg","id":"42"}`))
		case "/cdn/42.jpg":
			cdnAuth.Store(r.Header.Get("Authorization"))

			_, _ = w.Write([]byte("jpegbytes"))
		case "/cdn/403.jpg":
			w.WriteHeader(http.StatusForbidden)
		case "/403":
			_, _ = w.Write([]byte(`{"thumb_2048_url":"` + srv.URL + `/cdn/403.jpg"}`))
		case "/7": // exists but has no image
			_, _ = w.Write([]byte(`{"id":"7"}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)

	c := &Client{HTTP: srv.Client(), BaseURL: srv.URL}

	data, err := c.ImageBytes(t.Context(), testToken, "42")
	require.NoError(t, err)
	require.Equal(t, "jpegbytes", string(data))
	require.Empty(t, cdnAuth.Load(), "the CDN must not see the token")

	_, err = c.ImageBytes(t.Context(), testToken, "99")
	require.ErrorIs(t, err, ErrNoImagery)

	_, err = c.ImageBytes(t.Context(), testToken, "7")
	require.ErrorIs(t, err, ErrNoImagery)

	_, err = c.ImageBytes(t.Context(), testToken, "403")
	require.ErrorIs(t, err, ErrUnreachable)
	require.NotErrorIs(t, err, ErrInvalidToken)
}

func Test_Walker_Branches(t *testing.T) {
	ctx := t.Context()

	t.Run("a single way on is no junction", func(t *testing.T) {
		w := newNetworkClient(t).NewWalker(testToken)
		p, _ := w.Start(ctx, "A0")

		got, err := w.Branches(ctx, p)

		require.NoError(t, err)
		require.Nil(t, got)
	})

	t.Run("a junction lists every way on", func(t *testing.T) {
		w := newNetworkClient(t).NewWalker(testToken)
		p, _ := w.Start(ctx, "A0")
		walk{t, w, p}.to(4, "")

		got, err := w.Branches(ctx, p)

		require.NoError(t, err)
		require.Len(t, got, 3)
	})

	t.Run("none while a turn-around is retracing, even where ways lead on", func(t *testing.T) {
		w := newNetworkClient(t).NewWalker(testToken)
		p, _ := w.Start(ctx, "A0")
		walk{t, w, p}.to(4, "") // at the A4 junction

		p.pending = []PathImage{{}} // a retrace step still to hand out

		got, err := w.Branches(ctx, p)

		require.NoError(t, err)
		require.Nil(t, got)
	})
}

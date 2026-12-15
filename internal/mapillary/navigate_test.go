package mapillary

import (
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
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

	return newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "OAuth "+testToken || r.URL.Query().Has("access_token") {
			w.WriteHeader(http.StatusForbidden)

			return
		}

		out := serveNetwork(all.Data, r)
		if out == nil {
			w.WriteHeader(http.StatusNotFound)

			return
		}

		_ = json.NewEncoder(w).Encode(out)
	})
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
		walk{t, w, p}.to(3, "")     // turn around: C2, C1, A4

		require.Equal(t, []string{"A0", "A1", "A2", "A3", "A4", "C1", "C2", "C3", "C2", "C1", "A4"}, ids(p))

		walk{t, w, p}.to(1, "")

		require.Equal(t, "A5", p.Images[len(p.Images)-1].ID, "an unvisited branch, not seqC again")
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
		require.InDelta(t, 307, p.Images[5].CompassAngle, 0.001)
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
		_, _ = w.Next(ctx, p, "")

		var err error
		for range 40 {
			if _, err = w.Next(ctx, p, ""); err != nil {
				break
			}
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

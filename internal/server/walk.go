package server

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/andboson/pitpat/internal/mapillary"
	"github.com/andboson/pitpat/internal/walk"
)

// maxBodyBytes caps the small JSON bodies the walk routes read.
const maxBodyBytes = 4 << 10

// clock tells the time to the walk lifecycle; tests replace it.
var clock = time.Now

// walks serves the live walk: one session at a time, a new start replaces it.
type walks struct {
	start    start
	events   *Events
	prefetch walk.Prefetch

	mu      sync.Mutex
	current *walk.Session
	life    *walk.Lifecycle // of current
	closing sync.WaitGroup  // sessions finish is still closing
}

// Close ends the live walk, if any, and waits for its background prefetching to stop.
func (k *walks) Close() {
	k.closing.Wait()

	k.mu.Lock()
	defer k.mu.Unlock()

	if k.current != nil {
		k.current.Close()
		k.current, k.life = nil, nil
	}
}

// begin answers POST /api/walk {"imageId"}: start a walk at that image and return its first path.
func (k *walks) begin(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ImageID string `json:"imageId"`
	}

	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBodyBytes)).Decode(&body); err != nil || body.ImageID == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "bad_request"})

		return
	}

	token, ok := k.start.token(w)
	if !ok {
		return
	}

	sess, err := walk.NewSession(r.Context(), walk.Config{
		Walker: k.start.mly.NewWalker(token), ImageID: body.ImageID, Distance: k.events.Distance, Prefetch: k.prefetch,
	})
	if errors.Is(err, mapillary.ErrNoImagery) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "no_imagery"})

		return
	}

	if err != nil {
		k.start.mapillaryFailed(w, "walk start failed", err)

		return
	}

	k.mu.Lock()
	old := k.current
	k.current, k.life = sess, &walk.Lifecycle{}
	k.mu.Unlock()

	if old != nil {
		old.Close()
	}

	k.events.setWalk(walk.Waiting)

	k.respond(w, r, sess, 0)
}

// speed feeds a treadmill reading to the live walk and ends it when the lifecycle says so.
func (k *walks) speed(kmh float64) {
	k.mu.Lock()
	life := k.life
	k.mu.Unlock()

	if life == nil {
		return
	}

	before := life.Phase()
	if after := life.Speed(kmh, clock()); after == walk.Ended {
		k.finish(life) // does not wait for the session to wind down: this runs on the events loop
	} else if after != before {
		k.events.setWalk(after)
	}
}

// finish ends the walk life belongs to and tells the browsers; a replaced walk is left alone.
// ponytail: nothing is saved yet; #11 adds the GPX write here.
func (k *walks) finish(life *walk.Lifecycle) {
	k.mu.Lock()
	sess := k.current

	if k.life != life {
		k.mu.Unlock()

		return
	}

	k.current, k.life = nil, nil
	k.mu.Unlock()

	k.events.setWalk(walk.Ended)
	k.closing.Go(sess.Close)
}

// end answers POST /api/walk/end: end the live walk now.
func (k *walks) end(w http.ResponseWriter, _ *http.Request) {
	k.mu.Lock()
	life := k.life
	k.mu.Unlock()

	if life == nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "no_walk"})

		return
	}

	life.End()
	k.finish(life)
	w.WriteHeader(http.StatusNoContent)
}

// path answers GET /api/walk/path?from=N: the path from image N on, extended ahead of the walker.
func (k *walks) path(w http.ResponseWriter, r *http.Request) {
	from := 0

	if raw := r.URL.Query().Get("from"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 0 {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "bad_request"})

			return
		}

		from = n
	}

	sess, ok := k.session(w)
	if !ok {
		return
	}

	k.respond(w, r, sess, from)
}

// choose answers POST /api/walk/choice {"index","branch"}: pick a way at the junction the path waits at.
func (k *walks) choose(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Index  int    `json:"index"`
		Branch string `json:"branch"`
	}

	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBodyBytes)).Decode(&body); err != nil || body.Branch == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "bad_request"})

		return
	}

	sess, ok := k.session(w)
	if !ok {
		return
	}

	switch err := sess.Choose(body.Index, body.Branch); {
	case errors.Is(err, walk.ErrTooLate):
		writeJSON(w, http.StatusConflict, map[string]string{"error": "too_late"})
	case errors.Is(err, walk.ErrNoJunction):
		writeJSON(w, http.StatusConflict, map[string]string{"error": "no_junction"})
	case errors.Is(err, mapillary.ErrNoBranch):
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "no_branch"})
	case err != nil:
		slog.Error("walk choice failed", "err", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "internal"})
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

func (k *walks) session(w http.ResponseWriter) (*walk.Session, bool) {
	k.mu.Lock()
	defer k.mu.Unlock()

	if k.current == nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "no_walk"})
	}

	return k.current, k.current != nil
}

// respond writes the session's view; the end of the road is part of a normal answer ("end": true), not an error.
func (k *walks) respond(w http.ResponseWriter, r *http.Request, sess *walk.Session, from int) {
	view, err := sess.View(r.Context(), from)
	if err != nil {
		k.start.mapillaryFailed(w, "walk path failed", err)

		return
	}

	writeJSON(w, http.StatusOK, view)
}

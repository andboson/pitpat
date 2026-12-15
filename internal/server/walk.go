package server

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"sync"

	"github.com/andboson/pitpat/internal/mapillary"
	"github.com/andboson/pitpat/internal/walk"
)

// maxBodyBytes caps the small JSON bodies the walk routes read.
const maxBodyBytes = 4 << 10

// walks serves the live walk: one session at a time, a new start replaces it.
type walks struct {
	start    start
	events   *Events
	prefetch walk.Prefetch

	mu      sync.Mutex
	current *walk.Session
}

// Close ends the live walk, if any, and waits for its background prefetching to stop.
func (k *walks) Close() {
	k.mu.Lock()
	defer k.mu.Unlock()

	if k.current != nil {
		k.current.Close()
		k.current = nil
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
	k.current = sess
	k.mu.Unlock()

	if old != nil {
		old.Close()
	}

	k.respond(w, r, sess, 0)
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

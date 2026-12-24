package server

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/andboson/pitpat/internal/elevation"
	"github.com/andboson/pitpat/internal/mapillary"
	"github.com/andboson/pitpat/internal/osm"
	"github.com/andboson/pitpat/internal/walk"
)

// maxBodyBytes caps the small JSON bodies the walk routes read.
const maxBodyBytes = 4 << 10

// nearbyM is how far around the walker the ways and land cover are listed for the 3D view; it sees less far than that.
const nearbyM = 250.0

// placeTimeout is how long saving a walk waits for the name of its start.
const placeTimeout = 5 * time.Second

// clock tells the time to the walk lifecycle; tests replace it.
var clock = time.Now

// walks serves the live walk: one session at a time, a new start replaces it.
type walks struct {
	start    start
	events   *Events
	prefetch walk.Prefetch
	paths    *osm.Client
	ground   *elevation.Client
	history  *walk.History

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

// startRequest is where a walk starts: an image (Photo), a point on the map (Generated), the Trail, or the end of a
// saved walk.
type startRequest struct {
	ImageID string   `json:"imageId"`
	Lat     *float64 `json:"lat"`
	Lon     *float64 `json:"lon"`
	Radius  int      `json:"radius"` // meters around the point to look for a way; 0 is the default
	// Trail names the hand-designed trail to start, which needs no place; an unknown name is no start at all.
	Trail string `json:"trail"`
	// Continue is the id of a saved walk to carry on from; it replaces the fields above.
	Continue string `json:"continue"`

	// Heading is the degrees clockwise from north the first step heads: a continued walk sets it, and so does the
	// player to reverse the walk where it is.
	Heading *float64 `json:"heading"`
}

// point reports the requested map point, if the request names a valid one and no image.
func (q startRequest) point() (mapillary.Point, bool) {
	if q.ImageID != "" || q.Lat == nil || q.Lon == nil || !within(*q.Lat, 90) || !within(*q.Lon, 180) ||
		q.Radius < 0 || q.Radius > maxRadiusM {
		return mapillary.Point{}, false
	}

	return mapillary.Point{Lat: *q.Lat, Lon: *q.Lon}, true
}

// valid reports whether the request names a start.
func (q startRequest) valid() bool {
	_, onMap := q.point()

	return q.Trail != "" || q.ImageID != "" || onMap
}

// begin answers POST /api/walk {"imageId"}, {"lat","lon","radius"}, {"trail"} or {"continue"}: start a walk there and
// return its first path.
func (k *walks) begin(w http.ResponseWriter, r *http.Request) {
	var body startRequest

	err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBodyBytes)).Decode(&body)
	if err == nil && body.Continue != "" {
		var ok bool
		if body, ok = k.resume(w, r, body.Continue); !ok {
			return
		}
	}

	if err != nil || !body.valid() {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "bad_request"})

		return
	}

	cfg := walk.Config{Distance: k.events.Distance}

	if k.route(w, r, body, &cfg) {
		k.install(w, r, walk.NewSession(r.Context(), cfg))
	}
}

// route sets the walk's route and kind for what body starts, or answers why it can't and reports false.
func (k *walks) route(w http.ResponseWriter, r *http.Request, body startRequest, cfg *walk.Config) bool {
	if body.Trail != "" {
		t, ok := walk.TrailOf(body.Trail)
		if !ok {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "bad_request"})

			return false
		}

		cfg.Route, cfg.Kind = walk.TrailRoute(t), walk.Trail

		return true
	}

	if _, onMap := body.point(); onMap {
		return k.generated(w, r, body, cfg)
	}

	return k.photo(w, r, body, cfg)
}

// resume turns a saved walk's id into the start at its end, heading the way it was going, or answers why it can't
// and reports false.
func (k *walks) resume(w http.ResponseWriter, r *http.Request, id string) (startRequest, bool) {
	end, err := k.history.End(id)
	if errors.Is(err, walk.ErrNoWalk) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "no_walk"})

		return startRequest{}, false
	}

	if err != nil {
		slog.Error("couldn't read the walk", "id", id, "err", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "internal"})

		return startRequest{}, false
	}

	q := startRequest{Lat: &end.At.Lat, Lon: &end.At.Lon, Heading: end.Heading}
	if end.Kind == walk.Generated {
		return q, true
	}

	token, ok := k.start.token(w)
	if !ok {
		return startRequest{}, false
	}

	var img mapillary.Image

	// A track's end can lie between photos far apart, so look further when none is close.
	for _, radiusM := range []float64{defaultRadiusM, maxRadiusM} {
		img, err = k.start.mly.NearestImage(r.Context(), token, mapillary.NearestQuery{Point: end.At, RadiusM: radiusM})
		if !errors.Is(err, mapillary.ErrNoImagery) {
			break
		}
	}

	if errors.Is(err, mapillary.ErrNoImagery) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "no_imagery"})

		return startRequest{}, false
	}

	if err != nil {
		k.start.mapillaryFailed(w, "walk start failed", err)

		return startRequest{}, false
	}

	return startRequest{ImageID: img.ID, Heading: end.Heading}, true
}

// photo fills cfg with a Photo walk from the image of q, or answers why it can't and reports false.
func (k *walks) photo(w http.ResponseWriter, r *http.Request, q startRequest, cfg *walk.Config) bool {
	token, ok := k.start.token(w)
	if !ok {
		return false
	}

	route, err := walk.PhotoRoute(r.Context(), k.start.mly.NewWalker(token), q.ImageID, q.Heading)
	if errors.Is(err, mapillary.ErrNoImagery) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "no_imagery"})

		return false
	}

	if err != nil {
		k.start.mapillaryFailed(w, "walk start failed", err)

		return false
	}

	cfg.Route, cfg.Kind, cfg.Prefetch = route, walk.Photo, k.prefetch

	return true
}

// generated fills cfg with a Generated walk from near the point of q; no token is needed.
func (k *walks) generated(w http.ResponseWriter, r *http.Request, q startRequest, cfg *walk.Config) bool {
	at, _ := q.point()

	radiusM := float64(cmp.Or(q.Radius, defaultRadiusM))

	var (
		walker *osm.Walker
		err    error
	)

	if q.Heading != nil {
		walker, err = k.paths.StartToward(r.Context(), at, radiusM, *q.Heading)
	} else {
		walker, err = k.paths.Start(r.Context(), at, radiusM)
	}

	if errors.Is(err, osm.ErrNoWay) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "no_way"})

		return false
	}

	if err != nil {
		k.startFailed(w, err)

		return false
	}

	cfg.Route, cfg.Kind = walk.GeneratedRoute(walker), walk.Generated

	return true
}

// install makes sess the live walk once its first path is built, so a failed start leaves no walk behind.
func (k *walks) install(w http.ResponseWriter, r *http.Request, sess *walk.Session) {
	view, err := sess.View(r.Context(), 0)
	if err = cmp.Or(err, r.Context().Err()); err != nil { // a start the browser gave up on must not go live
		sess.Close()
		k.startFailed(w, err)

		return
	}

	k.mu.Lock()
	old := k.current
	k.current, k.life = sess, &walk.Lifecycle{}
	k.mu.Unlock()

	if old != nil { // replaced while live: it still counts as a walk
		k.closing.Go(func() { k.save(old) })
	}

	k.events.setWalk(walk.Waiting)

	writeJSON(w, http.StatusOK, view)
}

// startFailed is pathFailed for a start, which also says when a map server answered and still gave no data.
func (k *walks) startFailed(w http.ResponseWriter, err error) {
	const msg = "walk start failed"

	if errors.Is(err, osm.ErrServer) && !errors.Is(err, context.Canceled) {
		slog.Warn(msg, "err", err)
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": "map_server_error"})

		return
	}

	k.pathFailed(w, msg, err)
}

// pathFailed answers a failure to build a path, from either source.
func (k *walks) pathFailed(w http.ResponseWriter, msg string, err error) {
	if errors.Is(err, osm.ErrUnavailable) && !errors.Is(err, context.Canceled) {
		slog.Warn(msg, "err", err)
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": "map_unavailable"})

		return
	}

	k.start.mapillaryFailed(w, msg, err)
}

// speed feeds a treadmill reading to the live walk and ends it when the lifecycle says so.
func (k *walks) speed(kmh float64, elapsed time.Duration) {
	k.mu.Lock()
	life, sess := k.life, k.current
	k.mu.Unlock()

	if life == nil {
		return
	}

	now := clock()
	before := life.Phase()
	after := life.Speed(kmh, now)

	if after == walk.Ended {
		k.finish(life) // does not wait for the session to wind down: this runs on the events loop

		return
	}

	sess.Tick(now, kmh, elapsed)

	if after != before {
		k.events.setWalk(after)
	}
}

// finish ends the walk life belongs to, tells the browsers and saves it in the background; a replaced walk is left alone.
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
	k.closing.Go(func() { k.save(sess) })
}

// save closes the session, then writes its GPX file and index entry. A walk that never moved is dropped, and so is a
// Trail, which has no real place to save. A failure is logged and told to the browsers; the walk is over either way.
func (k *walks) save(sess *walk.Session) {
	sess.Close() // first: Record would wait behind a path load in flight

	rec := sess.Record()
	if rec.DistanceM <= 0 || len(rec.Points) == 0 || rec.Kind == walk.Trail {
		return
	}

	// A slow or busy lookup leaves the place empty; the page shows the coordinates then.
	ctx, cancel := context.WithTimeout(context.Background(), placeTimeout)
	defer cancel()

	place, err := k.start.geo.Reverse(ctx, rec.Points[0].Lat, rec.Points[0].Lon)
	if err != nil {
		slog.Warn("start place lookup failed, saving without it", "err", err)
	}

	if err := k.history.Add(walk.NewSummary(rec, place), rec.Points); err != nil {
		slog.Error("couldn't save the walk", "err", err)
		k.events.notify("walksave", "failed")
	}
}

// list answers GET /api/walks: the saved walks, newest first, and the units to show them in.
func (k *walks) list(w http.ResponseWriter, _ *http.Request) {
	all, err := k.history.List()
	if err != nil {
		slog.Error("couldn't read the walk history", "err", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "internal"})

		return
	}

	if all == nil {
		all = []walk.Summary{}
	}

	writeJSON(w, http.StatusOK, map[string]any{"walks": all, "units": k.start.store.Get().Units})
}

// kindOf gives the kind of the saved walk id; ok is false for an id the history doesn't hold.
func (k *walks) kindOf(id string) (string, bool) {
	all, err := k.history.List()
	if err != nil {
		return "", false
	}

	for _, s := range all {
		if s.ID == id {
			return string(s.Kind), true
		}
	}

	return "", false
}

// download answers GET /api/walks/{id}: the walk's GPX file.
func (k *walks) download(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")

	data, err := k.history.GPX(id)
	if errors.Is(err, walk.ErrNoWalk) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "no_walk"})

		return
	}

	if err != nil {
		slog.Error("couldn't read the walk", "id", id, "err", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "internal"})

		return
	}

	w.Header().Set("Content-Type", "application/gpx+xml")
	w.Header().Set("Content-Disposition", `attachment; filename="`+id+`.gpx"`)
	_, _ = w.Write(data)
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

// maxSpeedUp is the most the player's view may be sped up by.
const maxSpeedUp = 4

// parseSpeedUp reads a speed-up, 1 when there is none.
func parseSpeedUp(raw string) (float64, bool) {
	if raw == "" {
		return 1, true
	}

	x, err := strconv.ParseFloat(raw, 64)

	return x, err == nil && x >= 1 && x <= maxSpeedUp
}

// path answers GET /api/walk/path?from=N&speedup=X: the path from step N on, extended ahead of the walker, who covers
// it X times (1 to maxSpeedUp, 1 when left out) as fast as the belt runs when the view is sped up.
func (k *walks) path(w http.ResponseWriter, r *http.Request) {
	from := 0

	speedUp, ok := parseSpeedUp(r.URL.Query().Get("speedup"))
	if !ok {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "bad_request"})

		return
	}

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

	sess.SetSpeedUp(speedUp)

	view, err := sess.View(r.Context(), from)
	if err != nil {
		k.pathFailed(w, "walk path failed", err)

		return
	}

	// The end of the road is part of a normal answer ("end": true), not an error.
	writeJSON(w, http.StatusOK, view)
}

// ways answers GET /api/walk/ways?lat=&lon=: the walkable ways around the point, which a Generated walk draws.
func (k *walks) ways(w http.ResponseWriter, r *http.Request) {
	at, ok := parsePoint(r.URL.Query())
	if !ok {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "bad_request"})

		return
	}

	ways, partial, err := k.paths.Nearby(r.Context(), at, nearbyM)
	if err != nil {
		k.pathFailed(w, "map ways failed", err)

		return
	}

	writeJSON(w, http.StatusOK, map[string]any{"ways": ways, "partial": partial})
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

package server

import (
	"context"
	"errors"
	"log/slog"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/andboson/pitpat/internal/config"
	"github.com/andboson/pitpat/internal/imgcache"
	"github.com/andboson/pitpat/internal/mapillary"
	"github.com/andboson/pitpat/internal/nominatim"
)

const (
	// maxTileZoom is the deepest zoom Mapillary serves coverage tiles at; the map overzooms past it.
	maxTileZoom = 14
	// Bounds on the nearest-image search radius in meters; the page sends one that matches its zoom.
	defaultRadiusM = 50
	maxRadiusM     = 300
	// statusClientClosed is nginx's code for a request the client abandoned; net/http has no name for it.
	statusClientClosed = 499
)

// start serves the start screen: place search, coverage tiles and the nearest-image lookup.
type start struct {
	store  *config.Store
	mly    *mapillary.Client
	geo    *nominatim.Client
	images *imgcache.Cache
}

// places answers GET /api/places?q=: Nominatim matches, through the server so the 1 request/s limit holds
// across browser tabs.
func (s start) places(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if q == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "bad_request"})

		return
	}

	places, err := s.geo.Search(r.Context(), q)

	switch {
	case errors.Is(err, context.Canceled):
		w.WriteHeader(statusClientClosed)
	case errors.Is(err, nominatim.ErrBusy):
		w.Header().Set("Retry-After", "3")
		writeJSON(w, http.StatusTooManyRequests, map[string]string{"error": "busy"})
	case err != nil:
		slog.Warn("place search failed", "err", err)
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": "unreachable"})
	default:
		writeJSON(w, http.StatusOK, map[string]any{"places": places})
	}
}

// place answers GET /api/place?lat=&lon=: the name of the place there, "" when Nominatim knows none.
func (s start) place(w http.ResponseWriter, r *http.Request) {
	at, ok := parsePoint(r.URL.Query())
	if !ok {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "bad_request"})

		return
	}

	name, err := s.geo.Reverse(r.Context(), at.Lat, at.Lon)

	switch {
	case errors.Is(err, context.Canceled):
		w.WriteHeader(statusClientClosed)
	case errors.Is(err, nominatim.ErrBusy):
		w.Header().Set("Retry-After", "3")
		writeJSON(w, http.StatusTooManyRequests, map[string]string{"error": "busy"})
	case err != nil:
		slog.Warn("place lookup failed", "err", err)
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": "unreachable"})
	default:
		writeJSON(w, http.StatusOK, map[string]string{"name": name})
	}
}

// tile answers GET /api/tiles/{z}/{x}/{y}: a Mapillary coverage tile fetched with the saved token, so the
// browser never sees it.
func (s start) tile(w http.ResponseWriter, r *http.Request) {
	id, ok := parseTile(r)
	if !ok {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "bad_request"})

		return
	}

	token, ok := s.token(w)
	if !ok {
		return
	}

	data, err := s.mly.Tile(r.Context(), token, id)

	switch {
	case errors.Is(err, mapillary.ErrNoTile):
		w.WriteHeader(http.StatusNotFound)
	case err != nil:
		s.mapillaryFailed(w, "coverage tile failed", err)
	default:
		w.Header().Set("Content-Type", "application/vnd.mapbox-vector-tile")
		w.Header().Set("Cache-Control", "private, max-age=3600")

		if _, err := w.Write(data); err != nil {
			slog.Debug("couldn't write tile", "err", err)
		}
	}
}

// nearest answers GET /api/images/nearest?lat=&lon=&radius=&sequence=: the image closest to a click, preferring
// the clicked sequence's.
func (s start) nearest(w http.ResponseWriter, r *http.Request) {
	q, ok := parseNearest(r)
	if !ok {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "bad_request"})

		return
	}

	token, ok := s.token(w)
	if !ok {
		return
	}

	img, err := s.mly.NearestImage(r.Context(), token, q)

	switch {
	case errors.Is(err, mapillary.ErrNoImagery):
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "no_imagery"})
	case err != nil:
		s.mapillaryFailed(w, "nearest image lookup failed", err)
	default:
		writeJSON(w, http.StatusOK, img)
	}
}

// token returns the saved token, or answers 409 and reports false when there is none.
func (s start) token(w http.ResponseWriter) (string, bool) {
	token := s.store.Get().MapillaryToken
	if token == "" {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "no_token"})
	}

	return token, token != ""
}

// mapillaryFailed answers a failed Mapillary call; err never carries the token or the request URL.
func (s start) mapillaryFailed(w http.ResponseWriter, msg string, err error) {
	if errors.Is(err, context.Canceled) {
		// The browser gave up on the request (a tile aborted by a pan); nothing failed.
		w.WriteHeader(statusClientClosed)

		return
	}

	if errors.Is(err, mapillary.ErrInvalidToken) {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "invalid_token"})

		return
	}

	slog.Warn(msg, "err", err)
	writeJSON(w, http.StatusBadGateway, map[string]string{"error": "unreachable"})
}

func parseNearest(r *http.Request) (mapillary.NearestQuery, bool) {
	v := r.URL.Query()
	lat, latErr := strconv.ParseFloat(v.Get("lat"), 64)
	lon, lonErr := strconv.ParseFloat(v.Get("lon"), 64)
	radius, radiusErr := defaultRadiusM, error(nil)

	if raw := v.Get("radius"); raw != "" {
		radius, radiusErr = strconv.Atoi(raw)
	}

	if latErr != nil || lonErr != nil || radiusErr != nil || !within(lat, 90) || !within(lon, 180) ||
		radius < 1 || radius > maxRadiusM {
		return mapillary.NearestQuery{}, false
	}

	return mapillary.NearestQuery{
		Point:    mapillary.Point{Lat: lat, Lon: lon},
		RadiusM:  float64(radius),
		Sequence: v.Get("sequence"),
	}, true
}

// parsePoint reads the lat and lon parameters, if they name a point on the map.
func parsePoint(v url.Values) (mapillary.Point, bool) {
	lat, latErr := strconv.ParseFloat(v.Get("lat"), 64)
	lon, lonErr := strconv.ParseFloat(v.Get("lon"), 64)

	if latErr != nil || lonErr != nil || !within(lat, 90) || !within(lon, 180) {
		return mapillary.Point{}, false
	}

	return mapillary.Point{Lat: lat, Lon: lon}, true
}

// within reports whether |v| <= limit; unlike a > check it also rejects NaN.
func within(v, limit float64) bool { return math.Abs(v) <= limit }

func parseTile(r *http.Request) (mapillary.TileID, bool) {
	var n [3]int

	for i, key := range []string{"z", "x", "y"} {
		v, err := strconv.Atoi(r.PathValue(key))
		if err != nil {
			return mapillary.TileID{}, false
		}

		n[i] = v
	}

	z, x, y := n[0], n[1], n[2]
	// The unsigned compare also rejects negatives.
	if z < 0 || z > maxTileZoom || uint(x) >= 1<<z || uint(y) >= 1<<z {
		return mapillary.TileID{}, false
	}

	return mapillary.TileID{Z: z, X: x, Y: y}, true
}

// image answers GET /img/{id} from the disk cache, which fetches from Mapillary on a miss.
func (s start) image(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.token(w); !ok {
		return
	}

	data, err := s.images.Get(r.Context(), r.PathValue("id"))

	switch {
	case errors.Is(err, imgcache.ErrBadID):
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "bad_request"})
	case errors.Is(err, mapillary.ErrNoImagery):
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "no_imagery"})
	case err != nil:
		s.mapillaryFailed(w, "image fetch failed", err)
	default:
		w.Header().Set("Content-Type", "image/jpeg")
		w.Header().Set("Cache-Control", "private, max-age=86400")

		if _, err := w.Write(data); err != nil {
			slog.Debug("couldn't write image", "err", err)
		}
	}
}

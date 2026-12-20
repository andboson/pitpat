package server

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"

	"github.com/andboson/pitpat/internal/config"
	"github.com/andboson/pitpat/internal/mapillary"
)

const maxBody = 4 << 10

type settings struct {
	store *config.Store
	mly   *mapillary.Client
}

// status answers GET /api/settings: whether a token is set, never its value, and the units.
func (s settings) status(w http.ResponseWriter, _ *http.Request) {
	cfg := s.store.Get()
	writeJSON(w, http.StatusOK, map[string]any{"mapillaryTokenSet": cfg.MapillaryToken != "", "units": cfg.Units})
}

// saveToken answers PUT /api/settings/token: it validates the token with Mapillary, then saves it.
func (s settings) saveToken(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Token string `json:"token"`
	}

	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody)).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "bad_request"})

		return
	}

	token := strings.TrimSpace(body.Token)
	if token == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_token"})

		return
	}

	switch err := s.mly.ValidateToken(r.Context(), token); {
	case errors.Is(err, mapillary.ErrInvalidToken):
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_token"})

		return
	case err != nil:
		// The error carries the status or network failure, never the token.
		slog.Warn("couldn't validate the mapillary token", "err", err)
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": "unreachable"})

		return
	}

	if err := s.store.SetToken(token); err != nil {
		slog.Error("couldn't save the mapillary token", "err", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "save_failed"})

		return
	}

	w.WriteHeader(http.StatusNoContent)
}

// saveUnits answers PUT /api/settings/units: it saves "metric" or "imperial".
func (s settings) saveUnits(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Units string `json:"units"`
	}

	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody)).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "bad_request"})

		return
	}

	switch err := s.store.SetUnits(body.Units); {
	case errors.Is(err, config.ErrUnknownUnits):
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "bad_request"})

		return
	case err != nil:
		slog.Error("couldn't save the units", "err", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "save_failed"})

		return
	}

	w.WriteHeader(http.StatusNoContent)
}

// localOnly rejects requests that don't come from this machine, whatever Host they claim, whose Host isn't a loopback
// name (DNS rebinding) or whose Origin isn't the page itself (another website driving the user's browser).
func localOnly(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !isLocal(r) || !originMatches(r) {
			http.Error(w, "forbidden", http.StatusForbidden)

			return
		}

		next(w, r)
	}
}

// isLocal is true for a request from a loopback peer that also names a loopback Host: the server listens on every
// interface, so the Host header alone proves nothing.
func isLocal(r *http.Request) bool {
	peer, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return false
	}

	ip, err := netip.ParseAddr(peer)

	return err == nil && ip.Unmap().IsLoopback() && isLoopbackHost(r.Host)
}

func isLoopbackHost(hostport string) bool {
	host, _, err := net.SplitHostPort(hostport)
	if err != nil {
		host = hostport
	}

	if host == "localhost" {
		return true
	}

	ip, err := netip.ParseAddr(strings.Trim(host, "[]"))

	return err == nil && ip.IsLoopback()
}

// originMatches accepts a missing Origin (same-origin GETs and non-browser clients) and otherwise requires the
// page's own http origin: browsers always send Origin on cross-site requests.
func originMatches(r *http.Request) bool {
	origin := r.Header.Get("Origin")
	if origin == "" {
		return true
	}

	u, err := url.Parse(origin)

	return err == nil && u.Scheme == "http" && u.Host == r.Host
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)

	if err := json.NewEncoder(w).Encode(v); err != nil {
		slog.Debug("couldn't write response", "err", err)
	}
}

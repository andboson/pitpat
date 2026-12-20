package server

import (
	"bytes"
	"encoding/json"
	"io/fs"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/andboson/pitpat/internal/config"
	"github.com/andboson/pitpat/internal/mapillary"
	"github.com/andboson/pitpat/internal/nominatim"
)

const (
	localHost   = "127.0.0.1:8080"
	localOrigin = "http://127.0.0.1:8080"
)

// settingsEnv is a handler wired to a temp config file and a fake Mapillary answering with a fixed status.
type settingsEnv struct {
	h        http.Handler
	path     string
	store    *config.Store
	mlyCalls *atomic.Int32
}

func newSettingsEnv(t *testing.T, initialToken string, mapillaryStatus int) settingsEnv {
	t.Helper()

	var calls atomic.Int32

	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		w.WriteHeader(mapillaryStatus)
	}))
	t.Cleanup(fake.Close)

	path := filepath.Join(t.TempDir(), "config.json")
	cfg := config.Default()
	cfg.MapillaryToken = initialToken
	require.NoError(t, cfg.Save(path))

	store := config.NewStore(path, cfg)
	mly := &mapillary.Client{HTTP: fake.Client(), BaseURL: fake.URL}

	h, _ := Handler(NewEvents(), store, mly, nominatim.NewClient("test"), nil, nil, nil, nil)

	return settingsEnv{h: h, path: path, store: store, mlyCalls: &calls}
}

func (e settingsEnv) do(t *testing.T, method, body string, mutate func(*http.Request)) *httptest.ResponseRecorder {
	t.Helper()

	target := "/api/settings"
	if method == http.MethodPut {
		target += "/token"
	}

	req := httptest.NewRequestWithContext(t.Context(), method, target, strings.NewReader(body))
	req.Host = localHost
	req.RemoteAddr = "127.0.0.1:50000"

	if method != http.MethodGet {
		req.Header.Set("Origin", localOrigin)
	}

	if mutate != nil {
		mutate(req)
	}

	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, req)

	return rec
}

// putUnits sends PUT /api/settings/units with body.
func (e settingsEnv) putUnits(t *testing.T, body string, mutate func(*http.Request)) *httptest.ResponseRecorder {
	t.Helper()

	req := httptest.NewRequestWithContext(t.Context(), http.MethodPut, "/api/settings/units", strings.NewReader(body))
	req.Host = localHost
	req.RemoteAddr = "127.0.0.1:50000"
	req.Header.Set("Origin", localOrigin)

	if mutate != nil {
		mutate(req)
	}

	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, req)

	return rec
}

func (e settingsEnv) savedToken(t *testing.T) string {
	t.Helper()

	cfg, err := config.Load(e.path)
	require.NoError(t, err)

	return cfg.MapillaryToken
}

func Test_Settings_status(t *testing.T) {
	t.Run("no token reports false", func(t *testing.T) {
		rec := newSettingsEnv(t, "", http.StatusOK).do(t, http.MethodGet, "", nil)

		require.Equal(t, http.StatusOK, rec.Code)
		require.JSONEq(t, `{"mapillaryTokenSet":false,"units":"metric"}`, rec.Body.String())
		require.Equal(t, "application/json", rec.Header().Get("Content-Type"))
	})

	t.Run("token reports true and never the value", func(t *testing.T) {
		rec := newSettingsEnv(t, "stored-secret", http.StatusOK).do(t, http.MethodGet, "", nil)

		require.JSONEq(t, `{"mapillaryTokenSet":true,"units":"metric"}`, rec.Body.String())
		require.NotContains(t, rec.Body.String(), "stored-secret")
	})
}

func Test_Settings_saveToken(t *testing.T) {
	put := func(e settingsEnv, token string) *httptest.ResponseRecorder {
		body, err := json.Marshal(map[string]string{"token": token})
		require.NoError(t, err)

		return e.do(t, http.MethodPut, string(body), nil)
	}

	t.Run("valid token is saved with 0600 and used without a restart", func(t *testing.T) {
		e := newSettingsEnv(t, "", http.StatusOK)

		rec := put(e, "  new-token \n")

		require.Equal(t, http.StatusNoContent, rec.Code)
		require.Equal(t, "new-token", e.savedToken(t))
		require.Equal(t, "new-token", e.store.Get().MapillaryToken)
		require.JSONEq(t, `{"mapillaryTokenSet":true,"units":"metric"}`,
			e.do(t, http.MethodGet, "", nil).Body.String())

		if runtime.GOOS != "windows" {
			info, err := os.Stat(e.path)
			require.NoError(t, err)
			require.Equal(t, fs.FileMode(0o600), info.Mode().Perm())
		}
	})

	t.Run("invalid token is reported and nothing is saved", func(t *testing.T) {
		e := newSettingsEnv(t, "", http.StatusUnauthorized)

		rec := put(e, "bad")

		require.Equal(t, http.StatusBadRequest, rec.Code)
		require.JSONEq(t, `{"error":"invalid_token"}`, rec.Body.String())
		require.Equal(t, "application/json", rec.Header().Get("Content-Type"))
		require.Empty(t, e.savedToken(t))
		require.Empty(t, e.store.Get().MapillaryToken)
	})

	t.Run("unreachable Mapillary is a distinct error and nothing is saved", func(t *testing.T) {
		e := newSettingsEnv(t, "", http.StatusServiceUnavailable)

		rec := put(e, "tok")

		require.Equal(t, http.StatusBadGateway, rec.Code)
		require.JSONEq(t, `{"error":"unreachable"}`, rec.Body.String())
		require.Empty(t, e.savedToken(t))
	})

	t.Run("a failed replacement keeps the old token", func(t *testing.T) {
		e := newSettingsEnv(t, "old-token", http.StatusUnauthorized)

		require.Equal(t, http.StatusBadRequest, put(e, "new").Code)
		require.Equal(t, "old-token", e.savedToken(t))
		require.Equal(t, "old-token", e.store.Get().MapillaryToken)
	})

	t.Run("empty token is invalid without calling Mapillary", func(t *testing.T) {
		e := newSettingsEnv(t, "", http.StatusOK)

		rec := put(e, "   ")

		require.Equal(t, http.StatusBadRequest, rec.Code)
		require.JSONEq(t, `{"error":"invalid_token"}`, rec.Body.String())
		require.Zero(t, e.mlyCalls.Load())
	})

	t.Run("malformed body is a bad request", func(t *testing.T) {
		e := newSettingsEnv(t, "", http.StatusOK)

		rec := e.do(t, http.MethodPut, `{`, nil)

		require.Equal(t, http.StatusBadRequest, rec.Code)
		require.Zero(t, e.mlyCalls.Load())
	})

	t.Run("a body over the size limit is a bad request without calling Mapillary", func(t *testing.T) {
		e := newSettingsEnv(t, "", http.StatusOK)

		rec := e.do(t, http.MethodPut, `{"token":"`+strings.Repeat("a", maxBody)+`"}`, nil)

		require.Equal(t, http.StatusBadRequest, rec.Code)
		require.JSONEq(t, `{"error":"bad_request"}`, rec.Body.String())
		require.Zero(t, e.mlyCalls.Load())
	})

	t.Run("a config that can't be written is a server error and keeps the old token", func(t *testing.T) {
		e := newSettingsEnv(t, "old-token", http.StatusOK)
		require.NoError(t, os.Mkdir(e.path+".tmp", 0o700)) // blocks Save's temp file

		rec := put(e, "new")

		require.Equal(t, http.StatusInternalServerError, rec.Code)
		require.Equal(t, "old-token", e.store.Get().MapillaryToken)
	})
}

func Test_Settings_rejectsForeignRequests(t *testing.T) {
	tests := map[string]func(*http.Request){
		"foreign Origin":                func(r *http.Request) { r.Header.Set("Origin", "https://evil.example") },
		"https Origin on the same host": func(r *http.Request) { r.Header.Set("Origin", "https://127.0.0.1:8080") },
		"Origin on another port": func(r *http.Request) {
			r.Header.Set("Origin", "http://127.0.0.1:9999")
		},
		"null Origin": func(r *http.Request) { r.Header.Set("Origin", "null") },
		"private IPv4 Host with port": func(r *http.Request) {
			r.Host = "192.168.1.5:8080"
			r.Header.Set("Origin", "http://192.168.1.5:8080")
		},
		"private IPv4 Host without port": func(r *http.Request) {
			r.Host = "10.0.0.1"
			r.Header.Set("Origin", "http://10.0.0.1")
		},
		"foreign Host (DNS rebinding)": func(r *http.Request) {
			r.Host = "evil.example:8080"
			r.Header.Set("Origin", "http://evil.example:8080")
		},
	}

	for name, mutate := range tests {
		t.Run(name, func(t *testing.T) {
			e := newSettingsEnv(t, "old-token", http.StatusOK)

			rec := e.do(t, http.MethodPut, `{"token":"attacker"}`, mutate)

			require.Equal(t, http.StatusForbidden, rec.Code)
			require.Equal(t, "old-token", e.savedToken(t))
			require.Zero(t, e.mlyCalls.Load())
		})
	}

	t.Run("status with a foreign Host is rejected too", func(t *testing.T) {
		e := newSettingsEnv(t, "old-token", http.StatusOK)

		rec := e.do(t, http.MethodGet, "", func(r *http.Request) { r.Host = "evil.example" })

		require.Equal(t, http.StatusForbidden, rec.Code)
	})

	t.Run("localhost and ::1 are accepted", func(t *testing.T) {
		for _, host := range []string{"localhost:8080", "[::1]:8080", "[::1]"} {
			e := newSettingsEnv(t, "", http.StatusOK)

			rec := e.do(t, http.MethodPut, `{"token":"tok"}`, func(r *http.Request) {
				r.Host = host
				r.Header.Set("Origin", "http://"+host)
			})

			require.Equal(t, http.StatusNoContent, rec.Code, host)
		}
	})
}

func Test_Settings_neverLogsTheToken(t *testing.T) {
	var logs bytes.Buffer

	old := slog.Default()

	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(old) })

	for _, status := range []int{http.StatusOK, http.StatusUnauthorized, http.StatusServiceUnavailable} {
		e := newSettingsEnv(t, "", status)
		e.do(t, http.MethodPut, `{"token":"super-secret-token"}`, nil)
	}

	blocked := newSettingsEnv(t, "", http.StatusOK)
	require.NoError(t, os.Mkdir(blocked.path+".tmp", 0o700))
	blocked.do(t, http.MethodPut, `{"token":"super-secret-token"}`, nil)

	require.NotEmpty(t, logs.String(), "the failed save should be logged")
	require.NotContains(t, logs.String(), "super-secret-token")
}

func Test_Settings_saveUnits(t *testing.T) {
	t.Run("saves through the store and a reloaded config returns it", func(t *testing.T) {
		e := newSettingsEnv(t, "tok", http.StatusOK)

		rec := e.putUnits(t, `{"units":"imperial"}`, nil)

		require.Equal(t, http.StatusNoContent, rec.Code)

		cfg, err := config.Load(e.path)
		require.NoError(t, err)
		require.Equal(t, config.UnitsImperial, cfg.Units)
		require.Equal(t, "tok", cfg.MapillaryToken)
		require.JSONEq(t, `{"mapillaryTokenSet":true,"units":"imperial"}`, e.do(t, http.MethodGet, "", nil).Body.String())
	})

	t.Run("invalid or malformed input is a bad request and saves nothing", func(t *testing.T) {
		e := newSettingsEnv(t, "", http.StatusOK)

		for _, body := range []string{`{"units":"furlongs"}`, `{"units":""}`, `{}`, `nope`} {
			rec := e.putUnits(t, body, nil)

			require.Equal(t, http.StatusBadRequest, rec.Code, body)
		}

		cfg, err := config.Load(e.path)
		require.NoError(t, err)
		require.Equal(t, config.UnitsMetric, cfg.Units)
	})

	t.Run("foreign requests are rejected", func(t *testing.T) {
		e := newSettingsEnv(t, "", http.StatusOK)

		rec := e.putUnits(t, `{"units":"imperial"}`,
			func(r *http.Request) { r.Header.Set("Origin", "https://evil.example") })

		require.Equal(t, http.StatusForbidden, rec.Code)
		require.Equal(t, config.UnitsMetric, e.store.Get().Units)
	})

	t.Run("a config that can't be written is a server error", func(t *testing.T) {
		e := newSettingsEnv(t, "", http.StatusOK)
		require.NoError(t, os.Mkdir(e.path+".tmp", 0o700))

		rec := e.putUnits(t, `{"units":"imperial"}`, nil)

		require.Equal(t, http.StatusInternalServerError, rec.Code)
		require.Equal(t, config.UnitsMetric, e.store.Get().Units)
	})
}

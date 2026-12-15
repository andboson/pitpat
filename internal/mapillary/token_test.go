package mapillary

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func Test_Client_ValidateToken(t *testing.T) {
	serve := func(t *testing.T, h http.HandlerFunc) *Client {
		t.Helper()

		srv := httptest.NewServer(h)
		t.Cleanup(srv.Close)

		return &Client{HTTP: &http.Client{Timeout: 200 * time.Millisecond}, BaseURL: srv.URL}
	}
	status := func(code int) http.HandlerFunc {
		return func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(code) }
	}

	t.Run("valid token passes and is sent as an OAuth header, not in the URL", func(t *testing.T) {
		c := serve(t, func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") != "OAuth good-token" || r.URL.RawQuery == "" ||
				r.URL.Query().Has("access_token") {
				w.WriteHeader(http.StatusUnauthorized)

				return
			}

			_, _ = w.Write([]byte(`{"data":[]}`))
		})

		require.NoError(t, c.ValidateToken(t.Context(), "good-token"))
	})

	for _, code := range []int{http.StatusBadRequest, http.StatusUnauthorized, http.StatusForbidden} {
		t.Run(http.StatusText(code)+" is an invalid token", func(t *testing.T) {
			err := serve(t, status(code)).ValidateToken(t.Context(), "bad")

			require.ErrorIs(t, err, ErrInvalidToken)
			require.NotErrorIs(t, err, ErrUnreachable)
		})
	}

	for _, code := range []int{http.StatusInternalServerError, http.StatusBadGateway, http.StatusTooManyRequests} {
		t.Run(http.StatusText(code)+" is unreachable", func(t *testing.T) {
			err := serve(t, status(code)).ValidateToken(t.Context(), "tok")

			require.ErrorIs(t, err, ErrUnreachable)
			require.NotErrorIs(t, err, ErrInvalidToken)
		})
	}

	t.Run("timeout is unreachable", func(t *testing.T) {
		// The handler returns once the client gives up and hangs up.
		err := serve(t, func(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() }).
			ValidateToken(t.Context(), "tok")

		require.ErrorIs(t, err, ErrUnreachable)
	})

	t.Run("connection failure is unreachable and does not leak the token", func(t *testing.T) {
		srv := httptest.NewServer(nil)
		url := srv.URL
		srv.Close()

		err := (&Client{HTTP: http.DefaultClient, BaseURL: url}).ValidateToken(t.Context(), "secret-token")

		require.ErrorIs(t, err, ErrUnreachable)
		require.NotContains(t, err.Error(), "secret-token")
	})
}

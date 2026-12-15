package mapillary

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"
)

func Test_Client_ValidateToken(t *testing.T) {
	serve := func(t *testing.T, h http.HandlerFunc) *Client {
		t.Helper()

		srv := httptest.NewServer(h)
		t.Cleanup(srv.Close)

		return &Client{HTTP: &http.Client{}, BaseURL: srv.URL}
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

	t.Run("only 2xx is success", func(t *testing.T) {
		for code, want := range map[int]error{199: ErrUnreachable, 200: nil, 204: nil, 299: nil, 300: ErrUnreachable} {
			c := &Client{HTTP: &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
				return &http.Response{StatusCode: code, Body: http.NoBody}, nil
			})}, BaseURL: "http://mapillary.test"}

			err := c.ValidateToken(t.Context(), "tok")

			if want == nil {
				require.NoError(t, err, code)
			} else {
				require.ErrorIs(t, err, want, code)
			}
		}
	})

	t.Run("a zero HTTP client falls back to the default instead of panicking", func(t *testing.T) {
		srv := httptest.NewServer(status(http.StatusOK))
		t.Cleanup(srv.Close)

		require.NoError(t, (&Client{BaseURL: srv.URL}).ValidateToken(t.Context(), "tok"))
	})

	t.Run("an unusable base URL is unreachable", func(t *testing.T) {
		err := (&Client{HTTP: &http.Client{}, BaseURL: "http://bad\x7fhost"}).ValidateToken(t.Context(), "tok")

		require.ErrorIs(t, err, ErrUnreachable)
	})

	t.Run("a cancelled request is unreachable", func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		cancel()

		err := serve(t, status(http.StatusOK)).ValidateToken(ctx, "tok")

		require.ErrorIs(t, err, ErrUnreachable)
	})

	t.Run("a token with a control character is invalid and never sent", func(t *testing.T) {
		var calls atomic.Int32

		c := serve(t, func(w http.ResponseWriter, _ *http.Request) { calls.Add(1); w.WriteHeader(http.StatusOK) })

		err := c.ValidateToken(t.Context(), "bad\ntoken")

		require.ErrorIs(t, err, ErrInvalidToken)
		require.NotErrorIs(t, err, ErrUnreachable)
		require.Zero(t, calls.Load())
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

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

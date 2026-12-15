package mapillary

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func newTestClient(t *testing.T, h http.HandlerFunc) *Client {
	t.Helper()

	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)

	return &Client{HTTP: srv.Client(), BaseURL: srv.URL, TileURL: srv.URL}
}

func Test_Client_Tile(t *testing.T) {
	t.Run("fetches the tile path with the token", func(t *testing.T) {
		var gotPath, gotToken string

		c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
			gotPath, gotToken = r.URL.Path, r.URL.Query().Get("access_token")

			_, _ = w.Write([]byte("tile-bytes"))
		})

		data, err := c.Tile(t.Context(), "MLY|1|abc", TileID{Z: 14, X: 8186, Y: 5448})

		require.NoError(t, err)
		require.Equal(t, "tile-bytes", string(data))
		require.Equal(t, "/maps/vtp/mly1_public/2/14/8186/5448", gotPath)
		require.Equal(t, "MLY|1|abc", gotToken)
	})

	t.Run("404 is ErrNoTile", func(t *testing.T) {
		c := newTestClient(t, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNotFound) })

		_, err := c.Tile(t.Context(), "tok", TileID{})

		require.ErrorIs(t, err, ErrNoTile)
	})

	t.Run("a rejected token is ErrInvalidToken", func(t *testing.T) {
		c := newTestClient(t, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusForbidden) })

		_, err := c.Tile(t.Context(), "tok", TileID{})

		require.ErrorIs(t, err, ErrInvalidToken)
	})

	t.Run("a 400 about the token is ErrInvalidToken", func(t *testing.T) {
		c := newTestClient(t, func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusBadRequest)

			_, _ = w.Write([]byte(`{"error":{"message":"Invalid OAuth access token.","type":"OAuthException","code":190}}`))
		})

		_, err := c.Tile(t.Context(), "tok", TileID{})

		require.ErrorIs(t, err, ErrInvalidToken)
	})

	t.Run("any other 400 is ErrRejected, not a bad token", func(t *testing.T) {
		for _, body := range []string{"", "<html>", `{"error":{"type":"GraphMethodException"}}`} {
			c := newTestClient(t, func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(http.StatusBadRequest)

				_, _ = w.Write([]byte(body))
			})

			_, err := c.Tile(t.Context(), "tok", TileID{})

			require.ErrorIs(t, err, ErrRejected, body)
			require.NotErrorIs(t, err, ErrInvalidToken, body)
		}
	})

	t.Run("a transport failure is ErrUnreachable and its error never holds the token or URL", func(t *testing.T) {
		c := &Client{HTTP: &http.Client{}, TileURL: "http://127.0.0.1:1"}

		_, err := c.Tile(t.Context(), "secret-token", TileID{Z: 1})

		require.ErrorIs(t, err, ErrUnreachable)
		require.NotContains(t, err.Error(), "secret-token")
		require.NotContains(t, err.Error(), "127.0.0.1:1/maps")
	})
}

func Test_Client_NearestImage(t *testing.T) {
	const body = `{"data":[
		{"id":"far","sequence":"s1","geometry":{"type":"Point","coordinates":[2.3005,48.8588]}},
		{"id":"near-s1","sequence":"s1","geometry":{"type":"Point","coordinates":[2.3001,48.8588]}},
		{"id":"nearest-s2","sequence":"s2","geometry":{"type":"Point","coordinates":[2.30002,48.8588]}},
		{"id":"outside","sequence":"s3","geometry":{"type":"Point","coordinates":[2.4,48.8588]}}]}`

	serve := func(t *testing.T, response string) *Client {
		t.Helper()

		return newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") != "OAuth tok" || r.URL.Query().Get("bbox") == "" {
				w.WriteHeader(http.StatusBadRequest)

				return
			}

			_, _ = w.Write([]byte(response))
		})
	}
	click := Point{Lat: 48.8588, Lon: 2.3}

	t.Run("returns the closest image within the radius", func(t *testing.T) {
		img, err := serve(t, body).NearestImage(t.Context(), "tok", NearestQuery{Point: click, RadiusM: 100, Sequence: ""})

		require.NoError(t, err)
		require.Equal(t, "nearest-s2", img.ID)
		require.Equal(t, "s2", img.Sequence)
		require.InDelta(t, 2.30002, img.Lon, 1e-9)
		require.InDelta(t, 48.8588, img.Lat, 1e-9)
	})

	t.Run("prefers the clicked sequence even when another image is closer", func(t *testing.T) {
		img, err := serve(t, body).NearestImage(t.Context(), "tok", NearestQuery{Point: click, RadiusM: 100, Sequence: "s1"})

		require.NoError(t, err)
		require.Equal(t, "near-s1", img.ID)
	})

	t.Run("falls back to the closest when the sequence has no image in range", func(t *testing.T) {
		img, err := serve(t, body).NearestImage(t.Context(), "tok", NearestQuery{Point: click, RadiusM: 100, Sequence: "elsewhere"})

		require.NoError(t, err)
		require.Equal(t, "nearest-s2", img.ID)
	})

	t.Run("images beyond the radius, or none at all, is ErrNoImagery", func(t *testing.T) {
		_, err := serve(t, body).NearestImage(t.Context(), "tok", NearestQuery{Point: Point{Lat: 10, Lon: 10}, RadiusM: 100, Sequence: ""})
		require.ErrorIs(t, err, ErrNoImagery)

		_, err = serve(t, `{"data":[]}`).NearestImage(t.Context(), "tok", NearestQuery{Point: click, RadiusM: 100, Sequence: ""})
		require.ErrorIs(t, err, ErrNoImagery)
	})

	t.Run("asks for a box around the click sized by the radius", func(t *testing.T) {
		var bbox string

		c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
			bbox = r.URL.Query().Get("bbox")

			_, _ = w.Write([]byte(`{"data":[]}`))
		})

		_, _ = c.NearestImage(t.Context(), "tok", NearestQuery{Point: Point{Lat: 0, Lon: 0}, RadiusM: 111.32, Sequence: ""})

		require.Equal(t, "-0.001000,-0.001000,0.001000,0.001000", bbox)
	})

	t.Run("bad token, outage and garbage are told apart", func(t *testing.T) {
		status := func(code int) *Client {
			return newTestClient(t, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(code) })
		}

		_, err := status(http.StatusUnauthorized).NearestImage(t.Context(), "tok", NearestQuery{Point: click, RadiusM: 50, Sequence: ""})
		require.ErrorIs(t, err, ErrInvalidToken)

		_, err = status(http.StatusBadRequest).NearestImage(t.Context(), "tok", NearestQuery{Point: click, RadiusM: 50, Sequence: ""})
		require.ErrorIs(t, err, ErrRejected)
		require.NotErrorIs(t, err, ErrInvalidToken)

		_, err = status(http.StatusNotFound).NearestImage(t.Context(), "tok", NearestQuery{Point: click, RadiusM: 50, Sequence: ""})
		require.ErrorIs(t, err, ErrUnreachable)
		require.NotErrorIs(t, err, ErrNoTile)

		_, err = status(http.StatusBadGateway).NearestImage(t.Context(), "tok", NearestQuery{Point: click, RadiusM: 50, Sequence: ""})
		require.ErrorIs(t, err, ErrUnreachable)

		_, err = serve(t, `<html>`).NearestImage(t.Context(), "tok", NearestQuery{Point: click, RadiusM: 50, Sequence: ""})
		require.ErrorIs(t, err, ErrUnreachable)
	})

	t.Run("a cancelled context is ErrUnreachable", func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		cancel()

		_, err := serve(t, body).NearestImage(ctx, "tok", NearestQuery{Point: click, RadiusM: 50, Sequence: ""})

		require.ErrorIs(t, err, ErrUnreachable)
	})
}

func Test_nearest_radius(t *testing.T) {
	// 0.0005 degrees of longitude at 48.8588 N is about 36.6 m.
	images := []Image{
		{ID: "near", Sequence: "a", Lat: 48.8588, Lon: 2.3005},
		{ID: "far", Sequence: "b", Lat: 48.8588, Lon: 2.3015},
	}
	q := NearestQuery{Point: Point{Lat: 48.8588, Lon: 2.3}, RadiusM: 30}

	_, err := nearest(images, q)
	require.ErrorIs(t, err, ErrNoImagery, "nothing within 30 m")

	q.RadiusM = 40
	img, err := nearest(images, q)
	require.NoError(t, err)
	require.Equal(t, "near", img.ID)

	q.RadiusM, q.Sequence = 40, "b"
	img, err = nearest(images, q)
	require.NoError(t, err)
	require.Equal(t, "near", img.ID, "a sequence image beyond the radius doesn't count")

	q.RadiusM = 120
	img, err = nearest(images, q)
	require.NoError(t, err)
	require.Equal(t, "far", img.ID, "the clicked sequence wins once it is in range")
}

func Test_Client_get_sizeLimit(t *testing.T) {
	serve := func(body string) *Client {
		return newTestClient(t, func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(body)) })
	}

	ok := serve("abcd")
	got, err := ok.get(t.Context(), ok.BaseURL, "tok", 4)
	require.NoError(t, err)
	require.Equal(t, "abcd", string(got), "a body of exactly the limit is fine")

	over := serve("abcde")
	_, err = over.get(t.Context(), over.BaseURL, "tok", 4)
	require.ErrorIs(t, err, ErrUnreachable)
	require.NotContains(t, err.Error(), "abcde")
}

func Test_Client_Tile_overLimitIsAnError(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(strings.Repeat("x", maxTileBytes+1)))
	})

	_, err := c.Tile(t.Context(), "tok", TileID{})

	require.ErrorIs(t, err, ErrUnreachable)
}

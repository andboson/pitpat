package elevation_test

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/andboson/pitpat/internal/elevation"
	"github.com/andboson/pitpat/internal/mapillary"
)

// park is in the middle of zoom 14 tile 8192/5448.
var park = mapillary.Point{Lat: 51.505, Lon: 0.005}

// ramp is a Terrarium tile whose ground is base meters at its north-west corner and rises 1 m per pixel eastwards and
// 10 m per pixel southwards.
func ramp(t *testing.T, base int) []byte {
	t.Helper()

	img := image.NewNRGBA(image.Rect(0, 0, 256, 256))

	for x := range 256 {
		for y := range 256 {
			v := base + x + 10*y + 32768
			img.SetNRGBA(x, y, color.NRGBA{R: uint8(v / 256), G: uint8(v % 256), B: 128, A: 255}) // B adds half a metre
		}
	}

	var b bytes.Buffer
	require.NoError(t, png.Encode(&b, img))

	return b.Bytes()
}

func client(t *testing.T, dir string, h http.HandlerFunc) *elevation.Client {
	t.Helper()

	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)

	c := elevation.NewClient("pitpat-test", dir)
	c.BaseURL = srv.URL

	return c
}

func serve(tile []byte, asked *atomic.Int32) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		asked.Add(1)

		_, _ = w.Write(tile)
	}
}

func Test_Heights(t *testing.T) {
	t.Run("reads Terrarium tiles, interpolating between pixels", func(t *testing.T) {
		var path, agent atomic.Value

		tile := ramp(t, 100)
		c := client(t, t.TempDir(), func(w http.ResponseWriter, r *http.Request) {
			path.Store(r.URL.Path)
			agent.Store(r.UserAgent())

			_, _ = w.Write(tile)
		})
		// park is 58.254 pixels east and 70.054 south of the tile's corner; pixel centres are at half pixels
		got, err := c.Heights(t.Context(), []mapillary.Point{park})

		require.NoError(t, err)
		require.InDelta(t, 100+57.754+10*69.554+0.5, got[0], 0.01)
		require.Equal(t, "/elevation-tiles-prod/terrarium/14/8192/5448.png", path.Load())
		require.Equal(t, "pitpat-test", agent.Load())
	})

	t.Run("keeps tiles on disk, so a place looks the same later without the service", func(t *testing.T) {
		var asked atomic.Int32

		dir := t.TempDir()
		first, err := client(t, dir, serve(ramp(t, 100), &asked)).Heights(t.Context(), []mapillary.Point{park, park})
		require.NoError(t, err)
		require.Equal(t, int32(1), asked.Load())

		again, err := client(t, dir, func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusBadGateway)
		}).Heights(t.Context(), []mapillary.Point{park, park})

		require.NoError(t, err)
		require.Equal(t, first, again)
	})

	for name, answer := range map[string]http.HandlerFunc{
		"refused":     func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusForbidden) },
		"not a PNG":   func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("<Error/>")) },
		"a wrong PNG": func(w http.ResponseWriter, _ *http.Request) { _ = png.Encode(w, image.NewGray(image.Rect(0, 0, 8, 8))) },
	} {
		t.Run("unavailable and then left alone when "+name, func(t *testing.T) {
			var asked atomic.Int32

			c := client(t, t.TempDir(), func(w http.ResponseWriter, r *http.Request) {
				asked.Add(1)
				answer(w, r)
			})

			for range 2 {
				_, err := c.Heights(t.Context(), []mapillary.Point{park})
				require.ErrorIs(t, err, elevation.ErrUnavailable)
			}

			require.Equal(t, int32(1), asked.Load())
		})
	}

	t.Run("downloads a corrupt cached tile again", func(t *testing.T) {
		var asked atomic.Int32

		dir := t.TempDir()
		require.NoError(t, os.WriteFile(filepath.Join(dir, "14_8192_5448.png"), []byte("half a tile"), 0o600))

		got, err := client(t, dir, serve(ramp(t, 100), &asked)).Heights(t.Context(), []mapillary.Point{park})

		require.NoError(t, err)
		require.InDelta(t, 100+57.754+10*69.554+0.5, got[0], 0.01)
		require.Equal(t, int32(1), asked.Load())
	})

	t.Run("a download the caller gave up on doesn't pause the next", func(t *testing.T) {
		var asked atomic.Int32

		ctx, cancel := context.WithCancel(t.Context())
		tile := ramp(t, 100)
		c := client(t, t.TempDir(), func(w http.ResponseWriter, r *http.Request) {
			if asked.Add(1) == 1 {
				cancel()
				<-r.Context().Done() // answer nothing: the caller has gone

				return
			}

			_, _ = w.Write(tile)
		})

		_, err := c.Heights(ctx, []mapillary.Point{park})
		require.ErrorIs(t, err, context.Canceled)

		_, err = c.Heights(t.Context(), []mapillary.Point{park})
		require.NoError(t, err)
	})
}

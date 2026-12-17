package osm_test

import (
	"compress/gzip"
	"io"
	"net/http"
	"os"
	"path"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/andboson/pitpat/internal/mapillary"
	"github.com/andboson/pitpat/internal/osm"
	"github.com/andboson/pitpat/internal/osm/osmtest"
)

// tileServer serves a TileJSON naming build, and the checked-in Kyiv tiles under it.
func tileServer(t *testing.T, build *string, asked *[]string) *osm.Client {
	t.Helper()

	c := osmtest.Client(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*asked = append(*asked, r.URL.Path)

		if r.URL.Path == "/planet" {
			_, _ = io.WriteString(w, `{"tiles":["http://`+r.Host+`/`+*build+`/{z}/{x}/{y}.pbf"]}`)

			return
		}

		dir, y := path.Split(r.URL.Path)
		f, err := os.Open("testdata/tiles/kyiv_" + path.Base(dir) + "_" + strings.TrimSuffix(y, ".pbf") + ".pbf.gz")

		// an old build is gone, and so is every tile of the build "gone"; other tiles without a fixture are empty
		if !strings.HasPrefix(r.URL.Path, "/"+*build+"/") || *build == "gone" {
			http.NotFound(w, r)

			return
		}

		if err != nil {
			return
		}

		defer func() { _ = f.Close() }()

		z, err := gzip.NewReader(f)
		if assert.NoError(t, err) {
			_, _ = io.Copy(w, z) //nolint:gosec // G110: our own fixture.
		}
	}))
	c.TilesURL = c.Servers[0].URL + "/planet"

	return c
}

func Test_Client_tiles(t *testing.T) {
	// just west of the border of the two tiles, at x 9582
	const border = 30.541992

	west := mapillary.Point{Lat: 50.4497, Lon: border - 0.0005}

	t.Run("walks across a tile border", func(t *testing.T) {
		build, asked := "one", []string{}
		c := tileServer(t, &build, &asked)
		lines, partial, err := c.Nearby(t.Context(), mapillary.Point{Lat: 50.4497, Lon: border}, 150)
		require.NoError(t, err)
		require.False(t, partial)

		crossed := false

		for _, l := range lines {
			for i := 1; i < len(l.Points) && !crossed; i++ {
				if (l.Points[i-1].Lon-border)*(l.Points[i].Lon-border) <= 0 && l.Points[i-1].Lon != l.Points[i].Lon {
					west, crossed = l.Points[i-1], true
					if l.Points[i].Lon < west.Lon {
						west = l.Points[i]
					}
				}
			}
		}

		require.True(t, crossed, "a way reaches the border")

		w, err := c.Start(t.Context(), west, 25)
		require.NoError(t, err)

		low, high := west.Lon, west.Lon

		for range 300 {
			if w.Next(t.Context(), "") != nil {
				break
			}

			last := w.Points()[len(w.Points())-1]
			low, high = min(low, last.Lon), max(high, last.Lon)
		}

		assert.Less(t, low, border)
		assert.Greater(t, high, border)
	})

	t.Run("asks TileJSON again when a build is gone, and uses the cache after", func(t *testing.T) {
		build, asked := "one", []string{}
		c := tileServer(t, &build, &asked)
		_, _, err := c.Nearby(t.Context(), west, 25)
		require.NoError(t, err)

		build = "two"
		east := mapillary.Point{Lat: 50.4497, Lon: border + 0.03} // a tile not yet asked for
		_, _, err = c.Nearby(t.Context(), east, 25)
		require.NoError(t, err)
		assert.Contains(t, asked, "/two/14/9583/5524.pbf")

		before := len(asked)
		_, _, err = c.Nearby(t.Context(), west, 25)
		require.NoError(t, err)
		assert.Len(t, asked, before)
	})

	t.Run("says the server answered when a tile is missing", func(t *testing.T) {
		build, asked := "gone", []string{}
		c := tileServer(t, &build, &asked)

		_, _, err := c.Nearby(t.Context(), west, 25)

		require.ErrorIs(t, err, osm.ErrServer)
	})
}

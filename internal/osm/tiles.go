package osm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/andboson/pitpat/internal/cachefile"
	"github.com/andboson/pitpat/internal/mapillary"
)

// OpenFreeMapURL is the TileJSON of OpenFreeMap, which names the tiles of the current weekly build.
const OpenFreeMapURL = "https://tiles.openfreemap.org/planet"

var errNoTile = fmt.Errorf("%w: no such tile", ErrServer)

// tileAt returns the tile holding the point, as fractions of a tile.
func tileAt(p mapillary.Point) (float64, float64) {
	n := float64(int(1) << tileZoom)
	lat := p.Lat * math.Pi / 180

	return (p.Lon + 180) / 360 * n, (1 - math.Asinh(math.Tan(lat))/math.Pi) / 2 * n
}

// tileCellWays is walkLayer's cell from vector tiles: the ways of every tile that overlaps the cell.
func (c *Client) tileCellWays(ctx context.Context, at cell) ([]way, error) {
	corner := func(dx, dy int) (float64, float64) {
		return tileAt(mapillary.Point{Lat: float64(at.y+dy) * cellDeg, Lon: float64(at.x+dx) * cellDeg})
	}
	west, north := corner(0, 1)
	east, south := corner(1, 0)

	var out []way

	for x := int(west); x <= int(east); x++ {
		for y := int(north); y <= int(south); y++ {
			ways, err := c.tile(ctx, x, y)
			if err != nil {
				return nil, err
			}

			out = append(out, ways...)
		}
	}

	return out, nil
}

// tile returns a tile's ways, from the disk cache while it is fresh. A stale copy is better than none.
func (c *Client) tile(ctx context.Context, x, y int) ([]way, error) {
	// by position, not by address, which changes with each build
	path := filepath.Join(c.dir, "tiles", fmt.Sprintf("%d_%d_%d.pbf", tileZoom, x, y))

	// a cached tile doesn't wait for whatever is downloading
	if _, ways, ok := fromCache(path, parseAt(x, y)); ok {
		return ways, nil
	}

	select {
	case c.slot <- struct{}{}:
	case <-ctx.Done():
		return nil, fmt.Errorf("wait for map data: %w", ctx.Err())
	}

	defer func() { <-c.slot }()

	// another request may have downloaded the tile while this one waited
	cached, ways, ok := fromCache(path, parseAt(x, y))
	if ok {
		return ways, nil
	}

	ways, err := c.downloadTile(ctx, path, x, y)
	if err != nil && cached != nil && ctx.Err() == nil {
		if old, perr := parseTile(cached, x, y); perr == nil {
			return old, nil
		}
	}

	return ways, err
}

// downloadTile fetches a tile and caches it. The caller holds the slot.
func (c *Client) downloadTile(ctx context.Context, path string, x, y int) ([]way, error) {
	data, err := c.fetchTile(ctx, x, y)
	if err != nil {
		return nil, err
	}

	ways, err := parseTile(data, x, y)
	if err != nil {
		return nil, err
	}

	if err := cachefile.Write(path, data); err != nil {
		slog.Warn("couldn't cache map data", "err", err)
	}

	return ways, nil
}

// parseAt reads the tile at x, y, as fromCache wants it.
func parseAt(x, y int) func([]byte) ([]way, error) {
	return func(data []byte) ([]way, error) { return parseTile(data, x, y) }
}

func parseTile(data []byte, x, y int) ([]way, error) {
	features, err := layerFeatures(data, "transportation")
	if err != nil {
		return nil, err
	}

	return tileWays(features, x, y), nil
}

// fetchTile downloads a tile, asking TileJSON again once when the known address no longer has it.
// The caller holds the slot.
//
// ponytail: no pause after a failure; add one like a Server's before tiles become the default.
func (c *Client) fetchTile(ctx context.Context, x, y int) ([]byte, error) {
	known := c.template != ""

	template, err := c.tileTemplate(ctx)
	if err != nil {
		return nil, err
	}

	data, err := c.get(ctx, tileURL(template, x, y))
	if errors.Is(err, errNoTile) && known {
		c.template = ""

		if template, err = c.tileTemplate(ctx); err != nil {
			return nil, err
		}

		data, err = c.get(ctx, tileURL(template, x, y))
	}

	return data, err
}

func tileURL(template string, x, y int) string {
	return strings.NewReplacer("{z}", strconv.Itoa(tileZoom), "{x}", strconv.Itoa(x), "{y}", strconv.Itoa(y)).
		Replace(template)
}

// tileTemplate is the tiles' address from TileJSON, or the last one saved when TileJSON fails.
func (c *Client) tileTemplate(ctx context.Context) (string, error) {
	if c.template != "" {
		return c.template, nil
	}

	saved := filepath.Join(c.dir, "tiles", "template")

	var res struct{ Tiles []string }

	data, err := c.get(ctx, c.TilesURL)
	if err == nil {
		err = json.Unmarshal(data, &res)
	}

	if err != nil || len(res.Tiles) == 0 {
		old, readErr := os.ReadFile(saved) //nolint:gosec // G304: a fixed name in the cache dir.
		if readErr != nil {
			return "", fmt.Errorf("%w: tile address: %w", ErrUnavailable, errors.Join(err, readErr))
		}

		return string(old), nil
	}

	c.template = res.Tiles[0]

	if err := cachefile.Write(saved, []byte(c.template)); err != nil {
		slog.Warn("couldn't save the tile address", "err", err)
	}

	return c.template, nil
}

func (c *Client) get(ctx context.Context, address string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, http.NoBody)
	if err != nil {
		return nil, fmt.Errorf("%w: build request: %w", ErrUnavailable, err)
	}

	req.Header.Set("User-Agent", c.UserAgent)

	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrUnavailable, err)
	}

	defer func() { _ = resp.Body.Close() }()

	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusNotFound:
		return nil, errNoTile
	default:
		return nil, fmt.Errorf("%w: status %d", ErrServer, resp.StatusCode)
	}

	data, err := io.ReadAll(io.LimitReader(resp.Body, maxBody))
	if err != nil {
		return nil, fmt.Errorf("%w: read: %w", ErrServer, err)
	}

	return data, nil
}

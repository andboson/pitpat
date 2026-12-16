// Package elevation reads ground heights from the public Terrain Tiles on AWS and caches them on disk.
package elevation

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io"
	"log/slog"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/andboson/pitpat/internal/cachefile"
	"github.com/andboson/pitpat/internal/mapillary"
)

const (
	defaultBaseURL = "https://s3.amazonaws.com"
	// zoom 14 has a pixel every 6 m at 50 degrees of latitude, finer than the data it is made from.
	zoom   = 14
	tilePx = 256
	worldP = tilePx << zoom // pixels around the world
	// The pause after a failed or refused download.
	failurePause = 10 * time.Second
	maxBody      = 1 << 20
)

// ErrUnavailable means the elevation data could not be downloaded and none is cached.
var ErrUnavailable = errors.New("elevation data unavailable")

// Client reads ground heights; HTTP and BaseURL are injectable for tests. Use one Client, so that downloads stay one
// at a time. Make it with NewClient: the zero value is not usable.
type Client struct {
	HTTP      *http.Client
	BaseURL   string
	UserAgent string

	dir  string
	slot chan struct{} // held for a download: one at a time
	down time.Time     // refused until this after a failure; guarded by slot
	// ponytail: every tile read stays in memory, 256 KB per 2 km walked; evict if walks get very long
	tiles sync.Map // tileID to []float32
}

// NewClient returns a client of the public tiles that identifies itself as userAgent and caches in dir.
func NewClient(userAgent, dir string) *Client {
	return &Client{
		HTTP: &http.Client{Timeout: 30 * time.Second}, BaseURL: defaultBaseURL, UserAgent: userAgent,
		dir: dir, slot: make(chan struct{}, 1),
	}
}

type tileID struct{ x, y int }

// Heights returns the height of the ground above sea level at each point, in meters.
func (c *Client) Heights(ctx context.Context, points []mapillary.Point) ([]float64, error) {
	out := make([]float64, len(points))

	for i, p := range points {
		h, err := c.height(ctx, p)
		if err != nil {
			return nil, err
		}

		out[i] = h
	}

	return out, nil
}

// height interpolates between the four pixels around p in the web mercator projection.
func (c *Client) height(ctx context.Context, p mapillary.Point) (float64, error) {
	x := (p.Lon+180)/360*worldP - 0.5 // a pixel's height is that of its centre
	y := (1-math.Asinh(math.Tan(p.Lat*math.Pi/180))/math.Pi)/2*worldP - 0.5
	x0, y0 := math.Floor(x), math.Floor(y)
	fx, fy := x-x0, y-y0

	var sum float64

	for i, weight := range [4]float64{(1 - fx) * (1 - fy), fx * (1 - fy), (1 - fx) * fy, fx * fy} {
		h, err := c.pixel(ctx, int(x0)+i%2, int(y0)+i/2)
		if err != nil {
			return 0, err
		}

		sum += weight * h
	}

	return sum, nil
}

func (c *Client) pixel(ctx context.Context, x, y int) (float64, error) {
	x = (x + worldP) % worldP // the world wraps around east to west
	y = max(0, min(worldP-1, y))

	heights, err := c.tile(ctx, tileID{x / tilePx, y / tilePx})
	if err != nil {
		return 0, err
	}

	return float64(heights[y%tilePx*tilePx+x%tilePx]), nil
}

// tile returns a tile's heights, from memory, the disk cache or the service. The ground doesn't change, so a cached
// tile never expires.
func (c *Client) tile(ctx context.Context, id tileID) ([]float32, error) {
	if v, ok := c.tiles.Load(id); ok {
		heights, _ := v.([]float32)

		return heights, nil
	}

	select {
	case c.slot <- struct{}{}:
	case <-ctx.Done():
		return nil, fmt.Errorf("wait for elevation data: %w", ctx.Err())
	}

	defer func() { <-c.slot }()

	// another request may have loaded it while this one waited
	if v, ok := c.tiles.Load(id); ok {
		heights, _ := v.([]float32)

		return heights, nil
	}

	heights, err := c.load(ctx, id)
	if err != nil {
		return nil, err
	}

	c.tiles.Store(id, heights)

	return heights, nil
}

// load reads a tile from disk or downloads it. The caller holds the slot.
func (c *Client) load(ctx context.Context, id tileID) ([]float32, error) {
	path := filepath.Join(c.dir, fmt.Sprintf("%d_%d_%d.png", zoom, id.x, id.y))

	if data, err := os.ReadFile(path); err == nil { //nolint:gosec // G304: the name is built from integers.
		if heights, err := decode(data); err == nil {
			return heights, nil
		}
	}

	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("elevation data: %w", err)
	}

	if time.Now().Before(c.down) {
		return nil, fmt.Errorf("%w: backing off", ErrUnavailable)
	}

	data, err := c.download(ctx, id)

	var heights []float32
	if err == nil {
		heights, err = decode(data)
	}

	if err != nil {
		if ctx.Err() == nil {
			c.down = time.Now().Add(failurePause)
		}

		return nil, err
	}

	if err := cachefile.Write(path, data); err != nil {
		slog.Warn("couldn't cache elevation data", "err", err) // the data is good, only the disk failed
	}

	return heights, nil
}

func (c *Client) download(ctx context.Context, id tileID) ([]byte, error) {
	url := fmt.Sprintf("%s/elevation-tiles-prod/terrarium/%d/%d/%d.png", c.BaseURL, zoom, id.x, id.y)

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, http.NoBody)
	if err != nil {
		return nil, fmt.Errorf("%w: build request: %w", ErrUnavailable, err)
	}

	req.Header.Set("User-Agent", c.UserAgent)

	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrUnavailable, err)
	}

	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%w: status %d", ErrUnavailable, resp.StatusCode)
	}

	data, err := io.ReadAll(io.LimitReader(resp.Body, maxBody))
	if err != nil {
		return nil, fmt.Errorf("%w: read: %w", ErrUnavailable, err)
	}

	return data, nil
}

// decode reads a Terrarium PNG: the height in meters is red*256 + green + blue/256 - 32768.
func decode(data []byte) ([]float32, error) {
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("%w: decode: %w", ErrUnavailable, err)
	}

	if img.Bounds() != image.Rect(0, 0, tilePx, tilePx) {
		return nil, fmt.Errorf("%w: tile is %v", ErrUnavailable, img.Bounds().Size())
	}

	out := make([]float32, tilePx*tilePx)

	for i := range out {
		r, g, b, _ := img.At(i%tilePx, i/tilePx).RGBA()
		out[i] = float32(r>>8)*256 + float32(g>>8) + float32(b>>8)/256 - 32768
	}

	return out, nil
}

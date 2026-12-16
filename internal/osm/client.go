// Package osm walks mapped OpenStreetMap paths: it downloads them from the Overpass API within its usage limits,
// caches them on disk and follows them.
package osm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"math"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/andboson/pitpat/internal/mapillary"
)

const (
	defaultBaseURL = "https://overpass-api.de"
	// cellDeg is the side of a download cell: about 1 km, several minutes of walking.
	cellDeg = 0.01
	// cacheTTL is how long a cached cell is used before map edits are fetched again.
	cacheTTL = 30 * 24 * time.Hour
	// Spacing between requests, and the pause after a failed or refused one.
	minInterval  = time.Second
	failurePause = 10 * time.Second
	busyPause    = 30 * time.Second
	maxBody      = 20 << 20
)

// ErrUnavailable means the map data could not be downloaded and none is cached.
var ErrUnavailable = errors.New("map data unavailable")

// Client downloads map path data; HTTP, BaseURL and Interval are injectable for tests. Use one Client for all walks
// so the usage limits hold across them. Make it with NewClient: the zero value is not usable.
type Client struct {
	HTTP      *http.Client
	BaseURL   string
	UserAgent string
	Interval  time.Duration // between requests

	dir  string
	slot chan struct{} // held for a download and its cache write: one at a time
	next time.Time     // no request before this; guarded by slot
	down time.Time     // refused until this after a failure; guarded by slot

	failed sync.Map // cell to the time.Time its last download failed
}

// NewClient returns a client for the public Overpass API that identifies itself as userAgent and caches in dir.
func NewClient(userAgent, dir string) *Client {
	return &Client{
		HTTP: &http.Client{Timeout: time.Minute}, BaseURL: defaultBaseURL, UserAgent: userAgent,
		Interval: minInterval, dir: dir, slot: make(chan struct{}, 1),
	}
}

type cell struct{ x, y int }

func cellAt(p mapillary.Point) cell {
	return cell{x: int(math.Floor(p.Lon / cellDeg)), y: int(math.Floor(p.Lat / cellDeg))}
}

// cellsWithin lists the cells within radiusM of p.
func cellsWithin(p mapillary.Point, radiusM float64) []cell {
	dLat := radiusM / mapillary.DistanceM(mapillary.Point{Lat: p.Lat}, mapillary.Point{Lat: p.Lat + 1})
	dLon := dLat / max(math.Cos(p.Lat*math.Pi/180), 0.01)
	lo := cellAt(mapillary.Point{Lat: p.Lat - dLat, Lon: p.Lon - dLon})
	hi := cellAt(mapillary.Point{Lat: p.Lat + dLat, Lon: p.Lon + dLon})

	var out []cell

	for x := lo.x; x <= hi.x; x++ {
		for y := lo.y; y <= hi.y; y++ {
			out = append(out, cell{x, y})
		}
	}

	return out
}

// way is one walkable way: its nodes in order, with their positions.
type way struct {
	id     int64
	ids    []int64
	points []mapillary.Point
}

// Nearby lists the walkable ways within radiusM of p; partial means some of the map data there couldn't be loaded.
func (c *Client) Nearby(ctx context.Context, p mapillary.Point, radiusM float64) ([][]mapillary.Point, bool, error) {
	out := [][]mapillary.Point{}
	listed := map[int64]bool{} // every cell a way crosses answers with it

	var failed error // the first cell's: later ones may only say "backing off"

	loaded := false

	cells := cellsWithin(p, radiusM)
	// a failure pauses all downloads, so a cell that failed waits behind the others, the latest failure last
	slices.SortStableFunc(cells, func(a, b cell) int { return c.failedAt(a).Compare(c.failedAt(b)) })

	for _, at := range cells {
		ways, err := c.ways(ctx, at)
		if err != nil {
			if ctx.Err() != nil {
				return nil, false, err
			}

			if failed == nil {
				failed = err
			}

			continue
		}

		loaded = true

		for _, w := range unlisted(listed, ways) {
			if passes(w.points, p, radiusM) {
				out = append(out, w.points)
			}
		}
	}

	if !loaded {
		return nil, false, failed
	}

	if failed != nil {
		slog.Warn("part of the map data is missing", "err", failed)
	}

	return out, failed != nil, nil
}

// unlisted drops the ways an earlier cell already answered with: a way is in every cell it crosses.
func unlisted(listed map[int64]bool, ways []way) []way {
	return slices.DeleteFunc(ways, func(w way) bool {
		seen := listed[w.id]
		listed[w.id] = true

		return seen
	})
}

// failedAt is when at last failed to download, zero if it never did.
func (c *Client) failedAt(at cell) time.Time {
	v, _ := c.failed.Load(at)
	t, _ := v.(time.Time)

	return t
}

// passes reports whether a segment of the line comes within radiusM of p.
func passes(line []mapillary.Point, p mapillary.Point, radiusM float64) bool {
	for i := 1; i < len(line); i++ {
		if mapillary.DistanceM(p, closest(p, line[i-1], line[i])) <= radiusM {
			return true
		}
	}

	return false
}

// ways returns the walkable ways crossing c, from the disk cache while it is fresh. A stale copy is better than none.
func (c *Client) ways(ctx context.Context, at cell) ([]way, error) {
	path := filepath.Join(c.dir, strconv.Itoa(at.x)+"_"+strconv.Itoa(at.y)+".json")

	if _, ws, ok := fromCache(path); ok {
		return ws, nil
	}

	select {
	case c.slot <- struct{}{}:
	case <-ctx.Done():
		return nil, fmt.Errorf("wait for map data: %w", ctx.Err())
	}

	defer func() { <-c.slot }()

	// another walk may have downloaded the cell while this one waited
	cached, ws, ok := fromCache(path)
	if ok {
		return ws, nil
	}

	data, ws, err := c.download(ctx, at)
	if err != nil {
		if old, perr := parse(cached); perr == nil && ctx.Err() == nil {
			return old, nil
		}

		return nil, err
	}

	if err := writeCache(path, data); err != nil {
		slog.Warn("couldn't cache map data", "err", err) // the data is good, only the disk failed
	}

	return ws, nil
}

// fromCache returns the cached copy, if any, and its ways when it is fresh and readable.
func fromCache(path string) ([]byte, []way, bool) {
	data, fresh := readCache(path)
	if !fresh {
		return data, nil, false
	}

	ws, err := parse(data)

	return data, ws, err == nil
}

// download asks for a cell once it is its turn. The caller holds the slot.
func (c *Client) download(ctx context.Context, at cell) ([]byte, []way, error) {
	if err := c.pace(ctx); err != nil {
		return nil, nil, err
	}

	data, err := c.post(ctx, at)
	c.next = time.Now().Add(c.Interval)

	var ws []way
	if err == nil {
		ws, err = parse(data)
	}

	if err != nil && ctx.Err() == nil {
		c.failed.Store(at, time.Now())

		if c.down.Before(time.Now()) {
			c.down = time.Now().Add(failurePause)
		}
	}

	return data, ws, err
}

// pace refuses during a pause and otherwise waits for the next request's turn. The caller holds the slot.
func (c *Client) pace(ctx context.Context) error {
	if time.Now().Before(c.down) {
		return fmt.Errorf("%w: backing off", ErrUnavailable)
	}

	select {
	case <-time.After(time.Until(c.next)):
		return nil
	case <-ctx.Done():
		return fmt.Errorf("wait for map data: %w", ctx.Err())
	}
}

func (c *Client) post(ctx context.Context, at cell) ([]byte, error) {
	deg := func(n int) string { return strconv.FormatFloat(float64(n)*cellDeg, 'f', 2, 64) }
	q := fmt.Sprintf(`[out:json][timeout:25];way["highway"](%s,%s,%s,%s);(._;>;);out body qt;`,
		deg(at.y), deg(at.x), deg(at.y+1), deg(at.x+1))

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+"/api/interpreter",
		strings.NewReader(url.Values{"data": {q}}.Encode()))
	if err != nil {
		return nil, fmt.Errorf("%w: build request: %w", ErrUnavailable, err)
	}

	req.Header.Set("User-Agent", c.UserAgent)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrUnavailable, err)
	}

	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode == http.StatusTooManyRequests {
		c.down = time.Now().Add(busyPause)
	}

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%w: status %d", ErrUnavailable, resp.StatusCode)
	}

	data, err := io.ReadAll(io.LimitReader(resp.Body, maxBody))
	if err != nil {
		return nil, fmt.Errorf("%w: read: %w", ErrUnavailable, err)
	}

	return data, nil
}

// readCache returns the file's content, if any, and whether it is young enough to use without asking again.
func readCache(path string) ([]byte, bool) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, false
	}

	data, err := os.ReadFile(path) //nolint:gosec // G304: the name is built from two integers.
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			slog.Warn("couldn't read cached map data", "err", err)
		}

		return nil, false
	}

	return data, time.Since(info.ModTime()) < cacheTTL
}

func writeCache(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("create map cache dir: %w", err)
	}

	if err := os.WriteFile(path+".tmp", data, 0o600); err != nil {
		return fmt.Errorf("write map data: %w", err)
	}

	if err := os.Rename(path+".tmp", path); err != nil {
		return fmt.Errorf("save map data: %w", err)
	}

	return nil
}

type element struct {
	Type  string
	ID    int64
	Lat   float64
	Lon   float64
	Nodes []int64
	Tags  map[string]string
}

// parse reads an Overpass answer, keeping the walkable ways. A "remark" means the query was cut short.
func parse(data []byte) ([]way, error) {
	var res struct {
		Elements []element
		Remark   string
	}

	if err := json.Unmarshal(data, &res); err != nil {
		return nil, fmt.Errorf("%w: decode: %w", ErrUnavailable, err)
	}

	if res.Remark != "" {
		return nil, fmt.Errorf("%w: %s", ErrUnavailable, res.Remark)
	}

	return walkableWays(res.Elements), nil
}

func walkableWays(elements []element) []way {
	nodes := map[int64]mapillary.Point{}

	for _, e := range elements {
		if e.Type == "node" {
			nodes[e.ID] = mapillary.Point{Lat: e.Lat, Lon: e.Lon}
		}
	}

	var out []way

	for _, e := range elements {
		if e.Type != "way" || !walkable(e.Tags) {
			continue
		}

		w := way{id: e.ID}

		for _, id := range e.Nodes {
			if p, ok := nodes[id]; ok {
				w.ids, w.points = append(w.ids, id), append(w.points, p)
			}
		}

		out = append(out, w)
	}

	return out
}

// walkable reports whether a way with these tags is open to walking. Motorways never are.
func walkable(tags map[string]string) bool {
	closed := []string{"", "motorway", "motorway_link", "proposed", "construction", "abandoned", "disused", "razed", "raceway", "bus_guideway"}
	allowed := slices.Contains([]string{"yes", "designated", "permissive"}, tags["foot"])

	switch {
	case slices.Contains(closed, tags["highway"]), tags["motorroad"] == "yes", tags["foot"] == "no", tags["foot"] == "private":
		return false
	case tags["access"] == "no" || tags["access"] == "private":
		return allowed
	}

	return true
}

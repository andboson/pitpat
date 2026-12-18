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

	"github.com/andboson/pitpat/internal/cachefile"
	"github.com/andboson/pitpat/internal/mapillary"
)

const (
	mainURL   = "https://overpass-api.de/api"
	backupURL = "https://overpass.private.coffee/api" // asked when the main server's download fails
	// requestTimeout is how long a server has to answer.
	requestTimeout = 30 * time.Second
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

var (
	// ErrUnavailable means the map data could not be downloaded and none is cached.
	ErrUnavailable = errors.New("map data unavailable")
	// ErrServer is an ErrUnavailable where a server did answer, but with an error or no usable data.
	ErrServer = fmt.Errorf("%w: server error", ErrUnavailable)
)

// Server is one Overpass server, with its own request spacing and failure pause.
type Server struct {
	URL  string // of its API, without "/interpreter"
	Only []box  // where its data is; nil means everywhere

	next    time.Time // no request before this
	down    time.Time // refused until this after a failure
	failure error     // the last one, which refusals during the pause repeat
}

// covers reports whether the server is to be asked about the cell.
func (s *Server) covers(at cell) bool {
	return s.Only == nil || slices.ContainsFunc(s.Only, func(b box) bool { return b.has(at) })
}

// Client downloads map paths, land cover, buildings and mapped trees; HTTP, Servers and Interval are
// injectable for tests.
// Use one Client for all walks so the usage limits hold across them.
// Make it with NewClient: the zero value is not usable.
type Client struct {
	HTTP      *http.Client
	Servers   []Server // asked in order, until one gives the data
	UserAgent string
	Interval  time.Duration // between requests to one server

	dir  string
	slot chan struct{} // held for a download and its cache write: one at a time; guards the Servers' state

	failed sync.Map // cache file of a cell to the time.Time its last download failed
}

// NewClient returns a client for the public Overpass API that identifies itself as userAgent and caches in dir.
func NewClient(userAgent, dir string) *Client {
	return &Client{
		HTTP: &http.Client{}, Servers: append([]Server{{URL: mainURL}, {URL: backupURL}}, regionServers()...),
		UserAgent: userAgent, Interval: minInterval, dir: dir, slot: make(chan struct{}, 1),
	}
}

// cell is a square of the map, cellDeg wide, or a div-th of that when div is more than 1.
type cell struct{ x, y, div int }

// deg is the cell's side in degrees.
func (c cell) deg() float64 { return cellDeg / float64(max(c.div, 1)) }

func cellAt(p mapillary.Point) cell { return cellAtDiv(p, 1) }

func cellAtDiv(p mapillary.Point, div int) cell {
	at := cell{div: div}
	d := at.deg()

	return cell{x: int(math.Floor(p.Lon / d)), y: int(math.Floor(p.Lat / d)), div: div}
}

// cellsWithin lists the cells, div to a side's cellDeg, within radiusM of p.
func cellsWithin(p mapillary.Point, radiusM float64, div int) []cell {
	div = max(div, 1) // so a cell of a whole degree's cellDeg is one, whoever asks
	dLat := radiusM / mapillary.DistanceM(mapillary.Point{Lat: p.Lat}, mapillary.Point{Lat: p.Lat + 1})
	dLon := dLat / max(math.Cos(p.Lat*math.Pi/180), 0.01)
	lo := cellAtDiv(mapillary.Point{Lat: p.Lat - dLat, Lon: p.Lon - dLon}, div)
	hi := cellAtDiv(mapillary.Point{Lat: p.Lat + dLat, Lon: p.Lon + dLon}, div)

	var out []cell

	for x := lo.x; x <= hi.x; x++ {
		for y := lo.y; y <= hi.y; y++ {
			out = append(out, cell{x, y, div})
		}
	}

	return out
}

// way is one walkable way: its nodes in order, with their positions.
type way struct {
	id     int64
	ids    []int64
	points []mapillary.Point
	paved  bool
	tunnel bool
	bridge string  // the bridge tag of a way on a bridge, else empty
	widthM float64 // of a bridge
}

// Line is a walkable way's course, whether its surface is a hard one and whether it runs in a tunnel. A way on a bridge
// also has its id, which the path's steps refer to, the kind of bridge and the deck's width.
type Line struct {
	Points []mapillary.Point `json:"points"`
	Paved  bool              `json:"paved"`
	Tunnel bool              `json:"tunnel,omitempty"`
	ID     int64             `json:"id,omitempty"`
	Bridge string            `json:"bridge,omitempty"`
	WidthM float64           `json:"widthM,omitempty"`
}

// layer is one kind of map data, downloaded and cached cell by cell.
type layer[T any] struct {
	dir   string // under the client's cache dir
	div   int    // cells are this many to a side's cellDeg; 0 is 1
	query func(cell) string
	parse func([]byte) ([]T, error)
	id    func(T) string // every cell an item crosses answers with it
	near  func(T, circle) bool
}

type circle struct {
	p       mapillary.Point
	radiusM float64
}

func (l layer[T]) file(at cell) string {
	return filepath.Join(l.dir, strconv.Itoa(at.x)+"_"+strconv.Itoa(at.y)+".json")
}

var walkLayer = layer[way]{
	query: walkQuery, parse: parse,
	id:   func(w way) string { return strconv.FormatInt(w.id, 10) },
	near: func(w way, at circle) bool { return passes(w.points, at.p, at.radiusM) },
}

// Nearby lists the walkable ways within radiusM of p, and the bridge ways joined to them however far they reach;
// partial means some of the map data couldn't be loaded.
func (c *Client) Nearby(ctx context.Context, p mapillary.Point, radiusM float64) ([]Line, bool, error) {
	ways, partial, err := around(ctx, c, walkLayer, circle{p, radiusM})
	if err != nil {
		return nil, false, err
	}

	ways, cut, err := c.joined(ctx, ways)
	if err != nil {
		return nil, false, err
	}

	out := make([]Line, len(ways))
	for i, w := range ways {
		out[i] = Line{Points: w.points, Paved: w.paved, Tunnel: w.tunnel}
		if w.bridge != "" {
			out[i].ID, out[i].Bridge, out[i].WidthM = w.id, w.bridge, w.widthM
		}
	}

	return out, partial || cut, nil
}

// around lists a layer's items near a point, each once. It fails only when none of the cells there loads.
func around[T any](ctx context.Context, c *Client, l layer[T], at circle) ([]T, bool, error) {
	var out []T

	listed := map[string]bool{}

	var failed error // the first cell's: later ones may only say "backing off"

	loaded := false

	cells := cellsWithin(at.p, at.radiusM, l.div)
	// when every server fails all downloads pause, so a cell that failed waits behind the others, the latest failure last
	slices.SortStableFunc(cells, func(a, b cell) int { return c.failedAt(l.file(a)).Compare(c.failedAt(l.file(b))) })

	for _, in := range cells {
		items, err := load(ctx, c, l, in)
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
		out = appendNear(out, listed, items, l, at)
	}

	if !loaded {
		return nil, false, failed
	}

	if failed != nil {
		slog.Warn("part of the map data is missing", "err", failed)
	}

	return out, failed != nil, nil
}

// appendNear adds the items near the point that no earlier cell answered with.
//
//nolint:revive // argument-limit: a helper for the loops of around and waysBeyond, which pass what each needs
func appendNear[T any](out []T, listed map[string]bool, items []T, l layer[T], at circle) []T {
	for _, item := range items {
		if id := l.id(item); !listed[id] && l.near(item, at) {
			listed[id] = true

			out = append(out, item)
		}
	}

	return out
}

// failedAt is when the cell cached in file last failed to download, zero if it never did.
func (c *Client) failedAt(file string) time.Time {
	v, _ := c.failed.Load(file)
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

// ways returns the walkable ways crossing at.
func (c *Client) ways(ctx context.Context, at cell) ([]way, error) {
	return load(ctx, c, walkLayer, at)
}

// load returns a layer's cell, from the disk cache while it is fresh. A stale copy is better than none.
func load[T any](ctx context.Context, c *Client, l layer[T], at cell) ([]T, error) {
	path := filepath.Join(c.dir, l.file(at))

	if _, items, ok := fromCache(path, l.parse); ok {
		return items, nil
	}

	select {
	case c.slot <- struct{}{}:
	case <-ctx.Done():
		return nil, fmt.Errorf("wait for map data: %w", ctx.Err())
	}

	defer func() { <-c.slot }()

	// another request may have downloaded the cell while this one waited
	cached, items, ok := fromCache(path, l.parse)
	if ok {
		return items, nil
	}

	data, items, err := download(ctx, c, l, at)
	if err != nil {
		if old, perr := l.parse(cached); perr == nil && ctx.Err() == nil {
			return old, nil
		}

		return nil, err
	}

	if err := cachefile.Write(path, data); err != nil {
		slog.Warn("couldn't cache map data", "err", err) // the data is good, only the disk failed
	}

	return items, nil
}

// fromCache returns the cached copy, if any, and its items when it is fresh and readable.
func fromCache[T any](path string, parse func([]byte) ([]T, error)) ([]byte, []T, bool) {
	data, fresh := readCache(path)
	if !fresh {
		return data, nil, false
	}

	items, err := parse(data)

	return data, items, err == nil
}

// download asks the servers in turn for a cell. The caller holds the slot.
func download[T any](ctx context.Context, c *Client, l layer[T], at cell) ([]byte, []T, error) {
	var errs []error

	asked := false

	for i := range c.Servers {
		s := &c.Servers[i]
		if !s.covers(at) {
			continue
		}

		if time.Now().Before(s.down) {
			errs = append(errs, fmt.Errorf("%s: backing off: %w", s.URL, s.failure))

			continue
		}

		data, items, err := ask(ctx, c, s, l, at)
		if err == nil || ctx.Err() != nil {
			return data, items, err
		}

		asked = true

		errs = append(errs, fmt.Errorf("%s: %w", s.URL, err))
	}

	if asked {
		c.failed.Store(l.file(at), time.Now())
	}

	return nil, nil, errors.Join(errs...)
}

// serversFor counts the servers a cell is asked of.
func (c *Client) serversFor(at cell) int {
	n := 0

	for i := range c.Servers {
		if c.Servers[i].covers(at) {
			n++
		}
	}

	return n
}

// ask asks one server for a cell once it is its turn, and pauses the server when that fails.
//
//nolint:revive // argument-limit: download's one step, which passes on what it was given
func ask[T any](ctx context.Context, c *Client, s *Server, l layer[T], at cell) ([]byte, []T, error) {
	select {
	case <-time.After(time.Until(s.next)):
	case <-ctx.Done():
		return nil, nil, fmt.Errorf("wait for map data: %w", ctx.Err())
	}

	data, err := c.post(ctx, s, l.query(at))
	s.next = time.Now().Add(c.Interval)

	var items []T
	if err == nil {
		items, err = l.parse(data)
	}

	if err != nil && ctx.Err() == nil {
		s.failure = err

		if s.down.Before(time.Now()) {
			pause := failurePause
			if errors.Is(err, context.DeadlineExceeded) {
				// a hung server holds the slot requestTimeout per ask, so its pause must outlast a pass
				// through every server: otherwise the next cell asks it again while the others time out
				pause = time.Duration(c.serversFor(at)) * requestTimeout
			}

			s.down = time.Now().Add(pause)
		}
	}

	return data, items, err
}

// bbox is the cell's box as Overpass takes it: south, west, north, east.
func bbox(at cell) string {
	digits := 2
	if at.div > 1 {
		digits = 4 // 0.0050 and 0.0025 degrees
	}

	deg := func(n int) string { return strconv.FormatFloat(float64(n)*at.deg(), 'f', digits, 64) }

	return "(" + deg(at.y) + "," + deg(at.x) + "," + deg(at.y+1) + "," + deg(at.x+1) + ")"
}

func walkQuery(at cell) string {
	return `[out:json][timeout:25];way["highway"]` + bbox(at) + `;(._;>;);out body qt;`
}

func (c *Client) post(ctx context.Context, s *Server, q string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.URL+"/interpreter",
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

	if resp.StatusCode != http.StatusOK {
		err := fmt.Errorf("%w: status %d", ErrServer, resp.StatusCode)
		if resp.StatusCode == http.StatusTooManyRequests {
			s.down, s.failure = time.Now().Add(busyPause), err // kept even if the caller gives up now
		}

		return nil, err
	}

	data, err := io.ReadAll(io.LimitReader(resp.Body, maxBody))
	if err != nil {
		return nil, fmt.Errorf("%w: read: %w", ErrServer, err)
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

type element struct {
	Type  string
	ID    int64
	Lat   float64
	Lon   float64
	Nodes []int64
	Tags  map[string]string
	// the two below come only with "out geom", for land cover
	Geometry []mapillary.Point
	Members  []struct {
		Type     string
		Geometry []mapillary.Point
	}
}

// parse reads an Overpass answer, keeping the walkable ways.
func parse(data []byte) ([]way, error) {
	elements, err := decode(data)
	if err != nil {
		return nil, err
	}

	return walkableWays(elements), nil
}

// decode reads an Overpass answer's elements. A "remark" means the query was cut short.
func decode(data []byte) ([]element, error) {
	var res struct {
		Elements []element
		Remark   string
	}

	if err := json.Unmarshal(data, &res); err != nil {
		return nil, fmt.Errorf("%w: decode: %w", ErrServer, err)
	}

	if res.Remark != "" {
		return nil, fmt.Errorf("%w: %s", ErrServer, res.Remark)
	}

	return res.Elements, nil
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

		w := newWay(e)

		for _, id := range e.Nodes {
			if p, ok := nodes[id]; ok {
				w.ids, w.points = append(w.ids, id), append(w.points, p)
			}
		}

		out = append(out, w)
	}

	return out
}

// newWay is a way without its nodes, as its tags describe it.
func newWay(e element) way {
	w := way{id: e.ID, paved: paved(e.Tags), tunnel: set(e.Tags["tunnel"])}
	if set(e.Tags["bridge"]) {
		w.bridge, w.widthM = e.Tags["bridge"], width(e.Tags)
	}

	return w
}

// set reports whether a yes-or-kind tag says there is one.
func set(tag string) bool { return tag != "" && tag != "no" }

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

var hardSurfaces = []string{
	"paved", "asphalt", "chipseal", "concrete", "concrete:plates", "concrete:lanes", "paving_stones", "sett",
	"cobblestone", "unhewn_cobblestone", "bricks", "metal", "wood",
}

// paved reports whether a way's surface is a hard one; untagged, only paths and tracks count as soft.
func paved(tags map[string]string) bool {
	if s := tags["surface"]; s != "" {
		return slices.Contains(hardSurfaces, s)
	}

	return !slices.Contains([]string{"path", "track", "bridleway"}, tags["highway"])
}

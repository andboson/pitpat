package osm

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"

	"github.com/andboson/pitpat/internal/mapillary"
)

const (
	// exploreM is how far each way from the start is followed to tell which is the longer one.
	exploreM = 500.0
	// snapNodeM is how close to a node the start point counts as that node.
	snapNodeM = 1.0
	// startID is the made-up node of a start point in the middle of a segment; real node ids are positive.
	startID = int64(-1)
)

// ErrNoWay means no walkable way passes near the start point.
var ErrNoWay = errors.New("no walkable way there")

// Point is one step of a walk along mapped ways: a position and the meters walked to reach it.
type Point struct {
	mapillary.Point

	CumM float64
	// Bridge is the id of the bridge way the step to this point is on, 0 when it is on the ground.
	Bridge int64
	id     int64
}

// edge is a segment between two nodes, lower id first.
type edge [2]int64

func edgeOf(a, b int64) edge { return edge{min(a, b), max(a, b)} }

// Walker follows mapped ways from a start point: straightest at a junction unless told otherwise, turning around at
// a dead end. It loads map data as it goes. Not safe for concurrent use.
type Walker struct {
	c      *Client
	loaded map[cell]bool
	nodes  map[int64]mapillary.Point
	adj    map[int64]map[int64]bool
	split  edge // the segment the start point divides; zero when it is a node
	// bridges holds the way id of each segment on a bridge
	bridges map[edge]int64

	path      []Point
	walked    map[edge]bool
	junctions []int   // indexes in path where more than one way on existed
	pending   []int64 // retrace steps still to hand out after a turn-around
}

// Start snaps p to the closest walkable way within radiusM and starts a walk there, heading the longer way. It
// returns ErrNoWay when no way is that close and ErrUnavailable when there is no map data to look in.
func (c *Client) Start(ctx context.Context, p mapillary.Point, radiusM float64) (*Walker, error) {
	return c.start(ctx, p, radiusM, (*Walker).longer)
}

// StartToward is Start heading the way closest to the compass bearing headingDeg instead of the longer one.
func (c *Client) StartToward(ctx context.Context, p mapillary.Point, radiusM, headingDeg float64) (*Walker, error) {
	return c.start(ctx, p, radiusM, func(w *Walker, _ context.Context, start int64) int64 {
		ways := w.from(nil, start, nil)
		for i, on := range ways {
			ways[i].turn = turnDeg(headingDeg, mapillary.Bearing(w.nodes[start], w.nodes[on.to]))
		}

		to, _ := pick(ways, "")

		return to
	})
}

func (c *Client) start(ctx context.Context, p mapillary.Point, radiusM float64, firstWay func(*Walker, context.Context, int64) int64) (*Walker, error) {
	w := &Walker{
		c: c, loaded: map[cell]bool{}, nodes: map[int64]mapillary.Point{}, adj: map[int64]map[int64]bool{},
		walked: map[edge]bool{}, bridges: map[edge]int64{},
	}

	if err := w.loadAround(ctx, p, radiusM); err != nil {
		return nil, err
	}

	start, err := w.snap(p, radiusM)
	if err != nil {
		return nil, err
	}

	w.path = []Point{{Point: w.nodes[start], id: start}}

	first := firstWay(w, ctx, start)
	if len(w.adj[start]) > 1 {
		w.junctions = []int{0} // the other way from the start is a way on, for a later dead end
	}

	w.push(first)

	return w, nil
}

// Points is the path walked and about to be walked, from the start. It only ever grows.
func (w *Walker) Points() []Point { return w.path }

// Next appends the next node: the straightest way on, or the one branch names. At a dead end it turns around and
// retraces to the latest junction with a way not yet walked. With none left it returns mapillary.ErrEndOfPath.
func (w *Walker) Next(ctx context.Context, branch string) error {
	if len(w.pending) > 0 {
		w.push(w.pending[0])
		w.pending = w.pending[1:]

		return nil
	}

	last := len(w.path) - 1

	ways, err := w.waysOn(ctx, last)
	if err != nil {
		return err
	}

	if len(ways) == 0 {
		return w.turnAround(ctx)
	}

	to, ok := pick(ways, branch)
	if !ok {
		return fmt.Errorf("%w: %q", mapillary.ErrNoBranch, branch)
	}

	if len(ways) > 1 {
		w.junctions = append(w.junctions, last)
	}

	w.push(to)

	return nil
}

// Branches lists the ways on from the path's end, left to right, when there is more than one; otherwise it returns
// nil. A branch is named by its next node.
func (w *Walker) Branches(ctx context.Context) ([]mapillary.Branch, error) {
	ways, err := w.waysOn(ctx, len(w.path)-1)
	if err != nil || len(ways) < 2 {
		return nil, err
	}

	def, _ := pick(ways, "")
	out := make([]mapillary.Branch, len(ways))

	for i, on := range ways {
		out[i] = mapillary.Branch{Sequence: strconv.FormatInt(on.to, 10), TurnDeg: on.turn, Default: on.to == def}
	}

	slices.SortStableFunc(out, func(a, b mapillary.Branch) int { return cmp.Compare(a.TurnDeg, b.TurnDeg) })

	return out, nil
}

type onward struct {
	to   int64
	turn float64 // degrees off the direction of travel, negative left
}

// pick is the node asked for by branch, else the one closest to straight ahead.
func pick(ways []onward, branch string) (int64, bool) {
	var best onward

	found := false

	for _, o := range ways {
		if branch != "" && strconv.FormatInt(o.to, 10) != branch {
			continue
		}

		if !found || math.Abs(o.turn) < math.Abs(best.turn) {
			best, found = o, true
		}
	}

	return best.to, found
}

// waysOn lists the segments not yet walked from the node at path index i.
func (w *Walker) waysOn(ctx context.Context, i int) ([]onward, error) {
	cur := w.path[i]

	if err := w.load(ctx, cellAt(cur.Point)); err != nil {
		return nil, err
	}

	var prev *mapillary.Point
	if i > 0 {
		prev = &w.path[i-1].Point
	}

	return w.from(prev, cur.id, w.walked), nil
}

// from lists the ways from node at, reached from prev, that skip does not hold, in node order.
func (w *Walker) from(prev *mapillary.Point, at int64, skip map[edge]bool) []onward {
	here := w.nodes[at]

	var out []onward

	for to := range w.adj[at] {
		if skip[edgeOf(at, to)] {
			continue
		}

		o := onward{to: to}
		if prev != nil {
			o.turn = turnDeg(mapillary.Bearing(*prev, here), mapillary.Bearing(here, w.nodes[to]))
		}

		out = append(out, o)
	}

	slices.SortFunc(out, func(a, b onward) int { return cmp.Compare(a.to, b.to) }) // map order is random

	return out
}

// turnDeg is the turn from bearing a to bearing b in [-180, 180), negative left.
func turnDeg(a, b float64) float64 { return math.Mod(b-a+540, 360) - 180 }

func (w *Walker) push(to int64) {
	last := w.path[len(w.path)-1]
	p := w.nodes[to]
	w.walked[edgeOf(last.id, to)] = true
	w.path = append(w.path, Point{
		Point: p, id: to, CumM: last.CumM + mapillary.DistanceM(last.Point, p), Bridge: w.bridges[edgeOf(last.id, to)],
	})
}

// turnAround retraces the path back to the latest junction with a way not yet walked.
func (w *Walker) turnAround(ctx context.Context) error {
	for len(w.junctions) > 0 {
		j := w.junctions[len(w.junctions)-1]

		ways, err := w.waysOn(ctx, j)
		if err != nil {
			return err
		}

		if len(ways) > 0 {
			w.pending = wayBack(w.path[j:])

			return w.Next(ctx, "")
		}

		w.junctions = w.junctions[:len(w.junctions)-1]
	}

	return mapillary.ErrEndOfPath
}

// wayBack lists the nodes from the end of path to its first one, skipping every loop on it, so that excursions
// already retraced are not walked again.
func wayBack(path []Point) []int64 {
	ids := make([]int64, 0, len(path))

	for _, p := range path {
		if i := slices.Index(ids, p.id); i >= 0 {
			ids = ids[:i+1]
		} else {
			ids = append(ids, p.id)
		}
	}

	slices.Reverse(ids)

	return ids[1:]
}

// longer is the neighbour of start whose straightest way on goes furthest, looking up to exploreM.
func (w *Walker) longer(ctx context.Context, start int64) int64 {
	var best int64

	bestM := -1.0

	for _, o := range w.from(nil, start, nil) {
		if m := w.explore(ctx, start, o.to); m > bestM {
			best, bestM = o.to, m
		}
	}

	return best
}

// explore is the length of the straightest way from a through b. Map data that can't be loaded ends it there.
func (w *Walker) explore(ctx context.Context, a, b int64) float64 {
	seen := map[edge]bool{edgeOf(a, b): true}
	length := mapillary.DistanceM(w.nodes[a], w.nodes[b])

	for length < exploreM && w.load(ctx, cellAt(w.nodes[b])) == nil {
		prev := w.nodes[a]

		to, ok := pick(w.from(&prev, b, seen), "")
		if !ok {
			break
		}

		seen[edgeOf(b, to)] = true
		length += mapillary.DistanceM(w.nodes[b], w.nodes[to])
		a, b = b, to
	}

	return min(length, exploreM)
}

// loadAround loads every cell within radiusM of p.
func (w *Walker) loadAround(ctx context.Context, p mapillary.Point, radiusM float64) error {
	for _, at := range cellsWithin(p, radiusM, 1) {
		if err := w.load(ctx, at); err != nil {
			return err
		}
	}

	return nil
}

// load adds a cell's ways to the graph. A way crossing a node is in that node's cell, so the node's junction is
// complete once its cell is loaded.
func (w *Walker) load(ctx context.Context, at cell) error {
	if w.loaded[at] {
		return nil
	}

	ways, err := w.c.ways(ctx, at)
	if err != nil {
		return err
	}

	for _, wy := range ways {
		for i, id := range wy.ids {
			w.nodes[id] = wy.points[i]

			if i > 0 && id != wy.ids[i-1] {
				w.add(edgeOf(id, wy.ids[i-1]), wy)
			}
		}
	}

	w.loaded[at] = true

	return nil
}

// add puts a segment of a way into the graph, unless the start point has divided it.
func (w *Walker) add(e edge, of way) {
	if e == w.split {
		return
	}

	if of.bridge != "" {
		w.bridges[e] = of.id
	}

	w.link(e[0], e[1])
}

func (w *Walker) link(a, b int64) {
	for _, e := range [][2]int64{{a, b}, {b, a}} {
		if w.adj[e[0]] == nil {
			w.adj[e[0]] = map[int64]bool{}
		}

		w.adj[e[0]][e[1]] = true
	}
}

// snap returns the node of the point on the graph closest to p, dividing the segment it falls in.
func (w *Walker) snap(p mapillary.Point, radiusM float64) (int64, error) {
	best, bestM := edge{}, math.Inf(1)

	var at mapillary.Point

	for a, tos := range w.adj {
		for b := range tos {
			q := closest(p, w.nodes[a], w.nodes[b])

			// ties (two ways on one spot) break by node ids, as map order is random
			if m := mapillary.DistanceM(p, q); m < bestM || m == bestM && slices.Compare([]int64{a, b}, best[:]) < 0 {
				best, bestM, at = edge{a, b}, m, q
			}
		}
	}

	if bestM > radiusM {
		return 0, ErrNoWay
	}

	for _, id := range best {
		if mapillary.DistanceM(at, w.nodes[id]) <= snapNodeM {
			return id, nil
		}
	}

	a, b := best[0], best[1]
	w.split = edgeOf(a, b)
	delete(w.adj[a], b)
	delete(w.adj[b], a)
	w.nodes[startID] = at
	w.link(a, startID)
	w.link(startID, b)

	// both halves are on the bridge the segment was; 0 is the ground
	w.bridges[edgeOf(a, startID)], w.bridges[edgeOf(startID, b)] = w.bridges[w.split], w.bridges[w.split]

	return startID, nil
}

// closest is the point of segment ab nearest to p, on a plane flat around p.
func closest(p, a, b mapillary.Point) mapillary.Point {
	k := math.Cos(p.Lat * math.Pi / 180)
	dx, dy := (b.Lon-a.Lon)*k, b.Lat-a.Lat

	t := 0.0
	if l := dx*dx + dy*dy; l > 0 {
		t = max(0, min(1, ((p.Lon-a.Lon)*k*dx+(p.Lat-a.Lat)*dy)/l))
	}

	return mapillary.Point{Lat: a.Lat + (b.Lat-a.Lat)*t, Lon: a.Lon + (b.Lon-a.Lon)*t}
}

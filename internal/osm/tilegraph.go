package osm

import (
	"cmp"
	"hash/fnv"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/andboson/pitpat/internal/mapillary"
)

// Tiles are drawn for display: paths that meet often share no point. This file rejoins them. Lines are joined where a
// point lies on another line, where a line ends close to another, and where two cross, all only at the same level.

const (
	tileZoom = 14
	// how close, in tile units (about 0.4 m), a point must be to a line to join it.
	onLine  = 1.5
	nearEnd = 4.0 // for a line's end
	// bucket is the side of the squares segments are indexed by.
	bucket = 64
	// levelBits is room for a level in a node id, above two 26-bit coordinates.
	levelBits, coordBits = 11, 26
)

// level is where a line runs: ground, bridge or tunnel, and on which floor. Zero is the open ground.
type level int

func levelOf(tags map[string]string) level {
	brunnel := slices.Index([]string{"", "bridge", "tunnel", "ford"}, tags["brunnel"])
	floor := func(key string) int {
		n, _ := strconv.Atoi(tags[key])

		return max(-8, min(7, n)) & 15
	}
	indoor := 0

	if tags["indoor"] == "1" {
		indoor = 1
	}

	return level(max(brunnel, 0) | floor("layer")<<2 | floor("level")<<6 | indoor<<10)
}

// vertex is a point at a level: lines meet where they share one.
type vertex struct {
	at grid
	on level
}

type segment struct {
	a, b grid
	on   level
}

type split struct {
	t float64
	v vertex
}

type line struct {
	points []grid
	on     level
	paved  bool
}

type rebuild struct {
	lines  []line
	segs   []segment // of every line, in order
	index  map[grid][]int
	ends   map[vertex]int // how many segments end at each vertex
	splits [][]split      // by segment
}

// tags maps a feature of the transportation layer to the OpenStreetMap tags the walking rules read; false for what
// is not a way there at all.
func tags(f feature) (map[string]string, bool) {
	class := f.tags["class"]
	// platforms are stops of public transport, which the path data leaves out
	if slices.Contains([]string{"", "transit", "rail", "ferry", "pier", "bridge"}, class) ||
		strings.HasSuffix(class, "_construction") || f.tags["subclass"] == "platform" {
		return nil, false
	}

	highway := class

	switch class {
	case "path":
		highway = cmp.Or(f.tags["subclass"], "path")
	case "minor":
		highway = "residential"
	}

	return map[string]string{
		"highway": highway, "foot": f.tags["foot"], "access": f.tags["access"], "surface": f.tags["surface"],
	}, true
}

// tileWays rebuilds the walkable ways of the tile at x, y from its features, cut to the tile's square.
func tileWays(features []feature, x, y int) []way {
	r := &rebuild{index: map[grid][]int{}, ends: map[vertex]int{}}

	for _, f := range features {
		osmTags, ok := tags(f)
		if !ok || !walkable(osmTags) {
			continue
		}

		for _, part := range f.parts {
			r.add(line{points: part, on: levelOf(f.tags), paved: paved(osmTags)})
		}
	}

	r.splits = make([][]split, len(r.segs))
	r.joinPoints()
	r.joinCrossings()

	return r.ways(grid{x * tileUnits, y * tileUnits})
}

func (r *rebuild) add(l line) {
	l.points = slices.Compact(slices.Clone(l.points))
	r.lines = append(r.lines, l)

	for i := 1; i < len(l.points); i++ {
		s := segment{a: l.points[i-1], b: l.points[i], on: l.on}
		k := len(r.segs)
		r.segs = append(r.segs, s)
		r.ends[vertex{s.a, s.on}]++
		r.ends[vertex{s.b, s.on}]++

		for bx := floorDiv(min(s.a.x, s.b.x)-int(nearEnd), bucket); bx <= floorDiv(max(s.a.x, s.b.x)+int(nearEnd), bucket); bx++ {
			for by := floorDiv(min(s.a.y, s.b.y)-int(nearEnd), bucket); by <= floorDiv(max(s.a.y, s.b.y)+int(nearEnd), bucket); by++ {
				r.index[grid{bx, by}] = append(r.index[grid{bx, by}], k)
			}
		}
	}
}

func floorDiv(a, b int) int { return int(math.Floor(float64(a) / float64(b))) }

// project returns how far point p is from the segment, and how far along it the closest point is, 0 to 1.
func (s segment) project(p grid) (float64, float64) {
	dx, dy := float64(s.b.x-s.a.x), float64(s.b.y-s.a.y)
	px, py := float64(p.x-s.a.x), float64(p.y-s.a.y)
	t := max(0, min(1, (px*dx+py*dy)/(dx*dx+dy*dy)))

	return math.Hypot(px-t*dx, py-t*dy), t
}

// joinPoints splits lines at the points of others that lie on them.
func (r *rebuild) joinPoints() {
	done := map[vertex]bool{}

	for _, s := range r.segs {
		for _, p := range []grid{s.a, s.b} {
			v := vertex{p, s.on}

			switch {
			case done[v]:
			case r.ends[v] == 1:
				r.joinEnd(v)
			default:
				r.joinInner(v)
			}

			done[v] = true
		}
	}
}

func (r *rebuild) near(p grid) []int {
	return r.index[grid{floorDiv(p.x, bucket), floorDiv(p.y, bucket)}]
}

// joinEnd joins a line's end to the closest other line, at any level: that is where levels meet.
func (r *rebuild) joinEnd(v vertex) {
	best, bestM, bestT := -1, nearEnd, 0.0

	for _, k := range r.near(v.at) {
		s := r.segs[k]
		if v.at == s.a || v.at == s.b {
			continue
		}

		if m, t := s.project(v.at); m <= bestM {
			best, bestM, bestT = k, m, t
		}
	}

	if best >= 0 {
		r.splits[best] = append(r.splits[best], split{bestT, v})
	}
}

// joinInner splits every line of the same level that passes through the point.
func (r *rebuild) joinInner(v vertex) {
	for _, k := range r.near(v.at) {
		s := r.segs[k]
		if s.on != v.on || v.at == s.a || v.at == s.b {
			continue
		}

		if m, t := s.project(v.at); m <= onLine && t > 0 && t < 1 {
			r.splits[k] = append(r.splits[k], split{t, v})
		}
	}
}

// joinCrossings splits lines of one level where they cross.
func (r *rebuild) joinCrossings() {
	done := map[[2]int]bool{}

	for _, near := range r.index {
		for i, a := range near {
			for _, b := range near[i+1:] {
				if !done[[2]int{a, b}] {
					done[[2]int{a, b}] = true

					r.cross(a, b)
				}
			}
		}
	}
}

func side(a, b, c grid) int { return (b.x-a.x)*(c.y-a.y) - (b.y-a.y)*(c.x-a.x) }

func (r *rebuild) cross(i, j int) {
	p, q := r.segs[i], r.segs[j]
	if p.on != q.on {
		return
	}

	qa, qb := side(p.a, p.b, q.a), side(p.a, p.b, q.b)
	pa, pb := side(q.a, q.b, p.a), side(q.a, q.b, p.b)

	if qa*qb >= 0 || pa*pb >= 0 {
		return
	}

	t, u := float64(pa)/float64(pa-pb), float64(qa)/float64(qa-qb)
	v := vertex{at: lerp(p.a, p.b, t), on: p.on}
	r.splits[i] = append(r.splits[i], split{t, v})
	r.splits[j] = append(r.splits[j], split{u, v})
}

func lerp(a, b grid, t float64) grid {
	return grid{a.x + int(math.Round(t*float64(b.x-a.x))), a.y + int(math.Round(t*float64(b.y-a.y)))}
}

// joined maps each line end that shares its point with a line of another level to that line's vertex.
func (r *rebuild) joined(chains [][]vertex) map[vertex]vertex {
	at := map[grid][]vertex{}

	for _, chain := range chains {
		for _, v := range chain {
			if !slices.Contains(at[v.at], v) {
				at[v.at] = append(at[v.at], v)
			}
		}
	}

	out := map[vertex]vertex{}

	for _, here := range at {
		r.joinLevels(here, out)
	}

	return out
}

// joinLevels joins the line ends among the vertices of one point to one of them.
func (r *rebuild) joinLevels(here []vertex, out map[vertex]vertex) {
	if len(here) < 2 {
		return
	}

	slices.SortFunc(here, func(a, b vertex) int { return cmp.Compare(a.on, b.on) }) // the same in every tile
	to := here[0]

	if i := slices.IndexFunc(here, func(v vertex) bool { return r.ends[v] != 1 }); i >= 0 {
		to = here[i]
	}

	for _, v := range here {
		if r.ends[v] == 1 && v != to {
			out[v] = to
		}
	}
}

// chains lists each line's vertices with the joins made on the way.
func (r *rebuild) chains() [][]vertex {
	out := make([][]vertex, len(r.lines))
	k := 0

	for i, l := range r.lines {
		for j := 1; j < len(l.points); j++ {
			slices.SortStableFunc(r.splits[k], func(a, b split) int { return cmp.Compare(a.t, b.t) })

			out[i] = append(out[i], vertex{l.points[j-1], l.on})

			for _, s := range r.splits[k] {
				out[i] = append(out[i], s.v)
			}

			k++
		}

		if n := len(l.points); n > 1 {
			out[i] = append(out[i], vertex{l.points[n-1], l.on})
		}
	}

	return out
}

// ways turns the chains into ways on the world's grid, whose node ids neighbouring tiles share.
func (r *rebuild) ways(origin grid) []way {
	chains := r.chains()
	joined := r.joined(chains)

	var out []way

	for i, chain := range chains {
		for j, v := range chain {
			if to, ok := joined[v]; ok {
				chain[j] = to
			}
		}

		for _, piece := range toSquare(slices.Compact(chain)) {
			out = append(out, newWay(piece, origin, r.lines[i].paved))
		}
	}

	return out
}

// toSquare cuts a chain to the tile's square: the buffer around it belongs to the neighbours.
func toSquare(chain []vertex) [][]vertex {
	var out [][]vertex

	var piece []vertex

	for i := 1; i < len(chain); i++ {
		a, b, ok := clip(chain[i-1], chain[i])
		if !ok {
			continue
		}

		if len(piece) == 0 || piece[len(piece)-1] != a {
			if len(piece) > 1 {
				out = append(out, piece)
			}

			piece = []vertex{a}
		}

		if b != a {
			piece = append(piece, b)
		}
	}

	if len(piece) > 1 {
		out = append(out, piece)
	}

	return out
}

// clip cuts the segment from a to b to the tile's square, false when none of it is inside (Liang-Barsky).
func clip(a, b vertex) (vertex, vertex, bool) {
	lo, hi := 0.0, 1.0
	dx, dy := b.at.x-a.at.x, b.at.y-a.at.y

	for _, edge := range [][2]int{{-dx, a.at.x}, {dx, tileUnits - a.at.x}, {-dy, a.at.y}, {dy, tileUnits - a.at.y}} {
		p, q := float64(edge[0]), float64(edge[1])

		switch {
		case p == 0 && q < 0:
			return a, b, false
		case p < 0:
			lo = max(lo, q/p)
		case p > 0:
			hi = min(hi, q/p)
		}
	}

	if lo > hi {
		return a, b, false
	}

	from, to := a, b
	if lo > 0 {
		from.at = lerp(a.at, b.at, lo)
	}

	if hi < 1 {
		to = vertex{at: lerp(a.at, b.at, hi), on: a.on}
	}

	return from, to, true
}

func newWay(piece []vertex, origin grid, hard bool) way {
	w := way{paved: hard}
	sum := fnv.New64a()

	for _, v := range piece {
		x, y := origin.x+v.at.x, origin.y+v.at.y
		id := int64(v.on)<<(2*coordBits) | int64(x)<<coordBits | int64(y)
		w.ids, w.points = append(w.ids, id), append(w.points, position(x, y))
		_, _ = sum.Write([]byte(strconv.FormatInt(id, 36) + " "))
	}

	w.id = int64(sum.Sum64() >> 1) //nolint:gosec // G115: 63 bits fit.

	return w
}

// stitch returns the node already there for a point on a tile's border, id itself when there is none. Two tiles cut
// a line at their shared border from different ends, so their points there can be a unit or two apart.
func stitch(id int64, has func(int64) bool) int64 {
	if has(id) {
		return id
	}

	var step int64

	switch {
	case (id>>coordBits)%tileUnits == 0: // on a border running north: the points differ in y
		step = 1
	case id%tileUnits == 0:
		step = 1 << coordBits
	default:
		return id
	}

	for _, d := range []int64{step, -step, 2 * step, -2 * step} {
		if has(id + d) {
			return id + d
		}
	}

	return id
}

// position is the place of a point of the world's grid (Web Mercator).
func position(x, y int) mapillary.Point {
	const world = tileUnits << tileZoom

	return mapillary.Point{
		Lat: math.Atan(math.Sinh(math.Pi*(1-2*float64(y)/world))) * 180 / math.Pi,
		Lon: float64(x)/world*360 - 180,
	}
}

package osm

import (
	"context"
	"hash/fnv"
	"log/slog"
	"slices"
	"strconv"
	"strings"

	"github.com/andboson/pitpat/internal/mapillary"
)

const (
	storeyM   = 3.0
	maxHeight = 1000.0 // taller is a mapping mistake
	// insideM is how far within a footprint a way must run to be going through it, not along its wall.
	insideM = 0.3
	// reachM is how far past the radius a building's ways are looked for, so that a mis-mapped giant can't
	// ask for cell after cell.
	reachM = 1000.0
)

// Building is one block: its outline counterclockwise (north up), then its courtyards clockwise, each ring closed.
type Building struct {
	Rings   [][]mapillary.Point `json:"rings"`
	HeightM float64             `json:"heightM"`
}

// footprint is one block of a mapped building, so a way through one leaves the others standing.
type footprint struct {
	area // for its id, rings and bounding box

	heightM float64
}

var buildingLayer = layer[footprint]{
	dir: "buildings-500m", div: 2, query: buildingQuery, parse: parseBuildings,
	id:   func(f footprint) string { return f.id },
	near: func(f footprint, at circle) bool { return reaches(f.area, at) },
}

// Buildings lists the buildings within radiusM of p, without those a walkable way runs through; partial means some of
// the map data there couldn't be loaded.
func (c *Client) Buildings(ctx context.Context, p mapillary.Point, radiusM float64) ([]Building, bool, error) {
	found, partial, err := around(ctx, c, buildingLayer, circle{p, radiusM})
	if err != nil {
		return nil, false, err
	}

	// every way of the same cells: a large building can be entered far outside the radius
	ways, waysPartial, err := around(ctx, c, everyWay(), circle{p, radiusM})
	if err != nil {
		return nil, false, err
	}

	found = slices.DeleteFunc(found, func(f footprint) bool { return slices.ContainsFunc(ways, f.entered) })

	// and in the other cells those left reach into
	checked := map[string]bool{}
	for _, w := range ways {
		checked[walkLayer.id(w)] = true
	}

	beyond, beyondPartial, err := c.waysBeyond(ctx, circle{p, radiusM}, found, checked)
	if err != nil {
		return nil, false, err
	}

	out := []Building{}

	for _, f := range found {
		if slices.ContainsFunc(beyond, f.entered) {
			continue
		}

		out = append(out, Building{Rings: f.Rings, HeightM: f.heightM})
	}

	return out, partial || waysPartial || beyondPartial, nil
}

// everyWay is walkLayer without its distance limit.
func everyWay() layer[way] {
	all := walkLayer
	all.near = func(way, circle) bool { return true }

	return all
}

// waysBeyond lists the unchecked ways of the cells the footprints reach outside those around at; it fails only when
// ctx ends.
func (c *Client) waysBeyond(
	ctx context.Context, at circle, found []footprint, checked map[string]bool,
) ([]way, bool, error) {
	near := cellsWithin(at.p, at.radiusM, 1)
	cells := slices.DeleteFunc(cellsWithin(at.p, at.radiusM+reachM, 1), func(in cell) bool {
		return slices.Contains(near, in) || !slices.ContainsFunc(found, func(f footprint) bool { return f.spans(in) })
	})
	// as in around: a cell that failed waits behind the others
	slices.SortStableFunc(cells, func(a, b cell) int {
		return c.failedAt(walkLayer.file(a)).Compare(c.failedAt(walkLayer.file(b)))
	})

	var out []way

	partial := false

	for _, in := range cells {
		ways, err := c.ways(ctx, in)
		if err != nil {
			if ctx.Err() != nil {
				return nil, false, err
			}

			slog.Warn("part of the map data is missing", "err", err)

			partial = true

			continue
		}

		out = appendNear(out, checked, ways, everyWay(), at)
	}

	return out, partial, nil
}

// spans reports whether the footprint's bounding box is in the cell.
func (f footprint) spans(in cell) bool {
	lo, hi := cellAt(f.lo), cellAt(f.hi)

	return in.x >= lo.x && in.x <= hi.x && in.y >= lo.y && in.y <= hi.y
}

// entered reports whether the way runs inside the footprint; a courtyard is outside it.
func (f footprint) entered(w way) bool {
	for i := 1; i < len(w.points); i++ {
		a, b := w.points[i-1], w.points[i]
		if max(a.Lat, b.Lat) < f.lo.Lat || min(a.Lat, b.Lat) > f.hi.Lat ||
			max(a.Lon, b.Lon) < f.lo.Lon || min(a.Lon, b.Lon) > f.hi.Lon {
			continue
		}

		// between two crossings of the outline, a segment is inside all the way or not at all
		cuts := crossings(a, b, f.Rings)
		for k := 1; k < len(cuts); k++ {
			if f.deep(a, b, cuts[k-1], cuts[k]) {
				return true
			}
		}
	}

	return false
}

// deep reports whether the stretch of a to b between two crossings (0 to 1) is inside, and somewhere clear of the walls.
func (f footprint) deep(a, b mapillary.Point, from, to float64) bool {
	along := func(t float64) mapillary.Point {
		return mapillary.Point{Lat: a.Lat + (b.Lat-a.Lat)*t, Lon: a.Lon + (b.Lon-a.Lon)*t}
	}

	if !inside(along((from+to)/2), f.Rings) {
		return false
	}

	// looked at every insideM at most: the middle alone can be by a corner while the rest is far inside
	n := int((to-from)*mapillary.DistanceM(a, b)/insideM) + 1
	for i := range n {
		p := along(from + (to-from)*(float64(i)+0.5)/float64(n))

		if !slices.ContainsFunc(f.Rings, func(ring []mapillary.Point) bool { return passes(ring, p, insideM) }) {
			return true
		}
	}

	return false
}

// crossings lists, in order, where along a to b (0 to 1) the segment meets an edge of the rings, ends included.
func crossings(a, b mapillary.Point, rs [][]mapillary.Point) []float64 {
	cuts := []float64{0, 1}
	dx, dy := b.Lon-a.Lon, b.Lat-a.Lat

	for _, ring := range rs {
		for i := 1; i < len(ring); i++ {
			c, d := ring[i-1], ring[i]
			ex, ey := d.Lon-c.Lon, d.Lat-c.Lat

			den := dx*ey - dy*ex
			if den == 0 {
				continue
			}

			t := ((c.Lon-a.Lon)*ey - (c.Lat-a.Lat)*ex) / den
			u := ((c.Lon-a.Lon)*dy - (c.Lat-a.Lat)*dx) / den

			if t > 0 && t < 1 && u >= 0 && u <= 1 {
				cuts = append(cuts, t)
			}
		}
	}

	slices.Sort(cuts)

	return cuts
}

// inside reports whether p is within an odd number of the rings.
func inside(p mapillary.Point, rs [][]mapillary.Point) bool {
	in := false

	for _, ring := range rs {
		for i := 1; i < len(ring); i++ {
			a, b := ring[i-1], ring[i]
			if (a.Lat > p.Lat) != (b.Lat > p.Lat) && p.Lon < a.Lon+(b.Lon-a.Lon)*(p.Lat-a.Lat)/(b.Lat-a.Lat) {
				in = !in
			}
		}
	}

	return in
}

// blocks sorts a footprint's rings into blocks: an outline and the courtyards in it, turned as Building says.
func blocks(rs [][]mapillary.Point) [][][]mapillary.Point {
	enclosing := ringsAround(rs)

	var out [][][]mapillary.Point

	at := map[int]int{} // outline's ring to its block

	for i, ring := range rs {
		if len(enclosing[i])%2 == 0 {
			at[i] = len(out)
			out = append(out, [][]mapillary.Point{turned(ring, false)})
		}
	}

	for i, ring := range rs {
		if len(enclosing[i])%2 == 0 {
			continue
		}

		// the outline just around a courtyard has one ring less around it
		if j := slices.IndexFunc(enclosing[i], func(j int) bool { return len(enclosing[j]) == len(enclosing[i])-1 }); j >= 0 {
			block := at[enclosing[i][j]]
			out[block] = append(out[block], turned(ring, true))
		}
	}

	return out
}

// ringsAround lists the rings around each ring, judged by the middle of its first edge since rings can share corners.
func ringsAround(rs [][]mapillary.Point) [][]int {
	out := make([][]int, len(rs))

	for i, ring := range rs {
		mid := mapillary.Point{Lat: (ring[0].Lat + ring[1].Lat) / 2, Lon: (ring[0].Lon + ring[1].Lon) / 2}

		for j := range rs {
			if i != j && inside(mid, rs[j:j+1]) {
				out[i] = append(out[i], j)
			}
		}
	}

	return out
}

// turned is the ring going clockwise or not, seen with north up.
func turned(ring []mapillary.Point, clockwise bool) []mapillary.Point {
	var doubled float64 // twice the area, positive counterclockwise

	for i := 1; i < len(ring); i++ {
		a, b := ring[i-1], ring[i]
		doubled += (a.Lon-ring[0].Lon)*(b.Lat-ring[0].Lat) - (b.Lon-ring[0].Lon)*(a.Lat-ring[0].Lat)
	}

	out := slices.Clone(ring)
	if (doubled < 0) != clockwise {
		slices.Reverse(out)
	}

	return out
}

func buildingQuery(at cell) string {
	return `[out:json][timeout:25];(way["building"]` + bbox(at) + `;rel["building"]["type"="multipolygon"]` +
		bbox(at) + `;);out geom qt;`
}

func parseBuildings(data []byte) ([]footprint, error) {
	elements, err := decode(data)
	if err != nil {
		return nil, err
	}

	var out []footprint

	for _, e := range elements {
		if !standing(e.Tags) {
			continue
		}

		id := e.Type + strconv.FormatInt(e.ID, 10)
		for i, rings := range blocks(outline(e)) {
			block := bounded(id+"/"+strconv.Itoa(i), Area{Rings: rings})
			out = append(out, footprint{area: block, heightM: height(id, e.Tags)})
		}
	}

	return out, nil
}

// standing reports whether these tags are of a building with walls above the ground.
func standing(tags map[string]string) bool {
	switch tags["building"] {
	case "", "no", "roof":
		return false
	}

	return tags["location"] != "underground" && tags["parking"] != "underground" &&
		!strings.HasPrefix(tags["layer"], "-")
}

// height is the mapped height in meters, else from the floor count, else 1 to 3 storeys picked by the id.
func height(id string, tags map[string]string) float64 {
	if h, ok := positive(strings.TrimSuffix(tags["height"], "m")); ok {
		return h
	}

	if levels, ok := positive(tags["building:levels"]); ok && levels*storeyM <= maxHeight {
		return levels * storeyM
	}

	h := fnv.New32a()
	_, _ = h.Write([]byte(id))

	return float64(1+h.Sum32()%3) * storeyM
}

func positive(s string) (float64, bool) {
	v, err := strconv.ParseFloat(strings.TrimSpace(s), 64)

	return v, err == nil && v > 0 && v <= maxHeight
}

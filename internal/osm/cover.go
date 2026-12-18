package osm

import (
	"cmp"
	"context"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/andboson/pitpat/internal/mapillary"
)

// Kind is what a piece of ground is covered with.
type Kind string

// The kinds of ground cover.
const (
	Water  Kind = "water"
	Forest Kind = "forest"
	Grass  Kind = "grass"
	Paved  Kind = "paved"
	Sand   Kind = "sand"  // beaches
	Urban  Kind = "urban" // built-up land: no meadow between the houses
)

// Growth is what else an area's use says about its plants, "" for nothing more than its Kind does.
type Growth string

// The uses of ground that plants tell apart.
const (
	Park  Growth = "park" // gardens too
	Scrub Growth = "scrub"
	Pitch Growth = "pitch" // for sport: only a mapped tree grows on it
)

var growths = map[string]Growth{"leisure=park": Park, "leisure=garden": Park, "natural=scrub": Scrub, "leisure=pitch": Pitch}

// coverFilters pick the areas that coverKind knows.
var coverFilters = []string{
	`["natural"~"^(water|wood|grassland|heath|scrub|beach|sand)$"]`,
	`["landuse"~"^(reservoir|basin|forest|grass|meadow|village_green|recreation_ground|cemetery|residential|commercial|retail|industrial)$"]`,
	`["leisure"~"^(park|garden|pitch|golf_course)$"]`,
	`["natural"="coastline"]`,
	`["amenity"="parking"]`,
	`["place"="square"]`,
	`["highway"]["area"="yes"]`,
	`["highway"="pedestrian"]["type"="multipolygon"]`,
}

// sportSurfaces are the hard surfaces only sports grounds are tagged with, besides hardSurfaces.
var sportSurfaces = []string{"acrylic", "decoturf", "hard", "tartan"}

var coverKinds = map[string]Kind{
	"natural=water": Water, "landuse=reservoir": Water, "landuse=basin": Water,
	"natural=wood": Forest, "landuse=forest": Forest,
	"natural=grassland": Grass, "natural=heath": Grass, "natural=scrub": Grass,
	"landuse=grass": Grass, "landuse=meadow": Grass, "landuse=village_green": Grass,
	"landuse=recreation_ground": Grass, "landuse=cemetery": Grass,
	"leisure=park": Grass, "leisure=garden": Grass, "leisure=pitch": Grass, "leisure=golf_course": Grass,
	"natural=beach": Sand, "natural=sand": Sand,
	"landuse=residential": Urban, "landuse=commercial": Urban, "landuse=retail": Urban, "landuse=industrial": Urban,
	"amenity=parking": Paved, "place=square": Paved,
}

// Area is ground of one kind. A point is inside when it is inside an odd number of the rings, so holes are rings too.
type Area struct {
	Kind   Kind                `json:"kind"`
	Growth Growth              `json:"growth,omitempty"`
	Leaf   string              `json:"leaf,omitempty"` // "broadleaved" or "needleleaved" where the map says, else ""
	Rings  [][]mapillary.Point `json:"rings"`
}

type area struct {
	Area

	id     string
	lo, hi mapillary.Point // the corners of its bounding box
}

// size is only for ordering areas of one neighbourhood.
func (a area) size() float64 { return (a.hi.Lat - a.lo.Lat) * (a.hi.Lon - a.lo.Lon) }

// rank puts water over the rest: a river's box can be larger than that of the park it crosses.
func (a area) rank() int {
	if a.Kind == Water {
		return 1
	}

	return 0
}

// coverLayer caches under cover2: cells cached under cover lack beaches, built-up land and coastlines.
var coverLayer = layer[area]{
	dir: "cover2", query: coverQuery, parse: parseCover,
	id:   func(a area) string { return a.id },
	near: reaches,
}

// Cover lists the ground cover within radiusM of p in the order to draw it: larger areas first, so smaller ones show
// over them, and water last; partial means some of the map data there couldn't be loaded.
func (c *Client) Cover(ctx context.Context, p mapillary.Point, radiusM float64) ([]Area, bool, error) {
	found, partial, err := around(ctx, c, coverLayer, circle{p, radiusM})
	if err != nil {
		return nil, false, err
	}

	slices.SortStableFunc(found, func(a, b area) int {
		return cmp.Or(cmp.Compare(a.rank(), b.rank()), cmp.Compare(b.size(), a.size()))
	})

	out := make([]Area, len(found))
	for i, a := range found {
		out[i] = a.Area
	}

	return out, partial, nil
}

// reaches reports whether the area's bounding box meets the circle's; an area all around the circle has no outline
// near it, so the outline can't be what is asked about.
func reaches(a area, at circle) bool {
	dLat := at.radiusM / mapillary.DistanceM(mapillary.Point{Lat: at.p.Lat}, mapillary.Point{Lat: at.p.Lat + 1})
	dLon := at.radiusM / mapillary.DistanceM(at.p, mapillary.Point{Lat: at.p.Lat, Lon: at.p.Lon + 1})

	return a.lo.Lat <= at.p.Lat+dLat && a.hi.Lat >= at.p.Lat-dLat &&
		a.lo.Lon <= at.p.Lon+dLon && a.hi.Lon >= at.p.Lon-dLon
}

// coverQuery asks for the areas crossing the cell and, since those have no outline in it, the ones around its centre.
// ponytail: is_in knows no unnamed multipolygon, so a cell wholly inside one shows default ground; finding those takes
// a much wider, slower search for relations.
func coverQuery(at cell) string {
	deg := func(n int) string { return strconv.FormatFloat((float64(n)+0.5)*at.deg(), 'f', 3, 64) }

	var q strings.Builder

	q.WriteString("[out:json][timeout:25];is_in(" + deg(at.y) + "," + deg(at.x) + ")->.a;(")

	for _, f := range coverFilters {
		for _, kind := range []string{"way", "rel"} {
			q.WriteString(kind + f + bbox(at) + ";" + kind + "(pivot.a)" + f + ";")
		}
	}

	q.WriteString(");out geom qt;")

	return q.String()
}

func parseCover(data []byte) ([]area, error) {
	elements, err := decode(data)
	if err != nil {
		return nil, err
	}

	var out []area

	var coasts []element

	for _, e := range elements {
		if e.Type == "way" && e.Tags["natural"] == "coastline" {
			coasts = append(coasts, e)

			continue
		}

		kind := coverKind(e.Tags)
		if kind == "" {
			continue
		}

		if rs := outline(e); len(rs) > 0 {
			a := Area{Kind: kind, Growth: growth(e.Tags), Leaf: leafType(e.Tags), Rings: rs}
			out = append(out, bounded(e.Type+strconv.FormatInt(e.ID, 10), a))
		}
	}

	return append(out, seas(coasts)...), nil
}

// coverKind is what an area with these tags looks like from above, "" for nothing that shows on the ground.
func coverKind(tags map[string]string) Kind {
	if tags["location"] == "underground" || tags["parking"] == "underground" || tags["covered"] == "yes" {
		return ""
	}

	for _, key := range []string{"natural", "landuse", "leisure", "amenity", "place"} {
		if kind := coverKinds[key+"="+tags[key]]; kind != "" {
			return surfaced(kind, tags["surface"])
		}
	}

	if tags["highway"] != "" && (tags["area"] == "yes" || tags["type"] == "multipolygon") {
		return Paved
	}

	return ""
}

func growth(tags map[string]string) Growth {
	return cmp.Or(growths["leisure="+tags["leisure"]], growths["natural="+tags["natural"]])
}

// leafType is "broadleaved" or "needleleaved" where the map says which, else "".
func leafType(tags map[string]string) string {
	if t := tags["leaf_type"]; t == "broadleaved" || t == "needleleaved" {
		return t
	}

	return ""
}

// surfaced is what an area of this kind looks like with this surface: a hard sports pitch is not grass.
func surfaced(kind Kind, surface string) Kind {
	if kind == Grass && (slices.Contains(hardSurfaces, surface) || slices.Contains(sportSurfaces, surface)) {
		return Paved
	}

	return kind
}

// outline is the closed rings of a way or a multipolygon; what doesn't close is left out.
func outline(e element) [][]mapillary.Point {
	var parts [][]mapillary.Point

	switch {
	case e.Type == "way":
		parts = [][]mapillary.Point{e.Geometry}
	case e.Type == "relation" && e.Tags["type"] == "multipolygon":
		for _, m := range e.Members {
			if m.Type == "way" && len(m.Geometry) > 1 {
				parts = append(parts, m.Geometry)
			}
		}
	}

	return rings(parts)
}

// rings joins lines that share end points into closed rings, whichever way round each was mapped.
func rings(parts [][]mapillary.Point) [][]mapillary.Point {
	var out [][]mapillary.Point

	for len(parts) > 0 {
		ring := slices.Clone(parts[0])
		parts = parts[1:]

		for len(ring) > 0 && ring[0] != ring[len(ring)-1] {
			next, rest := continuation(ring[len(ring)-1], parts)
			if next == nil {
				break
			}

			ring, parts = append(ring, next[1:]...), rest
		}

		if len(ring) >= 4 && ring[0] == ring[len(ring)-1] {
			out = append(out, ring)
		}
	}

	return out
}

// continuation takes out of parts the line starting or ending at end, turned to start there.
func continuation(end mapillary.Point, parts [][]mapillary.Point) ([]mapillary.Point, [][]mapillary.Point) {
	for i, p := range parts {
		if p[len(p)-1] == end {
			p = slices.Clone(p)
			slices.Reverse(p)
		}

		if p[0] == end {
			return p, slices.Delete(parts, i, i+1)
		}
	}

	return nil, parts
}

func bounded(id string, a Area) area {
	out := area{Area: a, id: id, lo: a.Rings[0][0], hi: a.Rings[0][0]}

	for _, ring := range a.Rings {
		for _, p := range ring {
			out.lo = mapillary.Point{Lat: min(out.lo.Lat, p.Lat), Lon: min(out.lo.Lon, p.Lon)}
			out.hi = mapillary.Point{Lat: max(out.hi.Lat, p.Lat), Lon: max(out.hi.Lon, p.Lon)}
		}
	}

	return out
}

// seaM is how far from the coast the sea is drawn; seaStepM the shortest stretch of coast that gets a piece of it.
// seaM is how far from the coast the sea is drawn; seaStepM the shortest stretch of coast that gets a piece of it.
const (
	seaM     = 1000.0
	seaStepM = 10.0
)

// seas is the water to the right of the open coastlines, which OSM maps with the land on their left: a quad for each
// stretch of coast, reaching seaM to the right or as far as the first coast in its way. Quads, because rings drawn
// together cancel where they overlap; closed coastlines (islands) only stop the sea of the others.
// ponytail: stretches are straight and unjoined, so the sea has thin wedges missing outside a bend of the coast.
func seas(coasts []element) []area {
	if len(coasts) == 0 {
		return nil
	}

	w := newSeaWorld(coasts)

	var out []area

	for _, c := range coasts {
		line := c.Geometry
		if len(line) < 2 || line[0] == line[len(line)-1] {
			continue
		}

		from := line[0]

		for i, to := range line[1:] {
			if i < len(line)-2 && w.length(from, to) < seaStepM {
				continue // mapped in metres' steps: too short to tell which way it faces
			}

			out = append(out, w.quad(c.ID, len(out), from, to))
			from = to
		}
	}

	return out
}

// seaWorld is the coasts in meters east and north of the first one's start, which the sea stops at.
type seaWorld struct {
	ref, scale mapillary.Point // the origin, and the meters in a degree of latitude (Lat) and of longitude (Lon)
	shores     [][2][2]float64
}

func newSeaWorld(coasts []element) seaWorld {
	ref := coasts[0].Geometry[0]
	mLat := mapillary.DistanceM(mapillary.Point{}, mapillary.Point{Lat: 1})
	w := seaWorld{ref: ref, scale: mapillary.Point{Lat: mLat, Lon: mLat * math.Cos(ref.Lat*math.Pi/180)}}

	for _, c := range coasts {
		for i := range len(c.Geometry) - 1 {
			w.shores = append(w.shores, [2][2]float64{w.metres(c.Geometry[i]), w.metres(c.Geometry[i+1])})
		}
	}

	return w
}

func (w seaWorld) metres(p mapillary.Point) [2]float64 {
	return [2]float64{(p.Lon - w.ref.Lon) * w.scale.Lon, (p.Lat - w.ref.Lat) * w.scale.Lat}
}

func (w seaWorld) length(a, b mapillary.Point) float64 {
	p, q := w.metres(a), w.metres(b)

	return math.Hypot(q[0]-p[0], q[1]-p[1])
}

// quad is the sea to the right of the coast from from to to, as far as the nearest shore.
func (w seaWorld) quad(id int64, n int, from, to mapillary.Point) area {
	a, b := w.metres(from), w.metres(to)
	length := math.Hypot(b[0]-a[0], b[1]-a[1])
	right := [2]float64{(b[1] - a[1]) / length, (a[0] - b[0]) / length}
	mid := [2]float64{(a[0] + b[0]) / 2, (a[1] + b[1]) / 2}
	reach := seaM

	for _, s := range w.shores {
		ex, ey := s[1][0]-s[0][0], s[1][1]-s[0][1]
		den := right[0]*ey - right[1]*ex

		if den == 0 {
			continue
		}

		dx, dy := s[0][0]-mid[0], s[0][1]-mid[1]
		t := (dx*ey - dy*ex) / den             // along the ray
		u := (dx*right[1] - dy*right[0]) / den // along the shore, 0 to 1

		if t > 1 && t < reach && u >= 0 && u <= 1 {
			reach = t
		}
	}

	away := func(p mapillary.Point) mapillary.Point {
		return mapillary.Point{Lat: p.Lat + right[1]*reach/w.scale.Lat, Lon: p.Lon + right[0]*reach/w.scale.Lon}
	}
	quad := []mapillary.Point{from, to, away(to), away(from), from}

	return bounded("sea"+strconv.FormatInt(id, 10)+"_"+strconv.Itoa(n), Area{Kind: Water, Rings: [][]mapillary.Point{quad}})
}

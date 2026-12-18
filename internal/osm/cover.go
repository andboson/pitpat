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
	deg := func(n int) string { return strconv.FormatFloat((float64(n)+0.5)*cellDeg, 'f', 3, 64) }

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

	for _, e := range elements {
		if e.Type == "way" && e.Tags["natural"] == "coastline" {
			for i, quad := range sea(e.Geometry) {
				out = append(out, bounded("sea"+strconv.FormatInt(e.ID, 10)+"_"+strconv.Itoa(i), Area{Kind: Water, Rings: [][]mapillary.Point{quad}}))
			}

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

	return out, nil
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

// seaM is how far from the coast the sea is drawn.
const seaM = 1000.0

// sea is the water to the right of an open coastline, which OSM maps with the land on its left: a quad for each
// segment, reaching seaM to the right. Quads, because rings drawn together cancel where they overlap; closed
// coastlines (islands) are left out.
// ponytail: the sea is a band of fixed width, so a sharp bend of the coast can draw it over land; real polygons
// assembled from the whole coastline would be exact.
func sea(line []mapillary.Point) [][]mapillary.Point {
	if len(line) < 2 || line[0] == line[len(line)-1] {
		return nil
	}

	mLat := mapillary.DistanceM(mapillary.Point{}, mapillary.Point{Lat: 1})
	mLon := mLat * math.Cos(line[0].Lat*math.Pi/180)

	// each point and the one seaM to the right of it, along the bisector of its two segments
	out := make([]mapillary.Point, len(line))

	for i, p := range line {
		a, b := line[max(i-1, 0)], line[min(i+1, len(line)-1)]
		east, north := (b.Lon-a.Lon)*mLon, (b.Lat-a.Lat)*mLat
		length := math.Hypot(east, north)

		if length == 0 {
			out[i] = p

			continue
		}

		out[i] = mapillary.Point{Lat: p.Lat - east/length*seaM/mLat, Lon: p.Lon + north/length*seaM/mLon}
	}

	quads := make([][]mapillary.Point, 0, len(line)-1)

	for i := range len(line) - 1 {
		quads = append(quads, []mapillary.Point{line[i], line[i+1], out[i+1], out[i], line[i]})
	}

	return quads
}

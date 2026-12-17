package osm

import (
	"context"
	"strconv"

	"github.com/andboson/pitpat/internal/mapillary"
)

// Tree is a mapped tree, one point, or a row of them, the line they stand along.
type Tree struct {
	Points []mapillary.Point `json:"points"`
	Leaf   string            `json:"leaf,omitempty"` // "broadleaved" or "needleleaved" where the map says, else ""
}

type tree struct {
	Tree

	id string
}

var treeLayer = layer[tree]{
	dir: "trees", query: treeQuery, parse: parseTrees,
	id: func(t tree) string { return t.id },
	near: func(t tree, at circle) bool {
		if len(t.Points) == 1 {
			return mapillary.DistanceM(at.p, t.Points[0]) <= at.radiusM
		}

		return passes(t.Points, at.p, at.radiusM)
	},
}

// Trees lists the mapped trees and tree rows within radiusM of p; partial means some of the map data there couldn't be
// loaded.
func (c *Client) Trees(ctx context.Context, p mapillary.Point, radiusM float64) ([]Tree, bool, error) {
	found, partial, err := around(ctx, c, treeLayer, circle{p, radiusM})
	if err != nil {
		return nil, false, err
	}

	out := make([]Tree, len(found))
	for i, t := range found {
		out[i] = t.Tree
	}

	return out, partial, nil
}

func treeQuery(at cell) string {
	return `[out:json][timeout:25];(node["natural"="tree"]` + bbox(at) + `;way["natural"="tree_row"]` + bbox(at) +
		`;);out geom qt;`
}

func parseTrees(data []byte) ([]tree, error) {
	elements, err := decode(data)
	if err != nil {
		return nil, err
	}

	var out []tree

	for _, e := range elements {
		var points []mapillary.Point

		switch {
		case e.Type == "node" && e.Tags["natural"] == "tree":
			points = []mapillary.Point{{Lat: e.Lat, Lon: e.Lon}}
		case e.Type == "way" && e.Tags["natural"] == "tree_row" && len(e.Geometry) > 1:
			points = e.Geometry
		default:
			continue
		}

		out = append(out, tree{Tree: Tree{Points: points, Leaf: leafType(e.Tags)}, id: e.Type + strconv.FormatInt(e.ID, 10)})
	}

	return out, nil
}

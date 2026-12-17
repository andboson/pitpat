package osm

import (
	"context"
	"log/slog"
	"slices"
	"strings"
)

const (
	// The narrowest and widest deck drawn, whatever the width tag says.
	minWidthM = 1.5
	maxWidthM = 30.0
	// defaultWidthM is for the kinds of way widths does not list.
	defaultWidthM = 2.0
)

// widths are plausible deck widths in meters for a way without a width tag.
var widths = map[string]float64{
	"cycleway": 3, "track": 4, "service": 4, "pedestrian": 5, "living_street": 6, "residential": 7,
	"unclassified": 7, "tertiary": 7, "tertiary_link": 7, "secondary": 9, "secondary_link": 7, "primary": 9,
	"primary_link": 7, "trunk": 10, "trunk_link": 7,
}

// width is the deck's width of a way with these tags.
func width(tags map[string]string) float64 {
	if w, ok := positive(strings.TrimSuffix(tags["width"], "m")); ok {
		return min(max(w, minWidthM), maxWidthM)
	}

	if w, ok := widths[tags["highway"]]; ok {
		return w
	}

	return defaultWidthM
}

// joined adds the bridge ways joined to those listed, however far they reach: a deck needs both its ends. A way
// through a node is in the node's cell. partial means such a cell couldn't be loaded; it fails only when ctx ends.
func (c *Client) joined(ctx context.Context, ways []way) ([]way, bool, error) {
	listed := map[int64]bool{}
	for _, w := range ways {
		listed[w.id] = true
	}

	cells := map[cell][]way{}
	partial := false

	for i := 0; i < len(ways); i++ { // grows as it goes
		if ways[i].bridge == "" || len(ways[i].ids) == 0 {
			continue
		}

		for _, end := range []int{0, len(ways[i].ids) - 1} {
			at := cellAt(ways[i].points[end])

			if _, ok := cells[at]; !ok {
				there, err := c.ways(ctx, at)
				if err != nil {
					if ctx.Err() != nil {
						return nil, false, err
					}

					slog.Warn("part of the map data is missing", "err", err)

					partial = true
				}

				cells[at] = there
			}

			ways = appendJoined(ways, listed, cells[at], ways[i].ids[end])
		}
	}

	return ways, partial, nil
}

// appendJoined adds the bridge ways through the node that aren't listed yet.
func appendJoined(out []way, listed map[int64]bool, there []way, node int64) []way {
	for _, w := range there {
		if w.bridge != "" && !listed[w.id] && slices.Contains(w.ids, node) {
			listed[w.id] = true

			out = append(out, w)
		}
	}

	return out
}

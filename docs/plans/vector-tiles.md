# Plan: vector tiles as the Generated world's map source

Overpass servers are shared query servers that fail under load; a walk then can't start. OpenFreeMap serves the same
OpenStreetMap data as static z14 tiles (OpenMapTiles schema), with no key and no request limit.

## What we know (one central Kyiv tile, 2026-12-17)

- About 200 KB per tile, 2.4 km², all layers.
- Paths keep `foot`, `access`, `brunnel`, and paved/unpaved; buildings keep an approximate height; no single trees,
  no leaf type, no raw surface.
- Junctions are the risk: only 41% of the raw data's junctions share a vertex, 99% lie on a drawn line, and a first
  rejoining attempt recovered 82%.

## Measured (two tiles per area, points at least 75 m inside the outer edge)

Rules: join a vertex to the line it lies on, a line's end to a line close by, and lines that cross; only at the same
level (`brunnel`, `layer`, `level`, `indoor`), except at a line's end.

| Area, line-end reach | Junctions recovered | False junctions | False dead ends |
|---|---|---|---|
| Kyiv centre, 3.5 m | 99.2% of 1,547 | 63 of 1,702 | 34 of 356 |
| Richmond (London), 3.5 m | 99.2% of 1,191 | 24 of 1,247 | 6 of 299 |
| Kyiv centre, 1.5 m | 99.4% of 1,547 | 47 of 1,667 | 30 of 386 |
| Richmond (London), 1.5 m | 99.6% of 1,191 | 13 of 1,236 | 1 of 307 |

- The prototype uses 1.5 m. It was chosen after seeing both areas, so a third area has to confirm it.
- Checked against the raw data's connections, line-end joins are the weak rule: 19 wrong of 682 judged in Kyiv,
  none in Richmond. Crossing joins: 1 of 587.
- Open: Kyiv's 30 false dead ends, nearly all with no raw node within 6 m, so probably made by the prototype's
  handling of tile borders or by tile features the raw paths don't have (piers are a candidate).
- An earlier Kyiv figure of 98.0% was lower only because it counted artificial ends at the area's outer edge.
- Tiles carry a 64-unit buffer. Most border vertices match the neighbour's; the rest are mostly points clipped at
  the buffer's edge, with a few real differences.

## The Go prototype (`-tiles`)

**The stage 1 gate is not met**: Kyiv and Richmond pass, Amsterdam's centre does not. `Test_tileWays_accuracy` measures
all three; Amsterdam's bounds only stop it getting worse.

| Area | Junctions recovered | False junctions | False dead ends |
|---|---|---|---|
| Kyiv centre | 99.5% | 2.8% | 1.7% |
| Richmond | 99.6% | 0.2% | 0.6% |
| Amsterdam centre | 98.6% | 7.1% | 19.3% |

No area is untuned now: platforms were left out after seeing Amsterdam. A fourth area has to confirm the rules.

Amsterdam's false ones, sorted by what the raw data has there (a rough, position-based sorting):

| Cause | Dead ends (48) | Junctions (173) |
|---|---|---|
| A road closed to walkers that looks open in the tile (no `foot=no`) | 9 | 4 |
| An elevator or link between levels missing from the tile | 4 | 1 |
| A square mapped with `area=yes` | 12 | 48 |
| A tile pedestrian feature the raw data lacks, perhaps squares mapped as multipolygons (unchecked) | 11 | 79 |
| Other, with raw ways there | 12 | 41 |

The first cause can't be fixed by rebuilding: the tile has lost the information.

- Two tiles cut a line at their border a unit or two apart; `stitch` joins those nodes.
- A live walk in Kyiv went 1,000 steps (15.9 km).
- Not done: OpenFreeMap credit on screen, and a pause after failed tile downloads.

## Stages

Each stage is kept only if the one before it holds up.

1. **Paths (this prototype).** Decode tiles, rebuild junctions, walk on them behind an experimental `-tiles` flag.
   Overpass stays the default and still serves land cover, buildings and trees.
   *Gate*, on an area not used for tuning: at least 98% of junctions recovered, false junctions under 3%, false dead
   ends under 3% (Kyiv is above that today), and a walk across a tile border works.
2. **Everything else.** Land cover, water and buildings from the same tiles. Decide what replaces mapped trees.
3. **Switch over.** Tiles by default, Overpass removed or kept as a fallback; OpenFreeMap credit on screen, PLAN.md,
   ARCHITECTURE.md and an ADR. The tile address is read from TileJSON, never fixed in code.
4. **Offline areas.** "Download area around here", within OpenFreeMap's limit of 3,000 tiles and 50 MB at a time.

## Stage 1 design

- `internal/osm` gets a tile source for walkable ways only, so `Walker` is unchanged: it works on ways with node ids.
  A node id is its position on the world's z14 tile grid plus its level, kept positive; levels are joined only at a
  line's end. Each tile is rebuilt with its buffer and gives only the nodes inside its square.
- A minimal tile decoder (only the lines and tags used), no new dependency. Tags are mapped to OSM ones so that the
  existing `walkable` and `paved` rules apply.
- Tiles are cached on disk by z/x/y, not by URL: the URL carries a weekly build stamp. The last good address from
  TileJSON is saved for when TileJSON fails, and asked again once when a tile is not found. A stale copy beats none.
- Accuracy is a Go test: tiles and the raw Overpass data of their area, checked in gzipped as fixtures.
- Undecided: whether piers are walkable (the raw path query has no counterpart).

## Terms

[OpenFreeMap terms](https://openfreemap.org/tos/): no SLA, may stop without notice; automated collection only as
user-started downloads within the limit above. Credit: "OpenFreeMap © OpenMapTiles Data from OpenStreetMap".

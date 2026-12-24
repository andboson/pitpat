# PitPat virtual walk — plan

Walk real streets and trails on screen while you walk on a PitPat treadmill.
A local Go program reads the treadmill over Bluetooth LE and drives a browser UI
that steps through Mapillary photos as the belt moves (a Photo walk), or follows mapped paths on a map with no
photos and no token (a Generated walk), or shows a hand-designed 3D walk (the Trail).

## Decisions

| Area | Decision |
|---|---|
| Stack | One Go binary: BLE client + localhost web server + opens the default browser tab. UI is static files embedded in the binary. |
| Platforms | Windows, macOS, Linux. GitHub Actions cross-compiles Linux and Windows on Ubuntu, builds macOS on a Mac (BLE needs cgo), and attaches binaries to a release. |
| Audience | The author first; built so it can be shared later (no hard-coded keys or devices). |
| Treadmill | Any device whose name starts with `PitPat-T` (the brand's `PitPat-World` audio device is not a treadmill), found by scan. Read-only, never sends commands. |
| Reconnect | On disconnect: banner in the UI, retry every few seconds, keep the same walk. |
| Kinds of walk | Photo (Mapillary), Generated (OpenStreetMap paths) or Trail (hand-designed), picked on the start screen. Pause and end rules are shared by all; Junction, Dead end, GPX and History by Photo and Generated. |
| Trail | A first-person Three.js walk on one of two hand-designed trails, picked on the start screen and on the remote: the **lake** (a path round a mountain lake at low sun, with a fir wood, a birch wood, a flower meadow, a climb to a viewpoint where the view turns to the lake, grass, rocks, water that mirrors the far shore, and mountains, the lake on the walker's right) and the **canyon** (a 1 km loop of winding sandy path between layered red rock walls, narrow in places and opening once to a wide view with far mesas, with ribbed saguaros, barrel cacti, prickly pears, junipers, shrubs, dry grass and boulders, lizards that dart away as the walker nears, birds soaring above the walls, and a warm low sun with one side in shade). Each is a fixed loop of 1 km with no junctions; the walk goes round until the walker ends it. Neither needs a token, map data or internet. No mini-map, place name, Reverse, view switch, GPX or History. All of it ships in the binary. It draws at most 1920×1080 pixels, and lowers the resolution, grass and detail step by step, for the rest of the walk, when frames take longer than 55 ms on average. |
| Map path data | Overpass API (overpass-api.de; when its download fails, the same query goes to overpass.private.coffee, then to the ovp.dresel.systems database of that region), fetched by 0.01° cell and cached in the OS cache dir for 30 days (a stale copy beats none, once every server asked has failed). A walk that can't start says whether a map server answered with an error (`map_server_error`) or none answered (`map_unavailable`). Walkable = any `highway` way except motorways and ways closed to foot traffic. |
| Switch view | A Photo walk has a button that switches between the photos and the Generated world on the same path and back. The photo stays on screen while the world loads. The choice is for that walk only; it is saved in History as a Photo walk. |
| Move ×N | A button in the overlay cycles the view's speed through 1× to 4× the belt's, in photos and in 3D. Each meter the belt counts moves the path N meters; the server is told (`speedup` on the path request) so it builds the path and takes junctions that far ahead. The overlay's distance, speed and pace and the saved walk stay the belt's own. It resets to 1× on each walk. |
| Generated start | The click snaps to the closest walkable way; the walk first heads the way that goes further (compared up to 500 m). |
| Generated view | The Generated world: a first-person Three.js view, no looking around, of the ground around the walker at its true height under a fair-weather summer sky with drifting clouds and a sun low enough to be seen when walking towards it (the light falls from a little higher up, so shadows don't swallow the ways). Trees, bushes and buildings near the walker cast shadows, and the lit scenery has filmic, warm colours. The ground is shaded as if bumpy (the shape stays that of the elevation data) and is textured by land cover (grass, forest floor, water, paved areas, short turf elsewhere) with the walkable ways within 250 m on it (hard or soft surface). The mini-map stays in its corner. A loader covers the view until the map ways have arrived, so a walk that starts mid-bridge appears on the deck; if they fail to load, the walk goes on with what there is. The overlay shows the view's frames per second. ADRs in `docs/adr`. |
| Water | Mapped water areas have moving ripples that reflect the sky and its clouds, with a sun glint, and a soft bank: shallows, a muddy bed and damp land, round islands too. Scenery is not reflected. A walkable way across water stays dry land with a bank on each side, except a bridge or a tunnel, which leaves the water whole (so a walker in a tunnel stands on the water). It is drawn by the ground's own shader from a per-tile water mask, so it keeps the ground's shape and fades into the haze with it; anything painted into the mask is water, which is how water mapped as lines and the sea are to join it. |
| Bridges | A walkable way with a `bridge` tag other than `no` is a deck with thickness and railings, as wide as its `width` tag (else plausible for its kind), with no piers. Ways joined end to end make one deck (the straightest two where more meet; a branch starts at the deck's height, and decks crossing at a node are level there, at the height of the one that can rise least), loaded whole however far they reach. The deck runs straight between the ground heights at its ends and never dips; where that passes less than 2.5 m over the highest ground or water under it, it ramps up from each end, at most 1 in 6, so a short one rises less and one over a gully still humps. `boardwalk`, `low_water_crossing` and `culvert` are never raised. The way isn't painted on the ground and nothing lines it; water and ground carry on below. The eye follows the deck only when the walk's path step is on that way, so passing under stays on the ground. Flat ground (no elevation data) still has decks. |
| Plants | Trees (oak, poplar, fir, pine, in varied sizes), bushes and tall grass, as swaying cards of CC0 art shipped in the binary. Trees are dense in mapped woods, scattered in parks and gardens, and stand at mapped single trees and tree rows; `leaf_type` picks conifers or broadleaves, else they are mixed. Grass and bushes line the ways through green and unmapped ground (bushes thicker in woods and scrub), none on sports pitches. Nothing grows on a way, in a building, or on water or paved ground, except that a mapped tree stands on paved ground too. Placement is seeded by the world grid, the same on every visit. Detail within 45 m, simpler trees to 170 m, bushes to 70 m, grass to 40 m. Mapped trees are asked for last; without them woods and parks still grow and the walk says so. |
| Elevation data | [Terrain Tiles](https://registry.opendata.aws/terrain-tiles/) (Terrarium PNGs, zoom 14) from AWS Open Data, no key, fetched by the server and kept in the OS cache dir for good. Without it the ground is flat and the walk says so. |
| Land cover | Overpass areas (`natural`, `landuse`, `leisure`, car parks, squares, pedestrian areas), by the same 0.01° cells, cache and limits as the path data, in their own query and files. |
| Buildings | Overpass `building` ways and multipolygons, by the same cells, cache and limits, in their own query and files. Solid blocks with flat roofs and code-drawn windows, courtyards open; height from `height`, else `building:levels` × 3 m, else 1 to 3 storeys picked by the element's id. Not drawn: `building=no`/`roof`, underground ones, and any a walkable way runs through (passage, arcade, corridor, and a tunnel under it, since walks follow tunnels at ground level). For that, ways are also loaded for other cells a building reaches into, up to about 1 km beyond the 250 m around the walker; a passage further off is missed until the walker nears it. Walls reach down to the lowest ground under them. Buildings are asked for up to 600 m around the walker (`radius` on the route, 250 to 1000 m): past the haze's end (200 m) they stand as a skyline, tinted towards the haze colour the further they are, since fog would hide them. Asked for after the ways and land cover. |
| Ground textures | Drawn by the app's own code from a fixed seed: no artwork to licence, and a place looks the same on every visit. |
| Imagery | Mapillary. Token asked on a first-run setup page (skippable for Generated walks) and saved to the config file. |
| Viewer | Own image player, not MapillaryJS. Images are fetched ahead and kept in a disk cache. |
| Cache | OS cache dir, capped at ~2 GB (configurable), least-recently-used images are deleted first. |
| Movement | Free roam from a start point. Treadmill distance moves you along Mapillary sequences. |
| Junctions | Continue on the branch closest to straight ahead. Arrow keys or a click pick another branch. |
| Continue | Each History row can be continued: a new walk of the same kind (no kind means Photo) from the last point of the saved track, heading the way closest to the final direction, measured from the latest track point at least 10 m from the end, else the farthest one (a track that never left one spot: chosen as for a new walk). A Generated walk starts on the walkable way there; a Photo walk at the nearest Mapillary image within 50 m, else 300 m. It is saved as its own History entry and GPX file; the old one is unchanged. |
| Dead end | Turn around and take a different branch at the last junction. |
| Gaps | Between distant photos: slow zoom into the current photo, cross-fade to the next on arrival. |
| Start screen | OpenStreetMap map + place search + Mapillary coverage lines. Click a line to start there. |
| Overlay | Speed, distance, time, pace; mini-map with walked trail; current place name. |
| Units | Metric by default, switchable to imperial. |
| Walk lifecycle | Starts when the belt moves, pauses when it stops, ends and saves after 5 min stopped or on End. |
| Saving | GPX file per walk + a local history page (distance, time, avg speed). |

## Treadmill protocol (inferred, read-only)

- BLE service `0000fba0-…`, notify characteristic `0000fba2-…`. One frame about every second.
- Frame starts with `0x66 0x35`. Big-endian fields:

| Bytes | Meaning | Unit |
|---|---|---|
| 3–4 | current speed | m/h (1500 = 1.5 km/h) |
| 5–6 | target speed | m/h |
| 7–10 | distance | m |
| 19 | unknown slow counter (calories or steps?) | — |
| 20–23 | elapsed time | ms |

- Still unknown: byte 19 and the last 4 bytes (vary each frame). Verify all fields against the display.
- Walk progress uses the change in the distance counter, not its absolute value, so a counter reset
  (treadmill restart) never makes the position jump.
- Sample frames: `testdata/frames.csv` (column `raw`). Prototype logger: `tools/pitpat_log.py`.

## Architecture

```
treadmill ──BLE──> Go: ble (scan, decode, reconnect)
                     │ metrics
                     ▼
                   session (start/pause/end, distance deltas, GPX)
                     │ SSE /api/events
                     ▼
browser UI  <── http ── Go: server (embedded UI, /api/*, /img/* from cache)
   │                         │
   │                         └── mapillary client + disk cache (prefetch ahead)
   └── OSM tiles (direct from browser); Nominatim search, Mapillary tiles via the server
```

A Generated walk's elevation, land cover, buildings and mapped trees also come through the server, with disk caches.

Config and data live in the OS config / data dirs (`os.UserConfigDir`, `os.UserCacheDir`):
`config.json` (token, units, cache cap), `walks/*.gpx`, `walks/index.json`.

## Third-party rules to respect

- Mapillary: images are CC BY-SA; show attribution in the player and next to the coverage layer on the map.
  The browser never sees the token: coverage tiles and nearest-image lookups go through the server.
- Nominatim: max 1 request/second, identify the app. The browser never calls it: search goes through the server,
  which sends the User-Agent and enforces the limit across all tabs; throttle reverse lookups the same way.
- OSM tiles, path data, land cover, buildings and trees: attribution on every map and in the Generated world.
- Terrain Tiles: credit on screen in the Generated world; the [required source list](https://github.com/tilezen/joerd/blob/master/docs/attribution.md)
  is in `web/static/credits.html`. No published rate limit; download one tile at a time, pause after a failure.
- Overpass API (public, shared; overpass-api.de and the backups overpass.private.coffee and ovp.dresel.systems, fixed in code): identify
  the app, one request at a time at least a second apart, cache what was downloaded, give a server 30 s to answer,
  and pause it after a failure (30 s after `429`; after no answer in time, long enough to outlast a pass through
  the other servers, so the next cell skips it). Each server has its own spacing and pause.
  The backup's rules ([public instances](https://wiki.openstreetmap.org/wiki/Overpass_API)): private.coffee may be
  used in any project, with no rate limit, and asks to be told before large-scale use.
  dresel.systems ([FAQ](https://ovp.dresel.systems/faq.html)) allows 4 parallel queries per IP and asks to be told
  before large-scale use; it logs queries with the IP for 14 days. It has a database per region, and each
  answers a query from outside it with no elements, not an error, so a region is asked only about cells in the boxes
  it surely covers (`internal/osm/regions.go`).

## Work breakdown

Each item is a GitHub issue on the project board, roughly in order.

1. **Skeleton** — Go module, HTTP server with embedded UI, config file, open default browser.
2. **Treadmill BLE** — scan for `PitPat-T*`, connect, decode frames (unit test on `testdata/frames.csv`), auto-reconnect.
3. **Live metrics to UI** — SSE stream, distance-delta handling, connection-state banner.
4. **First-run setup** — page that asks for the Mapillary token and saves it.
5. **Start screen** — OSM map, place search, Mapillary coverage layer, click to choose start image.
6. **Mapillary navigation** — client for nearby images and sequences; next-image logic (straightest branch, junction choice, dead-end turn-around).
7. **Image cache + prefetch** — disk cache with ~2 GB LRU cap, prefetch the next images along the path.
8. **Walk player** — distance-paced stepping, slow zoom + cross-fade, arrow-key / click branch choice, attribution.
9. **Walk overlay** — metrics, units toggle, mini-map with trail, place name.
10. **Walk lifecycle** — auto start / pause / end after 5 min, End button.
11. **GPX + history** — write GPX per walk, history page.
12. **Release builds** — GitHub Actions matrix for Windows, macOS, Linux; release assets.

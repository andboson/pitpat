# Architecture

One Go binary that serves a browser UI on localhost and, later, reads a PitPat treadmill over Bluetooth LE to pace a Mapillary street-photo walk. [PLAN.md](PLAN.md) holds the design decisions and the treadmill protocol; this file says where things live.

## Components

| Path | Owns |
|---|---|
| `cmd/pitpat` | Wiring only: flags, config load, listener, HTTP server, graceful shutdown, opening the browser. |
| `internal/config` | `config.json` in the OS config dir (Mapillary token, units, cache cap): load with defaults, atomic 0600 save. `Store` is the running app's copy, safe to read while a request replaces the token; `Store.SetToken` and `Store.SetUnits` are the only write paths. |
| `internal/mapillary` | The Mapillary API client. `Client.ValidateToken` makes one authenticated request and tells a rejected token (`ErrInvalidToken`) from an outage (`ErrUnreachable`). `Client.Tile` fetches a coverage vector tile and `Client.NearestImage` finds the image closest to a click (preferring a given sequence, `ErrNoImagery` when none is in range). Errors never carry the request URL, which holds the token for tiles. The HTTP client and base URLs are injectable. |
| `internal/imgcache` | On-disk image cache in `os.UserCacheDir()/pitpat`, capped at `cache_max_mb` (read once at startup, so a change needs a restart): least-recently-used files are evicted first (a hit counts as a use; the file just written is kept). `Get` serves from disk and fetches on a miss; `Prefetch` fills ids in the background (bounded, cached ids cost nothing, stops on cancel). The index is rebuilt from the files on start. Ids must be safe file names (`ErrBadID`). |
| `internal/nominatim` | Place search and reverse lookup against Nominatim. `Client.Search` and `Client.Reverse` (name at a position) send an identifying `User-Agent` and spaces requests at least 1 second apart across all callers (waiting up to 3 seconds, then `ErrBusy`); the HTTP client and base URL are injectable. |
| `internal/server` | The HTTP handler: `/` serves the embedded UI; `GET /api/events` is the SSE stream. `Events` fans the treadmill's frames and states out to every browser (`state` events carry the state name, `metrics` events `{speedKmh, distanceM, elapsedMs}`, metric units) and replays the latest of each to a new browser. `GET /api/settings` says whether a Mapillary token is set (never the value) and the units; `PUT /api/settings/units {units}` saves `metric` or `imperial` (`400` otherwise); `PUT /api/settings/token` validates a pasted token with Mapillary, then saves it. The start screen's routes use the token or Nominatim on the browser's behalf: `GET /api/places?q=` (place search), `GET /api/place?lat=&lon=` (place name at a position for the walk overlay, `429 busy` when the Nominatim queue is full), `GET /api/tiles/{z}/{x}/{y}` (Mapillary coverage tile proxy; the token is added here and never reaches the browser or the logs) and `GET /api/images/nearest?lat=&lon=&radius=&sequence=` (nearest image to a click, `404 no_imagery` when none). The walk routes: `POST /api/walk {imageId}` starts a walk (replacing any live one) and returns its path; `GET /api/walk/path?from=N` returns the path from image N on, extended ahead of the walker (`junction` while it waits at one, `end: true` at the end of the road, which is a normal answer); `POST /api/walk/choice {index, branch}` picks a way (`409 too_late` / `no_junction`, `400 no_branch`). `GET /img/{id}` serves an image from `imgcache` (`404` unknown, `400` unsafe id, `502` Mapillary down). All of these routes accept only a loopback `Host` and a same-origin `Origin`, so another site can't drive them, which also means they refuse a non-loopback `-addr` reached by its LAN name. |
| `internal/walk` | Walk progress. `Distance` sums changes in the treadmill's distance counter, never its absolute value (a counter reset adds 0 and rebaselines). `Session` is one live walk: a `mapillary.Walker` and its `Path`, counted from the events stream's total at the moment it starts. `View` keeps the path built 150 m past the walker and prefetches those photos through `imgcache`; it stops at a junction the walker hasn't reached (reported with its `Branches`) and, on arrival, takes the branch picked by `Choose` or else the straightest. A choice after arrival is refused (`ErrTooLate`). When no unvisited way remains, `View.End` is set. |
| `internal/walk` lifecycle | `Lifecycle` is the walk's state machine (`waiting` until the belt moves, then `walking` / `paused`, `ended` after 5 minutes stopped or `End`); it is fed only treadmill speeds, and a silence longer than 10 seconds (a Bluetooth drop) does not count toward the 5 minutes, so a drop never ends a walk. A walk the belt never started also ends after 5 minutes. The server feeds it every frame, sends `walk` events with the phase, ends the session on `ended` (closing it in the background, off the events loop), and `POST /api/walk/end` is the End button (`404 no_walk` when none). When a walk ends (or a new start replaces it) and it moved, the session's record is saved in the background (see `internal/gpx` and History below); a failed save is logged and sent to browsers as a `walksave` event. |
| `internal/walk` history | `Session.Tick` (fed every treadmill frame) samples the position about once a second while the belt moves (metres walked, placed on the path by interpolating between the images around it) and sums the treadmill's elapsed-time increases into the moving time, so paused time does not count; the distance is frozen at the last reading. `NewSummary` turns the `Record` into a `Summary` (start, start place, distance, moving time, average speed = distance over moving time). `History` keeps `<yyyymmdd-hhmmss>.gpx` files and `index.json` in `walks/` next to `config.json`; both are written through a temp file and rename, a missing index is empty, an unreadable one is an error that is never overwritten. The start place is looked up when saving, for at most 5 seconds; a failed or busy lookup leaves it empty. A walk at 0 m writes nothing. `GET /api/walks` lists them newest first and `GET /api/walks/{id}` downloads the GPX; the id must be one the index holds, so no path can name another file. Both are loopback-only like the other routes. |
| `internal/gpx` | `Write` encodes timed positions as one GPX 1.1 track with the pitpat creator string. |
| `internal/treadmill` | BLE scan for `PitPat*`, subscribe to notifications (read-only), frame decoding, reconnect loop; exposes `Frames()` and `States()`. The Bluetooth stack sits behind the `Radio` interface so the loop is tested without hardware. |
| `internal/browser` | Building the URL and opening the default browser per OS. |
| `web` | The UI files in `web/static`, embedded into the binary and exposed as `web.Static`. `index.html` holds the setup page and the connection banner; `start.js` is the start screen (MapLibre GL map, place search, coverage lines, pick a start image); `player.js` is the full-screen walk player (photo for the distance walked, slow zoom and cross-fade, junction options by arrow keys or click, Mapillary CC BY-SA attribution). MapLibre GL JS (BSD-3, license kept) is vendored in `static/vendor/maplibre-gl`, so the app needs no CDN. |
| `tools` | `pitpat_log.py`, the prototype that captured `testdata/frames.csv`. Not used by the Go app. |

`internal/mapillary/mapillarytest` is a fake Graph API over a fixed set of images, for tests. 

## Data flow

```
treadmill ──BLE──> treadmill ──metrics──> walk ──SSE /api/events──> browser UI
                                                  browser UI <──HTTP── server ──> Mapillary + image cache
```

The browser talks to OSM tiles directly; everything else, including Nominatim search and Mapillary tiles, goes through the local server so it can add the token, send the Nominatim User-Agent and enforce the 1 request/second limit.

## Where data lives

- Config: `config.json` under `os.UserConfigDir()/pitpat`.
- Image cache: `os.UserCacheDir()/pitpat`. Saved walks (one GPX file each, plus `index.json`): `walks/` under the same `pitpat` dir as `config.json`.
- Test fixtures: `testdata/frames.csv` (real treadmill captures).

## Constraints

- Read-only toward the treadmill: the app only subscribes to notifications.
- macOS Bluetooth needs cgo; Linux and Windows stay buildable with `CGO_ENABLED=0`.

The walk overlay (`web/static/player.js`) shows speed, pace, distance and moving time from the `metrics` events (time sums the treadmill's elapsed increases, distance is walked since the start), a units toggle saved through `PUT /api/settings/units`, an OSM mini-map with the walked trail, and the place name, looked up again only after 100 m.

The history page (`web/static/history.html`, linked from the start screen) lists the saved walks from `GET /api/walks` in the saved units, showing the start coordinates when the place is empty, each with a GPX download link.

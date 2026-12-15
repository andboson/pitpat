# Architecture

One Go binary that serves a browser UI on localhost and, later, reads a PitPat treadmill over Bluetooth LE to pace a Mapillary street-photo walk. [PLAN.md](PLAN.md) holds the design decisions and the treadmill protocol; this file says where things live.

## Components

| Path | Owns |
|---|---|
| `cmd/pitpat` | Wiring only: flags, config load, listener, HTTP server, graceful shutdown, opening the browser. |
| `internal/config` | `config.json` in the OS config dir (Mapillary token, units, cache cap): load with defaults, atomic 0600 save. |
| `internal/server` | The HTTP handler: `/` serves the embedded UI; `GET /api/events` is the SSE stream. `Events` fans the treadmill's frames and states out to every browser (`state` events carry the state name, `metrics` events `{speedKmh, distanceM, elapsedMs}`, metric units) and replays the latest of each to a new browser. |
| `internal/walk` | Walk progress. `Distance` sums changes in the treadmill's distance counter, never its absolute value (a counter reset adds 0 and rebaselines). |
| `internal/treadmill` | BLE scan for `PitPat*`, subscribe to notifications (read-only), frame decoding, reconnect loop; exposes `Frames()` and `States()`. The Bluetooth stack sits behind the `Radio` interface so the loop is tested without hardware. |
| `internal/browser` | Building the URL and opening the default browser per OS. |
| `web` | The UI files in `web/static`, embedded into the binary and exposed as `web.Static`. |
| `tools` | `pitpat_log.py`, the prototype that captured `testdata/frames.csv`. Not used by the Go app. |

Planned packages (see PLAN.md's work breakdown): `mapillary` (client, navigation), `gpx`; `walk` gains the lifecycle.

## Data flow

```
treadmill ──BLE──> treadmill ──metrics──> walk ──SSE /api/events──> browser UI
                                                  browser UI <──HTTP── server ──> Mapillary + image cache
```

The browser talks to OSM tiles and Nominatim directly; everything else goes through the local server.

## Where data lives

- Config: `config.json` under `os.UserConfigDir()/pitpat`.
- Image cache and saved walks (one GPX file each, plus an index): OS cache and data dirs, once those features land.
- Test fixtures: `testdata/frames.csv` (real treadmill captures).

## Constraints

- Read-only toward the treadmill: the app only subscribes to notifications.
- macOS Bluetooth needs cgo; Linux and Windows stay buildable with `CGO_ENABLED=0`.

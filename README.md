# pitpat

Walk real streets and trails on screen while you walk on a PitPat treadmill.

A single Go program connects to the treadmill over Bluetooth LE, opens a page in your browser,
and steps through [Mapillary](https://www.mapillary.com/) street photos as the belt moves.
Pick any start point on a map, walk, and each walk is saved as a GPX file.

**Status:** planning. See [PLAN.md](PLAN.md) for the design and the GitHub project board for progress.

## Requirements (planned)

- A PitPat treadmill (found by Bluetooth name `PitPat*`)
- A computer with Bluetooth LE: Windows, macOS or Linux
- A free Mapillary access token (the app asks for it on first run)

## Prototype

`tools/pitpat_log.py` logs live treadmill metrics to CSV (needs Python and `bleak`):

```bash
python3 -m venv .venv && .venv/bin/pip install bleak
.venv/bin/python tools/pitpat_log.py run.csv
```

It connects to a hard-coded treadmill address; edit `ADDR` for yours.

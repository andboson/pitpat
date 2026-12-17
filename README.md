# pitpat

Walk real streets and trails on screen while you walk on a PitPat treadmill.

A single Go program connects to the treadmill over Bluetooth LE, opens a page in your browser,
and paces your walk as the belt moves. Pick a start on a map and one of two kinds of walk:

- **Photo**: steps through [Mapillary](https://www.mapillary.com/) street photos.
- **Generated**: follows mapped OpenStreetMap paths and streets, seen from eye level in a 3D view with real terrain,
  ground textured by land cover, simple buildings, trees, bushes and grass, and a summer sky.

Each walk is saved as a GPX file.

See [PLAN.md](PLAN.md) for the design.

## Requirements

- A PitPat treadmill (found by Bluetooth name `PitPat*`)
- A computer with Bluetooth LE: Windows, macOS or Linux
- For Photo walks, a free Mapillary access token (the app asks for it on first run; skip it for Generated walks)

## Download and run

Download the file for your computer from the
[latest release](https://github.com/andboson/pitpat/releases/latest). The binaries are not signed.
Run it from a terminal: it prints its address, opens it in your browser, and stops on Ctrl-C.

### Linux (x86-64): `pitpat-linux-amd64`

```bash
chmod +x pitpat-linux-amd64
./pitpat-linux-amd64
```

### macOS (Apple silicon): `pitpat-darwin-arm64`

```bash
chmod +x pitpat-darwin-arm64
xattr -c pitpat-darwin-arm64  # clears the Gatekeeper block
./pitpat-darwin-arm64
```

Allow Bluetooth when macOS asks. The permission belongs to the terminal app you run pitpat from:
if you denied it, or were never asked, enable that app under
**System Settings → Privacy & Security → Bluetooth**, then start pitpat again.

### Windows (x86-64): `pitpat-windows-amd64.exe`

```powershell
.\pitpat-windows-amd64.exe
```

If SmartScreen shows "Windows protected your PC", click **More info**, then **Run anyway**.

## Prototype

`tools/pitpat_log.py` logs live treadmill metrics to CSV (needs Python and `bleak`):

```bash
python3 -m venv .venv && .venv/bin/pip install bleak
.venv/bin/python tools/pitpat_log.py run.csv
```

It connects to a hard-coded treadmill address; edit `ADDR` for yours.

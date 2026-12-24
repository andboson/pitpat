
#  <img width="32" height="32" alt="image" src="https://github.com/user-attachments/assets/809b7440-90b0-4621-815b-8602be8709c6" /> pitpat

Your treadmill companion.

Walk real streets and trails on screen while you walk on a PitPat/SuperRun treadmill.

A single Go program connects to the treadmill over Bluetooth LE, opens a page in your browser,
and paces your walk as the belt moves. Pick one of three kinds of walk:

- **Photo**: steps through [Mapillary](https://www.mapillary.com/) street photos.
- **Trail**: a hand-designed 3D walk, round a mountain lake or through a red rock canyon, a 1 km loop you can walk for as long as you like, with no map, token or internet needed.
- **Generated**: follows mapped OpenStreetMap paths and streets, seen from eye level in a 3D view with real terrain,
  ground textured by land cover, simple buildings, trees, bushes and grass, and a summer sky.

Each Photo or Generated walk is saved as a GPX file.

https://github.com/user-attachments/assets/e6605ec3-d60d-49aa-8928-0a3887e72e1a


See [PLAN.md](PLAN.md) for the design and [ARCHITECTURE.md](ARCHITECTURE.md) for the components.

Built with [flow](https://github.com/andboson/my-claude/tree/main/plugins/flow).

## What it does

- **Paced by your belt.** The walk moves as the belt does: it starts when the belt moves, pauses when it stops, and
  ends and saves after 5 minutes stopped or when you press **End walk**. pitpat only listens to the treadmill; it
  never sends it a command.
- **Start anywhere.** Search for a place or click the map. A Photo walk starts at a Mapillary coverage line, a
  Generated walk at any street or path.
- **Photo walks** step through street photos, zooming slowly into one until the next is due and cross-fading to it.
- **Generated walks** are a first-person 3D view of the mapped world: terrain at its true height, ground drawn from
  the land cover (grass, woods, water, sand, paving), buildings with windows, a skyline of far buildings fading into
  the haze, trees, bushes and grass, street trees and lamps, bridges with railings, water with ripples, a summer sky
  with clouds and a sun that casts shadows.
- **The Trail** has two walks to pick from. The canyon winds between layered red walls to a wide view of far mesas. The lake is a first-person walk round a lake at low sun, by fir wood, birch wood and a flower meadow, with a climb to a viewpoint over the water. It wants a dedicated graphics chip: on a
  slower one it lowers its own resolution and detail.
- **Switch views.** In a Photo or Generated walk a button switches between the 3D view and the street photos on the same path and
  back, without losing your place.
- **Junctions.** At a fork the buttons show each way and its turn; the way closest to straight ahead is taken unless
  you pick another with a click or the arrow keys (left, right, up for straight on). At a dead end the walk turns
  around.
- **Move ×1 to ×4.** A button speeds the view up to 4 times the belt's speed, in photos and in 3D. Only the view
  moves faster: the distance, speed and pace shown, and the saved walk, stay the belt's own.
- **Reverse.** Turn around where you stand and walk back the way you came.
- **Overlay.** Speed, pace, distance and moving time (switch between km and miles), a mini-map with your trail,
  the name of the place, and, in 3D, the frame rate.
- **Walk history.** Every Photo or Generated walk is saved as a GPX file and listed with its date, kind, start, distance, time and
  average speed. Download the GPX or **Continue** a walk from where it ended.

## Using it

1. Run pitpat (see below) and switch the treadmill on: it is found by its Bluetooth name. If the connection drops,
   a banner shows and pitpat keeps trying, with the same walk.
2. Pick **Photo** or **Generated**, search for a place or pan the map, and click where to start; or pick
   **Trail**, pick the lake or the canyon and press **Start walking**.
3. Walk. Use the buttons at the top left to change units, switch views, speed the view up, reverse or end the walk.

Photo walks need a free [Mapillary](https://www.mapillary.com/) access token, which pitpat asks for on first run;
Generated walks and the Trail need none. The token is kept in the config file (`config.json` in your user config folder, under
`pitpat`), readable by you only. Saved walks are in the same folder; map data, elevation and photos are cached in
your OS cache folder (the photos up to about 2 GB, oldest used first).

## Data and credits

The OpenStreetMap map, paths and buildings are © [OpenStreetMap](https://www.openstreetmap.org/copyright)
contributors, loaded through the public Overpass servers within their usage limits. Elevation is from Mapzen Terrain
Tiles, place search and names from Nominatim (at most one request a second), and street photos are © Mapillary
contributors under CC BY-SA 4.0, shown with their attribution. Plant art and the other credits are in
[`web/static/credits.html`](web/static/credits.html), also linked from the 3D view.

## Requirements

- A PitPat treadmill (found by Bluetooth name `PitPat*`)
- A computer with Bluetooth LE: Windows, macOS or Linux
- For Photo walks, a free Mapillary access token (the app asks for it on first run; skip it for the others)

## Download and run

Download the file for your computer from the
[latest release](https://github.com/andboson/pitpat/releases/latest). The binaries are not signed.
Run it from a terminal: it prints its address, opens it in your browser, and stops on Ctrl-C.

By default it listens on all interfaces so a phone can open the remote control, so macOS and Windows show a
firewall prompt on first run. Run with `-addr 127.0.0.1:0` to keep it local, which turns the remote control off.

If the phone can't connect (the browser says `ERR_CONNECTION_ABORTED` or times out), a host firewall is probably
dropping it. The port is random on every run, so run on a fixed port and allow it from your local network. On Linux
with ufw:

```bash
./pitpat-linux-amd64 -addr :8765
sudo ufw allow from 192.168.1.0/24 to any port 8765 proto tcp
```

Use your own network range. On macOS and Windows, allow pitpat in the first-run prompt. The phone popover shows the
port, and the startup log prints the phone's address.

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

## License

[MIT](LICENSE). Bundled libraries in `web/static/vendor` keep their own licenses.

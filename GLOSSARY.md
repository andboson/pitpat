# pitpat

Walk real streets and trails on screen, paced by a PitPat treadmill's belt.

## Language

### Treadmill

**Treadmill**:
A PitPat device, found by a Bluetooth name starting with `PitPat`. The app only listens to it and never sends it commands.
_Avoid_: Device, machine

**Frame**:
One notification from the treadmill, about once a second, carrying speed, distance and elapsed time.
_Avoid_: Packet, message, sample

**Distance delta**:
The change in the treadmill's distance counter between two frames; the only distance the app trusts, since the counter resets when the treadmill restarts.
_Avoid_: Distance, odometer

### Walking

**Walk**:
One session of walking from a start point until it ends, saved as a GPX file and listed in the history.
_Avoid_: Session, run, workout

**Photo walk**:
A walk through Mapillary images, shown to the walker as photos.
_Avoid_: Mapillary walk, street view mode

**Generated walk**:
A walk along mapped OpenStreetMap paths, needing no Mapillary token.
_Avoid_: Map walk, virtual mode, 3D walk

**Trail**:
A hand-designed 3D walk on a loop, the same on every visit, that goes on for lap after lap until the walker ends it; it is nowhere on Earth, so it has no place name, mini-map or GPX file and is not in the history. There are two: a loop round a mountain lake and a loop along the floor of a desert canyon, and the walker picks one by name.
_Avoid_: Level, scene, fantasy walk

**Generated world**:
The 3D scenery a Generated walk is shown in, built from open map data around the walker and seen from eye height, facing the way of travel.
_Avoid_: Virtual world, 3D map

**Start point**:
Where a walk begins, chosen on the start screen: a Mapillary image for a Photo walk, a point on a mapped path for a Generated walk.
_Avoid_: Origin, start location

**Position**:
Where the walker currently is along the walk's path, advanced by distance deltas.
_Avoid_: Location, cursor

**Pause**:
The state of a walk while the belt is stopped; after 5 minutes paused, the walk ends.
_Avoid_: Idle, stop

### Mapped paths

**Walkable way**:
A mapped way open to walking: footpaths, trails, pedestrian areas and streets, never motorways.
_Avoid_: Road, route

### Street imagery

**Image**:
A single Mapillary photo, shown to the walker at a position.
_Avoid_: Photo, frame, picture

**Sequence**:
An ordered run of images captured in one trip; the path a Photo walk follows between junctions.
_Avoid_: Track, trace, route

**Coverage line**:
A line on the start screen's map showing where Mapillary has sequences.
_Avoid_: Coverage layer, tracks

**Junction**:
A place where sequences or walkable ways cross or branch, so the walker can go more than one way.
_Avoid_: Intersection, fork

**Branch**:
One way onward from a junction. The walk takes the branch closest to straight ahead unless the walker picks another.
_Avoid_: Option, turn

**Dead end**:
The end of a sequence or walkable way with no way onward; the walk turns around and takes a different branch at the last junction.
_Avoid_: End of road

**Gap**:
A stretch between two distant images, covered by a slow zoom into the current image and a cross-fade to the next.
_Avoid_: Jump, missing images

### Screens

**Start screen**:
The map with place search where the walker picks Photo (with coverage lines) or Generated, and a start point.
_Avoid_: Home, picker

**Overlay**:
The speed, distance, time, pace, mini-map and place name drawn over the walk.
_Avoid_: HUD, dashboard

**History**:
The local page listing saved walks with distance, time and average speed.
_Avoid_: Log, archive

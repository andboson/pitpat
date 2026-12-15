# pitpat

Walk real streets and trails on screen as photos, paced by a PitPat treadmill's belt.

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

**Start point**:
The Mapillary image where a walk begins, chosen on the start screen.
_Avoid_: Origin, start location

**Position**:
Where the walker currently is along the Mapillary photos, advanced by distance deltas.
_Avoid_: Location, cursor

**Pause**:
The state of a walk while the belt is stopped; after 5 minutes paused, the walk ends.
_Avoid_: Idle, stop

### Street imagery

**Image**:
A single Mapillary photo, shown to the walker at a position.
_Avoid_: Photo, frame, picture

**Sequence**:
An ordered run of images captured in one trip; the path a walk follows between junctions.
_Avoid_: Track, trace, route

**Coverage line**:
A line on the start screen's map showing where Mapillary has sequences.
_Avoid_: Coverage layer, tracks

**Junction**:
A place where sequences cross or branch, so the walker can go more than one way.
_Avoid_: Intersection, fork

**Branch**:
One way onward from a junction. The walk takes the branch closest to straight ahead unless the walker picks another.
_Avoid_: Option, turn

**Dead end**:
The end of a sequence with no way onward; the walk turns around and takes a different branch at the last junction.
_Avoid_: End of road

**Gap**:
A stretch between two distant images, covered by a slow zoom into the current image and a cross-fade to the next.
_Avoid_: Jump, missing images

### Screens

**Start screen**:
The map with place search and coverage lines where the walker picks a start point.
_Avoid_: Home, picker

**Overlay**:
The speed, distance, time, pace, mini-map and place name drawn over the walk.
_Avoid_: HUD, dashboard

**History**:
The local page listing saved walks with distance, time and average speed.
_Avoid_: Log, archive

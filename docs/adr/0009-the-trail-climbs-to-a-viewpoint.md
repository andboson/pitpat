# The Trail climbs to a viewpoint, and the view follows by the meters walked

Between 808 and 992 m into the lap the path climbs to a viewpoint 15 m above the lake and comes back down. The height
is part of the path's own (`trail-land.js`), so the land, the grass and the trees rise with it, and the lap still starts
and ends at the water. The lake's shore moves out along the climb, which makes the fall from the path to the water a
slope and not a cliff. The slope is steepest at its top, so it never comes between the eye and the lake.

At the top a level clearing has a rail. The tall trees on the water's side of the climb are taken out, and young birches,
firs and rocks that stay under the sight lines cover the slope, or it would be a bare dome from across the lake. They
have their own random numbers, so the rest of the lap stands as before. Node checks the sight lines from the top.

`view(s)` in the same file gives how the eyes look s meters into the walk: tilted by a part of the slope, and turned
toward the lake over the top. It goes by the meters only, not by time, so it is the same at any belt speed and speed-up,
and Node can check it has no jump. The turn is added to the smoothed heading, not smoothed with it: the smoothing is by
time and would make the swing depend on speed. At the highest speed-up the swing and back takes a little over two seconds.

The treadmill is read-only, so the climb is in the view alone.

![The way up, the view from the top, the way down and the viewpoint from across the lake](../media/trail-viewpoint.jpg)

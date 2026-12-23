# The Trail's lap is divided into parts

The loop is divided by the meters walked into a lap: lake shore from the start, birch wood from 200 to 400 m and meadow
from 600 to 800 m. One function in `trail-land.js`, `parts(s)`, says how much of each part there is at a place, from 0
to 1, changing over 36 m around each boundary; what is left is shore. Trees, small plants and the ground all go by it:
trees are kept or dropped by chance against the share, small plants change their number, reach and flowers with it, and
the ground takes it as a vertex attribute. A part therefore has no edge, and the lap closes in shore. The shore is wider
in the birch wood, for trees to hide the lake. A new part, such as the bridge or the climb, is one more share.

A part is told from the others by ground, plants and the shade of its trees, all under one sun, sky and haze. It uses
the pictures the Trail already has, tinted, and flowers drawn by code, so it adds nothing to download.

Zones drawn on the map by position were rejected: everything along the path is already placed by the meters into the lap
or the angle round the lake, so a second, two-dimensional map would only have to be kept in step with that. Separate
scenes swapped as the walker goes were rejected too: the whole loop is in sight across the water.

![From inside the parts, at the changes between them, and each across the lake](../media/trail-parts.jpg)

# The Trail's stream is cut into the ground, and the path crosses it on a level deck

The stream comes down from the wood into the lake and crosses the path 500 m into the lap. It is not a share of
`parts(s)` (ADR 0007): the stretch around it stays lake shore, and the stream and bridge are a landmark in it.

The land's formulas stay as they were, and `trail-land.js` cuts the bed into what they give. The water's height is a
table made once, from the spring down to the lake: it never rises, and lies under the land all the way. The bed is cut
below it and the banks are kept above it, so the water cannot float or climb, whatever bumps the land has. The path is
level for a little way before and after the bridge, at the deck's height.

There are two surfaces. `ground(x, z)` is the land with the bed in it: the land mesh, the lake's depth and everything
that stands on the land go by it. `height(x, z)` is what the walker stands on: the deck on the bridge, the ground
elsewhere. The bridge is a list of beams from the same file, so Node can check the deck and the railings.

Trees and rocks that would stand in the stream or reach into the bridge are taken out after all are placed, so the rest
stand where they did.

The land mesh's columns are meters apart up in the wood, too coarse to follow a stream that winds across them. Near
the stream its rows bend with it (`landPoint`), at no cost in corners, and Node checks the drawn triangles against the
water. The bridge is built square to the path, and the deck is measured the same way.

The stream has its own water material, with no mirror: the lake's mirrored picture is only right for water at height 0.
The wood of the bridge is drawn by code, so nothing is added to download.

![The approach, the deck, the stream from the bridge and the bridge from across the lake](../media/trail-bridge.jpg)

# Trails share an engine, and each brings its own scene

With a second trail (the canyon) the code that knew one lake was split. `trail-kit.js` holds what every walk on a trail
does alike: the eyes paced by the belt, the quality steps, the shadows that go with the walker and the drawing of many
plants at once. Each trail's module builds its own land, plants, materials, light and sky, and is loaded, with its
pictures, only when picked.

One engine fed by a description of each trail was rejected: the lake's water, mirror, stream and bridge and the canyon's
walls share nothing, so the description would have been the two scenes over again with a layer between.

Every trail is a loop as long as the lake's, `walk.TrailM`, so the server only needs to know their names.

# Each Trail is a module the engine loads by name

The Trail's pacing, quality steps, shadows and plant drawing are the same for every hand-designed trail, so they live in
`trail.js`, the engine. Each trail is a `trail-<name>.js` module: its land and plants in pure modules with no imports,
tested with Node, its materials, shapes, light and actors in the module itself. The engine imports the module of the
trail picked, and with it only that trail's code and pictures; the server knows the trails by name and refuses any
other, so a remote or a saved start can only pick a trail that ships.

The lake was the first trail and grew into the engine; the canyon is the second, and its shape forced the split: sharing
the pacing and the plant drawing would have meant writing them twice, and sharing the land would have meant one module
holding two loops. A trail with no water simply exports no `hasWater`, and the engine draws no mirror for it.

The price is a contract between engine and module, eleven exports and a `build`, easy to break silently: a misspelled
export is a blank walk, not an error. The Node cases cover the land of each trail; the rest is checked by walking it.
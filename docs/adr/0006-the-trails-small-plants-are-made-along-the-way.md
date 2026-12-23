# The Trail's small plants are made along the way

Grass, flowers and pebbles are about 315,000 of the items of a lap, and are drawn only some 50 m ahead. They are made by
stretches of 8 m as the walker nears them and freed once 16 m behind, so loading and memory don't grow with the lap.

A stretch is made in four pieces (three of grass with its flowers, one of pebbles), one piece a frame and a stretch
early, as making a whole one takes tens of milliseconds in a browser on a busy laptop. Each piece has its own random
numbers, seeded by its number on the lap, so it looks the same on every walk and lap without being kept. 125 stretches close the lap exactly. Trees and rocks are few and seen across the lake, so they are
still placed once for the whole lap, from one sequence.

Making them in a Web Worker was rejected: a piece takes a few milliseconds, and a worker would add messages and a second
load of Three.js. A pool of reused meshes was rejected too:
making and disposing of them is cheap enough.

The price is that a jump of the view, as when the page comes back from the background, makes all the near stretches in
one frame.

Trees beside the path get their far shapes from 130 m off, across the lake, which looks as complete as before:

![The view across the lake at eight places round the loop](../media/trail-across.jpg)

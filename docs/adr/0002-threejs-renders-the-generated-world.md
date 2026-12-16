# Three.js renders the Generated world

The first-person view needs a perspective camera and meshes now, and terrain, lighting, trees and buildings later.
Three.js gives those, is MIT-licensed, and ships as plain ES modules that we vendor into the binary, so there is no
build step and no CDN. MapLibre, already vendored, was rejected: it is a map camera looking down, without a true
eye-level first-person view or our own scenery. Hand-written WebGL would mean writing the scene graph ourselves.

// The Generated world: the ground around the walker at its true height, textured by mapped land cover with the
// walkable ways on it, the buildings standing on it and the plants growing on it, under a summer sky, seen from eye height and facing the way of
// travel. The player loads this module only for a Generated walk.
import * as THREE from './vendor/three/three.module.min.js';
import { deckMesh, decks, feet, grounded } from './bridge.js';
import { boxed, plantTile } from './plants.js';
import { roofHeight, sampleSpan } from './roof.js';
import { grain, groundPatterns, wallTexture } from './textures.js';
import { createVegetation } from './vegetation.js';
import { addWater, BANK_M, PAD, paintWater, skyColour } from './water.js';

const EYE_M = 1.7;
const WAY_M = 3; // drawn width of every way
const KERB_M = 0.25; // the kerb along each side of a paved one
const HORIZON = 0xc4daf0; // the sky at the horizon, and the haze
const ZENITH = 0x3f7fd0;
const SUN = new THREE.Vector3(0.4, 0.32, 0.53).normalize(); // a summer morning's, in the south-east, low enough to see
const FOG_M = [50, 200]; // where the haze starts and where it hides everything
// The light falls from the sun's side, but from higher than the sun is seen, so shadows don't swallow the ways.
const LIGHT = new THREE.Vector3(0.4, 0.45, 0.53).normalize();
const SHADOW_M = 60; // things this far around the walker cast shadows
const SHADOW_PX = 1024; // a side of the shadow map
const DATA_M = 250; // how far around the walker the server lists ways, land cover, buildings and trees
const SKYLINE_M = 600; // buildings are asked for this far, and the far ones stand dimmed in the haze
const VIEW_M = 220; // ground is built this far around the walker
const REFETCH_M = 50; // ask for the data again this far from where it was last asked for
const RETRY_MS = 5000;
const RETRY_MAX_MS = 60000; // a cell that stays broken mustn't keep the public map service busy
const TURN_S = 0.35; // time constant of a turn of the view
const M_PER_DEG = 111195;
// Heights and ground are laid out on a grid fixed to the world, so a place looks the same on every visit.
// The steps are the same everywhere; square on the ground at about 51 degrees of latitude.
const STEP_LAT = 0.00005; // between height samples north to south, about 5.5 m
const STEP_LON = 0.00008; // and east to west
const MAX_SIDE = 127; // samples either side of the walker that the server answers
const TILE_CELLS = 12; // samples along a side of a ground tile
const TILE_PX = 512;
const MASK_PX = 256; // a side of a tile's water mask
const PLANT_M = 170; // tiles this far around the walker have their plants
const PAINT_MS = 6; // ground is painted for at most about this long in one frame
const STOREY_M = 3; // one repeat of the wall texture up
const BAY_M = 3; // and about one along

let renderer; // one for the page: a canvas keeps one WebGL context
let patterns;
let fine; // the grain texture, repeating
let windows; // the wall texture, repeating
let dry; // the water mask of a tile with no water

// The uniforms of everything that shows the sky.
const skyUniforms = (time) => ({
  time,
  horizon: { value: new THREE.Color(HORIZON) },
  zenith: { value: new THREE.Color(ZENITH) },
  sun: { value: SUN },
});

function skyDome(time) {
  return new THREE.Mesh(
    new THREE.SphereGeometry(450, 32, 16),
    new THREE.ShaderMaterial({
      uniforms: skyUniforms(time),
      vertexShader: `varying vec3 dir;
        void main() {
          dir = position;
          gl_Position = projectionMatrix * modelViewMatrix * vec4(position, 1.0);
        }`,
      fragmentShader: `${skyColour}
        varying vec3 dir;
        void main() {
          vec3 d = normalize(dir);
          float s = max(dot(d, sun), 0.0);
          vec3 sky = skyColour(d, 5);
          float clear = 1.0 - 0.85 * cloud(d, 5); // clouds hide the disc and dull its glow
          float disc = smoothstep(0.9993, 0.9996, s);
          sky += vec3(1.0, 0.9, 0.7) * clear * (2.0 * disc + 0.7 * pow(s, 150.0) + 0.3 * pow(s, 10.0));
          gl_FragColor = vec4(sky, 1.0);
          #include <colorspace_fragment>
        }`,
      side: THREE.BackSide,
      depthWrite: false,
      fog: false,
    }),
  );
}

// A lit ground material showing texture, with the fine grain over it: one repeat is a couple of meters. water holds the
// uniforms of the water on it.
function groundMaterial(texture, water) {
  const material = new THREE.MeshLambertMaterial({ map: texture });
  material.onBeforeCompile = (shader) => {
    shader.uniforms.grain = { value: fine };
    shader.fragmentShader = `uniform sampler2D grain;\n${shader.fragmentShader.replace(
      '#include <map_fragment>',
      '#include <map_fragment>\ndiffuseColor.rgb *= 0.55 + 0.9 * texture2D(grain, vMapUv * 24.0).r;',
    )}`;
    // Bumps are shading only, so nothing standing on the ground has to know of them. Each size of bump fades out as a
    // pixel grows too long to tell it apart, or it would shimmer. noise and waterAt are the water's, declared above this
    // shader by addWater.
    shader.fragmentShader = shader.fragmentShader.replace(
      '#include <normal_fragment_maps>',
      `#include <normal_fragment_maps>
      {
        vec2 p = waterAt.xz;
        float near = 1.0 - smoothstep(20.0, 70.0, distance(cameraPosition, waterAt));
        // grey is asphalt or paving, which is flat: only earth and green have bumps
        float high = max(diffuseColor.r, max(diffuseColor.g, diffuseColor.b));
        float low = min(diffuseColor.r, min(diffuseColor.g, diffuseColor.b));
        near *= smoothstep(0.25, 0.5, (high - low) / max(high, 0.001));
        float pixel = length(fwidth(p)); // meters of ground a pixel covers
        vec2 seen = 1.0 - smoothstep(vec2(0.3, 0.09), vec2(0.6, 0.2), vec2(pixel)); // the large bumps, the small
        float h = bump(p, seen);
        vec2 slope = vec2(bump(p + vec2(0.05, 0.0), seen) - h, bump(p + vec2(0.0, 0.05), seen) - h) / 0.05;
        normal = normalize(normal - near * (viewMatrix * vec4(slope.x, 0.0, slope.y, 0.0)).xyz);
        diffuseColor.rgb *= 1.0 + near * 0.4 * (h - 0.2); // hollows are darker than the tops
      }`,
    ).replace('void main() {', `float bump(vec2 p, vec2 seen) { // meters high, exaggerated to catch the light
        // bumps not seen are level at their mean height, so the ground keeps its brightness
        return 0.3 * mix(0.5, noise(p * 0.8), seen.x) + 0.1 * mix(0.5, noise(p * 2.7), seen.y);
      }
      void main() {`);
  };
  addWater(material, water);
  return material;
}

// createWorld draws a walk starting at origin on canvas. It throws when the browser has no WebGL.
export function createWorld(canvas, origin) {
  renderer ??= new THREE.WebGLRenderer({ canvas, antialias: true });
  renderer.setPixelRatio(Math.min(window.devicePixelRatio, 1)); // a HiDPI screen's own pixels cost up to 4 times as much
  renderer.shadowMap.enabled = true;
  renderer.shadowMap.type = THREE.PCFShadowMap;
  renderer.toneMapping = THREE.ACESFilmicToneMapping; // of the lit scenery; the sky keeps the colours of the haze
  renderer.toneMappingExposure = 1.15;
  patterns ??= groundPatterns();
  if (!fine) {
    fine = new THREE.CanvasTexture(grain());
    fine.wrapS = fine.wrapT = THREE.RepeatWrapping;
    fine.anisotropy = renderer.capabilities.getMaxAnisotropy();
  }
  if (!windows) {
    windows = new THREE.CanvasTexture(wallTexture());
    windows.colorSpace = THREE.SRGBColorSpace;
    windows.wrapS = windows.wrapT = THREE.RepeatWrapping;
    windows.anisotropy = renderer.capabilities.getMaxAnisotropy();
  }

  if (!dry) {
    dry = new THREE.DataTexture(new Uint8Array([0, 0, 0, 255]), 1, 1);
    dry.needsUpdate = true;
  }

  const scene = new THREE.Scene();
  scene.background = new THREE.Color(HORIZON);
  scene.fog = new THREE.Fog(HORIZON, ...FOG_M);
  const camera = new THREE.PerspectiveCamera(65, 1, 0.5, SKYLINE_M + 200);
  const time = { value: 0 }; // moves the clouds and the water
  const sky = skyDome(time);
  sky.renderOrder = -1;
  const sunlight = new THREE.DirectionalLight(0xffdcae, 4.2);
  sunlight.castShadow = true;
  sunlight.shadow.mapSize.set(SHADOW_PX, SHADOW_PX);
  Object.assign(sunlight.shadow.camera, { left: -SHADOW_M, right: SHADOW_M, bottom: -SHADOW_M, top: SHADOW_M, far: 400 });
  sunlight.shadow.normalBias = 0.08;
  sunlight.shadow.bias = -0.0003;
  scene.add(sky, sunlight, sunlight.target, new THREE.HemisphereLight(0xbcd2ff, 0x8a7a5c, 1.4));

  // The shadows' square goes with the walker, a whole texel of the map at a time, so their edges don't crawl.
  const lightRight = new THREE.Vector3(0, 1, 0).cross(LIGHT).normalize();
  const lightUp = LIGHT.clone().cross(lightRight);
  function light(position) {
    const texel = (2 * SHADOW_M) / SHADOW_PX;
    const { target } = sunlight;
    target.position.copy(position);
    for (const axis of [lightRight, lightUp]) {
      const at = position.dot(axis);
      target.position.addScaledVector(axis, Math.round(at / texel) * texel - at);
    }
    sunlight.position.copy(target.position).addScaledVector(LIGHT, 200);
  }

  // Meters east (x) and south (z) of the origin, which is flat enough for the length of a walk.
  const eastM = M_PER_DEG * Math.cos((origin.lat * Math.PI) / 180);
  const flat = (p) => [(p.lon - origin.lon) * eastM, (origin.lat - p.lat) * M_PER_DEG];

  // The world grid: column c is at longitude c * STEP_LON, row r at latitude r * STEP_LAT.
  const cellE = STEP_LON * eastM;
  const cellN = STEP_LAT * M_PER_DEG;
  const tileE = TILE_CELLS * cellE;
  const tileN = TILE_CELLS * cellN;
  const reach = { value: new THREE.Vector2(BANK_M / tileE, BANK_M / tileN).divideScalar(1 + 2 * PAD) };
  // The pen that draws ways is stretched to fit the tile; their patterns are squeezed as much, so they still repeat a
  // whole number of times across it and match the next tile's.
  for (const way of [patterns.asphalt, patterns.dirt]) way.setTransform(new DOMMatrix().scale(1, tileN / tileE));

  const heights = new Map(); // grid sample to meters above sea level
  const sample = (c, r) => r * 2 ** 24 + c;
  let loaded = null; // the column and row of the south-west sample of the grid loaded last

  // Ground there is no data for is as high as the nearest sample of that grid, so there is no step where data ends.
  function heightOf(c, r) {
    const h = heights.get(sample(c, r));
    if (h !== undefined) return h;
    if (!loaded) return 0; // none at all: flat
    const { clamp } = THREE.MathUtils;
    return heights.get(sample(clamp(c, loaded[0], loaded[0] + cols - 1), clamp(r, loaded[1], loaded[1] + rows - 1)));
  }

  function heightAt(lat, lon) {
    const u = lon / STEP_LON;
    const v = lat / STEP_LAT;
    const c = Math.floor(u);
    const r = Math.floor(v);
    const south = heightOf(c, r) + (heightOf(c + 1, r) - heightOf(c, r)) * (u - c);
    const north = heightOf(c, r + 1) + (heightOf(c + 1, r + 1) - heightOf(c, r + 1)) * (u - c);
    return south + (north - south) * (v - r);
  }

  const abort = new AbortController();
  let areas = []; // land cover, in the order to draw it
  let lines = []; // walkable ways
  let version = 0; // of areas and lines
  let mapped = []; // single trees and tree rows
  let plantVersion = 0; // of what decides where plants grow
  let replanted = true; // the plants drawn are no longer those of the tiles on the ground
  const vegetation = createVegetation(scene, renderer.capabilities.getMaxAnisotropy());
  const tiles = new Map();
  let here = { lat: origin.lat, lon: origin.lon };
  let boost = 1; // how many times faster than the belt the view moves

  // Keeps one kind of data around the walker up to date: asked for again every REFETCH_M, and after a failed or
  // partial answer, waiting twice as long each time in a row.
  function feed(url, apply) {
    let at = null; // where the data in use was asked for; null to ask again wherever the walker is
    let retryAt = 0;
    let retryMs = RETRY_MS;
    const state = { loading: false, failed: false, loaded: false, tried: false };

    function retryLater() {
      retryAt = performance.now() + retryMs;
      retryMs = Math.min(retryMs * 2, RETRY_MAX_MS);
    }

    async function load(x, z) {
      state.loading = true;
      try {
        const res = await fetch(url(here.lat, here.lon), { signal: abort.signal });
        if (!res.ok) throw new Error(`scenery: ${res.status}`);
        const body = await res.json();
        if (abort.signal.aborted) return;
        state.failed = false;
        const again = apply(body); // true: ask again at once, for more
        state.loaded = true;
        at = body.partial || again ? null : [x, z];
        if (body.partial) retryLater(); // ask again for the missing part
        else retryMs = RETRY_MS;
      } catch {
        if (abort.signal.aborted) return;
        state.failed = true;
        at = null;
        retryLater(); // keep what is drawn
      }
      state.loading = false;
      state.tried = true;
    }

    state.tick = (x, z) => {
      if (!state.loading && performance.now() >= retryAt && (!at || Math.hypot(x - at[0], z - at[1]) > REFETCH_M * Math.min(boost, 2))) load(x, z);
    };
    return state;
  }

  const ways = feed((lat, lon) => `/api/walk/ways?lat=${lat}&lon=${lon}`, (body) => {
    lines = body.ways.map((w) => boxed(w.points, w));
    version++;
    plantVersion++;
    layDecks();
  });

  const cover = feed((lat, lon) => `/api/walk/cover?lat=${lat}&lon=${lon}`, (body) => {
    areas = body.areas.map((a) => boxed(a.rings.flat(), a));
    version++;
    plantVersion++;
  });

  // Samples reaching DATA_M around the walker; less far east and west near the poles.
  const toNorth = Math.ceil(DATA_M / cellN) + 1;
  const toEast = Math.min(MAX_SIDE, Math.ceil(DATA_M / cellE) + 1);
  const rows = 2 * toNorth + 1;
  const cols = 2 * toEast + 1;
  let grid = [0, 0]; // the column and row of the south-west sample last asked for

  const elevation = feed((lat, lon) => {
    grid = [Math.round(lon / STEP_LON) - toEast, Math.round(lat / STEP_LAT) - toNorth];
    return `/api/walk/elevation?lat=${grid[1] * STEP_LAT}&lon=${grid[0] * STEP_LON}`
      + `&dlat=${STEP_LAT}&dlon=${STEP_LON}&rows=${rows}&cols=${cols}`;
  }, (body) => {
    body.heights.forEach((h, i) => heights.set(sample(grid[0] + (i % cols), grid[1] + Math.floor(i / cols)), h));
    loaded = grid;
    tiles.forEach(shape);
    replanted = true; // at their new heights
    raise();
    layDecks();
  });

  // All walls are one mesh and all roofs another, so a city block costs two draw calls.
  let blocks = []; // the buildings: their rings (the outline, then courtyards) and height
  const walls = new THREE.Mesh(new THREE.BufferGeometry(), new THREE.MeshLambertMaterial({ map: windows, vertexColors: true, fog: false }));
  const roofs = new THREE.Mesh(new THREE.BufferGeometry(), new THREE.MeshLambertMaterial({ color: 0x8d6f63, vertexColors: true, fog: false }));
  scene.add(walls, roofs);
  for (const mesh of [walls, roofs]) mesh.castShadow = mesh.receiveShadow = true;

  // The lowest and highest ground under a footprint: of all the samples around it, so no wall can hang above the
  // ground between them.
  function groundUnder(outline) {
    if (!loaded) return [0, 0]; // flat
    const [west, east, south, north] = sampleSpan(outline, STEP_LON, STEP_LAT, loaded, cols, rows);
    let low = Infinity;
    let high = -Infinity;
    for (let c = west; c <= east; c++) {
      for (let r = south; r <= north; r++) {
        const h = heightOf(c, r);
        low = Math.min(low, h);
        high = Math.max(high, h);
      }
    }
    return [low, high];
  }

  function fill(mesh, xyz, normal, tint, uv) {
    mesh.geometry.dispose();
    mesh.geometry = new THREE.BufferGeometry()
      .setAttribute('position', new THREE.Float32BufferAttribute(xyz, 3))
      .setAttribute('normal', new THREE.Float32BufferAttribute(normal, 3))
      .setAttribute('color', new THREE.Float32BufferAttribute(tint, 3));
    if (uv) mesh.geometry.setAttribute('uv', new THREE.Float32BufferAttribute(uv, 2));
  }

  // Stands the buildings on the ground as it is now known.
  function raise() {
    const wall = { xyz: [], normal: [], uv: [], tint: [] };
    const roof = { xyz: [], normal: [], tint: [] };
    const haze = new THREE.Color(HORIZON);
    const [wx, wz] = flat(here);
    for (const { rings, heightM } of blocks) {
      // Past the haze's end the fog can't be used (it would hide them), so far blocks are tinted towards it instead.
      const [bx, bz] = flat(rings[0][0]);
      const mist = 0.85 * THREE.MathUtils.smoothstep(Math.hypot(bx - wx, bz - wz), FOG_M[0], SKYLINE_M);
      const tint = new THREE.Color(1, 1, 1).lerp(haze, mist);
      const [low, high] = groundUnder(rings[0]);
      const top = roofHeight(low, high, heightM, STOREY_M);
      const flats = rings.map((ring) => ring.slice(1).map((p) => new THREE.Vector2(...flat(p))));
      // The server turns outlines counterclockwise and courtyards clockwise, so the right of each edge is outside.
      for (const ring of flats) {
        let run = 0; // windows' worth of the short edges just before, so a curved facade gets windows too
        ring.forEach((a, k) => {
          const b = ring[(k + 1) % ring.length];
          const long = a.distanceTo(b);
          if (long === 0) return;
          const bays = Math.round(long / BAY_M); // whole windows, else the edge carries on where the last one stopped
          const from = bays ? 0 : run;
          const to = bays || run + long / BAY_M;
          run = bays ? 0 : to;
          const v = (low - top) / STOREY_M; // storeys are counted down from the roof
          for (const [p, u, y, t] of [[a, from, low, v], [b, to, low, v], [b, to, top, 0],
            [a, from, low, v], [b, to, top, 0], [a, from, top, 0]]) {
            wall.xyz.push(p.x, y, p.y);
            wall.normal.push((a.y - b.y) / long, 0, (b.x - a.x) / long);
            wall.uv.push(u, t);
            wall.tint.push(tint.r, tint.g, tint.b);
          }
        });
      }
      const [outline, ...holes] = flats.map((ring) => ring.slice());
      const faces = THREE.ShapeUtils.triangulateShape(outline, holes);
      const corners = [outline, ...holes].flat(); // after it: it drops a doubled end point from the rings
      for (const [i, j, k] of faces) {
        const [a, b, c] = [corners[i], corners[j], corners[k]];
        const up = (b.y - a.y) * (c.x - a.x) - (b.x - a.x) * (c.y - a.y) > 0;
        for (const p of up ? [a, b, c] : [a, c, b]) {
          roof.xyz.push(p.x, top, p.y);
          roof.normal.push(0, 1, 0);
          roof.tint.push(tint.r, tint.g, tint.b);
        }
      }
    }
    fill(walls, wall.xyz, wall.normal, wall.tint, wall.uv);
    fill(roofs, roof.xyz, roof.normal, roof.tint);
  }

  // The decks of hard and of other surfaces and their railings are a mesh each, however many the bridges.
  let bridges = [];
  const decked = [['paved', 0x6f6f74], ['wood', 0x8a6a48], ['rail', 0x4e4238]].map(([part, color]) => {
    const mesh = new THREE.Mesh(new THREE.BufferGeometry(), new THREE.MeshLambertMaterial({ color }));
    mesh.castShadow = mesh.receiveShadow = true;
    scene.add(mesh);
    return [part, mesh];
  });
  const meterGround = (x, z) => heightAt(origin.lat - z / M_PER_DEG, origin.lon + x / eastM); // flat()'s reverse

  // Lays the bridges over the ground as it is now known.
  // ponytail: a bridge reaching past the elevation loaded takes its far end's height from the edge of it, until the
  // walker nears; fetching the heights at the ends of such long bridges would fix that.
  function layDecks() {
    bridges = decks(lines, flat, meterGround);
    const parts = deckMesh(bridges);
    for (const [part, mesh] of decked) {
      mesh.geometry.dispose();
      mesh.geometry = new THREE.BufferGeometry().setAttribute('position', new THREE.Float32BufferAttribute(parts[part], 3));
      mesh.geometry.computeVertexNormals(); // no corner is shared, so every face stays flat
    }
  }

  // The nearby buildings come first, a few map cells to download, then the skyline, which is many more.
  let skyline = false;
  const buildings = feed((lat, lon) => `/api/walk/buildings?lat=${lat}&lon=${lon}&radius=${skyline ? SKYLINE_M : DATA_M}`, (body) => {
    blocks = body.buildings.map((b) => boxed(b.rings[0], b));
    buildings.partial = body.partial;
    plantVersion++;
    raise();
    if (skyline || body.partial) return false;
    skyline = true;
    return true;
  });

  const trees = feed((lat, lon) => `/api/walk/trees?lat=${lat}&lon=${lon}`, (body) => {
    mapped = body.trees.map((t) => boxed(t.points, t));
    trees.partial = body.partial;
    plantVersion++;
  });

  // Puts a tile's vertices at their heights, with normals from the neighbouring samples so that tiles meet unseen.
  function shape(tile) {
    const position = tile.mesh.geometry.attributes.position;
    const normal = tile.mesh.geometry.attributes.normal;
    const n = new THREE.Vector3();
    let k = 0;
    for (let j = 0; j <= TILE_CELLS; j++) {
      for (let i = 0; i <= TILE_CELLS; i++, k++) {
        const c = tile.i * TILE_CELLS + i;
        const r = tile.j * TILE_CELLS + j;
        position.setY(k, heightOf(c, r));
        n.set(
          (heightOf(c - 1, r) - heightOf(c + 1, r)) / (2 * cellE),
          1,
          (heightOf(c, r + 1) - heightOf(c, r - 1)) / (2 * cellN),
        ).normalize();
        normal.setXYZ(k, n.x, n.y, n.z);
      }
    }
    position.needsUpdate = true;
    normal.needsUpdate = true;
    tile.mesh.geometry.computeBoundingSphere();
  }

  function createTile(i, j) {
    const xyz = [];
    const uv = [];
    const index = [];
    const row = TILE_CELLS + 1;
    for (let b = 0; b <= TILE_CELLS; b++) {
      for (let a = 0; a <= TILE_CELLS; a++) {
        const [x, z] = flat({ lat: (j * TILE_CELLS + b) * STEP_LAT, lon: (i * TILE_CELLS + a) * STEP_LON });
        xyz.push(x, 0, z);
        uv.push(a / TILE_CELLS, b / TILE_CELLS);
        if (a < TILE_CELLS && b < TILE_CELLS) {
          const k = b * row + a;
          index.push(k, k + 1, k + row + 1, k, k + row + 1, k + row);
        }
      }
    }
    const geometry = new THREE.BufferGeometry()
      .setAttribute('position', new THREE.Float32BufferAttribute(xyz, 3))
      .setAttribute('normal', new THREE.Float32BufferAttribute(new Float32Array(xyz.length), 3))
      .setAttribute('uv', new THREE.Float32BufferAttribute(uv, 2));
    geometry.setIndex(index);

    const image = document.createElement('canvas');
    image.width = image.height = TILE_PX;
    const texture = new THREE.CanvasTexture(image);
    texture.colorSpace = THREE.SRGBColorSpace;
    texture.anisotropy = renderer.capabilities.getMaxAnisotropy();
    const water = { waterMask: { value: dry }, anyWater: { value: false }, reach, ...skyUniforms(time) };
    const mesh = new THREE.Mesh(geometry, groundMaterial(texture, water));
    mesh.receiveShadow = true;

    const tile = { i, j, mesh, texture, water, mask: null, g: image.getContext('2d'), version: -1, drawn: null, plants: [], planted: -1, grown: null };
    shape(tile);
    scene.add(mesh);
    return tile;
  }

  function disposeTile(tile) {
    replanted = true;
    scene.remove(tile.mesh);
    tile.mesh.geometry.dispose();
    tile.mesh.material.dispose();
    tile.texture.dispose();
    tile.mask?.texture.dispose();
  }

  // Draws the land cover and ways on a tile's texture, unless what is on it hasn't changed. It reports whether it drew.
  function paint(tile) {
    tile.version = version;
    const west = tile.i * TILE_CELLS * STEP_LON;
    const south = tile.j * TILE_CELLS * STEP_LAT;
    const east = west + TILE_CELLS * STEP_LON;
    const north = south + TILE_CELLS * STEP_LAT;
    const margin = (WAY_M + BANK_M) / M_PER_DEG; // a way and its bank show beyond its line
    const marginE = (WAY_M + BANK_M) / eastM; // degrees east are shorter
    const onTile = (f) => f.east >= west - marginE && f.west <= east + marginE
      && f.north >= south - margin && f.south <= north + margin;
    const under = areas.filter(onTile);
    const on = lines.filter(onTile);
    const drawn = [under, on].map((fs) => `${fs.length}:${fs.reduce((sum, f) => sum + f.size, 0)}`).join();
    if (drawn === tile.drawn) return false;
    tile.drawn = drawn;

    const { g } = tile;
    const tracer = (to) => (points) => points.forEach((p, k) => {
      const x = ((p.lon - west) / (east - west)) * TILE_PX;
      const y = ((north - p.lat) / (north - south)) * TILE_PX;
      if (k === 0) to.moveTo(x, y);
      else to.lineTo(x, y);
    });
    const trace = tracer(g);

    g.fillStyle = patterns.ground;
    g.fillRect(0, 0, TILE_PX, TILE_PX);
    for (const area of under) {
      g.beginPath();
      for (const ring of area.rings) {
        trace(ring);
        g.closePath();
      }
      g.fillStyle = patterns[area.kind] ?? patterns.ground;
      g.fill('evenodd'); // holes are rings too
    }
    g.lineWidth = (WAY_M / tileE) * TILE_PX;
    g.lineCap = 'round';
    g.lineJoin = 'round';
    for (const paved of [false, true]) {
      g.beginPath();
      for (const line of grounded(on)) if (line.paved === paved) trace(line.points);
      // The square canvas covers a tile that isn't: stretch the pen, so a way is as wide whichever way it runs.
      g.setTransform(1, 0, 0, tileE / tileN, 0, 0);
      if (paved) { // a pale kerb edges the road
        g.lineWidth = ((WAY_M + 2 * KERB_M) / tileE) * TILE_PX;
        g.strokeStyle = '#b4afa4';
        g.stroke();
        g.lineWidth = (WAY_M / tileE) * TILE_PX;
      }
      g.strokeStyle = paved ? patterns.asphalt : patterns.dirt;
      g.stroke();
      g.resetTransform();
    }
    tile.texture.needsUpdate = true;
    soak(tile, under, on, tracer);
    return true;
  }

  // Gives a tile with water its mask, and takes it from one without.
  function soak(tile, under, on, tracer) {
    if (!tile.mask && !under.some((area) => area.kind === 'water')) return; // most tiles: spare them a canvas
    const image = tile.mask?.g.canvas ?? Object.assign(document.createElement('canvas'), { width: MASK_PX, height: MASK_PX });
    const g = tile.mask?.g ?? image.getContext('2d');
    const pen = { tilePx: TILE_PX, width: ((WAY_M + 2 * BANK_M) / tileE) * TILE_PX, stretch: tileE / tileN };
    if (paintWater(g, under, on, tracer(g), pen)) {
      if (!tile.mask) {
        tile.mask = { g, texture: new THREE.CanvasTexture(image) };
        // seen at a shallow angle, far water and dry ways would blur into the bed
        tile.mask.texture.anisotropy = renderer.capabilities.getMaxAnisotropy();
      }
      tile.mask.texture.needsUpdate = true;
    } else {
      tile.mask?.texture.dispose();
      tile.mask = null;
    }
    tile.water.waterMask.value = tile.mask?.texture ?? dry;
    tile.water.anyWater.value = tile.mask !== null;
  }

  // Finds what grows on a tile, unless what decides it hasn't changed. It reports whether it looked.
  function plant(tile) {
    tile.planted = plantVersion;
    const west = tile.i * TILE_CELLS * STEP_LON;
    const south = tile.j * TILE_CELLS * STEP_LAT;
    const margin = 40 / M_PER_DEG; // grass and bushes reach past their way onto the next tile
    const onTile = (f) => f.east >= west - 2 * margin && f.west <= west + TILE_CELLS * STEP_LON + 2 * margin // degrees east are shorter
      && f.north >= south - margin && f.south <= south + TILE_CELLS * STEP_LAT + margin;
    const data = {
      areas: areas.filter(onTile), lines: lines.filter(onTile), buildings: blocks.filter(onTile), trees: mapped.filter(onTile),
    };
    const grown = Object.values(data).map((fs) => `${fs.length}:${fs.reduce((sum, f) => sum + f.size, 0)}`).join();
    if (grown === tile.grown) return false;
    tile.grown = grown;
    tile.plants = plantTile(tile.i, tile.j, { lon: TILE_CELLS * STEP_LON, lat: TILE_CELLS * STEP_LAT }, data);
    replanted = true;
    return true;
  }

  // Builds the ground around the walker, nearest first and a little each frame, and drops what is left behind.
  function build(x, z) {
    const due = [];
    const ci = Math.floor(here.lon / STEP_LON / TILE_CELLS);
    const cj = Math.floor(here.lat / STEP_LAT / TILE_CELLS);
    const away = (i, j) => {
      const [tx, tz] = flat({ lat: (j + 0.5) * TILE_CELLS * STEP_LAT, lon: (i + 0.5) * TILE_CELLS * STEP_LON });
      return Math.hypot(tx - x, tz - z);
    };
    const reachE = Math.ceil(VIEW_M / tileE);
    const reachN = Math.ceil(VIEW_M / tileN);
    for (let i = ci - reachE; i <= ci + reachE; i++) {
      for (let j = cj - reachN; j <= cj + reachN; j++) {
        const d = away(i, j);
        const tile = tiles.get(`${i},${j}`);
        if (d <= VIEW_M && tile?.version !== version) due.push({ i, j, d, tile });
      }
    }
    for (const [key, tile] of tiles) {
      if (away(tile.i, tile.j) > VIEW_M + tileE) {
        disposeTile(tile);
        tiles.delete(key);
      }
    }

    due.sort((a, b) => a.d - b.d);
    const stop = performance.now() + PAINT_MS;
    for (const { i, j, tile } of due) {
      const t = tile ?? createTile(i, j);
      if (!tile) tiles.set(`${i},${j}`, t);
      if (paint(t) && performance.now() > stop) break;
    }

    // Plants wait only for the ways, so they stay off them; water, houses and woods replant them as they arrive.
    // A tile a frame, nearest first.
    if (ways.loaded) {
      const stale = [...tiles.values()].filter((t) => t.planted !== plantVersion && away(t.i, t.j) <= PLANT_M);
      stale.sort((a, b) => away(a.i, a.j) - away(b.i, b.j));
      stale.find(plant);
    }
  }

  let viewM = 0; // meters along the path the view is at
  let yaw = null;
  let last = performance.now();

  // The treadmill counts whole meters, a few seconds apart at walking speed, so the belt's speed carries the view
  // between counts, never more than a meter ahead of them; a stopped belt holds it still.
  // With the view sped up each counted meter is worth that many, so a count moves the view that far at once.
  function advance(walked, speedKmh, dt) {
    if (walked - viewM > 10 * boost) viewM = walked; // the page was in the background: catch up at once
    if (speedKmh <= 0) return;
    const speed = speedKmh / 3.6 + (walked + 0.5 * boost - viewM) / 4; // drift towards the count, too gently to be seen
    viewM = Math.min(walked + boost, viewM + Math.max(0, speed) * dt);
  }

  function render(steps, walked, speedKmh, speedUp) {
    boost = speedUp;
    const now = performance.now();
    const dt = Math.min(0.1, (now - last) / 1000);
    last = now;
    advance(walked, speedKmh, dt);
    viewM = Math.min(viewM, steps[steps.length - 1].cumM); // waiting at a junction, the path ends there

    let i = Math.max(0, steps.length - 2); // the segment the view is on
    while (i > 0 && steps[i].cumM > viewM) i--;
    const a = steps[i];
    const b = steps[i + 1] ?? a;
    const span = b.cumM - a.cumM;
    const t = span > 0 ? Math.min(1, Math.max(0, (viewM - a.cumM) / span)) : 0;
    const [ax, az] = flat(a);
    const [bx, bz] = flat(b);
    const x = ax + (bx - ax) * t;
    const z = az + (bz - az) * t;
    here = { lat: a.lat + (b.lat - a.lat) * t, lon: a.lon + (b.lon - a.lon) * t };

    // Turn towards the segment's direction the short way round; a Dead end is a half turn.
    if (ax !== bx || az !== bz) {
      const heading = Math.atan2(ax - bx, az - bz);
      const turn = yaw === null ? 0 : Math.atan2(Math.sin(heading - yaw), Math.cos(heading - yaw));
      yaw = yaw === null ? heading : yaw + turn * (1 - Math.exp(-dt / TURN_S));
    }

    elevation.tick(x, z);
    ways.tick(x, z);
    // Land cover, the slowest, waits for the ways: the browser has few connections, and the walk's own requests need some.
    if (!ways.loading) cover.tick(x, z);
    // Buildings wait for both, so they hold neither up in the queue for the map service.
    if (!ways.loading && !cover.loading) buildings.tick(x, z);
    // and the mapped trees last: woods and parks grow without them.
    if (!ways.loading && !cover.loading && !buildings.loading) trees.tick(x, z);
    build(x, z);
    vegetation.fill(x, z, replanted, tiles.values(), flat, heightAt);
    replanted = false;
    vegetation.sway(now / 1000);
    time.value = now / 1000;

    // only the path says the walker is on a deck, so one passing under a bridge stays under it
    camera.position.set(x, feet(bridges, steps, i, [x, z], heightAt(here.lat, here.lon)) + EYE_M, z);
    camera.rotation.y = yaw ?? 0;
    sky.position.copy(camera.position);
    light(camera.position);

    const { clientWidth: w, clientHeight: h } = canvas;
    const size = renderer.getSize(new THREE.Vector2());
    const aspect = w / Math.max(1, h);
    // The renderer outlives a walk and keeps its size, so a new walk's camera is told apart by its aspect.
    if (w !== size.x || h !== size.y || camera.aspect !== aspect) {
      renderer.setSize(w, h, false);
      camera.aspect = aspect;
      camera.updateProjectionMatrix();
    }
    renderer.render(scene, camera);
  }

  function close() {
    abort.abort();
    tiles.forEach(disposeTile);
    tiles.clear();
    vegetation.dispose();
    sunlight.dispose(); // its shadow map
    sky.geometry.dispose();
    sky.material.dispose();
    for (const mesh of [walls, roofs, ...decked.map(([, mesh]) => mesh)]) {
      mesh.geometry.dispose();
      mesh.material.dispose();
    }
  }

  // What the walker should be told about the scenery, if anything.
  const notice = () => {
    const said = [];
    if (elevation.failed) {
      said.push(heights.size
        ? "Couldn't load more elevation data, the ground further on is flat."
        : "Couldn't load elevation data, the ground is flat.");
    }
    if (!buildings.loaded && !buildings.failed) said.push('Loading the buildings…');
    if (buildings.failed || buildings.partial) said.push("Couldn't load all the buildings.");
    if (trees.failed || trees.partial) said.push("Couldn't load all the mapped trees.");
    return said.join(' ');
  };

  // Until the ways have arrived, or failed to, there is no deck for a walker starting on a bridge to stand on.
  const ready = () => ways.tried;

  return { render, close, notice, ready };
}

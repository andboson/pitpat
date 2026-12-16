// The Generated world: the ground around the walker at its true height, textured by mapped land cover with the
// walkable ways on it and the buildings standing on it, under a summer sky, seen from eye height and facing the way of
// travel. The player loads this module only for a Generated walk.
import * as THREE from './vendor/three/three.module.min.js';
import { grain, groundPatterns, wallTexture } from './textures.js';

const EYE_M = 1.7;
const WAY_M = 3; // drawn width of every way
const HORIZON = 0xc4daf0; // the sky at the horizon, and the haze
const ZENITH = 0x3f7fd0;
const SUN = new THREE.Vector3(0.4, 0.75, 0.53).normalize(); // a summer day's, in the south-east
const FOG_M = [50, 200]; // where the haze starts and where it hides everything
const DATA_M = 250; // how far around the walker the server lists ways, land cover and buildings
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
const PAINT_MS = 6; // ground is painted for at most about this long in one frame
const STOREY_M = 3; // one repeat of the wall texture up
const BAY_M = 3; // and about one along

let renderer; // one for the page: a canvas keeps one WebGL context
let patterns;
let fine; // the grain texture, repeating
let windows; // the wall texture, repeating

function skyDome() {
  return new THREE.Mesh(
    new THREE.SphereGeometry(450, 32, 16),
    new THREE.ShaderMaterial({
      uniforms: {
        horizon: { value: new THREE.Color(HORIZON) },
        zenith: { value: new THREE.Color(ZENITH) },
        sun: { value: SUN },
      },
      vertexShader: `varying vec3 dir;
        void main() {
          dir = position;
          gl_Position = projectionMatrix * modelViewMatrix * vec4(position, 1.0);
        }`,
      fragmentShader: `uniform vec3 horizon, zenith, sun;
        varying vec3 dir;
        void main() {
          vec3 d = normalize(dir);
          float s = max(dot(d, sun), 0.0);
          vec3 sky = mix(horizon, zenith, sqrt(max(d.y, 0.0)));
          gl_FragColor = vec4(sky + vec3(1.0, 0.9, 0.7) * (pow(s, 900.0) + 0.12 * pow(s, 12.0)), 1.0);
          #include <colorspace_fragment>
        }`,
      side: THREE.BackSide,
      depthWrite: false,
      fog: false,
    }),
  );
}

// A lit ground material showing texture, with the fine grain over it: one repeat is a couple of meters.
function groundMaterial(texture) {
  const material = new THREE.MeshLambertMaterial({ map: texture });
  material.onBeforeCompile = (shader) => {
    shader.uniforms.grain = { value: fine };
    shader.fragmentShader = `uniform sampler2D grain;\n${shader.fragmentShader.replace(
      '#include <map_fragment>',
      '#include <map_fragment>\ndiffuseColor.rgb *= 0.55 + 0.9 * texture2D(grain, vMapUv * 24.0).r;',
    )}`;
  };
  return material;
}

// createWorld draws a walk starting at origin on canvas. It throws when the browser has no WebGL.
export function createWorld(canvas, origin) {
  renderer ??= new THREE.WebGLRenderer({ canvas, antialias: true });
  renderer.setPixelRatio(Math.min(window.devicePixelRatio, 2));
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

  const scene = new THREE.Scene();
  scene.background = new THREE.Color(HORIZON);
  scene.fog = new THREE.Fog(HORIZON, ...FOG_M);
  const camera = new THREE.PerspectiveCamera(65, 1, 0.5, 500);
  const sky = skyDome();
  sky.renderOrder = -1;
  const sunlight = new THREE.DirectionalLight(0xfff1dc, 2.2);
  sunlight.position.copy(SUN);
  scene.add(sky, sunlight, new THREE.HemisphereLight(0xcfe0ff, 0x8a7a5c, 1.5));

  // Meters east (x) and south (z) of the origin, which is flat enough for the length of a walk.
  const eastM = M_PER_DEG * Math.cos((origin.lat * Math.PI) / 180);
  const flat = (p) => [(p.lon - origin.lon) * eastM, (origin.lat - p.lat) * M_PER_DEG];

  // The world grid: column c is at longitude c * STEP_LON, row r at latitude r * STEP_LAT.
  const cellE = STEP_LON * eastM;
  const cellN = STEP_LAT * M_PER_DEG;
  const tileE = TILE_CELLS * cellE;
  const tileN = TILE_CELLS * cellN;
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
  const tiles = new Map();
  let here = { lat: origin.lat, lon: origin.lon };

  // Keeps one kind of data around the walker up to date: asked for again every REFETCH_M, and after a failed or
  // partial answer, waiting twice as long each time in a row.
  function feed(url, apply) {
    let at = null; // where the data in use was asked for; null to ask again wherever the walker is
    let retryAt = 0;
    let retryMs = RETRY_MS;
    const state = { loading: false, failed: false };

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
        apply(body);
        at = body.partial ? null : [x, z];
        if (body.partial) retryLater(); // ask again for the missing part
        else retryMs = RETRY_MS;
      } catch {
        if (abort.signal.aborted) return;
        state.failed = true;
        at = null;
        retryLater(); // keep what is drawn
      }
      state.loading = false;
    }

    state.tick = (x, z) => {
      if (!state.loading && performance.now() >= retryAt && (!at || Math.hypot(x - at[0], z - at[1]) > REFETCH_M)) load(x, z);
    };
    return state;
  }

  // A feature with its bounding box, to find the tiles it shows on.
  function boxed(points, extra) {
    const box = { ...extra, size: points.length, south: 90, north: -90, west: 180, east: -180 };
    for (const p of points) { // not Math.min(...), which a long outline overflows
      box.south = Math.min(box.south, p.lat);
      box.north = Math.max(box.north, p.lat);
      box.west = Math.min(box.west, p.lon);
      box.east = Math.max(box.east, p.lon);
    }
    return box;
  }

  const ways = feed((lat, lon) => `/api/walk/ways?lat=${lat}&lon=${lon}`, (body) => {
    lines = body.ways.map((w) => boxed(w.points, w));
    version++;
  });

  const cover = feed((lat, lon) => `/api/walk/cover?lat=${lat}&lon=${lon}`, (body) => {
    areas = body.areas.map((a) => boxed(a.rings.flat(), a));
    version++;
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
    raise();
  });

  // All walls are one mesh and all roofs another, so a city block costs two draw calls.
  let blocks = []; // the buildings: their rings (the outline, then courtyards) and height
  const walls = new THREE.Mesh(new THREE.BufferGeometry(), new THREE.MeshLambertMaterial({ map: windows }));
  const roofs = new THREE.Mesh(new THREE.BufferGeometry(), new THREE.MeshLambertMaterial({ color: 0x8d6f63 }));
  scene.add(walls, roofs);

  // The lowest and highest ground under a footprint: of all the samples around it, so no wall can hang above the
  // ground between them.
  function groundUnder(outline) {
    let [west, south, east, north] = [Infinity, Infinity, -Infinity, -Infinity];
    for (const p of outline) {
      west = Math.min(west, Math.floor(p.lon / STEP_LON));
      east = Math.max(east, Math.ceil(p.lon / STEP_LON));
      south = Math.min(south, Math.floor(p.lat / STEP_LAT));
      north = Math.max(north, Math.ceil(p.lat / STEP_LAT));
    }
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

  function fill(mesh, xyz, normal, uv) {
    mesh.geometry.dispose();
    mesh.geometry = new THREE.BufferGeometry()
      .setAttribute('position', new THREE.Float32BufferAttribute(xyz, 3))
      .setAttribute('normal', new THREE.Float32BufferAttribute(normal, 3));
    if (uv) mesh.geometry.setAttribute('uv', new THREE.Float32BufferAttribute(uv, 2));
  }

  // Stands the buildings on the ground as it is now known.
  function raise() {
    const wall = { xyz: [], normal: [], uv: [] };
    const roof = { xyz: [], normal: [] };
    for (const { rings, heightM } of blocks) {
      const [low, high] = groundUnder(rings[0]);
      // measured from the lowest ground, but a storey still shows where the ground is highest
      const top = Math.max(low + heightM, high + STOREY_M);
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
          }
        });
      }
      const [outline, ...holes] = flats.map((ring) => ring.slice());
      const corners = [outline, ...holes].flat();
      for (const [i, j, k] of THREE.ShapeUtils.triangulateShape(outline, holes)) {
        const [a, b, c] = [corners[i], corners[j], corners[k]];
        const up = (b.y - a.y) * (c.x - a.x) - (b.x - a.x) * (c.y - a.y) > 0;
        for (const p of up ? [a, b, c] : [a, c, b]) {
          roof.xyz.push(p.x, top, p.y);
          roof.normal.push(0, 1, 0);
        }
      }
    }
    fill(walls, wall.xyz, wall.normal, wall.uv);
    fill(roofs, roof.xyz, roof.normal);
  }

  const buildings = feed((lat, lon) => `/api/walk/buildings?lat=${lat}&lon=${lon}`, (body) => {
    blocks = body.buildings;
    buildings.partial = body.partial;
    raise();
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
    const mesh = new THREE.Mesh(geometry, groundMaterial(texture));

    const tile = { i, j, mesh, texture, g: image.getContext('2d'), version: -1, drawn: null };
    shape(tile);
    scene.add(mesh);
    return tile;
  }

  function disposeTile(tile) {
    scene.remove(tile.mesh);
    tile.mesh.geometry.dispose();
    tile.mesh.material.dispose();
    tile.texture.dispose();
  }

  // Draws the land cover and ways on a tile's texture, unless what is on it hasn't changed. It reports whether it drew.
  function paint(tile) {
    tile.version = version;
    const west = tile.i * TILE_CELLS * STEP_LON;
    const south = tile.j * TILE_CELLS * STEP_LAT;
    const east = west + TILE_CELLS * STEP_LON;
    const north = south + TILE_CELLS * STEP_LAT;
    const margin = WAY_M / M_PER_DEG; // a way shows beyond its line
    const onTile = (f) => f.east >= west - margin && f.west <= east + margin
      && f.north >= south - margin && f.south <= north + margin;
    const under = areas.filter(onTile);
    const on = lines.filter(onTile);
    const drawn = [under, on].map((fs) => `${fs.length}:${fs.reduce((sum, f) => sum + f.size, 0)}`).join();
    if (drawn === tile.drawn) return false;
    tile.drawn = drawn;

    const { g } = tile;
    const trace = (points) => points.forEach((p, k) => {
      const x = ((p.lon - west) / (east - west)) * TILE_PX;
      const y = ((north - p.lat) / (north - south)) * TILE_PX;
      if (k === 0) g.moveTo(x, y);
      else g.lineTo(x, y);
    });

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
      for (const line of on) if (line.paved === paved) trace(line.points);
      g.strokeStyle = paved ? patterns.asphalt : patterns.dirt;
      // The square canvas covers a tile that isn't: stretch the pen, so a way is as wide whichever way it runs.
      g.setTransform(1, 0, 0, tileE / tileN, 0, 0);
      g.stroke();
      g.resetTransform();
    }
    tile.texture.needsUpdate = true;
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
  }

  let viewM = 0; // meters along the path the view is at
  let yaw = null;
  let last = performance.now();

  // The treadmill counts whole meters, a few seconds apart at walking speed, so the belt's speed carries the view
  // between counts, never more than a meter ahead of them; a stopped belt holds it still.
  function advance(walked, speedKmh, dt) {
    if (walked - viewM > 10) viewM = walked; // the page was in the background: catch up at once
    if (speedKmh <= 0) return;
    const speed = speedKmh / 3.6 + (walked + 0.5 - viewM) / 4; // drift towards the count, too gently to be seen
    viewM = Math.min(walked + 1, viewM + Math.max(0, speed) * dt);
  }

  function render(steps, walked, speedKmh) {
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
    build(x, z);

    camera.position.set(x, heightAt(here.lat, here.lon) + EYE_M, z);
    camera.rotation.y = yaw ?? 0;
    sky.position.copy(camera.position);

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
    sky.geometry.dispose();
    sky.material.dispose();
    for (const mesh of [walls, roofs]) {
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
    if (buildings.failed || buildings.partial) said.push("Couldn't load all the buildings.");
    return said.join(' ');
  };

  return { render, close, notice };
}

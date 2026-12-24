// The desert canyon trail: a hand-designed walk along the floor of a winding canyon, the same on every visit and
// needing no map data. The player loads this module only for a canyon Trail walk. Its land is in canyon-land.js, its
// cactus in canyon-plants.js and its materials in canyon-looks.js; the machinery the lake's trail shares is in
// trail-engine.js.
import * as THREE from './vendor/three/three.module.min.js';
import { keepUp, watch } from './pace.js';
import { rendererFor } from './renderer.js';
import { along, angle, COLUMNS, ground, LENGTH_M, point, plants, ROWS, turn, width } from './canyon-land.js';
import { LIGHT, looks } from './canyon-looks.js';
import { chunks, makeFit, makePut, makeShadow, QUALITY, SHADOW_M, SHADOW_PX } from './trail-engine.js';
import { grassClump, rock, trunk } from './trail-plants.js';
import { cactus } from './canyon-plants.js';

const EYE_M = 1.68;
const LOOK_M = 9; // the walker looks at the path this far ahead
const TURN_S = 0.9;
const CHUNK_M = 16; // plants are drawn by stretches of the trail this long

// The sheet's indices: every corner with the ones after it, the last row joined to the first, as the lake's land does.
function indices(rows, cols) {
  const index = [];
  for (let j = 0; j < rows; j++) {
    const ahead = ((j + 1) % rows) * cols;
    for (let i = 1; i < cols; i++) {
      const [a, b, c, d] = [ahead + i - 1, ahead + i, j * cols + i, j * cols + i - 1];
      index.push(a, d, c, a, c, b);
    }
  }
  return index;
}

// createTrail draws a canyon walk on canvas. It throws when the browser has no WebGL.
export function createTrail(canvas) {
  const renderer = rendererFor(canvas);
  renderer.toneMappingExposure = 1.12;
  const time = { value: 0 };
  let loaded = false;
  let failed = false;
  const manager = new THREE.LoadingManager(() => { loaded = true; }, undefined, () => { failed = true; });
  const look = looks(manager, Math.min(4, renderer.capabilities.getMaxAnisotropy()), time);

  const scene = new THREE.Scene();
  const camera = new THREE.PerspectiveCamera(62, 1, 0.12, 1600);
  camera.rotation.order = 'YXZ';
  const geometries = [];
  const mesh = (geometry, material) => {
    geometries.push(geometry);
    const m = new THREE.Mesh(geometry, material);
    scene.add(m);
    return m;
  };

  const sky = mesh(new THREE.SphereGeometry(1200, 48, 32), look.sky);
  sky.renderOrder = -1;
  sky.frustumCulled = false;

  // The ground: a sheet all round the canyon, one column for each of COLUMNS meters off the path and a row for each
  // of ROWS. wall tells the shader where the red rock begins, sand where the pale path runs.
  const extras = {
    wall: (x, z, off, s) => THREE.MathUtils.smoothstep(Math.abs(off) - width(angle(s)), -1.2, 1.2),
    sand: (x, z, off) => 1 - THREE.MathUtils.smoothstep(Math.abs(off) - 0.9, 0.2, 1.4),
    shade: () => 1,
    sway: () => 0,
  };
  const position = [];
  const extra = Object.fromEntries(Object.keys(extras).map((name) => [name, []]));
  for (const s of ROWS) {
    for (const off of COLUMNS) {
      const [x, z] = point(s, off);
      position.push(x, ground(x, z), z);
      for (const [name, f] of Object.entries(extras)) extra[name].push(f(x, z, off, s));
    }
  }
  const landGeometry = new THREE.BufferGeometry().setIndex(indices(ROWS.length, COLUMNS.length));
  landGeometry.setAttribute('position', new THREE.Float32BufferAttribute(position, 3));
  for (const [name, array] of Object.entries(extra)) landGeometry.setAttribute(name, new THREE.Float32BufferAttribute(array, 1));
  landGeometry.computeVertexNormals();
  const land = mesh(landGeometry, look.ground);
  land.receiveShadow = true;

  const sunlight = new THREE.DirectionalLight(0xffb37a, 4.8);
  sunlight.castShadow = true;
  sunlight.shadow.mapSize.set(SHADOW_PX, SHADOW_PX);
  Object.assign(sunlight.shadow.camera, { left: -SHADOW_M, right: SHADOW_M, bottom: -SHADOW_M, top: SHADOW_M, near: 1, far: 260 });
  sunlight.shadow.autoUpdate = false;
  sunlight.shadow.normalBias = 0.05;
  sunlight.shadow.bias = -0.0004;
  const skylight = new THREE.HemisphereLight(0x9a8a76, 0x7a4a32, 1.2); // warm dust above, red rock below
  scene.add(sunlight, sunlight.target, skylight);

  // The shapes: the boulders and shrubs wear the rock, the grass and cactus their own colour, the juniper a trunk
  // and a crown. Each stands in one shape only; the canyon has no far shapes, its plants being few and low.
  const shapes = {
    boulder: { near: [[rock(2, 11), look.rock]] },
    grass: { near: [[grassClump(9, 0.18, 0.45, 31), look.grass]] },
    shrub: { near: [[rock(1, 13), look.shrub]] },
    cactus: { near: [[cactus(2.6, 3, 17), look.cactus]] },
    juniper: { near: [[trunk(0.22, 0.08, 2.6, 7, 19), look.bark], [rock(1, 23), look.crown]] },
  };
  for (const shape of Object.values(shapes)) for (const [g] of Object.values(shape).flat()) geometries.push(g);
  // the juniper's crown sits on its trunk, not at its foot
  shapes.juniper.near[1][0].scale(1.6, 0.9, 1.6);
  shapes.juniper.near[1][0].translate(0, 2.9, 0);

  const put = makePut(shapes, ground, scene);
  const stretches = []; // [meters into the lap of the stretch, meshes]
  chunks(plants(), CHUNK_M, (kind, mid, list) => {
    stretches.push([mid, put(kind, 'near', list, { shadow: kind !== 'grass', tint: kind === 'grass' ? 0.5 : 0.3 })]);
  });

  // Leaves out the stretches 60-500 m ahead, s meters into the walk; wrapped-behind stays visible, the camera culls it. Farther grass is thinner, which the haze hides.
  function pick(s, thin) {
    for (const [mid, meshes] of stretches) {
      const ahead = mid - s - Math.round((mid - s) / LENGTH_M) * LENGTH_M;
      for (const m of meshes) {
        m.visible = ahead < 60;
        if (m.instanceMatrix && m.material === look.grass) m.count = Math.ceil(m.instanceMatrix.count * thin);
      }
    }
  }

  // The shadows' square goes with the walker, a whole texel at a time, so their edges don't crawl.
  const light = makeShadow(sunlight, LIGHT);
  const fit = makeFit(renderer, camera, canvas, null);

  let viewM = 0;
  let frame = 0;
  const slow = watch(QUALITY.length - 1);
  let yaw = null;
  let last = performance.now();

  function render(path, walked, speedKmh, speedUp) {
    const now = performance.now();
    const dt = Math.min(0.1, (now - last) / 1000);
    const [shrink, thin, , every] = QUALITY[loaded ? slow(now - last) : 0];
    last = now;
    const before = viewM;
    viewM = Math.min(keepUp(viewM, walked, speedKmh, speedUp, dt), path[path.length - 1].cumM);
    time.value = now / 1000 % 3600;

    const [x, z] = along(viewM);
    const [ax, az] = along(viewM + LOOK_M);
    const heading = Math.atan2(x - ax, z - az);
    if (viewM - before > 10 * speedUp) yaw = null; // keepUp caught up at once: look the new way at once too
    yaw = turn(yaw, heading, 1 - Math.exp(-dt / TURN_S));
    // the mean height of a pace or so, so that bumps don't shake the view
    const y = [-0.8, -0.4, 0, 0.4, 0.8].reduce((sum, d) => sum + ground(...along(viewM + d)), 0) / 5;
    camera.position.set(x, y + EYE_M, z);
    camera.rotation.set(0, yaw, 0);
    camera.updateMatrixWorld();
    sky.position.set(x, 0, z);
    light(x, y - 0.35, z, camera.rotation.y);
    pick(viewM, thin);
    fit(shrink);
    frame++;
    if (frame % every === Math.floor(every / 2) || frame === 1) sunlight.shadow.needsUpdate = true;
    renderer.render(scene, camera);
  }

  function close() {
    look.dispose();
    sunlight.dispose(); // its shadow map
    scene.children.forEach((m) => { if (m.isInstancedMesh) m.dispose(); });
    geometries.forEach((g) => g.dispose());
  }

  return { render, close, ready: () => loaded, notice: () => (failed ? "Couldn't load all of the canyon's pictures." : '') };
}

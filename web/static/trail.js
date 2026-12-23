// The Trail: a hand-designed walk round a mountain lake, the same on every visit and needing no map data. The player
// loads this module only for a Trail walk. Its land is in trail-land.js, its plants in trail-plants.js and its materials
// in trail-looks.js.
import * as THREE from './vendor/three/three.module.min.js';
import { keepUp, watch } from './pace.js';
import { rendererFor } from './renderer.js';
import {
  along, angle, at, bridge, BRIDGE_AT_M, ground, height, LENGTH_M, middleM, parts, PIECES, plant, shoreM, smalls, STREAM_FROM, streamD,
  streamPlace, STRETCH_M, tend, turn, waterY,
} from './trail-land.js';
import { LIGHT, looks } from './trail-looks.js';
import { birchCrown, daisy, firCrown, grassClump, lupin, rock, spire, trunk } from './trail-plants.js';

const EYE_M = 1.68;
const LOOK_M = 9; // the walker looks at the path this far ahead
const TURN_S = 0.9;
const MAX_PIXELS = 1920 * 1080; // a bigger screen gets this many, stretched
const SHADOW_M = 42; // half the side of the square around the walker that has shadows
const SHADOW_PX = 2048;
const MIRROR_SHARE = 0.4; // of the view's width and height, for the picture the water mirrors
const ROW_M = 1.1; // between the rows of points across the land
const CHUNK_M = 16; // trees are drawn by stretches of the trail this long, and small plants this far behind the walker
const FINE_M = 38; // nearer trees have all their boughs
const DISTANT_M = 130; // trees beside the path farther from the eye than this, across the lake, get the far shapes
const GRASS_M = 46;
const PEBBLES_M = 26;
const BED_M = 40; // how far right of the path the lake's bed is drawn: farther out the water hides it
// What a graphics chip too slow for it all gets instead, step by step: the share of the pixels' width and height, of the
// grass, how near trees have all their boughs, and every how many frames the mirror and the shadows are drawn.
const QUALITY = [[1, 1, FINE_M, 2], [0.75, 0.7, 26, 4], [0.55, 0.4, 14, 8], [0.4, 0.2, 0, 32]];
const MIRRORED = 1; // the layer of what the water mirrors

const UP = new THREE.Vector3(0, 1, 0);

// Growing steps from a to b: fine meters near 0, wider by grow for each meter more than still away from it.
function steps(a, b, fine, grow, still = 0) {
  const out = [];
  const step = (x) => fine + grow * Math.max(0, Math.abs(x) - still);
  for (let x = 0; x < b; x += step(x)) out.push(x);
  out.push(b);
  for (let x = -fine; x > a; x -= step(x)) out.unshift(x);
  out.unshift(a);
  return out;
}

// The meters into the lap of the rows across the land: closer together where the stream's bed needs it.
function rowsAt() {
  const rows = [];
  for (let s = 0; s < LENGTH_M - ROW_M / 2; s += Math.abs(s - BRIDGE_AT_M) < 16 ? 0.4 : ROW_M) rows.push(s);
  return rows;
}

// A sheet all round the lake, one column for each of offs meters right of the path. The last row joins the first.
function sheet(offs, y, extras) {
  const position = [];
  const extra = Object.fromEntries(Object.keys(extras).map((name) => [name, []]));
  const along = rowsAt();
  const rows = along.length;
  for (let j = 0; j < rows; j++) {
    const s = along[j];
    const a = angle(s);
    for (const o of offs) {
      const off = typeof o === 'function' ? o(a) : o;
      const [x, z] = at(a, off);
      position.push(x, y(x, z), z);
      for (const [name, f] of Object.entries(extras)) extra[name].push(f(x, z, off, s));
    }
  }
  const index = [];
  const w = offs.length;
  for (let j = 0; j < rows; j++) {
    const ahead = ((j + 1) % rows) * w;
    for (let i = 1; i < w; i++) {
      const [a, b, c, d] = [ahead + i - 1, ahead + i, j * w + i, j * w + i - 1];
      index.push(a, d, c, a, c, b);
    }
  }
  const g = new THREE.BufferGeometry().setIndex(index);
  g.setAttribute('position', new THREE.Float32BufferAttribute(position, 3));
  for (const [name, array] of Object.entries(extra)) g.setAttribute(name, new THREE.Float32BufferAttribute(array, 1));
  g.computeVertexNormals();
  return g;
}

// The stream's water, a ribbon down its bed with a row at each of offs meters right of the path. flow is where a corner
// is in the stream: meters across it and off the path.
function ribbon(offs) {
  const across = [-3, -2, -1, 0, 1, 2, 3];
  const position = [];
  const flow = [];
  const index = [];
  offs.forEach((off, j) => {
    across.forEach((d, i) => {
      const [x, z] = streamPlace(off, d);
      position.push(x, waterY(off) + 0.005, z);
      flow.push(d, off);
      if (!i || !j) return;
      const [a, b] = [j * across.length + i, (j - 1) * across.length + i];
      index.push(a - 1, b - 1, b, a - 1, b, a);
    });
  });
  const g = new THREE.BufferGeometry().setIndex(index);
  g.setAttribute('position', new THREE.Float32BufferAttribute(position, 3));
  g.setAttribute('flow', new THREE.Float32BufferAttribute(flow, 2));
  return g;
}

// createTrail draws a walk along the trail on canvas. It throws when the browser has no WebGL.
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
  const mesh = (geometry, material, mirrored) => {
    geometries.push(geometry);
    const m = new THREE.Mesh(geometry, material);
    if (mirrored) m.layers.enable(MIRRORED);
    scene.add(m);
    return m;
  };

  const sky = mesh(new THREE.SphereGeometry(1200, 48, 32), look.sky, true);
  sky.renderOrder = -1;
  sky.frustumCulled = false;

  const offs = steps(-190, BED_M, 0.36, 0.07, 1.5);
  const land = mesh(sheet(offs, ground, {
    off: (x, z, off) => off, birch: (x, z, off, s) => parts(s).birch, meadow: (x, z, off, s) => parts(s).meadow, shade: () => 1, sway: () => 0,
    stream: (x, z) => 1 - THREE.MathUtils.smoothstep(streamD(x, z), 2, 3.6),
  }), look.ground, true);
  land.receiveShadow = true;
  land.renderOrder = 1; // after the plants, which hide much of it
  const across = steps(0, 1, 0.035, 0.25).slice(1).map((t) => (a) => THREE.MathUtils.lerp(shoreM(a) - 2, middleM(a), t));
  const water = mesh(sheet(across, () => 0, { depth: (x, z) => -ground(x, z) }), look.water, false);
  water.renderOrder = 2;
  const mouth = shoreM(angle(BRIDGE_AT_M));
  const stream = mesh(ribbon([...offs.filter((off) => off > STREAM_FROM && off < mouth), mouth]), look.stream, true);
  stream.renderOrder = 3;
  stream.frustumCulled = false; // so that its shader is made at the start, not on the way, holding a frame up

  const sunlight = new THREE.DirectionalLight(0xffc98a, 5.2);
  sunlight.castShadow = true;
  sunlight.shadow.mapSize.set(SHADOW_PX, SHADOW_PX);
  Object.assign(sunlight.shadow.camera, { left: -SHADOW_M, right: SHADOW_M, bottom: -SHADOW_M, top: SHADOW_M, near: 1, far: 260 });
  sunlight.shadow.autoUpdate = false;
  sunlight.shadow.normalBias = 0.05;
  sunlight.shadow.bias = -0.0004;
  const skylight = new THREE.HemisphereLight(0xa9c6ee, 0x6b5f45, 1.75);
  for (const light of [sunlight, skylight]) light.layers.enable(MIRRORED);
  scene.add(sunlight, sunlight.target, skylight);

  // The shapes: parts of [geometry, material] for a plant beside the path and for one farther off.
  const firs = (tall, from, reach, seed) => {
    const parts = (detail, sides) => [[trunk(0.2 + tall * 0.007, 0.03, tall, sides, seed), look.bark], [firCrown(tall, from, reach, detail, seed), look.boughs]];
    return { near: parts(1, 9), mid: parts(0.5, 6), far: parts(0.3, 4), tiny: [[spire(tall, from, reach), look.spire]] };
  };
  const birch = (count, size, sides) => [[trunk(0.15, 0.05, 9, sides, 5), look.birchBark], [birchCrown(count, size, 6.9, 2.3, 4.4, 5), look.leaves]];
  const shapes = {
    tall: firs(19, 2.6, 3.4, 1), broad: firs(14.5, 1.1, 3.6, 2), slim: firs(16.5, 3.6, 2.5, 3),
    birch: { near: birch(420, 1.05, 8), mid: birch(150, 1.6, 6), far: birch(40, 2.8, 4) },
    sapling: { near: birch(130, 1.8, 5), mid: birch(50, 2.6, 4), far: birch(16, 4, 4) },
    pebble: { near: [[rock(1, 9), look.rock]] },
    lupin: { near: [[lupin(4), look.lupin]] },
    daisy: { near: [[daisy(), look.daisy]] },
    poppy: { near: [[daisy(), look.poppy]] },
    buttercup: { near: [[daisy(), look.buttercup]] },
  };
  for (let k = 0; k < 4; k++) shapes[`rock${k}`] = { near: [[rock(4, 20 + k), look.rock]], mid: [[rock(2, 20 + k), look.rock]] };
  for (let k = 0; k < 3; k++) shapes[`grass${k}`] = { near: [[grassClump(11, 0.2, 0.5, 30 + k), look.grass]] };
  for (const shape of Object.values(shapes)) for (const [g] of Object.values(shape).flat()) geometries.push(g);

  const matrix = new THREE.Matrix4();
  const spot = new THREE.Vector3();
  const turned = new THREE.Quaternion();
  const scale = new THREE.Vector3();
  const colour = new THREE.Color();
  // One mesh for each part of a shape, with all of list, which stand in one stretch of the trail. The meshes share
  // where and what colour their instances are, also with like, an earlier mesh of the same list.
  function put(kind, lod, list, { shadow = false, mirrored = false, tint = 0.3, like } = {}) {
    let first = like;
    return (shapes[kind][lod] ?? shapes[kind].near).map(([geometry, material]) => {
      const m = new THREE.InstancedMesh(geometry, material, first ? 0 : list.length);
      if (first) {
        Object.assign(m, { instanceMatrix: first.instanceMatrix, instanceColor: first.instanceColor, count: list.length });
      } else {
        list.forEach((p, k) => {
          spot.set(p.x, (p.y ?? ground(p.x, p.z)) - (p.sink ?? 0) * p.size, p.z);
          matrix.compose(spot, turned.setFromAxisAngle(UP, p.turn), scale.setScalar(p.size));
          m.setMatrixAt(k, matrix);
          m.setColorAt(k, colour.setRGB(1 - tint / 2 + tint * p.tint, 1 - tint / 2 + tint * p.tint * 0.8, 1 - tint / 2 + tint * (1 - p.tint) * 0.6));
        });
        first = m;
      }
      m.computeBoundingSphere();
      m.castShadow = shadow;
      m.receiveShadow = true;
      if (material.shadow) m.customDepthMaterial = material.shadow;
      if (mirrored) m.layers.enable(MIRRORED);
      scene.add(m);
      return m;
    });
  }
  // Groups list by kind and stretch of the trail, long meters each.
  function chunks(list, long, each) {
    const groups = new Map();
    for (const p of list) {
      const key = `${p.kind} ${Math.floor(p.s / long)}`;
      if (!groups.has(key)) groups.set(key, []);
      groups.get(key).push(p);
    }
    for (const [key, group] of groups) {
      const [kind, n] = key.split(' ');
      each(kind, (Number(n) + 0.5) * long, group);
    }
  }

  // The bridge: one box, stretched into each of its beams, the grain of the wood along the longest side.
  const box = new THREE.BoxGeometry();
  for (const [name, value] of [['shade', 1], ['sway', 0]]) box.setAttribute(name, new THREE.Float32BufferAttribute(Array(box.attributes.position.count).fill(value), 1));
  geometries.push(box);
  const beams = bridge();
  const wooden = new THREE.InstancedMesh(box, look.wood, beams.length);
  const tip = new THREE.Quaternion();
  beams.forEach(({ s, off, y, len, wide, high }, k) => {
    const [[x, z], [bx, bz], [ax, az]] = [at(angle(s), off), along(s - 0.5), along(s + 0.5)];
    turned.setFromAxisAngle(UP, Math.atan2(bx - ax, bz - az));
    const long = Math.max(len, wide, high);
    if (long === wide) scale.set(wide, high, len);
    else if (long === len) {
      turned.multiply(tip.setFromAxisAngle(UP, Math.PI / 2));
      scale.set(len, high, wide);
    } else {
      turned.multiply(tip.setFromAxisAngle(spot.set(0, 0, 1), Math.PI / 2));
      scale.set(high, wide, len);
    }
    wooden.setMatrixAt(k, matrix.compose(spot.set(x, y, z), turned, scale));
    const tint = 0.8 + 0.4 * ((k * 0.618) % 1); // no two planks alike
    wooden.setColorAt(k, colour.setRGB(tint, tint, tint));
  });
  wooden.castShadow = true;
  wooden.receiveShadow = true;
  wooden.frustumCulled = false;
  wooden.layers.enable(MIRRORED);
  scene.add(wooden);

  const { trees, rocks } = plant();
  const switched = []; // [meters into the lap of the stretch, meshes shown near by, meshes shown farther off, kind]
  chunks(trees.filter((t) => !t.far), CHUNK_M, (kind, mid, list) => {
    const near = put(kind, 'near', list, { shadow: true, mirrored: false });
    switched.push([mid, near, put(kind, 'mid', list, { mirrored: true, like: near[0] }), kind]);
  });
  chunks(trees.filter((t) => t.far), 90, (kind, mid, list) => {
    for (const lod of ['far', 'tiny']) {
      const some = list.filter((t) => t.far === lod);
      if (some.length) put(kind, lod, some, { mirrored: true, tint: 0.45 });
    }
  });
  chunks(rocks, CHUNK_M * 2, (kind, mid, list) => {
    for (const [lod, some] of [['near', list.filter((s) => s.size > 1)], ['mid', list.filter((s) => s.size <= 1)]]) {
      if (some.length) put(kind, lod, some, { shadow: true, mirrored: true });
    }
  });
  const live = new Map(); // the meshes of the small plants and pebbles, by piece of the lap (trail-land.js)
  const grow = (piece) => Object.entries(smalls(piece)).filter(([, list]) => list.length).flatMap(([kind, list]) => {
    const meshes = put(kind, 'near', list, { tint: kind.startsWith('grass') ? 0.5 : 0.3 });
    for (const m of meshes) m.userData.pebble = kind === 'pebble';
    return meshes;
  });
  const drop = (meshes) => meshes.forEach((m) => {
    scene.remove(m);
    m.dispose(); // its instances; the shape stays
  });

  // Leaves out what is behind the walker, s meters into the walk, or too far off to tell.
  function pick(s, thin, fine) {
    // how far ahead a stretch is, or behind when that is shorter
    const aheadM = (mid) => mid - s - Math.round((mid - s) / LENGTH_M) * LENGTH_M;
    for (const [mid, near, far, kind] of switched) {
      const close = Math.abs(aheadM(mid)) < fine;
      near.forEach((m) => { m.visible = close; });
      // across the lake is far off however near it is along the path
      const distant = far[0].boundingSphere.center.distanceTo(camera.position) - far[0].boundingSphere.radius > DISTANT_M;
      // the mirrored picture is small: it always gets the simpler trees, which only it sees when close by
      far.forEach((m, k) => {
        m.geometry = shapes[kind][distant ? 'far' : 'mid'][k][0];
        m.layers.mask = close ? 1 << MIRRORED : 1 | (1 << MIRRORED);
      });
    }
    tend(live, s, CHUNK_M, GRASS_M + STRETCH_M, STRETCH_M, grow, drop);
    for (const [piece, meshes] of live) {
      const ahead = aheadM((Math.floor(piece / PIECES) + 0.5) * STRETCH_M);
      // farther grass is thinner, which the haze and the distance hide
      const share = THREE.MathUtils.clamp(1.45 - ahead / GRASS_M, 0.3, 1);
      for (const m of meshes) {
        m.visible = ahead < (m.userData.pebble ? PEBBLES_M : GRASS_M) + STRETCH_M;
        if (!m.userData.pebble) m.count = Math.ceil(m.instanceMatrix.count * share * thin);
      }
    }
  }

  // The shadows' square goes with the walker, a whole texel at a time, so their edges don't crawl.
  const lightRight = new THREE.Vector3().crossVectors(UP, LIGHT).normalize();
  const lightUp = LIGHT.clone().cross(lightRight);
  function light(x, z, yaw) {
    const { target } = sunlight;
    const texel = (2 * SHADOW_M) / SHADOW_PX;
    target.position.set(x - Math.sin(yaw) * SHADOW_M * 0.6, 1, z - Math.cos(yaw) * SHADOW_M * 0.6); // most of it ahead
    for (const axis of [lightRight, lightUp]) {
      const d = target.position.dot(axis);
      target.position.addScaledVector(axis, Math.round(d / texel) * texel - d);
    }
    sunlight.position.copy(target.position).addScaledVector(LIGHT, 130);
  }

  const mirror = new THREE.WebGLRenderTarget(16, 16, { type: THREE.HalfFloatType });
  look.mirror.value = mirror.texture;
  const below = new THREE.PerspectiveCamera();
  below.rotation.order = 'YXZ';
  below.layers.set(MIRRORED);
  const bias = new THREE.Matrix4().set(0.5, 0, 0, 0.5, 0, 0.5, 0, 0.5, 0, 0, 0.5, 0.5, 0, 0, 0, 1);
  const aboveWater = [new THREE.Plane(UP, 0.03)];
  // Draws what the water mirrors: the view of an eye as far under the water as the walker's is over it.
  function reflect() {
    below.position.set(camera.position.x, -camera.position.y, camera.position.z);
    below.rotation.set(-camera.rotation.x, camera.rotation.y, 0);
    below.projectionMatrix.copy(camera.projectionMatrix);
    below.projectionMatrixInverse.copy(camera.projectionMatrixInverse);
    below.updateMatrixWorld();
    look.mirrorAt.value.copy(bias).multiply(below.projectionMatrix).multiply(below.matrixWorldInverse);
    renderer.clippingPlanes = aboveWater;
    renderer.setRenderTarget(mirror);
    renderer.render(scene, below);
    renderer.setRenderTarget(null);
    renderer.clippingPlanes = [];
  }

  function fit(shrink) {
    const { clientWidth: w, clientHeight: h } = canvas;
    if (!w || !h) return;
    const ratio = Math.min(window.devicePixelRatio, 1, Math.sqrt(MAX_PIXELS / (w * h))) * shrink;
    const size = renderer.getSize(new THREE.Vector2());
    // The renderer outlives a walk and keeps its size, so a new walk's camera is told apart by its aspect.
    if (size.x === w && size.y === h && renderer.getPixelRatio() === ratio && camera.aspect === w / h) return;
    renderer.setPixelRatio(ratio);
    renderer.setSize(w, h, false);
    mirror.setSize(Math.ceil(w * ratio * MIRROR_SHARE), Math.ceil(h * ratio * MIRROR_SHARE));
    camera.aspect = w / h;
    camera.updateProjectionMatrix();
  }

  let viewM = 0;
  let frame = 0;
  const slow = watch(QUALITY.length - 1);
  let yaw = null;
  let last = performance.now();

  function render(path, walked, speedKmh, speedUp) {
    const now = performance.now();
    const dt = Math.min(0.1, (now - last) / 1000);
    const [shrink, thin, fine, every] = QUALITY[loaded ? slow(now - last) : 0];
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
    const ground = [-0.8, -0.4, 0, 0.4, 0.8].reduce((sum, d) => sum + height(...along(viewM + d)), 0) / 5;
    camera.position.set(x, ground + EYE_M, z);
    camera.rotation.set(-0.035, yaw, 0);
    camera.updateMatrixWorld();
    sky.position.set(x, 0, z);
    light(x, z, yaw);
    pick(viewM, thin, fine);
    fit(shrink);
    // The mirror and the shadows take turns, every other frame or less: nobody walks fast enough to see it.
    frame++;
    if (frame % every === 1) reflect();
    if (frame % every === every / 2 || frame === 1) sunlight.shadow.needsUpdate = true;
    renderer.render(scene, camera);
  }

  function close() {
    look.dispose();
    mirror.dispose();
    sunlight.dispose(); // its shadow map
    scene.children.forEach((m) => { if (m.isInstancedMesh) m.dispose(); });
    geometries.forEach((g) => g.dispose());
  }

  return { render, close, ready: () => loaded, notice: () => (failed ? "Couldn't load all of the trail's pictures." : '') };
}

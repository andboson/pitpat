// The Trail's mountain lake: the land, plants, animals and pictures of one hand-designed trail, for the engine in
// trail.js. Its land is in trail-land.js, its plants in trail-plants.js and its materials in trail-looks.js.
import * as THREE from './vendor/three/three.module.min.js';
import {
  along, angle, at, bridge, BRIDGE_AT_M, climbed, COLUMNS, ground, height, landPoint, LENGTH_M, middleM, parts, PIECES, plant, railing, ROWS, shoreM,
  smalls, steps, STREAM_ROWS, streamD, streamPlace, STRETCH_M, tend, triangles, turn, view, waterY,
} from './trail-land.js';
import { LIGHT, looks } from './trail-looks.js';
import { birchCrown, daisy, firCrown, grassClump, lupin, rock, spire, trunk } from './trail-plants.js';

export { along, angle, ground, height, view, turn, tend, triangles, plant, smalls, looks, LIGHT, LENGTH_M, STRETCH_M, PIECES, ROWS };
export const fine = 38; // nearer trees have all their boughs
export const DISTANT_M = 130; // trees beside the path farther from the eye than this, across the lake, get the far shapes
export const GRASS_M = 46;
export const PEBBLES_M = 26;
export const hasWater = true;
export const lights = { sun: [0xffc98a, 5.2], hemi: [0xa9c6ee, 0x6b5f45, 1.75] };

export function shapes(look) {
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
  return shapes;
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

const UP = new THREE.Vector3(0, 1, 0);
const Z = new THREE.Vector3(0, 0, 1);

export function build({ scene, mesh, sheet, look, geometries, MIRRORED }) {
  const mouth = shoreM(angle(BRIDGE_AT_M));
  const land = mesh(sheet(COLUMNS, landPoint, ground, {
    off: (x, z, off) => off, birch: (x, z, off, s) => parts(s).birch, meadow: (x, z, off, s) => parts(s).meadow, shade: () => 1, sway: () => 0,
    climb: (x, z, off, s) => (off > 0 ? climbed(s) : 0),
    stream: (x, z, off) => (1 - THREE.MathUtils.smoothstep(streamD(x, z), 2, 3.6)) * (1 - THREE.MathUtils.smoothstep(off, mouth, mouth + 1.5)),
  }), look.ground, true);
  land.receiveShadow = true;
  land.renderOrder = 1; // after the plants, which hide much of it
  const across = steps(0, 1, 0.035, 0.25).slice(1).map((t) => (a) => THREE.MathUtils.lerp(shoreM(a) - 2, middleM(a), t));
  const water = mesh(sheet(across, (s, off) => at(angle(s), off), () => 0, { depth: (x, z) => -ground(x, z) }), look.water, false);
  water.renderOrder = 2;
  const stream = mesh(ribbon(STREAM_ROWS), look.stream, true);
  stream.renderOrder = 3;
  stream.frustumCulled = false; // so that its shader is made at the start, not on the way, holding a frame up

  // The bridge and the viewpoint's rail: one box, stretched into each of their beams, the grain of the wood along the longest side.
  const box = new THREE.BoxGeometry();
  for (const [name, value] of [['shade', 1], ['sway', 0]]) box.setAttribute(name, new THREE.Float32BufferAttribute(Array(box.attributes.position.count).fill(value), 1));
  geometries.push(box);
  const beams = [...bridge(), ...railing()];
  const wooden = new THREE.InstancedMesh(box, look.wood, beams.length);
  const matrix = new THREE.Matrix4();
  const turned = new THREE.Quaternion();
  const tip = new THREE.Quaternion();
  const spot = new THREE.Vector3();
  const scale = new THREE.Vector3();
  const colour = new THREE.Color();
  beams.forEach(({ x, y, z, yaw, len, wide, high }, k) => {
    turned.setFromAxisAngle(UP, yaw);
    const long = Math.max(len, wide, high);
    if (long === wide) scale.set(wide, high, len);
    else if (long === len) {
      turned.multiply(tip.setFromAxisAngle(UP, Math.PI / 2));
      scale.set(len, high, wide);
    } else {
      turned.multiply(tip.setFromAxisAngle(Z, Math.PI / 2));
      scale.set(high, wide, len);
    }
    wooden.setMatrixAt(k, matrix.compose(spot.set(x, y, z), turned, scale));
    const tint = 0.8 + 0.4 * ((k * 0.618) % 1); // no two planks alike
    wooden.setColorAt(k, colour.setRGB(tint, tint, tint));
  });
  wooden.castShadow = true;
  wooden.receiveShadow = true;
  wooden.frustumCulled = false; // as the stream's: its shader is made at the start
  wooden.layers.enable(MIRRORED);
  scene.add(wooden);
}
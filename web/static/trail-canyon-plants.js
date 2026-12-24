// The shapes that grow and lie in the canyon: ribbed saguaros with curved arms, barrel cacti, prickly pears, junipers,
// shrubs, dry grass and boulders. Self-contained, like the canyon's land, so nothing of the lake's loads for it.
// Every geometry has the attributes shade (0 in the shade of a crown to 1 on its skin) and sway (how far the wind moves
// a corner, in meters), like the lake's plants.
import * as THREE from './vendor/three/three.module.min.js';

const v = (x, y, z) => new THREE.Vector3(x, y, z);

// A small seeded random number generator (mulberry32), the same as the land's, so a walk is the same every time.
const random = (seed) => {
  let a = seed >>> 0;
  return () => {
    a = (a + 0x6d2b79f5) >>> 0;
    let t = Math.imul(a ^ (a >>> 15), 1 | a);
    t = (t + Math.imul(t ^ (t >>> 7), 61 | t)) ^ t;
    return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
  };
};

function builder() {
  const position = [];
  const normal = [];
  const uv = [];
  const shade = [];
  const sway = [];
  const index = [];
  const point = (p, n, s, t, light, move) => {
    position.push(p.x, p.y, p.z);
    normal.push(n.x, n.y, n.z);
    uv.push(s, t);
    shade.push(light);
    sway.push(move);
    return shade.length - 1;
  };
  const quad = (a, b, c, d) => index.push(a, b, c, a, c, d);
  const geometry = () => {
    const g = new THREE.BufferGeometry();
    const set = (name, array, size) => g.setAttribute(name, new THREE.Float32BufferAttribute(array, size));
    set('position', position, 3);
    set('normal', normal, 3);
    set('uv', uv, 2);
    set('shade', shade, 1);
    set('sway', sway, 1);
    return g.setIndex(index);
  };
  return { point, quad, index, geometry };
}

// A plain picture's geometry, given the shade and sway the materials ask for.
function plain(g, light = 1, move = 0) {
  const count = g.attributes.position.count;
  g.setAttribute('shade', new THREE.Float32BufferAttribute(Array(count).fill(light), 1));
  g.setAttribute('sway', new THREE.Float32BufferAttribute(Array(count).fill(move), 1));
  return g;
}

// A limb swept along a line of points: rings of radius, ribbed by cos(ribs of the way round), capped at both ends.
function sweep(points, radius, ribs) {
  const b = builder();
  const sides = Math.max(8, ribs * 2);
  const up = v(0, 1, 0);
  const rings = points.map((p, i) => {
    const before = points[Math.max(0, i - 1)];
    const after = points[Math.min(points.length - 1, i + 1)];
    const tangent = after.clone().sub(before).normalize();
    const side = new THREE.Vector3().crossVectors(up, tangent).normalize();
    const other = new THREE.Vector3().crossVectors(tangent, side).normalize();
    const r = radius(p.y) * (1 + 0.09 * Math.exp(-p.y * 1.5)); // the foot spreads into the roots
    const ring = [];
    for (let k = 0; k <= sides; k++) {
      const a = (k / sides) * 2 * Math.PI;
      const rib = 1 + 0.1 * Math.cos(ribs * a);
      const n = side.clone().multiplyScalar(Math.cos(a)).addScaledVector(other, Math.sin(a)).normalize();
      ring.push(b.point(p.clone().addScaledVector(side, Math.cos(a) * r * rib).addScaledVector(other, Math.sin(a) * r * rib), n, k / sides, p.y * 0.5, 0.75 + 0.25 * Math.cos(ribs * a), 0));
    }
    return ring;
  });
  for (let i = 1; i < rings.length; i++) {
    for (let k = 0; k < sides; k++) b.quad(rings[i - 1][k], rings[i][k], rings[i][k + 1], rings[i - 1][k + 1]);
  }
  for (const [end, flip] of [[0, true], [rings.length - 1, false]]) {
    const center = b.point(points[end], flip ? v(0, -1, 0) : v(0, 1, 0), 0.5, points[end].y, 0.9, 0);
    for (let k = 0; k < sides; k++) {
      if (flip) b.index.push(center, rings[end][k + 1], rings[end][k]);
      else b.index.push(center, rings[end][k], rings[end][k + 1]);
    }
  }
  return b.geometry();
}

// A saguaro: a ribbed column with curved arms growing out and up, arms and column of the same green.
export function saguaro(seed, arms) {
  const next = random(seed);
  const tall = 3.2 + 2.4 * next();
  const column = [];
  for (let i = 0; i <= 8; i++) column.push(v(0, (tall * i) / 8, 0));
  const parts = [sweep(column, (y) => 0.22 + 0.05 * Math.sin(y * 1.4), 13)];
  for (let a = 0; a < arms; a++) {
    const out = next() * 6.283;
    const high = tall * (0.42 + 0.3 * next());
    const reach = 0.55 + 0.35 * next();
    const arm = [];
    for (let i = 0; i <= 6; i++) {
      const t = i / 6;
      const bend = Math.sin(t * 1.57); // out first, then up: the arm curves like an elbow
      arm.push(v(Math.cos(out) * reach * bend, high + (tall - high) * t * t, Math.sin(out) * reach * bend));
    }
    parts.push(sweep(arm, () => 0.15, 11));
  }
  return parts;
}

// A barrel cactus: a squat ribbed sphere, flat on top.
export function barrel(seed) {
  const g = new THREE.SphereGeometry(0.3, 18, 12);
  const next = random(seed);
  const ribs = 13;
  const at = g.attributes.position;
  const p = v(0, 0, 0);
  for (let k = 0; k < at.count; k++) {
    p.fromBufferAttribute(at, k);
    const a = Math.atan2(p.z, p.x);
    const rib = 1 + 0.12 * Math.cos(ribs * a);
    p.x *= rib;
    p.z *= rib;
    p.y = p.y * 0.85 - 0.02;
    at.setXYZ(k, p.x, p.y, p.z);
  }
  g.computeVertexNormals();
  return [plain(g, 1, 0)];
}

// A prickly pear: flat round pads standing up from one another, no ribs to speak of.
export function pear(seed) {
  const next = random(seed);
  const pads = 3 + Math.floor(next() * 3);
  const parts = [];
  for (let k = 0; k < pads; k++) {
    const g = new THREE.SphereGeometry(0.16, 12, 9);
    const tall = 0.16 + 0.14 * next();
    const turn = next() * 6.283;
    const lean = 0.35 * next();
    g.scale(1, 1.3, 0.28);
    g.rotateX(lean * Math.sin(turn));
    g.rotateZ(lean * Math.cos(turn));
    g.translate(Math.cos(turn) * 0.09 * k, tall * (0.7 + 0.3 * k), Math.sin(turn) * 0.09 * k);
    parts.push(plain(g, 1, 0));
  }
  return parts;
}

// A crown of leaf cards: count quads a size meters across, scattered through an ellipsoid of radius and tall at
// height y, each the whole of the leaf picture, lit as if it were the crown's skin. Like the Trail's trees.
function crown(count, size, radius, tall, y, seed) {
  const b = builder();
  const next = random(seed);
  for (let k = 0; k < count; k++) {
    const high = 1 - (2 * (k + 0.5)) / count;
    const a = k * 2.39996;
    const flat = Math.sqrt(1 - high * high);
    const depth = 0.45 + 0.55 * next();
    const out = v(Math.cos(a) * flat, high, Math.sin(a) * flat);
    const mid = v(out.x * radius * depth, y + out.y * tall * depth, out.z * radius * depth);
    const face = v(out.x + next() - 0.5, out.y + next() - 0.5, out.z + next() - 0.5).normalize();
    const right = v(0, 1, 0).cross(face).normalize();
    const up = face.clone().cross(right);
    const n = v(out.x, out.y + 0.5, out.z).normalize();
    const half = (size / 2) * (0.75 + 0.5 * next());
    b.quad(...[[-1, -1], [1, -1], [1, 1], [-1, 1]].map(([e, u]) => b.point(
      mid.clone().addScaledVector(right, e * half).addScaledVector(up, u * half), n,
      (e + 1) / 2, (u + 1) / 2, Math.min(1, 0.2 + 0.8 * depth), 0.05)));
  }
  return b.geometry();
}

// A juniper: a short crooked trunk under a low tangled crown of grey-green leaf cards.
export function juniper(seed, detail) {
  const next = random(seed);
  const tall = 1.4 + 0.9 * next();
  const trunk = [];
  for (let i = 0; i <= 3; i++) trunk.push(v(0.06 * Math.sin(i * 2.1), (tall * 0.55 * i) / 3, 0.06 * Math.cos(i * 1.7)));
  const count = detail > 0.5 ? 70 : 26;
  return [sweep(trunk, () => 0.09, 6), crown(count, 0.55, 0.95, 0.55, tall * 0.75, seed)];
}

// A low shrub: a tangle of leaf cards, half a meter across.
export function shrub(seed) {
  return [crown(14, 0.32, 0.5, 0.3, 0.18, seed)];
}

// A boulder fallen from the walls: broken along flat faces, worn at the edges.
export function boulder(detail, seed) {
  const g = new THREE.IcosahedronGeometry(1, detail);
  const next = random(seed);
  const cuts = Array.from({ length: 9 }, () => [v(next() - 0.5, (next() - 0.5) * 0.9, next() - 0.5).normalize(), 0.55 + 0.3 * next()]);
  // one squash for the whole stone, or the vertices tear the faces apart
  const squash = v(0.9 + 0.3 * next(), 0.55 + 0.2 * next(), 0.9 + 0.3 * next());
  const at = g.attributes.position;
  const p = v(0, 0, 0);
  for (let k = 0; k < at.count; k++) {
    p.fromBufferAttribute(at, k).normalize();
    let r = 1;
    for (const [n, d] of cuts) {
      const c = p.dot(n);
      if (c > 0.05) r = Math.min(r, d / c);
    }
    p.multiplyScalar(r).multiply(squash);
    at.setXYZ(k, p.x, p.y, p.z);
  }
  g.computeVertexNormals();
  return [plain(g, 1, 0)];
}

// A clump of dry grass: blades leaning whatever way the wind left them, straw-colored.
export function dryClump(count, spread, tall, seed) {
  const b = builder();
  const next = random(seed);
  for (let k = 0; k < count; k++) {
    const a = next() * 6.283;
    const r = Math.sqrt(next()) * spread;
    const foot = v(Math.cos(a) * r, -0.04, Math.sin(a) * r);
    const turn = next() * 6.283;
    const side = v(Math.cos(turn), 0, Math.sin(turn));
    const lean = v(-side.z, 0, side.x).multiplyScalar((0.2 + 0.6 * next()) * tall);
    const h = tall * (0.55 + 0.6 * next());
    const w = 0.006 + 0.006 * next();
    const n = v(lean.x * 0.6, 1, lean.z * 0.6).normalize();
    const hue = next();
    const row = [0, 0.5].map((u) => [-1, 1].map((e) => b.point(
      foot.clone().addScaledVector(side, e * w * (1 - 0.3 * u)).addScaledVector(lean, u * u).add(v(0, h * u, 0)), n, hue, u, u, 0.09 * u * u)));
    const tip = b.point(foot.clone().add(lean).add(v(0, h * 0.95, 0)), n, hue, 1, 1, 0.09);
    b.quad(row[0][0], row[0][1], row[1][1], row[1][0]);
    b.index.push(row[1][0], row[1][1], tip);
  }
  return b.geometry();
}
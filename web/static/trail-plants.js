// The shapes that grow and lie along the Trail: firs, birches, grass, flowers and rocks. Every geometry has the
// attributes shade (0 in the depth of a crown to 1 on its skin) and sway (how far the wind moves a corner, in meters).
import * as THREE from './vendor/three/three.module.min.js';
import { noise, random } from './trail-land.js';

const v = (x, y, z) => new THREE.Vector3(x, y, z);
const UP = v(0, 1, 0);

export function builder() {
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

// A trunk from the ground to height, crooked by lean meters, bark repeating every meter.
export function trunk(bottom, top, height, sides, seed) {
  const b = builder();
  const next = random(seed);
  const lean = [next() * 6.28, next() * 0.02 * height];
  const rings = Math.max(3, Math.round(height / 2.5));
  for (let i = 0; i <= rings; i++) {
    const t = i / rings;
    const flare = 1 + 0.8 * Math.exp(-t * height * 2.2); // the foot spreads into the roots
    const r = (bottom + (top - bottom) * t) * flare;
    const bend = lean[1] * Math.sin(t * 3);
    for (let k = 0; k <= sides; k++) {
      const a = (k / sides) * 2 * Math.PI;
      const n = v(Math.cos(a), 0, Math.sin(a));
      const p = n.clone().multiplyScalar(r).add(v(bend * Math.cos(lean[0]), t * height - 0.3, bend * Math.sin(lean[0])));
      b.point(p, n, (k / sides) * Math.max(1, Math.round(bottom * 5)), t * height * 0.7, 0.55 + 0.45 * (1 - t), 0);
      if (i && k) b.quad((i - 1) * (sides + 1) + k - 1, i * (sides + 1) + k - 1, i * (sides + 1) + k, (i - 1) * (sides + 1) + k);
    }
  }
  return b.geometry();
}

// The boughs of a fir: drooping, longest near the foot of the crown, each one of the four in the boughs picture.
// detail is 1 for a tree beside the path, less for one farther off.
export function firCrown(height, from, reach, detail, seed) {
  const b = builder();
  const next = random(seed);
  const tiers = Math.round((height - from) * 1.9 * detail);
  const parts = detail > 0.7 ? 4 : detail > 0.4 ? 2 : 1;
  for (let i = 0; i <= tiers; i++) {
    const t = i / tiers;
    const y = from + (height - from - 0.4) * t ** 0.92;
    const around = detail > 0.7 ? 6 : detail > 0.4 ? 5 : 4;
    for (let k = 0; k < around; k++) {
      const a = ((k + 0.7 * next()) / around) * 2 * Math.PI + i * 2.39996;
      const long = (reach * (1 - t) ** 0.75 + 0.45) * (0.72 + 0.45 * next()) * (t < 0.08 ? 0.75 : 1);
      const wide = long * (detail > 0.7 ? 0.5 : 0.72) + 0.15;
      const out = v(Math.cos(a), 0, Math.sin(a));
      const side = v(-out.z, 0, out.x);
      const roll = (next() - 0.5) * 0.7;
      const rise = -0.12 + 0.85 * t ** 1.5 + (next() - 0.5) * 0.2; // the top ones reach for the light
      const droop = 0.3 * (1 - 0.7 * t);
      const col = Math.floor(next() * 4) / 4;
      const rows = [];
      for (let j = 0; j <= parts; j++) {
        const u = j / parts;
        const mid = out.clone().multiplyScalar(long * u).add(v(0, y + long * (rise * u - droop * u * u + 0.12 * u ** 4), 0));
        const n = v(out.x * (0.35 + 0.5 * u), 0.75, out.z * (0.35 + 0.5 * u)).normalize();
        const light = Math.min(1, 0.18 + 0.75 * u + 0.25 * t);
        const move = 0.05 * u * u * long * 0.5;
        const half = side.clone().multiplyScalar(wide / 2);
        const tilt = v(0, (wide / 2) * roll, 0);
        const sag = -0.1 * wide; // the sides hang a little below the stem
        const at = (e) => mid.clone().addScaledVector(half, e).addScaledVector(tilt, e).add(v(0, Math.abs(e) * sag, 0));
        rows.push([-1, 0, 1].map((e) => b.point(at(e), n, col + 0.002 + 0.246 * ((e + 1) / 2), 0.005 + 0.98 * u, light, move)));
        if (j) {
          const [p, q] = [rows[j - 1], rows[j]];
          b.quad(p[0], p[1], q[1], q[0]);
          b.quad(p[1], p[2], q[2], q[1]);
        }
      }
    }
  }
  // the leader, two boughs standing up
  for (const side of [v(1, 0, 0), v(0, 0, 1)]) {
    const c = [[-1, 0], [1, 0], [1, 1], [-1, 1]].map(([e, u]) => b.point(
      side.clone().multiplyScalar(e * 0.42).add(v(0, height - 1.1 + u * 1.7, 0)), UP, 0.25 * ((e + 1) / 2), 0.35 + 0.62 * u, 1, 0.05 * u));
    b.quad(...c);
  }
  return b.geometry();
}

// A whole fir for the far woods, where cut-out boughs would be too thin to see: solid cones in a stack.
export function spire(height, from, reach) {
  const b = builder();
  const sides = 6;
  for (let i = 0; i < 4; i++) {
    const foot = from + (height - from) * i * 0.23;
    const r = reach * 0.8 * (1 - i * 0.23);
    const top = v(0, i === 3 ? height : foot + (height - from) * 0.42, 0);
    for (let k = 0; k < sides; k++) {
      const [p, q, mid] = [0, 1, 0.5].map((d) => v(Math.cos(((k + d) / sides) * 6.2832 + i), 0, Math.sin(((k + d) / sides) * 6.2832 + i)));
      const n = mid.clone().setY(0.5).normalize();
      const at = [q, p].map((e, j) => b.point(e.clone().multiplyScalar(r * (j ? 1 : 0.75)).setY(foot), n, 0, 0, 0.35, 0));
      b.index.push(...at, b.point(top, n, 0, 1, 1, 0));
    }
  }
  return b.geometry();
}

// The crown of a birch: count sprays of leaves size meters across, in clumps through an egg shape.
export function birchCrown(count, size, y, radius, tall, seed) {
  const b = builder();
  const next = random(seed);
  for (let k = 0; k < count; k++) {
    const high = 1 - (2 * (k + 0.5)) / count;
    const a = k * 2.39996;
    const flat = Math.sqrt(1 - high * high);
    const lump = Math.min(1.05, 0.4 + 1.05 * noise(Math.cos(a) * flat * 2.6 + 7 + high * 2.9, Math.sin(a) * flat * 2.6 + 7 - high * 2.1));
    const depth = lump * (0.45 + 0.55 * Math.sqrt(next()));
    const out = v(Math.cos(a) * flat, high, Math.sin(a) * flat);
    const mid = v(out.x * radius * depth * (1.15 - 0.35 * high), y + out.y * tall * depth, out.z * radius * depth * (1.15 - 0.35 * high));
    const face = v(out.x + next() - 0.5, out.y + next() - 0.5, out.z + next() - 0.5).normalize();
    const right = UP.clone().cross(face).normalize();
    const up = face.clone().cross(right);
    const n = v(out.x, out.y + 0.5, out.z).normalize();
    const half = (size / 2) * (0.75 + 0.5 * next());
    b.quad(...[[-1, -1], [1, -1], [1, 1], [-1, 1]].map(([e, u]) => b.point(
      mid.clone().addScaledVector(right, e * half).addScaledVector(up, u * half), n, (e + 1) / 2, (u + 1) / 2,
      Math.min(1, 0.15 + 0.85 * depth), 0.06)));
  }
  return b.geometry();
}

// A clump of count grass blades within spread meters; shade runs from its foot to the tips.
export function grassClump(count, spread, tall, seed) {
  const b = builder();
  const next = random(seed);
  for (let k = 0; k < count; k++) {
    const a = next() * 6.283;
    const r = Math.sqrt(next()) * spread;
    const foot = v(Math.cos(a) * r, -0.04, Math.sin(a) * r);
    const turn = next() * 6.283;
    const side = v(Math.cos(turn), 0, Math.sin(turn));
    const lean = v(-side.z, 0, side.x).multiplyScalar((0.15 + 0.5 * next()) * tall);
    const h = tall * (0.55 + 0.6 * next());
    const w = 0.006 + 0.006 * next();
    const n = v(lean.x * 0.6, 1, lean.z * 0.6).normalize();
    const hue = next(); // the u coordinate tells the blades of a clump apart
    const row = [0, 0.5].map((u) => [-1, 1].map((e) => b.point(
      foot.clone().addScaledVector(side, e * w * (1 - 0.3 * u)).addScaledVector(lean, u * u).add(v(0, h * u, 0)), n, hue, u, u, 0.09 * u * u)));
    const tip = b.point(foot.clone().add(lean).add(v(0, h * 0.95, 0)), n, hue, 1, 1, 0.09);
    b.quad(row[0][0], row[0][1], row[1][1], row[1][0]);
    b.index.push(row[1][0], row[1][1], tip);
  }
  return b.geometry();
}

// A flower: a stem with petals. The v coordinate is 0 on the stem and 1 on petals, 0.5 on a daisy's heart.
export function lupin(seed) {
  const b = builder();
  const next = random(seed);
  const tall = 0.62;
  for (const side of [v(1, 0, 0), v(0, 0, 1)]) {
    b.quad(...[[-1, 0], [1, 0], [1, 1], [-1, 1]].map(([e, u]) => b.point(side.clone().multiplyScalar(e * 0.005).add(v(0, u * tall, 0)), UP, 0, 0, u, 0.05 * u)));
  }
  for (let k = 0; k < 34; k++) {
    const t = k / 33;
    const a = k * 2.39996;
    const out = v(Math.cos(a), 0.35, Math.sin(a));
    const side = v(-Math.sin(a), 0, Math.cos(a));
    const r = 0.034 * (1 - 0.75 * t) + 0.006;
    const at = v(0, 0.26 + (tall - 0.24) * t, 0);
    const n = v(out.x, 0.7, out.z).normalize();
    const hue = 0.3 + 0.7 * next();
    b.quad(...[[0, 0.2], [0.55, 1], [0, 1.5], [-0.55, 1]].map(([e, u]) => b.point(
      at.clone().addScaledVector(out, r * u).addScaledVector(side, r * e), n, hue, 1, 0.75 + 0.25 * u, 0.05)));
  }
  for (let k = 0; k < 7; k++) { // leaves at the foot
    const a = k * 0.9;
    const out = v(Math.cos(a), 0.6, Math.sin(a));
    const side = v(-Math.sin(a), 0, Math.cos(a));
    b.quad(...[[0, 0], [0.18, 0.6], [0, 1], [-0.18, 0.6]].map(([e, u]) => b.point(
      v(0, 0.06, 0).addScaledVector(out, 0.16 * u).addScaledVector(side, 0.16 * e), UP, 0, 0, 0.7, 0.02 * u)));
  }
  return b.geometry();
}

export function daisy() {
  const b = builder();
  const tall = 0.3;
  b.quad(...[[-1, 0], [1, 0], [1, 1], [-1, 1]].map(([e, u]) => b.point(v(e * 0.004, u * tall, 0), UP, 0, 0, u, 0.04 * u)));
  const n = v(0.25, 1, 0).normalize();
  const flat = (a, r, up) => v(Math.cos(a) * r, tall + up - Math.cos(a) * r * 0.3, Math.sin(a) * r);
  for (let k = 0; k < 9; k++) {
    const a = (k / 9) * 6.283;
    b.quad(...[flat(a, 0.006, 0), flat(a - 0.24, 0.028, 0.004), flat(a, 0.036, 0), flat(a + 0.24, 0.028, 0.004)].map((p) => b.point(p, n, 1, 1, 1, 0.04)));
  }
  for (let k = 0; k < 3; k++) {
    b.quad(...[0, 0.7, 1.4, 2.1].map((d) => b.point(flat(k * 2.09 + d, 0.011, 0.006), n, 1, 0.5, 1, 0.04)));
  }
  return b.geometry();
}

// A rock about a meter across, broken along flat faces and worn at the edges.
export function rock(detail, seed) {
  const g = new THREE.IcosahedronGeometry(1, detail);
  const next = random(seed);
  const cuts = Array.from({ length: 11 }, () => [v(next() - 0.5, (next() - 0.5) * 0.9, next() - 0.5).normalize(), 0.5 + 0.32 * next()]);
  const squash = v(0.62, 0.4 + 0.16 * next(), 0.5);
  const at = g.attributes.position;
  const p = v(0, 0, 0);
  for (let k = 0; k < at.count; k++) {
    p.fromBufferAttribute(at, k).normalize();
    let r = 1;
    for (const [n, d] of cuts) {
      const c = p.dot(n);
      if (c > 0.05) r = Math.min(r, d / c);
    }
    const s = seed * 3.7;
    r += 0.13 * (noise(p.x * 2.3 + s + p.y, p.z * 2.3 + s - p.y) - 0.5) + 0.05 * (noise(p.x * 7 + s + p.y * 3, p.z * 7 - p.y * 5 + s) - 0.5);
    p.multiplyScalar(r).multiply(squash);
    at.setXYZ(k, p.x, p.y, p.z);
  }
  // The faces of an icosahedron share no corners, so its normals are worked out from the shape around each point.
  const sums = new Map();
  const key = (k) => `${at.getX(k).toFixed(4)},${at.getY(k).toFixed(4)},${at.getZ(k).toFixed(4)}`;
  const [a, c, d] = [v(), v(), v()];
  for (let k = 0; k < at.count; k += 3) {
    a.fromBufferAttribute(at, k);
    c.fromBufferAttribute(at, k + 1).sub(a);
    d.fromBufferAttribute(at, k + 2).sub(a);
    const n = c.clone().cross(d);
    for (let j = 0; j < 3; j++) {
      if (!sums.has(key(k + j))) sums.set(key(k + j), v(0, 0, 0));
      sums.get(key(k + j)).add(n);
    }
  }
  const normal = g.attributes.normal;
  for (let k = 0; k < at.count; k++) {
    const n = sums.get(key(k)).clone().normalize();
    normal.setXYZ(k, n.x, n.y, n.z);
  }
  g.setAttribute('shade', new THREE.Float32BufferAttribute(new Float32Array(at.count).map((_, k) => Math.min(1, 0.55 + at.getY(k) * 1.6)), 1));
  g.setAttribute('sway', new THREE.Float32BufferAttribute(new Float32Array(at.count), 1));
  return g;
}

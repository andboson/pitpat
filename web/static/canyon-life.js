// The canyon's cacti, lizards and birds. Each part is one geometry with its colours at its corners.
import * as THREE from './vendor/three/three.module.min.js';

const v = (x, y, z) => new THREE.Vector3(x, y, z);
const tone = (hex) => new THREE.Color(hex);

const FRAMES = 200;
// A tube along points, r(t) thick from its start (t = 0) to its end, in colour(t, angle round it, ring). crowd says
// where the rings are, as shares of the way.
function sweep(points, rings, sides, r, colour, crowd = (u) => u) {
  const curve = new THREE.CatmullRomCurve3(points);
  const { normals, binormals } = curve.computeFrenetFrames(FRAMES);
  const position = [];
  const colours = [];
  const index = [];
  for (let i = 0; i <= rings; i++) {
    const t = crowd(i / rings);
    const f = Math.round(t * FRAMES);
    const at = curve.getPointAt(t);
    for (let k = 0; k < sides; k++) {
      const a = (k / sides) * 2 * Math.PI;
      const p = at.clone().addScaledVector(normals[f], Math.cos(a) * r(t, a)).addScaledVector(binormals[f], Math.sin(a) * r(t, a));
      position.push(p.x, p.y, p.z);
      colours.push(...colour(t, a, i, k).toArray());
    }
  }
  for (let i = 0; i < rings; i++) {
    for (let k = 0; k < sides; k++) {
      const [p, q] = [i * sides + k, i * sides + ((k + 1) % sides)];
      index.push(p, q, q + sides, p, q + sides, p + sides);
    }
  }
  const g = new THREE.BufferGeometry().setIndex(index);
  g.setAttribute('position', new THREE.Float32BufferAttribute(position, 3));
  g.setAttribute('color', new THREE.Float32BufferAttribute(colours, 3));
  g.computeVertexNormals();
  return g;
}

function merge(parts) {
  const all = { position: [], normal: [], color: [] };
  const index = [];
  for (const g of parts) {
    const from = all.position.length / 3;
    for (const [name, array] of Object.entries(all)) for (const n of g.getAttribute(name).array) array.push(n);
    for (const n of g.index.array) index.push(from + n);
    g.dispose();
  }
  const g = new THREE.BufferGeometry().setIndex(index);
  for (const [name, array] of Object.entries(all)) g.setAttribute(name, new THREE.Float32BufferAttribute(array, 3));
  return g;
}

// How thick a stem is, t of its way up: r, a little waisted at its foot and domed over its last share, tip.
const domed = (r, tip) => (t) => r * (0.86 + 0.14 * Math.min(1, 4 * t)) * Math.sqrt(Math.max(0, 1 - (Math.max(0, t - 1 + tip) / tip) ** 2));
// Pleats a stem into ribs. Rings crowd to the tip, so that the dome is round.
function ribbed(points, r, tip, ribs, fine, foot = 0) {
  const crest = tone(0x7f9160);
  const groove = tone(0x3c5030);
  const spine = tone(0xc9bd8e);
  const cork = tone(0x8a7254);
  const thick = domed(r, tip);
  const deep = (a) => Math.abs(Math.cos((a * ribs) / 2)) ** 0.6;
  return sweep(points, fine ? 22 : 9, fine ? ribs * 4 : 9, (t, a) => thick(t) * (fine ? 0.84 + 0.2 * deep(a) : 0.96), (t, a, i, k) => {
    const c = groove.clone().lerp(crest, fine ? deep(a) : 0.65);
    if (fine && k % 4 === 0 && i % 2) c.lerp(spine, 0.7); // the spines' cushions sit along the crests
    return c.lerp(cork, foot * Math.max(0, 1 - t * 7));
  }, (u) => Math.sin((u * Math.PI) / 2)); // close at the tip, so that its dome is round
}

// A saguaro: a trunk and arms that leave it level and turn up, each [height they leave at, bearing, reach, rise].
function saguaro(tall, arms, fine) {
  const trunk = ribbed([v(0, -0.1, 0), v(0.02, tall * 0.35, 0), v(-0.02, tall * 0.7, 0.01), v(0, tall, 0)], 0.19, 0.09, 14, fine, 0.9);
  return merge([trunk, ...arms.map(([y, bearing, reach, rise]) => {
    const [x, z] = [Math.cos(bearing), Math.sin(bearing)];
    const out = (d, up) => v(x * d, y + up, z * d);
    return ribbed([out(0.08, 0), out(reach * 0.75, 0.04), out(reach, 0.26), out(reach * 1.04, rise * 0.6), out(reach, rise)], 0.115, 0.15, 10, fine);
  })]);
}

function barrel(fine) {
  const body = ribbed([v(0, -0.06, 0), v(0, 0.2, 0), v(0.02, 0.48, 0)], 0.27, 0.45, 18, fine);
  const flower = tone(0xd9a02c);
  const buds = [0, 1, 2, 3, 4].map((k) => {
    const [x, z] = [0.02 + 0.08 * Math.cos(k * 1.26), 0.08 * Math.sin(k * 1.26)];
    return sweep([v(x, 0.42, z), v(x * 1.2, 0.51, z * 1.2)], 3, 6, domed(0.032, 0.6), () => flower);
  });
  return merge([body, ...buds]);
}

// A prickly pear: flat oval pads growing out of one another. Each is [the pad it grows from, where on that one's rim (an
// angle from its top), size, turn, lean]; the first grows from the ground.
const PADS = [[-1, 0, 1, 0.2, 0], [0, 0.6, 0.85, -0.3, -0.5], [0, -0.7, 0.8, 0.9, 0.55],
  [1, 0.4, 0.6, 0.6, -0.4], [2, -0.3, 0.55, -0.5, 0.25], [0, 1.6, 0.6, 1.7, -0.9]];
function pear(fine) {
  const skin = tone(0x687f52);
  const young = tone(0x7f9258);
  const spine = tone(0xd6cb9c);
  const grown = []; // the matrix that stands each pad in its place
  return merge(PADS.map(([from, rim, size, turn, lean], n) => {
    const base = from < 0 ? v(0, -0.03, 0)
      : v(0.15 * Math.sin(rim), 0.2 * (1 + Math.cos(rim)), 0).multiplyScalar(PADS[from][2]).applyMatrix4(grown[from]);
    grown[n] = new THREE.Matrix4().makeRotationFromEuler(new THREE.Euler(0, turn, lean, 'YXZ')).setPosition(base);
    // its foot is at the origin, a little inside what it grows from
    const g = new THREE.SphereGeometry(1, fine ? 18 : 8, fine ? 14 : 6).scale(0.17 * size, 0.23 * size, 0.042 * size).translate(0, 0.2 * size, 0);
    const at = g.attributes.position;
    const colours = [];
    for (let k = 0; k < at.count; k++) {
      const c = (n > 2 ? young : skin).clone().multiplyScalar(0.85 + 0.6 * at.getY(k));
      if (fine && k % 11 === 0) c.lerp(spine, 0.45);
      colours.push(c.r, c.g, c.b);
    }
    g.setAttribute('color', new THREE.Float32BufferAttribute(colours, 3));
    return g.applyMatrix4(grown[n]);
  }));
}

// The cacti by kind, each with all its parts near by and fewer farther off.
export function cacti() {
  const kinds = {
    saguaro0: (fine) => saguaro(3.4, [[1.5, 0.2, 0.55, 1.25], [2.05, 3.5, 0.48, 0.85]], fine),
    saguaro1: (fine) => saguaro(2.8, [[1.2, 2.1, 0.5, 0.9], [1.55, 5.3, 0.45, 1.05], [1.9, 0.6, 0.4, 0.55]], fine),
    saguaro2: (fine) => saguaro(2.1, [], fine),
    barrel,
    pear,
  };
  return Object.fromEntries(Object.entries(kinds).map(([name, make]) => [name, { near: make(true), mid: make(false) }]));
}

// A lizard basking, about 40 cm from snout to the tip of its curled tail, facing +z, its back faintly banded.
export function lizard(back, band) {
  const dark = tone(back);
  const pale = tone(band);
  const hide = (t) => dark.clone().lerp(pale, Math.max(0, Math.sin(t * 46)) ** 2);
  // the thickness at shares of the way from the snout: head, neck, belly, hips, tail
  const shape = [[0, 0.008], [0.07, 0.03], [0.15, 0.019], [0.28, 0.042], [0.4, 0.03], [0.5, 0.018], [1, 0.002]];
  const thick = (t) => {
    const k = Math.max(1, shape.findIndex(([m]) => m >= t));
    const [[m0, r0], [m1, r1]] = [shape[k - 1], shape[k]];
    return r0 + ((r1 - r0) * (t - m0)) / (m1 - m0);
  };
  const body = sweep([v(0, 0.058, 0.19), v(0, 0.048, 0.12), v(0.008, 0.042, 0.04), v(-0.004, 0.038, -0.03),
    v(0.012, 0.022, -0.1), v(0.06, 0.012, -0.16), v(0.11, 0.008, -0.17), v(0.13, 0.007, -0.12)], 40, 8, thick, hide);
  const legs = [];
  for (const side of [-1, 1]) {
    for (const [z, bend] of [[0.085, 1], [-0.025, -1]]) {
      legs.push(sweep([v(side * 0.018, 0.035, z), v(side * 0.075, 0.042, z - bend * 0.012), v(side * 0.085, 0.006, z + bend * 0.035),
        v(side * 0.11, 0.002, z + bend * 0.055)], 9, 5, (t) => 0.013 - 0.01 * t, () => dark));
    }
  }
  return merge([body, ...legs]);
}

// A vulture seen from below, facing +z: its body with the tail's fan, and one wing, reaching toward +x with its
// feathers spread at the tip. The wingspan is about 2.4 m.
export function bird() {
  const flat = (points) => {
    const shape = new THREE.Shape(points.map(([x, z]) => new THREE.Vector2(x, z)));
    return new THREE.ShapeGeometry(shape).rotateX(Math.PI / 2);
  };
  const shape = [[0, 0.008], [0.12, 0.06], [0.22, 0.05], [0.45, 0.12], [1, 0.03]];
  const thick = (t) => {
    const k = Math.max(1, shape.findIndex(([m]) => m >= t));
    const [[m0, r0], [m1, r1]] = [shape[k - 1], shape[k]];
    return r0 + ((r1 - r0) * (t - m0)) / (m1 - m0);
  };
  const dark = tone(0x241a14);
  const body = sweep([v(0, 0.02, 0.42), v(0, 0, 0.2), v(0, 0, -0.3)], 12, 8, thick, () => dark);
  const tail = flat([[-0.05, -0.25], [0.05, -0.25], [0.17, -0.55], [0, -0.6], [-0.17, -0.55]]);
  const wing = flat([[0, 0.16], [0.45, 0.22], [0.95, 0.13], [1.2, 0.1], [0.98, 0.04], [1.18, -0.03], [0.95, -0.05],
    [1.1, -0.14], [0.85, -0.14], [0.45, -0.2], [0, -0.2]]);
  return { body, tail, wing };
}

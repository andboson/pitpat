// Runs static/world.js over stand-ins for the page, Three.js and the server: see Test_world_bridges.
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';

const load = (name) => import(`data:text/javascript,${encodeURIComponent(readFileSync(`static/${name}`, 'utf8'))}`);
const { deckMesh, decks, feet, grounded } = await load('bridge.js');
const { boxed } = await load('plants.js');
const { keepUp } = await load('pace.js');

// Anything at all: any property, call or construction of it is another, and as a number it is 0.
const any = () => new Proxy(function stub() {}, {
  get: (t, k) => {
    if (k === Symbol.toPrimitive) return () => 0;
    if (k === 'then') return undefined;
    if (!Object.hasOwn(t, k)) t[k] = any();
    return t[k];
  },
  apply: () => any(),
  construct: () => any(),
});

let eye; // where the camera is put
let meshes;
class Geometry {
  attributes = {};
  setAttribute(name, a) { this.attributes[name] = a; return this; }
  setIndex() {}
  computeVertexNormals() {}
  computeBoundingSphere() {}
  dispose() {}
}
const stubs = {
  BufferGeometry: Geometry,
  Float32BufferAttribute: class { constructor(array) { this.array = [...array]; } setY() {} setXYZ() {} },
  Mesh: class {
    constructor(geometry, material) {
      Object.assign(this, { geometry, material, position: any() });
      meshes.push(this);
    }
  },
  MeshLambertMaterial: class { constructor(options) { Object.assign(this, options); } dispose() {} },
  PerspectiveCamera: class {
    position = { set: (x, y, z) => { eye = { x, y, z }; }, dot: () => 0 };
    rotation = {};
    updateProjectionMatrix() {}
  },
  MathUtils: { clamp: (v, low, high) => Math.min(high, Math.max(low, v)) },
};
const THREE = new Proxy(stubs, { get: (t, k) => (t[k] ??= any()) });

let strokes = []; // the number of points of each line stroked on the ground
let line = [];
const g = new Proxy({
  beginPath: () => { line = []; },
  moveTo: () => line.push(1),
  lineTo: () => { line[line.length - 1]++; },
  stroke: () => strokes.push(...line),
}, { get: (t, k) => (t[k] ??= () => {}) });
globalThis.window = {};
globalThis.document = { createElement: () => ({ getContext: () => g }) };
globalThis.DOMMatrix = class { scale() { return this; } };
const groundPatterns = () => ({ asphalt: any(), dirt: any() });
const [grain, wallTexture, plantTile, addWater] = [any(), any(), () => [], () => {}];
const createVegetation = () => ({ fill() {}, sway() {}, dispose() {} });
const paintWater = () => false;
const [BANK_M, PAD, skyColour] = [1, 0.1, ''];
const rendererFor = () => any();
const [roofHeight, sampleSpan] = [any(), any()];

const asked = new Map(); // the answer awaited, by the kind of data
globalThis.fetch = (url) => new Promise((resolve) => {
  const u = new URL(url, 'http://pitpat');
  asked.set(u.pathname.split('/').at(-1), (body, ok = true) => resolve({ ok, json: async () => body }));
  if (u.pathname.endsWith('elevation')) asked.samples = u.searchParams.get('rows') * u.searchParams.get('cols');
});
const settle = () => new Promise((r) => setImmediate(r));

// PAGE
const east = (m, north = 0) => ({ lat: north / 111195, lon: m / 111195 });
const canvas = { clientWidth: 800, clientHeight: 600 };
// a walk starting in the middle of a bridge 100 m long
const onIt = [{ ...east(50), cumM: 0 }, { ...east(60), cumM: 10, bridge: 1 }];
const under = [{ ...east(50), cumM: 0 }, { ...east(50, 10), cumM: 10 }];
const bridge = { id: 1, bridge: 'yes', widthM: 4, paved: false, points: [east(0), east(100)] };
const ground = { paved: false, points: [east(0, 5), east(50, 5), east(100, 5)] };
const open = () => {
  meshes = [];
  asked.clear();
  return createWorld(canvas, east(0));
};
const slab = () => meshes.find((m) => m.material?.color === 0x8a6a48).geometry.attributes.position.array;
const lowest = (xyz) => Math.min(...xyz.filter((_, k) => k % 3 === 1));
const near = (got, want, what) => assert.ok(Math.abs(got - want) < 1e-6, `${what}: ${got}, want ${want}`);

let world = open();
world.render(onIt, 0, 0);
assert.equal(world.ready(), false, 'the map ways are still on their way');
near(eye.y, 1.7, 'no deck yet');

strokes = [];
asked.get('ways')({ ways: [bridge, ground] });
await settle();
assert.equal(world.ready(), true);
world.render(onIt, 0, 0);
near(eye.y, 2.5 + 1.7, 'on the deck');
assert.ok(slab().length > 0, 'the deck is drawn');
assert.ok(strokes.length > 0 && strokes.every((n) => n === 3), `only the way on the ground is painted: ${strokes}`);
world.render(under, 0, 0);
near(eye.y, 1.7, 'passing under it');

// The ground turns out to be higher: the deck is laid again over it.
asked.get('elevation')({ heights: Array(asked.samples).fill(10) });
await settle();
world.render(onIt, 0, 0);
near(eye.y, 12.5 + 1.7, 'on the deck over higher ground');
assert.ok(lowest(slab()) > 9, 'the deck is drawn there');
world.close();

// Ways that can't be loaded leave the walk to go on with what there is.
for (const [body, ok] of [[{}, false], [null, true]]) {
  world = open();
  world.render(onIt, 0, 0);
  asked.get('ways')(body, ok);
  await settle();
  assert.equal(world.ready(), true, 'no loader for ever');
  world.close();
}

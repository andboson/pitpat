// Appended to static/bridge.js and run by node: see Test_decks_bridges.
import assert from 'node:assert/strict';

// Test ground is laid out in meters: a point's lon is x (east) and its lat is north, so z (south) is -lat.
const flat = (p) => [p.lon, -p.lat];
const at = (x, north = 0) => ({ lon: x, lat: north });
const way = (id, xs, extra) => ({ id, bridge: 'yes', widthM: 4, paved: false, points: xs.map((x) => at(x)), ...extra });
const level = () => 0;
const near = (got, want, what) => assert.ok(Math.abs(got - want) < 1e-6, `${what}: ${got}, want ${want}`);
// the deck's height x meters east, for the walker whose path says they are on way id
const y = (all, x, id = 1) => standing(all, id, [x, 0], -100);
const heights = (lines, ground, xs) => {
  const all = decks(lines, flat, ground);
  return xs.map((x) => Math.round(y(all, x) * 1000) / 1000);
};

// Over flat ground, or with no elevation data, a deck ramps up 1 in 6 to 2.5 m.
assert.deepEqual(heights([way(1, [0, 100])], level, [0, 6, 12, 16, 50, 88, 94, 100]), [0, 1, 2, 2.5, 2.5, 2, 1, 0]);
// A short one rises only as far as that allows.
assert.deepEqual(heights([way(1, [0, 12])], level, [0, 6, 12]), [0, 1, 0]);
// It stands 2.5 m over the highest ground under it, a hump in the middle or at one side of the deck.
const hump = (x) => (x > 40 && x < 60 ? 3 : 0);
assert.deepEqual(heights([way(1, [0, 100])], hump, [6, 20, 50]), [1, 3.333, 5.5]);
assert.deepEqual(heights([way(1, [0, 100])], (x, z) => (z > 1.5 && x > 40 && x < 60 ? 3 : 0), [50]), [5.5]);
assert.deepEqual(heights([way(1, [0, 100])], (x, z) => (z > 3 ? 3 : 0), [50]), [2.5]); // beside it
// It never dips with the ground below.
const gully = (x) => (x > 10 && x < 90 ? -20 : 10);
assert.deepEqual(heights([way(1, [0, 100])], gully, [0, 30, 50, 100]), [10, 12.5, 12.5, 10]);
// Between ends of different heights it follows the straight line wherever that is higher than the ramps.
const bank = (x) => (x >= 100 ? 6 : 0);
assert.deepEqual(heights([way(1, [0, 100])], bank, [6, 50, 90, 100]), [1, 8.333, 7.667, 6]);
const cliff = (x) => (x >= 12 ? 6 : 0); // the line is steeper than any ramp
assert.deepEqual(heights([way(1, [0, 12])], cliff, [6]), [3]);
// These kinds are never raised.
for (const bridge of ['boardwalk', 'low_water_crossing', 'culvert']) {
  assert.deepEqual(heights([way(1, [0, 100], { bridge })], level, [6, 50]), [0, 0], bridge);
}

// Ways joined end to end make one deck, whichever way each was drawn and however they are listed.
const parts = [way(1, [30, 0]), way(2, [30, 70]), way(3, [100, 70])];
const whole = decks(parts, flat, level);
assert.equal(whole.length, 1);
assert.deepEqual([...whole[0].ids].sort(), [1, 2, 3]);
for (const id of [1, 2, 3]) near(y(whole, 30, id), 2.5, 'level at the joint');
near(y(whole, 70, 2), 2.5, 'level at the other joint');
assert.deepEqual(decks([parts[2], parts[0], parts[1]], flat, level), whole, 'the same on every visit');
// a ring of bridge ways ends somewhere rather than looping for ever
assert.equal(decks([way(1, [0, 50]), way(2, [50, 0], { points: [at(50), at(25, 20), at(0)] })], flat, level).length, 1);
// boardwalk joined to a bridge is not raised with it
assert.equal(decks([way(1, [0, 50]), way(2, [50, 100], { bridge: 'boardwalk' })], flat, level).length, 2);
// Where three meet, the shorter branch starts at the height of the deck it leaves.
const fork = decks([way(1, [0, 50]), way(2, [50, 100]), way(3, [0, 0], { points: [at(50), at(50, 30)] })], flat, level);
assert.equal(fork.length, 2);
near(standing(fork, 3, [50, 0], -100), 2.5, 'the branch leaves the deck level');
// However long the branch is.
const spur = decks([way(1, [0, 50]), way(2, [50, 100]), way(3, [0, 0], { points: [at(50), at(50, 300)] })], flat, level);
near(standing(spur, 3, [50, 0], -100), 2.5, 'the long branch leaves the deck level');
// A branch of a branch starts from its height too, though longer than the deck it leaves.
const north = (id, ...points) => way(id, [], { points });
const twig = decks([way(1, [0, 50]), way(2, [50, 100]), north(3, at(50), at(50, 15), at(50, 30)),
  north(4, at(50, 15), at(150, 15))], flat, level);
assert.equal(twig.length, 3);
near(standing(twig, 4, [50, -15], -100), 2.5, 'the branch of the branch leaves level');
// Decks leaving one another are still all made.
assert.equal(decks([north(1, at(0), at(20), at(20, 20)), north(2, at(20), at(0), at(0, 20))], flat, level).length, 2);
// The straightest two make one deck, however the three are numbered.
const tee = decks([north(1, at(50), at(50, 30)), way(2, [0, 50]), way(3, [50, 100])], flat, level);
assert.deepEqual(tee.map((d) => [...d.ids].sort()), [[2, 3], [1]]);
// A way looping back to where it began doesn't join itself while another carries on from there.
const lollipop = [north(1, at(50), at(70), at(70, 20), at(30), at(50)), north(2, at(50), at(50, -30))];
assert.equal(decks(lollipop, flat, level).length, 1);
// A way of no length has no deck.
assert.deepEqual(decks([way(1, [0, 0])], flat, level), []);
// The widest of its ways sets a deck's width, and a node mapped twice changes nothing.
assert.equal(decks([way(1, [0, 50]), way(2, [50, 100], { widthM: 8 }), way(3, [100, 150])], flat, level)[0].width, 8);
assert.deepEqual(decks([way(1, [0, 50, 50, 100])], flat, level)[0].samples, decks([way(1, [0, 50, 100])], flat, level)[0].samples);
// A bend keeps the deck's width.
const [bent] = decks([north(1, at(0), at(10), at(10, 10))], flat, level);
const corner = bent.samples.find((p) => p.x === 10 && p.z === 0);
near(Math.hypot(corner.rx, corner.rz), Math.SQRT2, 'the miter');
// A hairpin has no miter, and a sharp bend's stops at twice the width.
for (const turn of [north(1, at(0), at(10), at(0)), north(1, at(0), at(10), at(0, 5))]) {
  const [{ samples }] = decks([turn], flat, level);
  assert.ok(samples.every((p) => Math.hypot(p.rx, p.rz) <= 2 + 1e-6), 'no spike at the turn');
}

// Ways not on a bridge have no deck, and are the only ones drawn on the ground.
const road = { points: [at(0), at(10)] };
assert.deepEqual(decks([road], flat, level), []);
assert.deepEqual(grounded([road, way(1, [0, 100])]), [road]);

// The walker's feet: on the deck only when the path says so, and never under the ground.
const span = decks([way(1, [0, 100])], flat, level);
near(standing(span, 1, [50, 0], 0), 2.5, 'on the bridge, a start in the middle of it too');
near(standing(span, undefined, [50, 0], 0), 0, 'under it');
near(standing(span, 9, [50, 0], 0), 0, 'a bridge not loaded yet');
near(standing(span, 1, [50, 0], 4), 4, 'ground over the deck');

// The path: the step being walked is named by the one it leads to, or by the last where the path ends.
const steps = [{}, { bridge: 1 }, {}];
near(feet(span, steps, 0, [50, 0], 0), 2.5, 'walking onto a bridge step');
near(feet(span, steps, 1, [50, 0], 0), 0, 'walking off it');
near(feet(span, steps.slice(0, 2), 1, [50, 0], 0), 2.5, 'waiting at the end of a path on the bridge');

// The mesh: a slab with thickness, its top facing up, and railings on both sides.
const mesh = deckMesh(decks([way(1, [0, 20], { bridge: 'culvert' })], flat, level));
const corners = (xyz) => Array.from({ length: xyz.length / 3 }, (_, k) => xyz.slice(3 * k, 3 * k + 3));
const slab = corners(mesh.wood);
assert.equal(mesh.paved.length, 0);
assert.ok(corners(deckMesh(decks([way(1, [0, 20], { paved: true })], flat, level)).paved).length > 0);
near(Math.min(...slab.map((p) => p[2])), -2, 'as wide as the way');
near(Math.max(...slab.map((p) => p[2])), 2, 'as wide as the way');
const top = Math.max(...slab.map((p) => p[1]));
near(top - Math.min(...slab.map((p) => p[1])), 0.4, 'thickness');
// every triangle faces away from the middle of the slab: up on top, down underneath, out at the sides and ends
for (let k = 0; k < slab.length; k += 3) {
  const [a, b, c] = slab.slice(k, k + 3);
  const [u, v] = [b.map((n, i) => n - a[i]), c.map((n, i) => n - a[i])];
  const normal = [u[1] * v[2] - u[2] * v[1], u[2] * v[0] - u[0] * v[2], u[0] * v[1] - u[1] * v[0]];
  const middle = [Math.max(0, Math.min(20, (a[0] + b[0] + c[0]) / 3)), top - 0.2, 0];
  const centre = [0, 1, 2].map((i) => (a[i] + b[i] + c[i]) / 3);
  if (Math.abs(centre[0] - 0) > 1e-6 && Math.abs(centre[0] - 20) > 1e-6) middle[0] = centre[0];
  else middle[0] = 10;
  assert.ok(normal.reduce((sum, n, i) => sum + n * (centre[i] - middle[i]), 0) > 0, `triangle ${k / 3} faces in`);
}
// the slab is closed at both ends
for (const x of [0, 20]) {
  assert.ok(slab.some((p, k) => k % 3 === 0 && slab.slice(k, k + 3).every((q) => Math.abs(q[0] - x) < 1e-6)), `an end face at ${x}`);
}
const rail = corners(mesh.rail);
for (const side of [-1, 1]) {
  const own = rail.filter((p) => p[2] * side > 1.5);
  assert.ok(own.length > 0, `a railing at side ${side}`);
  near(Math.max(...own.map((p) => p[1])) - top, 1.1, 'its height');
  assert.ok(Math.min(...own.map((p) => p[0])) < 0.1 && Math.max(...own.map((p) => p[0])) > 19.9, 'end to end');
}
assert.ok(rail.every((p) => Math.abs(p[2]) <= 2), 'none hangs off the deck');
// no railing crosses the way onto a branch
const forkRails = corners(deckMesh(fork).rail);
assert.ok(!forkRails.some((p) => Math.abs(p[0] - 50) < 1 && p[2] < -1.5 && p[2] > -2.5), 'the main railing opens');
// but one passing well over another keeps them
const crossing = decks([way(1, [0, 100], { bridge: 'culvert' }), north(2, at(50, -50), at(50, 50))],
  flat, level);
const low = corners(deckMesh(crossing.filter((d) => d.ids.has(1))).rail).length;
const high = corners(deckMesh(crossing.filter((d) => d.ids.has(2))).rail).length;
assert.equal(corners(deckMesh(crossing).rail).length, low + high);

// Ground over the highest point under either side of the deck counts.
assert.deepEqual(heights([way(1, [0, 100])], (x, z) => (z < -1.5 && x > 40 && x < 60 ? 3 : 0), [50]), [5.5]);

// Decks crossing at a node are level there, at the height the shorter one reaches, however they are numbered.
for (const [long, short] of [[1, 2], [2, 1]]) {
  const cross = [north(long, at(0), at(50), at(100)), north(short, at(50, -9), at(50), at(50, 9))];
  const made = decks(cross, flat, level);
  near(standing(made, long, [50, 0], -100), 1.5, 'the long one comes down');
  near(standing(made, short, [50, 0], -100), 1.5, 'the short one rises what it can');
  assert.deepEqual([0, 6, 44, 50, 56, 94, 100].map((x) => Math.round(y(made, x, long) * 1000) / 1000),
    [0, 1, 2.5, 1.5, 2.5, 1, 0], 'no ramp of it steeper than 1 in 6');
}
// A bridge never raised stays down, and the one crossing it comes to it.
const boards = decks([north(1, at(50, -9), at(50), at(50, 9)),
  way(2, [], { bridge: 'boardwalk', points: [at(0), at(50), at(100)] })], flat, level);
near(standing(boards, 2, [50, 0], -100), 0, 'the boardwalk stays');
near(standing(boards, 1, [50, 0], -100), 0, 'the bridge meets it');

// Only a deck's own stretch opens a railing, not its line carried on past an end.
const rails = (lines) => corners(deckMesh(decks(lines, flat, level)).rail).length;
const long = way(1, [0, 100], { bridge: 'culvert' });
for (const points of [[at(50, -10), at(50, -50)], [at(50, -50), at(50, -10)]]) {
  const short = north(2, ...points);
  short.bridge = 'culvert';
  assert.equal(rails([long, short]), rails([long]) + rails([short]), 'both keep their railings');
}

// Round a sharp bend no railing stands on the deck's own way, and both sides keep theirs.
const bend = [at(0), at(3), at(3, 10)];
const posts = corners(deckMesh(decks([north(1, ...bend)], flat, level)).rail);
const off = ([x, , z]) => Math.min(Math.hypot(x - Math.max(0, Math.min(3, x)), z),
  Math.hypot(x - 3, z - Math.max(-10, Math.min(0, z))));
assert.ok(posts.every((p) => off(p) > 1.75), 'a railing stands on the way');
for (const [what, side] of [['inner', (p) => p[0] < 1.5 && p[2] < -3], ['outer', (p) => p[0] > 4.5 && p[2] < -3]]) {
  assert.ok(posts.some(side), `${what} railing`);
}

import assert from 'node:assert/strict';

const near = (a, b, d, what) => assert.ok(Math.abs(a - b) < d, `${what}: ${a} and ${b}`);
const heading = (s) => {
  const [x, z] = along(s);
  const [ax, az] = along(s + 1);
  return Math.atan2(ax - x, z - az); // clockwise from -z
};

let turned = 0;
let widest = [0, 0];
for (let s = 0; s <= LENGTH_M; s++) { // the last meter goes over the start
  const [x, z] = along(s);
  const [ax, az] = along(s + 1);
  near(Math.hypot(ax - x, az - z), 1, 0.02, `a meter is a meter at ${s}`);
  assert.ok(height(x, z) > 0.4, `dry at ${s}`);
  near(height(ax, az), height(x, z), 0.15, `no step at ${s}`);

  const [right, ahead] = [[z - az, ax - x], [ax - x, az - z]]; // the walker's
  const beside = (m) => height(x + right[0] * m, z + right[1] * m);
  assert.ok(beside(PATH_M + 1) > 0, `the water keeps off the path at ${s}`);
  assert.ok(beside(30) < 0, `the lake is on the right at ${s}`);
  assert.ok(beside(-30) > 0, `the land is on the left at ${s}`);
  near(Math.hypot(...ahead), 1, 0.02, `ahead at ${s}`);

  const bend = Math.atan2(Math.sin(heading(s + 1) - heading(s)), Math.cos(heading(s + 1) - heading(s)));
  near(bend, 0, 0.06, `no kink at ${s}`);
  if (s < LENGTH_M) turned += bend;
  widest = [Math.max(widest[0], Math.abs(x)), Math.max(widest[1], Math.abs(z))];
}
near(turned, 2 * Math.PI, 0.01, 'a lap goes round once, clockwise');
near(Math.min(...widest) * 2, 225, 35, 'the lake and its shores are about 200 m across');

for (const s of [0, 0.3, 417.25, LENGTH_M - 0.1]) {
  for (const laps of [1, 2]) {
    along(s + laps * LENGTH_M).forEach((v, k) => near(v, along(s)[k], 1e-6, `lap ${laps} at ${s}`));
  }
}

// The view looks a little behind the walker too, at the very start of a walk as well.
along(-0.8).forEach((v, k) => near(v, along(LENGTH_M - 0.8)[k], 1e-6, 'before the start'));

// at and lie are each other's opposite, on both sides of the path and across the seam.
for (const a of [0.001, 1, 2.5, 4, 6.28]) {
  for (const off of [-150, -3, 0, 5, 60]) {
    const [b, m] = lie(...at(a, off));
    near(b, a, 1e-6, 'the angle');
    near(m, off, 1e-6, 'the meters off the path');
  }
}

// The view turns with the path by the short way round, lap after lap.
let yaw = null;
for (let s = 0; s < 3 * LENGTH_M; s += 0.05) {
  const next = turn(yaw, heading(s), 0.05);
  if (yaw !== null) near(next, yaw, 0.02, `no spin at ${s}`);
  yaw = next;
}
near(yaw, 6 * Math.PI + heading(0), 0.3, 'three times round');

// The lap's parts: lake shore, then birch wood from 200 m and meadow from 600 m, each running into the next.
const names = (s) => Object.entries(parts(s)).filter(([, w]) => w >= 0.5).map(([name]) => name).join();
for (const lap of [0, 1, 2]) {
  for (let s = 0.5; s < LENGTH_M; s++) {
    const want = s > 200 && s < 400 ? 'birch' : s > 600 && s < 800 ? 'meadow' : '';
    assert.equal(names(lap * LENGTH_M + s), want, `the part at ${s}, lap ${lap}`);
  }
}
for (let s = -1; s <= LENGTH_M; s += 0.5) {
  for (const [name, w] of Object.entries(parts(s))) {
    assert.ok(w >= 0 && w <= 1, `a share at ${s}`);
    near(parts(s + 0.5)[name], w, 0.05, `no edge in ${name} at ${s}`);
  }
}
assert.deepStrictEqual([parts(0), parts(LENGTH_M)], [{ birch: 0, meadow: 0 }, { birch: 0, meadow: 0 }], 'shore where the lap closes');

// Trees: birches close in on both sides of the wood, the meadow is cleared well back with wood behind.
const { trees } = plant();
assert.deepStrictEqual(plant().trees, trees, 'the same trees on another walk');
const offOf = (p) => lie(p.x, p.z)[1];
const within = (from, to) => trees.filter((p) => p.s >= from && p.s < to);
for (let s = 225; s < 375; s += 10) {
  const birches = within(s, s + 10).filter((p) => ['birch', 'sapling'].includes(p.kind) && Math.abs(offOf(p)) < 4.5);
  assert.ok(birches.some((p) => offOf(p) < 0) && birches.some((p) => offOf(p) > 0), `birches on both sides at ${s}`);
}
// The strip between the path and the water is wide enough there for a screen of young birches.
for (let s = 222; s <= 378; s++) assert.ok(shoreM(angle(s)) >= 7.9, `room for birches beside the water at ${s}`);
for (let s = 225; s < 375; s += 10) {
  assert.ok(within(s, s + 10).filter((p) => p.kind === 'sapling' && offOf(p) > 0).length >= 2, `a screen before the lake at ${s}`);
}
const inland = (from, to, back) => within(from, to).filter((p) => offOf(p) < 0 && offOf(p) > -back);
const birchy = inland(225, 375, 30).filter((p) => ['birch', 'sapling'].includes(p.kind));
assert.ok(birchy.length > 0.95 * inland(225, 375, 30).length, 'the wood is birch');
assert.ok(birchy.length > 2 * inland(25, 175, 30).length, 'and dense');
assert.equal(inland(630, 770, 34).length, 0, 'the meadow is clear well back');
assert.ok(within(630, 770).filter((p) => offOf(p) < -40).length > 100, 'with wood behind');
assert.ok(trees.every((p) => Math.abs(offOf(p)) > 2), 'no trunk on the path');
assert.ok(trees.filter((p) => ['birch', 'sapling'].includes(p.kind)).every((p) => p.far !== 'tiny'), 'birches have no tiny shape');

// The small items of a piece are the same on every lap and walk, and no other piece has them.
const stretches = LENGTH_M / STRETCH_M;
assert.ok(Number.isInteger(stretches), 'stretches close the lap');
assert.deepStrictEqual(smalls(12), smalls(12), 'the same on another walk');
assert.notDeepStrictEqual(smalls(12), smalls(16));
const count = { shore: {}, birch: {}, meadow: {} };
let pebbles = 0;
let farthest = 0;
for (let piece = 0; piece < stretches * PIECES; piece++) {
  const n = Math.floor(piece / PIECES);
  const s = (n + 0.5) * STRETCH_M;
  const { birch, meadow } = parts(s);
  // the hearts of the parts, away from the changes
  const part = birch === 1 ? 'birch' : meadow === 1 ? 'meadow' : birch === 0 && meadow === 0 ? 'shore' : null;
  for (const [kind, list] of Object.entries(smalls(piece))) {
    if (kind === 'pebble') pebbles += list.length;
    else if (part) count[part][kind.replace(/\d/, '')] = (count[part][kind.replace(/\d/, '')] ?? 0) + list.length / STRETCH_M;
    for (const p of list) {
      const [a, off] = lie(p.x, p.z);
      assert.ok(Math.abs(off) > 0.7 && height(p.x, p.z) > -0.2, `off the middle of the path and dry in ${n}`);
      const from = a - angle(n * STRETCH_M);
      assert.ok(Math.abs(Math.atan2(Math.sin(from), Math.cos(from))) < 0.2, `in its stretch ${n}`);
      if (meadow === 1 && kind === 'poppy') farthest = Math.max(farthest, -off);
    }
  }
}
near(pebbles, 10000, 2500, 'pebbles a lap');
// how many a meter of the lap has, on average, in each part
const lengths = { shore: 0, birch: 0, meadow: 0 };
for (let n = 0; n < stretches; n++) {
  const { birch, meadow } = parts((n + 0.5) * STRETCH_M);
  if (birch === 1) lengths.birch++;
  else if (meadow === 1) lengths.meadow++;
  else if (birch === 0 && meadow === 0) lengths.shore++;
}
const perM = (part, kind) => (count[part][kind] ?? 0) / lengths[part];
near(perM('shore', 'grass'), 292, 20, 'grass on the shore, as before');
near(perM('shore', 'lupin'), 6.4, 2, 'lupins on the shore');
near(perM('shore', 'daisy'), 6.3, 2, 'daisies on the shore');
assert.ok(perM('birch', 'grass') < 0.7 * perM('shore', 'grass'), 'the wood floor shows');
assert.ok(perM('meadow', 'poppy') > 4 && perM('meadow', 'buttercup') > 4, 'the meadow has its own flowers');
assert.equal(perM('shore', 'poppy') + perM('shore', 'buttercup') + perM('birch', 'poppy') + perM('birch', 'lupin'), 0, 'which grow nowhere else');
assert.ok(farthest > 22, `and grow well back: ${farthest}`);

// Only the pieces near the walker are made; those left behind are freed, and a later lap makes the same again.
let freed = 0;
const made = new Map();
let calls = 0;
const make = (piece) => {
  calls++;
  made.set(piece, (made.get(piece) ?? 0) + 1);
  return piece;
};
const live = new Map();
const [behind, ahead, lead] = [16, 50, 8];
const check = (s) => {
  calls = 0;
  tend(live, s, behind, ahead, lead, make, () => freed++);
  for (let m = s - behind + STRETCH_M; m < s + ahead - STRETCH_M / 2; m += STRETCH_M / 2) {
    const n = Math.floor((((m % LENGTH_M) + LENGTH_M) % LENGTH_M) / STRETCH_M);
    for (let p = 0; p < PIECES; p++) assert.ok(live.has(n * PIECES + p), `nothing missing at ${m}, walker at ${s}`);
  }
  assert.ok(live.size <= ((behind + ahead + lead) / STRETCH_M + 1) * PIECES, `${live.size} live at ${s}`);
  return calls;
};
check(0);
assert.ok(made.size < 10 * PIECES, `at the start only the near ones: ${made.size}`);
for (let k = 0; k < 4 * PIECES; k++) check(0);
for (let s = 0; s < 3 * LENGTH_M; s += 20 / 30) assert.ok(check(s) <= 1, `one a frame at most at ${s}`); // 18 km/h, four times
assert.equal(made.size, stretches * PIECES);
assert.ok([...made.values()].every((times) => times >= 3 && times <= 4), 'once a lap');
check(3 * LENGTH_M + 437); // the page was in the background
assert.equal([...made.values()].reduce((a, b) => a + b) - freed, live.size, 'all others freed');

// The stream crosses the path 500 m into every lap, on the deck of a bridge.
for (const lap of [0, 1, 2]) assert.ok(streamD(...along(lap * LENGTH_M + BRIDGE_AT_M)) < 0.1, `the stream crosses on lap ${lap}`);
assert.equal(BRIDGE_AT_M, 500);
// Its water falls all the way from the wood to the lake, over its own bed and between its banks.
const mouth = shoreM(angle(BRIDGE_AT_M));
let above = Infinity;
for (let off = -100; off <= mouth; off += 0.5) {
  const y = waterY(off);
  assert.ok(y >= 0 && (y < above || y === 0), `downhill at ${off}: ${above} to ${y}`);
  above = y;
  assert.ok(ground(...streamPlace(off, 0)) < y - 0.1 || off > mouth - 0.5, `water over the bed at ${off}`);
  if (off < mouth - 3) for (const d of [-3.5, 3.5]) assert.ok(ground(...streamPlace(off, d)) > y, `a bank at ${off}`);
}
assert.ok(waterY(-100) > 3 && waterY(mouth) < 0.02, 'from up in the wood into the lake');
// The path is the ground or the level deck, with no step onto it or off it.
let before = height(...along(480));
for (let s = 480; s <= 520; s += 0.05) {
  const y = height(...along(s));
  near(y, before, 0.02, `no step at ${s}`);
  before = y;
  if (s > 495.01 && s < 504.99) assert.equal(y, DECK_Y, `on the deck at ${s}`);
}
assert.ok(ground(...along(500)) < DECK_Y - 0.6, 'the bed runs under the deck');
// The deck has railings on both sides, from end to end.
for (const side of [-1, 1]) {
  const rails = bridge().filter((b) => b.kind === 'rail' && b.off * side > PATH_M && b.y > DECK_Y + 0.8).sort((a, b) => a.s - b.s);
  assert.ok(rails[0].s - rails[0].len / 2 <= 495.01 && rails.at(-1).s + rails.at(-1).len / 2 >= 504.99, `rails on side ${side}`);
  for (let k = 1; k < rails.length; k++) assert.ok(rails[k].s - rails[k].len / 2 <= rails[k - 1].s + rails[k - 1].len / 2 + 0.01, 'unbroken');
}

// No tree, rock or small plant stands in the stream or comes through the bridge. r is how far a thing reaches.
const through = (p, r) => {
  const [a, off] = lie(p.x, p.z);
  const [x, z] = along(BRIDGE_AT_M);
  return Math.abs(off) < 1.4 + r && Math.hypot(p.x - x, p.z - z) < 5 + r && a > 0;
};
const { rocks } = plant();
for (const t of trees) assert.ok(streamD(t.x, t.z) > 2.6 && !through(t, 3.6 * t.size), `tree at ${t.s}`);
for (const r of rocks) assert.ok(streamD(r.x, r.z) > 2 + 0.8 * r.size && !through(r, r.size), `rock at ${r.s}`);
assert.ok(rocks.filter((r) => streamD(r.x, r.z) < 4).length > 20, 'stones line the banks');
let beside = 0;
for (let piece = 0; piece < stretches * PIECES; piece++) {
  for (const list of Object.values(smalls(piece))) {
    for (const p of list) {
      const d = streamD(p.x, p.z);
      assert.ok(d > 2 && !through(p, 0.1), `small plant at ${p.x}, ${p.z}`);
      if (d < 4) beside++;
    }
  }
}
assert.ok(beside > 100, 'plants grow up to the banks');

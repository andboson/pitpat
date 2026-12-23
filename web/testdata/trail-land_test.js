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
  // the climb rises and falls at most 30 cm a meter
  near(height(ax, az), height(x, z), s >= 800 && s < 1000 ? 0.3 : 0.15, `no step at ${s}`);

  const [right, ahead] = [[z - az, ax - x], [ax - x, az - z]]; // the walker's
  const beside = (m) => height(x + right[0] * m, z + right[1] * m);
  assert.ok(beside(PATH_M + 1) > 0, `the water keeps off the path at ${s}`);
  assert.ok(beside(s > 800 && s < 1000 ? 45 : 30) < 0, `the lake is on the right at ${s}`); // farther off up the climb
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
  const end = (b, way) => [b.x + (way * b.len * Math.sin(b.yaw)) / 2, b.z + (way * b.len * Math.cos(b.yaw)) / 2];
  // the yaw points back down the path
  for (let k = 1; k < rails.length; k++) {
    const [[x, z], [bx, bz]] = [end(rails[k], 1), end(rails[k - 1], -1)];
    near(Math.hypot(x - bx, z - bz), 0, 0.03, `rails meet on side ${side} at ${rails[k].s}`);
  }
  // each reaches a meter up and down the path from its middle
  assert.ok(rails[0].s - 1 <= 495.01 && rails.at(-1).s + 1 >= 504.99, `rails on side ${side}`);
}

// The left and right posts stand in step, square to the path, and the deck is under all of its planks' width.
const posts = bridge().filter((b) => b.kind === 'post');
for (const left of posts.filter((b) => b.off < 0)) {
  const right = posts.find((b) => b.off > 0 && b.s === left.s);
  const [[ax, az], [bx, bz]] = [along(left.s - 0.5), along(left.s + 0.5)];
  near(((right.x - left.x) * (bx - ax) + (right.z - left.z) * (bz - az)) / Math.hypot(bx - ax, bz - az), 0, 0.02, `posts in step at ${left.s}`);
}
for (let s = 495.05; s < 505; s += 0.1) {
  for (const off of [-1.38, 1.38]) assert.equal(height(...square(s, off)), DECK_Y, `the deck's edge at ${s}`);
}

// The drawn land, a mesh with far fewer corners than ground() has places, stays under the drawn water all the way.
const rows = ROWS.filter((s) => Math.abs(s - BRIDGE_AT_M) < 40);
const corners = rows.flatMap((s) => COLUMNS.map((off) => {
  const [x, z] = landPoint(s, off);
  return [x, ground(x, z), z];
}));
const index = triangles(rows.length, COLUMNS.length).slice(0, -6 * (COLUMNS.length - 1)); // the subset doesn't close
const tris = [];
for (let k = 0; k < index.length; k += 3) tris.push(index.slice(k, k + 3).map((i) => corners[i]));
const drawn = (x, z) => {
  for (const [a, b, c] of tris) {
    if (Math.abs(a[0] - x) > 20 || Math.abs(a[2] - z) > 20) continue; // no triangle is that big
    const d = (b[2] - c[2]) * (a[0] - c[0]) + (c[0] - b[0]) * (a[2] - c[2]);
    const u = ((b[2] - c[2]) * (x - c[0]) + (c[0] - b[0]) * (z - c[2])) / d;
    const v = ((c[2] - a[2]) * (x - c[0]) + (a[0] - c[0]) * (z - c[2])) / d;
    if (u >= -1e-9 && v >= -1e-9 && u + v <= 1 + 1e-9) return u * a[1] + v * b[1] + (1 - u - v) * c[1];
  }
  return assert.fail(`no land at ${x}, ${z}`);
};
let covered = '';
for (let k = 1; k < STREAM_ROWS.length; k++) {
  for (const t of [0, 0.25, 0.5, 0.75]) {
    const [from, to] = [STREAM_ROWS[k - 1], STREAM_ROWS[k]];
    const off = from + (to - from) * t;
    if (off < STREAM_FROM + 12 || off > mouth - 0.5) continue;
    for (const d of [-1, 0, 1]) {
      const [[x, z], [bx, bz]] = [streamPlace(from, d), streamPlace(to, d)];
      const over = drawn(x + (bx - x) * t, z + (bz - z) * t) - (waterY(from) + (waterY(to) - waterY(from)) * t + 0.005);
      if (over >= 0) covered += ` ${off.toFixed(1)}/${d}:${over.toFixed(2)}`;
    }
  }
}
assert.equal(covered, '', 'land over the water (off/d:meters)');
for (const off of COLUMNS) {
  for (let j = 1; j < rows.length; j++) assert.ok(lie(...landPoint(rows[j], off))[0] > lie(...landPoint(rows[j - 1], off))[0], `rows don't fold at ${off}`);
}
// No step in the ground where the stream's bed ends in the lake.
for (let d = -8; d <= 8; d += 0.25) {
  let last = ground(...streamPlace(mouth - 4, d));
  for (let off = mouth - 4; off < mouth + 4; off += 0.05) {
    const y = ground(...streamPlace(off, d));
    near(y, last, 0.05, `no step in the ground ${d} m from the mouth at ${off}`);
    last = y;
  }
}

// No tree, rock or small plant stands in the stream or comes through the bridge. r is how far a thing reaches.
const path = Array.from({ length: 801 }, (_, k) => BRIDGE_AT_M - 20 + k / 20).map((s) => [s, ...along(s)]);
const [midX, midZ] = along(BRIDGE_AT_M);
const through = (p, r) => {
  if (Math.hypot(p.x - midX, p.z - midZ) > 7 + 2 * r) return false; // the search below is slow
  let [s, x, z] = path[0];
  for (const q of path) if (Math.hypot(p.x - q[1], p.z - q[2]) < Math.hypot(p.x - x, p.z - z)) [s, x, z] = q;
  return Math.hypot(p.x - x, p.z - z) < 1.4 + r && Math.abs(s - BRIDGE_AT_M) < 5 + r;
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

// The path climbs between 800 and 1000 m of every lap to a viewpoint about 15 m above the lake, and comes back down.
for (const lap of [0, 1, 2]) {
  let top = 0;
  let last = height(...along(lap * LENGTH_M + 780));
  for (let s = 780; s <= LENGTH_M + 20; s += 0.05) {
    const y = height(...along(lap * LENGTH_M + s));
    near(y, last, 0.02, `no step at ${s}, lap ${lap}`);
    last = y;
    top = Math.max(top, y);
    if (s <= 800 || s >= 1000) assert.ok(y < 2.5, `down by the water at ${s}`);
  }
  assert.ok(top >= 13 && top <= 17, `the top: ${top}`);
}
near(height(...along(LENGTH_M - 0.01)), height(...along(0)), 0.01, 'the lap ends at its height');
near(height(...along(0.5)) - height(...along(0)), height(...along(LENGTH_M)) - height(...along(LENGTH_M - 0.5)), 0.01, 'and its slope');

// Nothing stands in the way from the viewpoint to the water across the lake: eyes are 1.68 m up, and the sight lines go
// out to the right of the walker to water 110 m off. A tree is a column as tall and nearly as wide as its kind grows.
const TALL = { tall: 19, broad: 14.5, slim: 16.5, birch: 10, sapling: 10 };
const things = [
  ...trees.map((t) => ({ ...t, high: TALL[t.kind] * t.size, wide: 2.5 * t.size })),
  ...plant().rocks.map((r) => ({ ...r, high: r.size, wide: r.size })),
];
for (let s = 0; s < LENGTH_M / STRETCH_M * PIECES; s++) {
  for (const [kind, list] of Object.entries(smalls(s))) {
    for (const p of list) things.push({ ...p, high: (kind === 'lupin' ? 0.9 : 0.6) * p.size, wide: 0.2 });
  }
}
let blocked = '';
for (let s = VIEW_M - 8; s <= VIEW_M + 8; s += 4) {
  const [x, z] = along(s);
  const eye = height(x, z) + 1.68;
  for (let bearing = 30; bearing <= 110; bearing += 2) {
    const a = heading(s) + (bearing * Math.PI) / 180;
    const [dx, dz] = [Math.sin(a), -Math.cos(a)];
    const sight = (d) => eye * (1 - d / 110);
    assert.ok(ground(x + dx * 110, z + dz * 110) < 0, `water ${bearing} degrees right at ${s}`);
    for (let d = 2; d < 100; d += 0.5) assert.ok(ground(x + dx * d, z + dz * d) < sight(d), `the ground hides the lake ${d} m off, ${bearing} degrees right at ${s}`);
    for (const t of things) {
      const d = (t.x - x) * dx + (t.z - z) * dz;
      if (d <= 0 || d > 105 || Math.abs((t.x - x) * dz - (t.z - z) * dx) > t.wide) continue;
      if ((t.y ?? ground(t.x, t.z)) + t.high > sight(d)) blocked += ` ${t.kind ?? 'small'}@${d.toFixed(0)}m/${bearing}/${s}`;
    }
  }
}
assert.equal(blocked.slice(0, 600), '', 'in the way');
// Nothing stands on the path, on the climb either.
// r is how far a rock reaches.
for (const t of things) {
  const r = t.kind?.startsWith('rock') ? 0.7 * t.size : 0;
  assert.ok(Math.abs(lie(t.x, t.z)[1]) > (r ? PATH_M + r : 0.7), `on the path at ${t.x}, ${t.z}`);
}
// No tree of the climb stands in the lake.
for (const t of trees) if (t.s >= 808 && t.s < 992) assert.ok(ground(t.x, t.z) > 0, `in the water at ${t.s}`);
// The view's turn is to the lake, by the camera's own convention: turning grows to the left of the heading.
{
  const [x, z] = along(VIEW_M);
  const yaw = heading(VIEW_M) * -1 + view(VIEW_M).turn;
  assert.ok(ground(x - 60 * Math.sin(yaw), z - 60 * Math.cos(yaw)) < 0, 'the view turns to the water');
}

// A rail runs along the water's side of the clearing, its posts on the level ground.
const rail = railing();
for (const b of rail) {
  assert.ok(b.off > PATH_M + 2 && b.y > TOP_Y - 0.2 && b.y < TOP_Y + 1.2, `beside the path, at the top: ${b.kind} at ${b.s}`);
  if (b.kind === 'post') near(height(b.x, b.z), TOP_Y, 0.1, `the post stands at ${b.s}`);
}
const posted = rail.filter((b) => b.kind === 'post').map((b) => b.s);
assert.ok(Math.min(...posted) <= VIEW_M - 8 && Math.max(...posted) >= VIEW_M + 8, 'all along the clearing');

// The view tilts up the climb and down it, and turns right, to the lake, at the top; all by the meters walked.
const level = view(100).pitch;
assert.ok(view(850).pitch > level + 0.05 && view(950).pitch < level - 0.05, 'up, then down');
assert.ok(view(850).pitch < level + 0.2, 'gently');
near(view(VIEW_M).pitch, level, 0.01, 'level at the top');
assert.ok(view(VIEW_M).turn < -0.9, 'to the lake');
assert.deepStrictEqual([view(860).turn, view(940).turn, view(0).turn], [0, 0, 0], 'ahead elsewhere');
assert.deepStrictEqual(view(2 * LENGTH_M + 850), view(850), 'the same on every lap');
const frame = (18 / 3.6) * 4 / 30; // meters walked in a frame at the highest speed, 30 of them a second
for (let s = 0; s < 2 * LENGTH_M; s += frame) {
  const [before, after] = [view(s), view(s + frame)];
  near(after.pitch, before.pitch, 0.02, `no jump in the tilt at ${s}`);
  near(after.turn, before.turn, 0.09, `no jump in the turn at ${s}`);
}

// Up the climb the verge by the water is as thick as elsewhere on the shore.
// kept is the share of each list that is drawn, from its start.
const verge = (from, kept = 1) => {
  let count = 0;
  for (let piece = (from / STRETCH_M) * PIECES; piece < ((from + 32) / STRETCH_M) * PIECES; piece++) {
    for (const [kind, list] of Object.entries(smalls(piece))) {
      if (!kind.startsWith('grass')) continue;
      count += list.slice(0, Math.ceil(list.length * kept)).filter((p) => { const off = lie(p.x, p.z)[1]; return off > 0 && off < 5; }).length;
    }
  }
  return count;
};
assert.ok(verge(840) > 0.7 * verge(80), `the verge up the climb: ${verge(840)} against ${verge(80)}`);
assert.ok(verge(840, 0.7) > 0.7 * verge(80, 0.7), `and thinned: ${verge(840, 0.7)} against ${verge(80, 0.7)}`);
// No young tree of the slope stands in one of its rocks.
const stones = plant().rocks.filter((r) => r.s > 808 && r.s < 992 && lie(r.x, r.z)[1] > 7);
for (const t of trees.filter((t) => t.kind === 'sapling' && t.s > 808 && t.s < 992)) {
  for (const r of stones) assert.ok(Math.hypot(t.x - r.x, t.z - r.z) > 0.5 * r.size, `a tree in a rock at ${t.s}`);
}

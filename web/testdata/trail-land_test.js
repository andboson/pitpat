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

// The small items of a piece are the same on every lap and walk, and no other piece has them.
const stretches = LENGTH_M / STRETCH_M;
assert.ok(Number.isInteger(stretches), 'stretches close the lap');
assert.deepStrictEqual(smalls(12), smalls(12), 'the same on another walk');
assert.notDeepStrictEqual(smalls(12), smalls(16));
const count = { grass: 0, lupin: 0, daisy: 0, pebble: 0 };
for (let piece = 0; piece < stretches * PIECES; piece++) {
  const n = Math.floor(piece / PIECES);
  for (const [kind, list] of Object.entries(smalls(piece))) {
    count[kind.replace(/\d/, '')] += list.length;
    for (const p of list) {
      const [a, off] = lie(p.x, p.z);
      assert.ok(Math.abs(off) > 0.7 && height(p.x, p.z) > -0.2, `off the middle of the path and dry in ${n}`);
      const from = a - angle(n * STRETCH_M);
      assert.ok(Math.abs(Math.atan2(Math.sin(from), Math.cos(from))) < 0.2, `in its stretch ${n}`);
    }
  }
}
// as much of each as a lap had when it was all placed at once
const about = { grass: 292000, lupin: 6400, daisy: 6300, pebble: 10000 };
for (const [kind, n] of Object.entries(about)) near(count[kind], n, 0.25 * n, `${kind} a lap`);
near(count.grass, about.grass, 0.03 * about.grass, 'grass a lap');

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

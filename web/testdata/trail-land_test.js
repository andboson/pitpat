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

// The small items of a stretch are the same on every lap and walk, and no other stretch has them.
const stretches = LENGTH_M / STRETCH_M;
assert.ok(Number.isInteger(stretches), 'stretches close the lap');
assert.deepStrictEqual(smalls(3), smalls(3), 'the same on another walk');
assert.notDeepStrictEqual(smalls(3), smalls(4));
const made = new Map();
const tufts = (n) => Object.entries(smalls(n)).reduce((sum, [kind, list]) => sum + (kind.startsWith('grass') ? list.length : 0), 0);
let grass = 0;
for (let n = 0; n < stretches; n++) {
  grass += tufts(n);
  for (const list of Object.values(smalls(n))) {
    for (const p of list) {
      const [a, off] = lie(p.x, p.z);
      assert.ok(Math.abs(off) > 0.7 && height(p.x, p.z) > -0.2, `off the middle of the path and dry in ${n}`);
      const from = a - angle(n * STRETCH_M);
      assert.ok(Math.abs(Math.atan2(Math.sin(from), Math.cos(from))) < 0.2, `in its stretch ${n}`);
    }
  }
}
assert.ok(grass > 270000 && grass < 310000, `as much grass as before: ${grass}`);

// Only the stretches near the walker are made; those left behind are freed, and a later lap makes the same again.
let freed = 0;
const make = (n) => {
  made.set(n, (made.get(n) ?? 0) + 1);
  return n;
};
const live = new Map();
const [behind, ahead] = [16, 50];
const check = (s) => {
  tend(live, s, behind, ahead, make, () => freed++);
  for (let m = s - behind + STRETCH_M; m < s + ahead - STRETCH_M; m += STRETCH_M / 2) {
    const n = Math.floor((((m % LENGTH_M) + LENGTH_M) % LENGTH_M) / STRETCH_M);
    assert.ok(live.has(n), `nothing missing at ${m}, walker at ${s}`);
  }
  assert.ok(live.size <= (behind + ahead) / STRETCH_M + 1, `${live.size} live at ${s}`);
};
check(0);
assert.equal(made.size, live.size, 'at the start only the near ones');
assert.ok(live.size < 10);
for (let s = 0; s < 3 * LENGTH_M; s += 20 / 60) check(s);
assert.equal(made.size, stretches);
assert.ok([...made.values()].every((times) => times >= 3 && times <= 4), 'once a lap');
check(3 * LENGTH_M + 437); // the page was in the background
assert.equal([...made.values()].reduce((a, b) => a + b) - freed, live.size, 'all others freed');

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

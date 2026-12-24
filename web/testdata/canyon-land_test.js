import assert from 'node:assert/strict';

const near = (a, b, d, what) => assert.ok(Math.abs(a - b) < d, `${what}: ${a} and ${b}`);
const heading = (s) => {
  const [x, z] = along(s);
  const [ax, az] = along(s + 1);
  return Math.atan2(ax - x, z - az); // clockwise from -z
};

let turned = 0;
let narrow = 1e9;
let wide = 0;
let lowRim = 1e9;
for (let s = 0; s <= LENGTH_M; s++) { // the last meter goes over the start
  const [x, z] = along(s);
  const [ax, az] = along(s + 1);
  near(Math.hypot(ax - x, az - z), 1, 0.02, `a meter is a meter at ${s}`);
  near(ground(x, z), 0, 0.3, `the path is on the flat floor at ${s}`);

  const a = angle(s);
  const w = width(a);
  narrow = Math.min(narrow, w);
  wide = Math.max(wide, w);
  lowRim = Math.min(lowRim, rim(a));
  // the wall rises from the floor's edge to the rim, and the plateau runs past it
  const [mx, mz] = at(a, w + 3.5);
  assert.ok(ground(mx, mz) > rim(a) * 0.3, `the wall stands at ${s}`);
  const [px, pz] = at(a, w + 12);
  near(ground(px, pz), rim(a), 1.3, `the plateau is past the wall at ${s}`);
  // and the ground does not step where the floor meets the wall
  const [f1x, f1z] = at(a, w - 0.25);
  const [f2x, f2z] = at(a, w + 0.25);
  near(ground(f2x, f2z), ground(f1x, f1z), 0.15, `no step at the wall's foot at ${s}`);

  const bend = Math.atan2(Math.sin(heading(s + 1) - heading(s)), Math.cos(heading(s + 1) - heading(s)));
  near(bend, 0, 0.06, `no kink at ${s}`);
  if (s < LENGTH_M) turned += bend;
}
near(turned, 2 * Math.PI, 0.01, 'a lap goes round once');
assert.ok(narrow < 6, `the canyon is narrow in places: ${narrow}`);
assert.ok(wide > 25, `the canyon opens wide once: ${wide}`);
assert.ok(lowRim < 5, `the rim is low at the opening: ${lowRim}`);

for (const s of [0, 0.3, 417.25, LENGTH_M - 0.1]) {
  for (const laps of [1, 2]) {
    along(s + laps * LENGTH_M).forEach((v, k) => near(v, along(s)[k], 1e-6, `lap ${laps} at ${s}`));
  }
}

// The plants stand on the floor or the plateau, and the trail is the same on every walk.
const grown = plants();
assert.deepEqual(grown, plants(), 'the trail is the same on every walk');
assert.ok(grown.length > 300, `the canyon has plants: ${grown.length}`);
for (const p of grown) {
  assert.ok(p.s >= 0 && p.s < LENGTH_M, `a plant is on the lap: ${p.s}`);
  assert.ok(Math.abs(p.off) < width(angle(p.s)) + 21, `a plant is on the land: ${p.off} at ${p.s}`);
  assert.ok(Number.isFinite(p.x) && Number.isFinite(p.z), `a plant stands somewhere: ${p.x}, ${p.z} at ${p.s}`);
  assert.ok(Number.isFinite(ground(p.x, p.z)), `a plant's ground is a number at ${p.s}`);
  if (p.kind === 'boulder') assert.ok(Math.abs(p.off) >= PATH_M + p.size, `a boulder keeps off the path: ${p.off} at ${p.s}`);
}

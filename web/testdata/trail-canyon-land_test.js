import assert from 'node:assert/strict';

const near = (a, b, d, what) => assert.ok(Math.abs(a - b) < d, `${what}: ${a} and ${b}`);
const dir = (s) => {
  const [x, z] = along(s);
  const [ax, az] = along(s + 1);
  return Math.atan2(ax - x, z - az);
};

// A lap is a lap: it closes on itself, a meter is a meter, the path has no kink and no step, and it goes once round.
let turned = 0;
for (let s = 0; s < LENGTH_M; s++) {
  const [x, z] = along(s);
  const [ax, az] = along(s + 1);
  near(Math.hypot(ax - x, az - z), 1, 0.02, `a meter is a meter at ${s}`);
  near(ground(x, z), pathY(s), 0.2, `the path is flat sand at ${s}`);
  const bend = Math.atan2(Math.sin(dir(s + 1) - dir(s)), Math.cos(dir(s + 1) - dir(s)));
  near(bend, 0, 0.12, `no kink at ${s}`);
  turned += bend;
}
near(turned, Math.PI * 2, 0.05, 'the lap goes once round');
near(Math.hypot(along(LENGTH_M)[0] - along(0)[0], along(LENGTH_M)[1] - along(0)[1]), 0, 1e-6, 'the lap closes');

// The walls: narrow in places, wide in others, and low and far around the wide view, where the mesas show.
let minW = Infinity;
let maxW = 0;
for (let s = 0; s < LENGTH_M; s += 5) {
  minW = Math.min(minW, wallOff(s));
  maxW = Math.max(maxW, wallOff(s));
}
assert.ok(minW < 6, `narrow in places: ${minW}`);
assert.ok(maxW > 20, `wide in places: ${maxW}`);
assert.ok(wallOff(330) > 45 && wallHigh(330) < 4, 'the wide view opens');
{
  const [x, z] = beside(100, wallOff(100) + 2);
  assert.ok(ground(x, z) > pathY(100) + 2, 'the wall rises where it stands');
  const [ox, oz] = beside(100, wallOff(100) + 30);
  assert.ok(ground(ox, oz) < pathY(100) + 3, 'the land falls away outside the wall');
  const [sx, sz] = beside(100, 0.5);
  assert.ok(ground(sx, sz) < pathY(100) + 0.3, 'the path stays open');
}

// nearest finds the place a thing is at, for places off the path as well as on it.
for (let s = 0; s < LENGTH_M; s += 37) {
  for (const off of [1, 5, Math.max(2, wallOff(s) - 1)]) {
    const [s2, d] = nearest(...beside(s, off));
    near((((s2 - s) % LENGTH_M) + LENGTH_M * 1.5) % LENGTH_M - LENGTH_M / 2, 0, 1.5, `nearest finds s at ${s}, ${off} off`);
    near(d, off, 0.6, `nearest finds the distance at ${s}, ${off} off`);
  }
}

// The trail is the same on every walk, and tend keeps only the pieces near the walker.
assert.deepEqual(plant(), plant(), 'the plants are the same on every walk');
assert.deepEqual(smalls(7), smalls(7), 'the smalls are the same on every walk');
{
  const { trees, rocks } = plant();
  assert.ok(trees.length > 100 && rocks.length > 30, `the lap has plants: ${trees.length} trees, ${rocks.length} rocks`);
  const live = new Map();
  for (let s = 0; s <= 300; s += 4) tend(live, s, 16, 68, 8, smalls, () => {});
  assert.ok(live.size > 0 && live.size < 60, `tend keeps few pieces: ${live.size}`);
}

// The eyes follow the path's slope, and turn goes the short way round.
{
  const v = view(100);
  near(v.pitch, -0.035 + 0.6 * Math.atan((pathY(104) - pathY(96)) / 8), 1e-9, 'the eyes follow the slope');
  near(view(100).turn, 0, 1e-9, 'the eyes go forward');
  near(turn(null, 1, 0.5), 1, 1e-9, 'the first heading is the way');
  near(turn(0, Math.PI, 0.5), Math.PI / 2, 1e-9, 'the short way round');
}

// The lizards bask beside the path and dart elsewhere when startled, the same spot every time.
{
  const liz = lizards();
  assert.equal(liz.length, 9, 'lizards bask all round the lap');
  for (const l of liz) {
    const first = dartSpot(l, 1);
    assert.deepEqual(first, dartSpot(l, 1), 'a dart is the same every time');
    assert.notDeepEqual(first, dartSpot(l, 2), 'each startle goes elsewhere');
    assert.ok(Math.hypot(first.x - l.x, first.z - l.z) > 3, 'a dart leaves the path');
  }
}
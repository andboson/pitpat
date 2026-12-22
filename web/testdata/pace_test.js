
import assert from 'node:assert/strict';

assert.equal(keepUp(5, 5, 0, 1, 1), 5, 'a stopped belt holds the view still');
assert.equal(keepUp(5, 50, 3, 1, 0.016), 50, 'back from the background: catches up at once');
let m = 0;
for (let t = 0; t < 60; t += 0.02) { // a minute at 3.6 km/h, counted in whole meters
  const next = keepUp(m, Math.floor(t), 3.6, 1, 0.02);
  assert.ok(next >= m && next <= Math.floor(t) + 1, `at ${t} s: ${next}`);
  m = next;
}
assert.ok(Math.abs(m - 60) < 1.5, `${m} m after a minute`);

const run = (level, ms, seconds) => {
  let got;
  for (let t = 0; t < seconds * 1000; t += ms) got = level(ms);
  return got;
};
assert.equal(run(watch(3), 33, 30), 0, '30 FPS is fast enough');
const slow = watch(3);
assert.equal(run(slow, 200, 3), 0, 'the first frames do not count');
assert.equal(run(slow, 200, 30), 3, 'a slow chip gets the least');
assert.equal(run(slow, 16, 30), 3, 'and the picture stays as it is');

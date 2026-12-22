
import assert from 'node:assert/strict';

for (let s = 0; s <= LENGTH_M; s++) {
  const [x, z] = along(s);
  const [ax, az] = along(s + 1);
  assert.ok(Math.abs(Math.hypot(ax - x, az - z) - 1) < 0.02, `a meter is a meter at ${s}`);
  assert.ok(Math.abs(x - pathX(z)) < 0.05, `on the path at ${s}`);
  assert.ok(height(x, z) > 0.4, `dry at ${s}`);
  assert.ok(Math.abs(height(ax, az) - height(x, z)) < 0.15, `no step at ${s}`);
  assert.ok(shoreM(z) > PATH_M + 1, `the water keeps off the path at ${s}`);
  assert.ok(height(pathX(z) + shoreM(z) + 20, z) < 0, `the lake is beside it at ${s}`);
}

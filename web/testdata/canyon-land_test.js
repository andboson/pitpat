import assert from 'node:assert/strict';
import { along, COLUMNS, footM, height, LENGTH_M, lie, open, PATH_M, plant, ROWS, steep, topM, view } from './canyon-land.js';

const near = (a, b, d, what) => assert.ok(Math.abs(a - b) < d, `${what}: ${a} and ${b}`);

let narrowest = Infinity;
for (let s = 0; s <= LENGTH_M; s++) { // the last meter goes over the start
  const [x, z] = along(s);
  const [ax, az] = along(s + 1);
  near(Math.hypot(ax - x, az - z), 1, 0.02, `a meter is a meter at ${s}`);
  near(height(ax, az), height(x, z), 0.1, `no step at ${s}`);
  // the walls keep off the path, ribs and all
  const [rx, rz] = [z - az, ax - x]; // the walker's right
  for (const off of [-PATH_M, PATH_M]) near(height(x + rx * off, z + rz * off), height(x, z), 0.35, `path is flat at ${s}`);
  narrowest = Math.min(narrowest, footM(s, -1) + footM(s, 1));
}
assert.ok(narrowest < 8, `narrow in places: ${narrowest}`);
assert.ok(open(675) === 1 && topM(675, -1) < 2 && footM(675, -1) > 18, 'it opens to a wide view');
assert.ok(topM(200, -1) > 8 && topM(200, 1) > 8, 'walls on both sides elsewhere');
assert.ok(view(675).turn > 0.5 && view(200).turn === 0, 'the eyes turn to the view');
near(footM(0, 1), footM(LENGTH_M, 1), 1e-6, 'the lap closes');

assert.ok(COLUMNS.every((c, i) => !i || c > COLUMNS[i - 1]), 'columns in order');
assert.ok(ROWS.at(-1) < LENGTH_M && ROWS.at(-1) > LENGTH_M - 1, 'rows cover the lap once');

const lists = plant();
for (const [name, list] of Object.entries(lists)) {
  assert.ok(list.length > (name === 'lizards' ? 25 : 100), `enough ${name}`);
  for (const p of list) {
    assert.ok(Number.isFinite(p.x) && Number.isFinite(p.z), `${name} are somewhere`);
    const clear = name === 'boulders' ? 0.6 * p.size : 0;
    assert.ok(Math.abs(lie(p.x, p.z)[1]) > PATH_M + clear, `${p.kind} keeps off the path`);
    assert.ok(steep(p.x, p.z) <= 0.6, `${p.kind} isn't stuck to a wall`);
  }
}
for (const p of lists.lizards) {
  assert.ok(Math.abs(lie(p.x, p.z)[1]) < PATH_M + 0.8, 'lizards are by the path');
  for (const b of lists.boulders) assert.ok(Math.hypot(b.x - p.x, b.z - p.z) > 0.6 * b.size, 'no lizard is under a boulder');
}
assert.deepEqual(plant(), lists, 'the same on every walk');

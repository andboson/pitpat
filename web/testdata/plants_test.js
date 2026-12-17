// Appended to static/plants.js and run by node: see Test_plantTile_growsByTheMap.
import assert from 'node:assert/strict';

const step = { lon: 0.00096, lat: 0.0006 }; // the world's tiles
const [i, j] = [10, 85841];
const eastM = 111195 * Math.cos((j * step.lat * Math.PI) / 180);
const [W, H] = [step.lon * eastM, step.lat * 111195]; // the tile in meters, about 67 a side

// The point east and north meters from the tile's south-west corner, and back.
const at = (x, y) => ({ lon: i * step.lon + x / eastM, lat: j * step.lat + y / 111195 });
const xy = (p) => [(p.lon - i * step.lon) * eastM, (p.lat - j * step.lat) * 111195];

const ring = (x0, y0, x1, y1) => [at(x0, y0), at(x1, y0), at(x1, y1), at(x0, y1), at(x0, y0)];
const area = (kind, r, extra) => boxed(r, { kind, rings: [r], ...extra });
const way = (...points) => boxed(points, { points });
const house = (r) => boxed(r, { rings: [r] });
const tree = (points, leaf) => boxed(points, { points, leaf });
const all = ring(-100, -100, 200, 200);

const data = (d) => ({ areas: [], lines: [], buildings: [], trees: [], ...d });
const grown = (d) => plantTile(i, j, step, data(d));
const isTree = (p) => !['grass', 'bush'].includes(p.type);
const count = (plants, type) => plants.filter((p) => p.type === type).length;
const trees = (plants) => plants.filter(isTree);
const species = (plants) => [...new Set(trees(plants).map((p) => p.type))].sort();

const path = way(at(-20, 30), at(90, 30)); // west to east across the tile
const fromPath = (p) => Math.abs(xy(p)[1] - 30);

// Woods are dense, parks scattered, other ground has no trees; a lawn mapped on its park is still the park's.
const wood = grown({ areas: [area('forest', all)], lines: [path] });
const park = grown({ areas: [area('grass', all, { growth: 'park' }), area('grass', ring(-50, -50, 150, 150))] });
assert.ok(trees(wood).length > 60, `wood: ${trees(wood).length} trees`);
assert.ok(trees(park).length > 2 && trees(park).length < 25, `park: ${trees(park).length} trees`);
assert.equal(trees(grown({ lines: [path] })).length, 0);
assert.equal(trees(grown({ areas: [area('grass', all)] })).length, 0);

// Species: all four where the map doesn't say, else the matching ones.
assert.deepEqual(species(wood), ['fir', 'oak', 'pine', 'poplar']);
assert.deepEqual(species(grown({ areas: [area('forest', all, { leaf: 'needleleaved' })] })), ['fir', 'pine']);
assert.deepEqual(species(grown({ areas: [area('forest', all, { leaf: 'broadleaved' })] })), ['oak', 'poplar']);
assert.ok(new Set(trees(wood).map((p) => p.size.toFixed(1))).size > 3, 'sizes vary');

// Grass and bushes line the paths through unmapped and green ground, bushes thicker in woods and scrub.
for (const areas of [[], [area('grass', all)], [area('forest', all)], [area('grass', all, { growth: 'scrub' })]]) {
  const under = grown({ areas, lines: [path] }).filter((p) => !isTree(p));
  assert.ok(count(under, 'grass') > 100 && count(under, 'bush') > 0, `${areas.length}: ${under.length}`);
  assert.ok(under.every((p) => fromPath(p) < 9.1), 'only along the path');
}
assert.equal(grown({ areas: [area('grass', all)] }).length, 0, 'no path, no undergrowth');
assert.ok(count(grown({ areas: [area('grass', all, { growth: 'scrub' })], lines: [path] }), 'bush')
  > 2 * count(grown({ lines: [path] }), 'bush'));
assert.equal(grown({ areas: [area('grass', all), area('grass', all, { growth: 'pitch' })], lines: [path] }).length, 0);

// Nothing on a way, in a building, on water or on paved ground.
assert.ok(wood.every((p) => fromPath(p) >= 2), 'clear of the way');
const block = ring(10, 10, 50, 50);
const built = grown({ areas: [area('forest', all)], lines: [path], buildings: [house(block)] });
assert.ok(built.every((p) => !(xy(p)[0] > 10 && xy(p)[0] < 50 && xy(p)[1] > 10 && xy(p)[1] < 50)), 'clear of the house');
assert.ok(built.length > 0);
for (const kind of ['water', 'paved']) {
  const areas = [area('forest', all), area(kind, all)];
  assert.equal(grown({ areas, lines: [path], trees: [tree([at(20, 50)])] }).length, 0, kind);
}

// A mapped tree and a tree row stand where mapped, streets included, unless on a way or in a house.
const mapped = [tree([at(20, 50)], 'needleleaved'), tree([at(5, 10), at(45, 10)]), tree([at(30, 31)])];
const street = trees(grown({ lines: [path], trees: mapped }));
assert.deepEqual(street.map((p) => xy(p).map(Math.round)).sort((a, b) => a[0] - b[0]),
  [[5, 10], [13, 10], [20, 50], [21, 10], [29, 10], [37, 10], [45, 10]]);
assert.ok(['fir', 'pine'].includes(street.find((p) => Math.round(xy(p)[1]) === 50).type));
assert.equal(trees(grown({ trees: mapped, buildings: [house(all)] })).length, 0);
assert.equal(trees(grown({ trees: [tree([at(W + 5, H / 2)])] })).length, 0, "another tile's");

// A row is spaced by its length, not by how many vertices draw it, and a tree mapped on it is drawn once.
const spots = (plants) => trees(plants).map((p) => xy(p).map(Math.round)).sort((a, b) => a[0] - b[0]);
const dense = tree(Array.from({ length: 21 }, (_, k) => at(5 + 2 * k, 10)));
const spaced = [5, 13, 21, 29, 37, 45].map((x) => [x, 10]);
assert.deepEqual(spots(grown({ trees: [dense] })), spaced);
assert.deepEqual(spots(grown({ trees: [dense, tree([at(23, 10)])] })), spaced.map((s) => (s[0] === 21 ? [23, 10] : s)));
// and across the edge of a tile, each of its trees is on one side only
const column = tree([at(20, H - 20), at(20, H + 20)]);
const both = [j, j + 1].flatMap((v) => plantTile(i, v, step, data({ trees: [column] })));
assert.deepEqual(both.map((p) => Math.round(xy(p)[1] - H)).sort((a, b) => a - b), [-20, -12, -4, 4, 12, 20]);

// The same plants on every visit: nothing but the tile and the data there decides them.
const here = { areas: [area('forest', all)], lines: [path, way(at(30, -20), at(30, 90))] };
const again = grown({
  areas: [area('water', ring(5000, 5000, 5100, 5100)), ...here.areas],
  lines: [way(at(5000, 0), at(5100, 0)), ...here.lines.toReversed()],
});
assert.deepEqual(again, grown(here));
// and what arrives later takes plants away without moving the others
const later = grown({ ...here, buildings: [house(block)] });
const known = new Set(grown(here).map((p) => JSON.stringify(p)));
assert.ok(later.length < known.size && later.every((p) => known.has(JSON.stringify(p))));

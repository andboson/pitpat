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
const isTree = (p) => !['grass', 'bush', 'lamp'].includes(p.type);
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

// Nothing lines a bridge, and no tree grows through its deck.
const deck = boxed(path.points, { points: path.points, bridge: 'yes', widthM: 8 });
assert.equal(grown({ lines: [deck] }).length, 0, 'no grass below a bridge');
const beside = grown({ areas: [area('forest', all)], lines: [deck] });
assert.ok(trees(beside).length > 40 && trees(beside).every((p) => fromPath(p) >= 6), 'trees clear of the deck');
assert.equal(grown({ lines: [deck], trees: [tree([at(30, 34)])] }).length, 0, 'a mapped tree under it too');

// Grass and bushes of the way up to a bridge stop at its deck.
const [ramp, over] = [way(at(-20, 30), at(20, 30)), boxed([at(20, 30), at(90, 30)], { points: [at(20, 30), at(90, 30)], bridge: 'yes', widthM: 8 })];
const up = grown({ areas: [area('forest', all)], lines: [ramp, over] }).filter((p) => !isTree(p));
for (const [type, room] of [['grass', 4.5], ['bush', 4.9]]) {
  const own = up.filter((p) => p.type === type);
  assert.ok(own.some((p) => xy(p)[0] < 15), `${type} along the way up`);
  assert.ok(own.every((p) => xy(p)[0] <= 20 || fromPath(p) >= room), `no ${type} through the deck`);
}
assert.ok(up.some((p) => p.type === 'grass' && xy(p)[0] > 21), 'beside its start the way up is still lined');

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
assert.ok(count(grown({ areas: [area('forest', all)], lines: [path] }), 'bush')
  > 2 * count(grown({ lines: [path] }), 'bush'), 'thicker in woods');
// a pitch mapped in a park has no trees either
const lawnPark = area('grass', all, { growth: 'park' });
assert.equal(grown({ areas: [lawnPark, area('grass', all, { growth: 'pitch' })] }).length, 0);

// Water, lawns and scrub count by what is drawn on top; a pitch counts wherever it lies.
const lawn = area('grass', all);
assert.equal(trees(grown({ areas: [area('forest', all), lawn] })).length, 0, 'a clearing');
assert.equal(count(grown({ areas: [area('grass', all, { growth: 'scrub' }), lawn], lines: [path] }), 'bush'),
  count(grown({ lines: [path] }), 'bush'), 'a lawn in scrub');
assert.equal(grown({ areas: [area('grass', all, { growth: 'pitch' }), lawn], lines: [path] }).length, 0);

// Plants of a kind are not copies of each other, and tiles don't repeat one another.
for (const field of ['size', 'turn', 'tint']) {
  for (const plants of [trees(wood), wood.filter((p) => !isTree(p))]) {
    assert.ok(new Set(plants.map((p) => p[field])).size > 20, `${field} varies`);
  }
}
const open = { areas: [area('forest', ring(-500, -500, 500, 500))], lines: [way(at(-500, 30), at(500, 30)), way(at(-500, H + 30), at(500, H + 30))] };
const offsets = (di, dj) => plantTile(i + di, j + dj, step, data(open))
  .map((p) => `${p.type === 'grass' || p.type === 'bush'} ${p.turn}`);
for (const next of [offsets(1, 0), offsets(0, 1)]) {
  for (const under of ['true', 'false']) {
    const here = new Set(offsets(0, 0).filter((o) => o.startsWith(under)));
    assert.ok(next.filter((o) => here.has(o)).length < here.size / 2, 'another tile, other plants');
  }
}

// What lies just across an edge of the tile still counts: a way there is lined with plants on this side.
for (const line of [way(at(-20, -5), at(90, -5)), way(at(-20, H + 5), at(90, H + 5)),
  way(at(-5, -20), at(-5, 90)), way(at(W + 5, -20), at(W + 5, 90))]) {
  assert.ok(grown({ lines: [line] }).length > 10, JSON.stringify(line.points.map(xy)));
}

// A way ends where it ends, and a vertex mapped twice changes nothing.
const stub = grown({ areas: [area('forest', all)], lines: [way(at(25, 30), at(40, 30))] });
assert.ok(stub.length > 0 && stub.filter((p) => !isTree(p)).every((p) => xy(p)[0] > 15.9 && xy(p)[0] < 49.1));
assert.deepEqual(grown({ areas: [area('forest', all)], lines: [way(at(-20, 30), at(20, 30), at(20, 30), at(90, 30))] }),
  grown({ areas: [area('forest', all)], lines: [way(at(-20, 30), at(20, 30), at(90, 30))] }));

// Each plant keeps its own distance from the way, and tall grass stays closer to it than bushes.
const thick = grown({ areas: [area('forest', all)], lines: [path] });
const nearest = (plants) => Math.min(...plants.map(fromPath));
const farthest = (plants) => Math.max(...plants.map(fromPath));
const only = (plants, type) => plants.filter((p) => p.type === type);
assert.ok(nearest(trees(thick)) >= 2.3, 'trees clear of the way');
assert.ok(nearest(only(thick, 'bush')) >= 2.4, 'bushes clear of the way');
assert.ok(farthest(only(thick, 'grass')) <= 6, 'grass by the way');
assert.ok(farthest(only(thick, 'bush')) > 6, 'bushes further out');

// Nothing on a way, in a building, on water or on paved ground.
assert.ok(wood.every((p) => fromPath(p) >= 2), 'clear of the way');
const block = ring(10, 10, 50, 50);
const built = grown({ areas: [area('forest', all)], lines: [path], buildings: [house(block)] });
assert.ok(built.every((p) => !(xy(p)[0] > 10 && xy(p)[0] < 50 && xy(p)[1] > 10 && xy(p)[1] < 50)), 'clear of the house');
assert.ok(built.length > 0);
// nor right against its walls, each plant at its own distance
const walls = block.slice(1).map((b, k) => [...xy(block[k]), ...xy(b)]);
for (const [plants, clear] of [[trees(built), 1], [only(built, 'bush'), 0.8], [only(built, 'grass'), 0.4]]) {
  assert.ok(plants.length > 0 && plants.every((p) => distance(xy(p), walls) >= clear - 1e-6), `${clear} m from walls`);
}
for (const kind of ['water', 'paved']) {
  const areas = [area('forest', all), area(kind, all)];
  assert.equal(grown({ areas, lines: [path] }).length, 0, kind);
}
// but a tree mapped on a square or a car park stands there, while none stands in water
const planted = [tree([at(20, 50)])];
assert.equal(grown({ areas: [area('forest', all), area('paved', all)], lines: [path], trees: planted }).length, 1);
assert.equal(grown({ areas: [area('forest', all), area('water', all)], lines: [path], trees: planted }).length, 0);

// A mapped tree and a tree row stand where mapped, streets included, unless on a way or in a house.
const mapped = [tree([at(20, 50)], 'needleleaved'), tree([at(5, 10), at(45, 10)]), tree([at(30, 31)])];
const street = trees(grown({ lines: [path], trees: mapped }));
assert.deepEqual(street.map((p) => xy(p).map(Math.round)).sort((a, b) => a[0] - b[0]),
  [[5, 10], [13, 10], [20, 50], [21, 10], [29, 10], [37, 10], [45, 10]]);
assert.ok(['fir', 'pine'].includes(street.find((p) => Math.round(xy(p)[1]) === 50).type));
assert.equal(trees(grown({ trees: mapped, buildings: [house(all)] })).length, 0);
assert.equal(trees(grown({ trees: [tree([at(W + 5, H / 2)])] })).length, 0, "another tile's");

// An untagged mapped tree matches the leaf type of its area.
const stand = [tree([at(5, 10), at(45, 10)]), tree([at(20, 50)])];
for (const [leaf, kinds] of [['needleleaved', ['fir', 'pine']], ['broadleaved', ['oak', 'poplar']]]) {
  const got = trees(grown({ areas: [area('grass', all, { leaf })], trees: stand }));
  assert.equal(got.length, 7);
  assert.ok(got.every((p) => kinds.includes(p.type)), leaf);
}

// Its own leaf type comes first, else that of the last area there that has one.
const leafy = (...leaves) => leaves.map((leaf) => area('grass', all, { leaf }));
const fir = (d) => trees(grown(d)).map((p) => ['fir', 'pine'].includes(p.type));
assert.deepEqual(fir({ areas: leafy('broadleaved'), trees: [tree([at(5, 10), at(45, 10)], 'needleleaved')] }),
  Array(6).fill(true));
for (const areas of [leafy('broadleaved', 'needleleaved'), leafy('needleleaved', '')]) {
  assert.deepEqual(fir({ areas, trees: stand }), Array(7).fill(true));
}
// and a mapped tree looks the same every time; a row shorter than the spacing has one at each end
assert.deepEqual(grown({ trees: stand }), grown({ trees: stand }));
assert.equal(trees(grown({ trees: [tree([at(20, 20), at(23, 20)])] })).length, 2);

// A grass pitch has no mapped trees struck from it, and mapped trees are not copies of each other.
assert.equal(trees(grown({ areas: [area('grass', all, { growth: 'pitch' })], trees: stand })).length, 7);
for (const field of ['size', 'turn', 'tint']) {
  assert.equal(new Set(trees(grown({ trees: stand })).map((p) => p[field])).size, 7, `mapped ${field} varies`);
}

// A closed row has one tree where it starts and ends.
const loop = trees(grown({ trees: [tree(ring(10, 10, 26, 26))] }));
assert.equal(loop.length, 8);
assert.equal(new Set(loop.map((p) => xy(p).map(Math.round).join())).size, 8);

// Far north, where a degree of longitude is short, a way just across the east or west edge still counts.
const north = 116667; // the row of tiles at 70 degrees
const short = 111195 * Math.cos((north * step.lat * Math.PI) / 180);
for (const x of [-8, step.lon * short + 8]) {
  const beyond = [-20, 90].map((y) => ({ lon: i * step.lon + x / short, lat: north * step.lat + y / 111195 }));
  assert.ok(plantTile(i, north, step, data({ lines: [way(...beyond)] })).length > 0, `${x} m east`);
}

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

// The widest deck keeps the trees off, though its line runs well outside the tile.
const forest = area('forest', all);
const wide = (x) => boxed([at(x, -100), at(x, 200)], { points: [at(x, -100), at(x, 200)], bridge: 'yes', widthM: 30 });
const nearEdge = (plants) => trees(plants).filter((p) => xy(p)[0] < 3);
assert.ok(nearEdge(grown({ areas: [forest] })).length > 0, 'trees there without it');
assert.equal(nearEdge(grown({ areas: [forest], lines: [wide(-14)] })).length, 0, 'none through its edge');
assert.equal(grown({ lines: [wide(-14)], trees: [tree([at(1, 30)])] }).length, 0, 'a mapped one neither');

// Paved streets in a built-up place have lamps on one side and trees on the other, each owned by one tile, and none
// where it is not built up, on a bridge, or on an unpaved way.
const paving = boxed(path.points, { points: path.points, paved: true });
const lit = grown({ lines: [paving], areas: [area('urban', all)] });
const lamps = lit.filter((p) => p.type === 'lamp');
assert.ok(lamps.length >= 2 && count(lit, 'oak') > lamps.length, `street: ${lamps.length} lamps, ${count(lit, 'oak')} trees`);
assert.ok(lamps.every((p) => Math.abs(fromPath(p) - 2.4) < 0.1), 'lamps stand beside the way');
assert.ok(lamps.every((p) => Math.abs(Math.sin(p.turn) * Math.sign(xy(p)[1] - 30) + 1) < 1e-6), 'arms reach over the way');
assert.equal(count(grown({ lines: [paving] }), 'lamp'), 0, 'not in the country');
assert.equal(grown({ lines: [path], areas: [area('urban', all)] }).length, 0, 'not along an unpaved way');
assert.equal(grown({ lines: [{ ...paving, bridge: 'yes', widthM: 8 }], areas: [area('urban', all)] }).length, 0);

// Street trees are mostly palms in the warm south (here about 38 degrees north), oaks further north.
const south = 63333;
const eastS = 111195 * Math.cos((south * step.lat * Math.PI) / 180);
const atS = (x, y) => ({ lon: i * step.lon + x / eastS, lat: south * step.lat + y / 111195 });
const lineS = [atS(-20, 30), atS(90, 30)];
const [sw, ne] = [atS(-100, -100), atS(200, 200)];
const townS = boxed([sw, ne], { kind: 'urban', rings: [[sw, { lat: sw.lat, lon: ne.lon }, ne, { lat: ne.lat, lon: sw.lon }, sw]] });
const warm = plantTile(i, south, step, data({ lines: [boxed(lineS, { points: lineS, paved: true })], areas: [townS] }));
assert.ok(count(warm, 'palm') > 0 && count(warm, 'palm') > count(warm, 'oak'), `palms: ${count(warm, 'palm')}, oaks: ${count(warm, 'oak')}`);
assert.equal(count(lit, 'palm'), 0, 'none at 51 degrees north');

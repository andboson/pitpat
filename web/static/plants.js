// What grows on a tile of the Generated world's ground, and where. It depends only on the tile's place in the world
// grid and the map data there, so a place has the same plants on every visit, wherever the walk started.

const M_PER_DEG = 111195;
const TREE_CELLS = 10; // grid cells along a side of a tile that each may hold a tree
const UNDER_CELLS = 44; // and grass or a bush
const ROW_M = 8; // between the trees of a mapped row
// Street furniture along the paved ways of built-up places: a lamp every LAMP_M on one side, a tree every STREET_TREE_M
// on the other, each this far from the way's line.
const LAMP_M = 30;
const STREET_TREE_M = 14;
const LAMP_OFF_M = 2.4;
const STREET_TREE_OFF_M = 3.2;
const PALM_LAT = 40; // street trees are mostly palms this near the equator (degrees), as round the Mediterranean
const PALM_SHARE = 0.85;
// How close to a way's line (ways are drawn 3 m wide) and to a wall each plant may stand.
const FROM_WAY_M = { tree: 2.3, bush: 2.4, grass: 2 };
const FROM_WALL_M = { tree: 1, bush: 0.8, grass: 0.4 };
// and to the edge of a bridge's deck
const DECK_M = { tree: 2, bush: 0.9, grass: 0.5 };
const GRASS_M = 6; // tall grass lines a way this far from its line
const BUSH_M = 9;
const TREE_SHARE = { wood: 0.85, park: 0.09 }; // of the tree cells that have one
const SPECIES = { broadleaved: ['oak', 'poplar'], needleleaved: ['fir', 'pine'], '': ['oak', 'poplar', 'fir', 'pine'] };

// A feature with its bounding box, to find the tiles it shows on.
export function boxed(points, extra) {
  const box = { ...extra, size: points.length, south: 90, north: -90, west: 180, east: -180 };
  for (const p of points) { // not Math.min(...), which a long outline overflows
    box.south = Math.min(box.south, p.lat);
    box.north = Math.max(box.north, p.lat);
    box.west = Math.min(box.west, p.lon);
    box.east = Math.max(box.east, p.lon);
  }
  return box;
}

// A small seeded random number generator (mulberry32), seeded by the integers given.
function random(...seed) {
  let a = seed.reduce((h, v) => Math.imul(h ^ v, 0x5bd1e995) ^ (h >>> 13), 0x2545f491);
  return () => {
    a = (a + 0x6d2b79f5) | 0;
    let t = Math.imul(a ^ (a >>> 15), 1 | a);
    t = (t + Math.imul(t ^ (t >>> 7), 61 | t)) ^ t;
    return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
  };
}

// Whether p is within an odd number of the rings these edges [ax, ay, bx, by] are of. Edges wholly above or below p
// may be left out.
function inside([x, y], edges) {
  let within = false;
  for (const [ax, ay, bx, by] of edges) {
    if ((ay > y) !== (by > y) && x < ax + ((bx - ax) * (y - ay)) / (by - ay)) within = !within;
  }
  return within;
}

// From p to the nearest of the segments [ax, ay, bx, by].
function distance([x, y], segments) {
  let near = Infinity;
  for (const [ax, ay, bx, by] of segments) {
    const dx = bx - ax;
    const dy = by - ay;
    const t = Math.max(0, Math.min(1, ((x - ax) * dx + (y - ay) * dy) / (dx * dx + dy * dy || 1)));
    const ex = x - ax - t * dx;
    const ey = y - ay - t * dy;
    near = Math.min(near, ex * ex + ey * ey); // not Math.hypot, which is slow, and this runs most
  }
  return Math.sqrt(near);
}

// Where the trees of a mapped row stand: evenly along its whole length, about gap apart. Measured from the row
// alone, so every tile it crosses finds the same ones. Each stem also has the unit direction the row runs, in meters
// east and north.
function rowStems(points, gap = ROW_M) {
  const east = M_PER_DEG * Math.cos((points[0].lat * Math.PI) / 180);
  const legs = points.slice(1).map((b, k) => {
    const a = points[k];
    return { a, b, long: Math.hypot((b.lon - a.lon) * east, (b.lat - a.lat) * M_PER_DEG) };
  });
  const total = legs.reduce((sum, leg) => sum + leg.long, 0);
  const n = Math.max(1, Math.round(total / gap));
  let k = 0;
  let before = 0; // the length of the legs passed
  const [first, last] = [points[0], points[points.length - 1]];
  const closed = first.lat === last.lat && first.lon === last.lon; // it ends on its first tree
  return Array.from({ length: closed ? n : n + 1 }, (_, t) => {
    const d = (total * t) / n;
    while (k < legs.length - 1 && d > before + legs[k].long) before += legs[k++].long;
    const { a, b, long } = legs[k];
    const part = long ? (d - before) / long : 0;
    const [de, dn] = [(b.lon - a.lon) * east, (b.lat - a.lat) * M_PER_DEG];
    const norm = Math.hypot(de, dn) || 1;
    return { lat: a.lat + (b.lat - a.lat) * part, lon: a.lon + (b.lon - a.lon) * part, de: de / norm, dn: dn / norm };
  });
}

// The plants of tile i, j of the grid whose tiles are step.lon by step.lat degrees. The data's features are boxed; its
// areas are in the order to draw them. Each plant is {type, lat, lon, size, turn, tint}, type being a tree species,
// "bush" or "grass".
export function plantTile(i, j, step, { areas, lines, buildings, trees }) {
  const west = i * step.lon;
  const south = j * step.lat;
  const east = M_PER_DEG * Math.cos((south * Math.PI) / 180); // meters in a degree of longitude, the same for every walk
  const width = step.lon * east;
  const height = step.lat * M_PER_DEG;
  const local = (p) => [(p.lon - west) * east, (p.lat - south) * M_PER_DEG]; // meters from the south-west corner
  const margin = (BUSH_M + 1) / M_PER_DEG;
  const side = (BUSH_M + 1) / east; // the same in degrees of longitude, which shorten towards the poles
  const onTile = (f) => f.east >= west - side && f.west <= west + step.lon + side
    && f.north >= south - margin && f.south <= south + step.lat + margin;
  const edges = (points) => points.slice(1).map((p, k) => [...local(points[k]), ...local(p)]);
  // only those level with the tile: an outline can have thousands, far from it
  const level = (all) => all.filter(([, ay, , by]) => Math.max(ay, by) > -BUSH_M && Math.min(ay, by) < height + BUSH_M);
  const segments = (points) => level(edges(points))
    .filter(([ax, , bx]) => Math.max(ax, bx) > -BUSH_M && Math.min(ax, bx) < width + BUSH_M);

  const near = lines.filter(onTile);
  // grass and bushes line the ways on the ground, not the decks over it
  const ways = near.filter((line) => !line.bridge).flatMap((line) => segments(line.points));
  // A deck reaches further than a way, up to half of the server's widest (30 m) and DECK_M.tree, so none of its legs
  // is left out for being far from the tile.
  const overhead = lines.filter((line) => line.bridge).map((line) => [line.widthM / 2, edges(line.points)]);
  // nothing grows through a deck: room is how far from its edge
  const decked = (p, room) => overhead.some(([half, legs]) => distance(p, legs) < half + room);
  const ground = areas.filter(onTile).map((a) => ({ ...a, edges: level(a.rings.flatMap(edges)) }));
  const houses = buildings.filter(onTile).map((b) => ({ edges: level(b.rings.flatMap(edges)), walls: b.rings.flatMap(segments) }));

  // What the ground at p is like: top is the area drawn there, if any.
  function at(p) {
    const here = ground.filter((a) => inside(p, a.edges));
    const top = here.at(-1);
    return {
      water: top?.kind === 'water',
      bare: ['water', 'paved', 'sand', 'urban'].includes(top?.kind),
      pitch: here.some((a) => a.growth === 'pitch'),
      wood: top?.kind === 'forest',
      park: here.some((a) => a.growth === 'park'), // lawns are often mapped on top of their park
      scrub: top?.growth === 'scrub',
      leaf: here.findLast((a) => a.leaf)?.leaf ?? '',
    };
  }

  const built = (p, type) => houses.some((h) => inside(p, h.edges) || distance(p, h.walls) < FROM_WALL_M[type]);

  const out = [];
  function grow(type, [x, y], size, turn, tint) {
    out.push({ type, lat: south + y / M_PER_DEG, lon: west + x / east, size, turn, tint });
  }
  function growTree(p, leaf, next) {
    const [kind, size, turn, tint] = [next(), next(), next(), next()];
    const species = SPECIES[leaf];
    grow(species[Math.floor(kind * species.length)], p, 0.7 + 0.6 * size, turn * 2 * Math.PI, tint);
  }

  // Every cell draws all its numbers whether or not anything grows, so data arriving later only takes plants away or
  // adds them where it is, and never reshuffles the rest.
  for (let a = 0; a < TREE_CELLS; a++) {
    for (let b = 0; b < TREE_CELLS; b++) {
      const next = random(i, j, a, b, 1);
      const p = [((a + 0.1 + 0.8 * next()) / TREE_CELLS) * width, ((b + 0.1 + 0.8 * next()) / TREE_CELLS) * height];
      const chance = next();
      if (chance >= TREE_SHARE.wood) continue;
      const g = at(p);
      const share = g.bare || g.pitch ? 0 : g.wood ? TREE_SHARE.wood : g.park ? TREE_SHARE.park : 0;
      if (chance < share && distance(p, ways) >= FROM_WAY_M.tree && !built(p, 'tree') && !decked(p, DECK_M.tree)) growTree(p, g.leaf, next);
    }
  }

  for (let a = 0; a < UNDER_CELLS; a++) {
    for (let b = 0; b < UNDER_CELLS; b++) {
      const next = random(i, j, a, b, 2);
      const p = [((a + next()) / UNDER_CELLS) * width, ((b + next()) / UNDER_CELLS) * height];
      const [chance, size, turn, tint] = [next(), next(), next(), next()];
      const d = distance(p, ways);
      if (d < FROM_WAY_M.grass || d > BUSH_M) continue;
      const g = at(p);
      if (g.bare || g.pitch) continue;
      const bushes = g.wood || g.scrub ? 0.14 : 0.03;
      let type = null;
      if (chance < bushes) type = d >= FROM_WAY_M.bush ? 'bush' : null;
      else if (d <= GRASS_M && chance < 0.8) type = 'grass';
      if (type && !built(p, type) && !decked(p, DECK_M[type])) grow(type, p, 0.7 + 0.6 * size, turn * 2 * Math.PI, tint);
    }
  }

  // Mapped trees and rows, streets included. A tree belongs to the one tile it stands on.
  const mappedTrees = trees.filter(onTile);
  const singles = mappedTrees.filter((t) => t.points.length === 1).map((t) => local(t.points[0]));
  const apart = (p) => singles.every(([x, y]) => Math.hypot(p[0] - x, p[1] - y) >= ROW_M / 2);
  for (const { points, leaf } of mappedTrees) {
    const single = points.length === 1;
    for (const stem of single ? points : rowStems(points)) {
      if (Math.floor(stem.lon / step.lon) !== i || Math.floor(stem.lat / step.lat) !== j) continue;
      const p = local(stem);
      if (!single && !apart(p)) continue; // the mapped tree there is drawn instead
      const g = at(p);
      if (g.water || distance(p, ways) < FROM_WAY_M.tree || built(p, 'tree') || decked(p, DECK_M.tree)) continue;
      growTree(p, leaf || g.leaf, random(Math.round(stem.lat * 1e6), Math.round(stem.lon * 1e6), 3));
    }
  }

  // Lamps and street trees along the paved ways where it is built up: land that is paved, urban or sand, or a building
  // within BUSH_M. Every way has its own, found from the way alone; none at its ends, where ways meet.
  const nearHouse = (p) => houses.some((h) => distance(p, h.edges) < BUSH_M);
  const streets = near.filter((line) => line.paved && !line.bridge && !line.tunnel && line.points.length > 1);
  for (const { points } of streets) {
    for (const [gap, off, side, type] of [[LAMP_M, LAMP_OFF_M, 1, 'lamp'], [STREET_TREE_M, STREET_TREE_OFF_M, -1, 'tree']]) {
      const stems = rowStems(points, gap);
      stems.slice(1, -1).forEach((stem, k) => {
        const east = M_PER_DEG * Math.cos((stem.lat * Math.PI) / 180);
        const [px, py] = [stem.lon + (-stem.dn * side * off) / east, stem.lat + (stem.de * side * off) / M_PER_DEG];
        if (Math.floor(px / step.lon) !== i || Math.floor(py / step.lat) !== j) return;
        const p = local({ lon: px, lat: py });
        const g = at(p);
        const town = ['paved', 'urban', 'sand'].some((kind) => ground.some((a) => a.kind === kind && inside(p, a.edges)));
        if (g.water || !(town || nearHouse(p)) || distance(p, ways) < 1.8 || built(p, 'tree') || decked(p, DECK_M.tree)) return;
        // a lamp's arm reaches over the way, which lies towards the line: -side times the left-hand normal
        const palm = Math.abs(stem.lat) < PALM_LAT && (k * 0.618) % 1 < PALM_SHARE;
        const kind = type === 'tree' ? (palm ? 'palm' : 'oak') : type;
        const turn = type === 'lamp' ? Math.atan2(-stem.de * side, stem.dn * side) : (k * 2.39996) % (2 * Math.PI);
        grow(kind, p, type === 'lamp' ? 1 : 0.8 + 0.3 * ((k * 0.618) % 1), turn, (k * 0.37) % 1);
      });
    }
  }
  return out;
}

// The lie of the Trail's land, made up by hand: a path round a lake, the water on its right, wooded slopes on its left.
// Meters from the lake's middle: x is right of the walker setting out, y up from the water, z back. A place is also told
// by its angle a round the lake, 0 at the start and growing as the walk goes, clockwise; what changes along the path does
// so in whole waves a lap, so that the lap closes. No Three.js here, so Node can test it.

export const LENGTH_M = 1000; // of a lap, as long as the server's walk.TrailM
export const PATH_M = 1.15; // half the path's width
const ROUND = 2 * Math.PI;

const smooth = (a, b, x) => {
  const t = Math.min(1, Math.max(0, (x - a) / (b - a)));
  return t * t * (3 - 2 * t);
};

// The lap's parts: lake shore everywhere but the birch wood and the meadow, [from, to] meters into the lap. A part
// runs into the next over BLEND_M, half of it on each side of the meter between them.
const PARTS_M = { birch: [200, 400], meadow: [600, 800] };
export const BLEND_M = 36;

// share is how much of the part from the first meter of the lap to the second there is m meters into a lap.
const share = (m, [from, to]) => smooth(from - BLEND_M / 2, from + BLEND_M / 2, m) * (1 - smooth(to - BLEND_M / 2, to + BLEND_M / 2, m));

// parts gives how much of each part there is s meters into the walk, on any lap, from 0 to 1; what is left is shore.
// Trees, small plants and ground all go by it.
export function parts(s) {
  const m = ((s % LENGTH_M) + LENGTH_M) % LENGTH_M;
  return { birch: share(m, PARTS_M.birch), meadow: share(m, PARTS_M.meadow) };
}

// The path's distance from the middle, before it is sized to LENGTH_M: an oval, longer the way the walk sets out, with
// bends. Each wave is [how high, how many a lap, where it starts].
const WAVES = [[0.25, 2, -Math.PI / 2], [0.03, 5, 0.4], [0.016, 11, 1.3]];
const shape = (a) => WAVES.reduce((sum, [high, n, from]) => sum + high * Math.sin(n * a + from), 1);
const slant = (a) => WAVES.reduce((sum, [high, n, from]) => sum + high * n * Math.cos(n * a + from), 0) / shape(a);
// How much longer a line towards the middle is than one straight across the path.
const skew = (a) => Math.hypot(1, slant(a));

// The angles at every STEP_M walked, found by going round in small steps.
const STEP_M = 0.5;
const SUMS = 8000;
const sums = [0];
for (let k = 0; k < SUMS; k++) {
  const a = ((k + 0.5) / SUMS) * ROUND;
  sums.push(sums[k] + (shape(a) * skew(a) * ROUND) / SUMS);
}
const size = LENGTH_M / sums[SUMS];
const angles = [];
for (let k = 0; angles.length < LENGTH_M / STEP_M; k++) {
  const [from, to] = [sums[k] * size, sums[k + 1] * size];
  while (angles.length * STEP_M < to && angles.length < LENGTH_M / STEP_M) angles.push(((k + (angles.length * STEP_M - from) / (to - from)) / SUMS) * ROUND);
}
angles.push(ROUND);

// angle is how far round the lake s meters of walking lead, from 0 to ROUND on every lap.
export function angle(s) {
  const at = (((s % LENGTH_M) + LENGTH_M) % LENGTH_M) / STEP_M;
  const i = Math.min(angles.length - 2, Math.floor(at));
  return angles[i] + (angles[i + 1] - angles[i]) * (at - i);
}

// at is the place off meters right of the path at the angle a, and lie the [a, off] of a place.
export function at(a, off) {
  const r = size * shape(a) - off * skew(a);
  return [-r * Math.cos(a), -r * Math.sin(a)];
}
export function lie(x, z) {
  const a = (Math.atan2(-z, -x) + ROUND) % ROUND;
  return [a, (size * shape(a) - Math.hypot(x, z)) / skew(a)];
}

// along is the place s meters into the walk, on any lap.
export const along = (s) => at(angle(s), 0);

// middleM is how far right of the path the lake's middle is, and shoreM how far the water starts.
export const middleM = (a) => (size * shape(a)) / skew(a);
// In the birch wood it is at least WOOD_SHORE_M, for the birches that hide the lake.
const WOOD_SHORE_M = 8.5;
export const shoreM = (a) => {
  const wide = 6.6 + 2.6 * Math.sin(8 * a + 0.6) + 1.1 * Math.sin(21 * a);
  const k = (((a / ROUND) * SUMS) % SUMS + SUMS) % SUMS;
  const i = Math.floor(k);
  const m = (sums[i] + (sums[i + 1] - sums[i]) * (k - i)) * size; // walked at the angle a
  return wide + Math.max(0, WOOD_SHORE_M - wide) * share(m, PARTS_M.birch);
};

// turn goes the share t of the way from the heading yaw to another, the short way round; there may be no yaw yet.
export function turn(yaw, heading, t) {
  return yaw === null ? heading : yaw + Math.atan2(Math.sin(heading - yaw), Math.cos(heading - yaw)) * t;
}

// A small seeded random number generator (mulberry32), so the trail is the same on every walk.
export function random(seed) {
  let a = seed | 0;
  return () => {
    a = (a + 0x6d2b79f5) | 0;
    let t = Math.imul(a ^ (a >>> 15), 1 | a);
    t = (t + Math.imul(t ^ (t >>> 7), 61 | t)) ^ t;
    return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
  };
}

const lattice = (i, j) => {
  let h = Math.imul(i, 374761393) ^ Math.imul(j, 668265263);
  h = Math.imul(h ^ (h >>> 13), 1274126177);
  return ((h ^ (h >>> 16)) >>> 0) / 4294967296;
};

// noise is smooth, 0 to 1, with bumps a meter or so apart.
export function noise(x, y) {
  const i = Math.floor(x);
  const j = Math.floor(y);
  const u = smooth(0, 1, x - i);
  const v = smooth(0, 1, y - j);
  const top = lattice(i, j) * (1 - u) + lattice(i + 1, j) * u;
  return top * (1 - v) + (lattice(i, j + 1) * (1 - u) + lattice(i + 1, j + 1) * u) * v;
}

// height is the ground's at x, z; below 0 it is the bed of the lake.
export function height(x, z) {
  const [a, off] = lie(x, z);
  const path = 1.35 + 0.35 * Math.sin(4 * a) + 0.2 * Math.sin(10 * a);
  const rough = smooth(PATH_M, PATH_M + 2, Math.abs(off));
  const bumps = rough * (0.5 * noise(x / 3.1, z / 3.1) + 0.16 * noise(x / 0.9, z / 0.9) - 0.3);
  if (off <= 0) {
    const up = Math.max(0, -off - 2.2);
    // the slope is gentle at first, then steeper, and levels off high in the wood; it is highest beside the start and
    // low across the lake, to leave the mountains and the sun in sight
    const top = 19 + 11 * Math.cos(a + 0.35);
    const hill = top * (1 - Math.exp(-((up / 62) ** 1.35))) * (0.65 + 0.7 * noise(x / 27 + 9, z / 27));
    return path + hill + bumps * (1 + up / 20) - 0.05 * (1 - rough);
  }
  const shore = shoreM(a);
  const t = (off - 1.7) / (shore - 1.7);
  if (t < 1) return path * (1 - smooth(0, 1, t) * 0.55 - 0.45 * Math.max(0, t) ** 2) + bumps * Math.max(0, 1 - t) - 0.05 * (1 - rough);
  return Math.max(-4, -0.28 * (off - shore) + 0.25 * bumps);
}

// Grass, flowers and pebbles are far too many to make for a whole lap: they are made by stretches of the trail, only
// those near the walker. A stretch is made in PIECES pieces, so that no frame has much to make, and each piece has its
// own random numbers. The piece p of the stretch n of a lap is numbered n * PIECES + p, both counted from 0.
export const STRETCH_M = 8;
export const PIECES = 4; // three of grass, each with its own shape of clump, and the pebbles
const STRETCHES = LENGTH_M / STRETCH_M;
const GRASS_TRIES = 343000 / STRETCHES / 3; // most come to nothing: the ground there is bare or under water
const PEBBLES = 10000 / STRETCHES;
// The flowers that grow among the first two pieces' grass: where noise puts their patches, how often one does there and
// their least size. BLOOMS grow all round the lap, thinned out by the part that has none of them; MEADOW only there.
const BLOOMS = [['lupin', (bloom) => bloom > 0.72, 0.48, 0.75, ['birch', 'meadow']], ['daisy', (bloom) => bloom < 0.27, 0.6, 0.7, ['birch']]];
const MEADOW = [['poppy', (bloom) => bloom > 0.52, 0.55, 1.4], ['buttercup', (bloom) => bloom < 0.48, 0.6, 1.3]];

// smalls are the small items of a piece, by kind: the same on every lap and every walk.
export function smalls(piece) {
  const [n, part] = [Math.floor(piece / PIECES), piece % PIECES];
  const next = random(piece + 1);
  const anywhere = () => (n + next()) * STRETCH_M;
  const item = ([x, z], size, sink) => ({ x, z, size, turn: next() * 6.283, tint: next(), sink });
  if (part === PIECES - 1) {
    return {
      pebble: Array.from({ length: PEBBLES }, () => {
        const side = next() < 0.5 ? -1 : 1;
        const off = side * (0.75 + 1.3 * next() ** 1.6);
        return item(at(angle(anywhere()), off), 0.02 + 0.07 * next() ** 3, 0.1);
      }),
    };
  }
  const grass = [];
  const found = {};
  const [flower, inPatch, often, least, not] = BLOOMS[part] ?? [];
  const [wild, inWild, wildOften, wildLeast] = MEADOW[part] ?? [];
  for (let k = 0; k < GRASS_TRIES; k++) {
    const left = next() < 0.62;
    const s = anywhere();
    const a = angle(s);
    const share = parts(s);
    const { birch, meadow } = share;
    // the meadow's grass reaches farther up its slope
    const off = left ? -(1.25 + (17 + 17 * meadow) * next() ** (1.7 - 0.5 * meadow)) : 1.25 + next() ** 1.15 * (shoreM(a) - 1.5);
    const [x, z] = at(a, off);
    const patch = noise(x / 2.6 + 11, z / 2.6) * 0.65 + noise(x / 9 + 5, z / 9) * 0.5;
    // bare spots grow with the meters up the slope; the meadow has fewer, the wood more
    const bare = (left ? 0.017 * Math.max(0, -off - 6) * (1 - meadow) : 0) + 0.27 * birch - 0.08 * meadow;
    if (patch < 0.38 + bare - 0.1 * next()) continue;
    const y = height(x, z);
    if (y < 0.13) continue;
    const near = Math.min(1, 0.42 + (Math.abs(off) - 1.25) * 0.4); // trodden short beside the path
    const tall = near * (0.6 + 0.75 * patch * (0.6 + 0.6 * next())) * (1 - 0.25 * meadow); // flowers show over it
    grass.push({ ...item([x, z], tall, 0), y });
    const grow = (kind, size) => (found[kind] ??= []).push({ ...item([x + 0.1, z], size, 0), y }); // on the clump's ground
    const bloom = noise(x / 4.2 + 60, z / 4.2);
    if (flower && Math.abs(off) >= 1.7 && Math.abs(off) <= 11 && inPatch(bloom) && next() < often * not.reduce((r, p) => r * (1 - share[p]), 1)) {
      grow(flower, least + 0.6 * next());
    }
    // more of them up the slope than by the water, where the grass stands closer together
    if (wild && meadow > 0 && Math.abs(off) >= 1.6 && inWild(noise(x / 5.5 + 20, z / 5.5)) && next() < wildOften * meadow * (left ? 1.5 : 0.6)) {
      grow(wild, wildLeast + 0.7 * next());
    }
  }
  return { [`grass${part}`]: grass, ...found };
}

// Where the trees and rocks stand: lists of {s, x, z, size, turn, tint, ...}, s meters into the lap, the same on every
// walk. They are few enough to place for the whole lap at once.
export function plant() {
  const next = random(20261222);
  const thin = random(5); // the chances of being thinned out by a part
  const trees = [];
  const cells = new Map(); // of the trees so far, to keep them apart
  const room = (x, z, apart) => {
    const [i, j] = [Math.floor(x / 6), Math.floor(z / 6)];
    for (let a = i - 1; a <= i + 1; a++) {
      for (let b = j - 1; b <= j + 1; b++) {
        if (cells.get(`${a},${b}`)?.some((t) => Math.hypot(t.x - x, t.z - z) < apart)) return false;
      }
    }
    return true;
  };
  const add = (tree) => {
    const key = `${Math.floor(tree.x / 6)},${Math.floor(tree.z / 6)}`;
    if (!cells.has(key)) cells.set(key, []);
    cells.get(key).push(tree);
    trees.push(tree);
  };
  const spot = (s, off) => {
    const [x, z] = at(angle(s), off);
    return { s, x, z };
  };
  const any = (kind, place, size, far) => ({ kind, ...place, size, turn: next() * 6.283, tint: next(), far });
  const fir = () => ['tall', 'broad', 'slim'][Math.floor(next() * 3)];
  // whether the meadow is cleared here, off meters inland: its edge is farther back the more meadow there is, and ragged
  const cleared = ({ x, z }, meadow, off) => -off < meadow * (37 + 16 * noise(x / 13, z / 13));

  // The birch wood: birches close beside the path and over it, young ones under them, to hide most of the lake.
  const wood = random(400);
  const [from, to] = PARTS_M.birch;
  for (let k = 0; k < 6000; k++) {
    const s = from - BLEND_M / 2 + wood() * (to - from + BLEND_M);
    const water = k % 2 === 0;
    const wide = shoreM(angle(s));
    const off = water ? 2.2 + wood() * (wide - 2.7) : -(2.2 + wood() ** 1.8 * 32);
    const young = wood() < (water ? 0.65 : 0.3);
    const place = spot(s, off);
    if (wood() > parts(s).birch || !room(place.x, place.z, young ? 1.3 : water ? 2.3 : 2.7)) continue;
    const size = young ? 0.22 + 0.2 * wood() : (water ? 0.7 : 0.85) + 0.4 * wood();
    add({ kind: young ? 'sapling' : 'birch', ...place, size, turn: wood() * 6.283, tint: wood(), far: off < -16 && 'far' });
  }

  for (let k = 0; k < 20000; k++) { // the wood on the left
    const off = -(3.3 + next() ** 1.5 * 105);
    const place = spot(next() * LENGTH_M, off);
    const { x, z } = place;
    const glade = noise(x / 13 + 40, z / 13);
    if (off > -14 && glade < 0.52) continue; // open stretches beside the path
    const young = next() < (off > -12 ? 0.42 : 0.18);
    const kind = !young && off > -26 && next() < 0.3 ? 'birch' : fir();
    const { birch, meadow } = parts(place.s);
    if (cleared(place, meadow, off) || (off > -34 && thin() < birch)) continue;
    if (!room(x, z, young ? 1.7 : off > -40 ? 3.3 : 4.4)) continue;
    if (!young && off > -4.4) continue;
    add(any(kind, place, young ? 0.18 + 0.3 * next() : 0.75 + 0.5 * next(), off < -34 && (off < -60 ? 'tiny' : 'far')));
  }
  for (let k = 0; k < 1270; k++) { // the few between the path and the water
    const s = next() * LENGTH_M;
    const wide = shoreM(angle(s));
    const off = 2.6 + next() * (wide - 3.2);
    const place = spot(s, off);
    const { x, z } = place;
    const { birch, meadow } = parts(s);
    if (thin() < Math.max(birch, 0.85 * meadow)) continue;
    if (wide < 6 || noise(x / 17 + 3, z / 17) < 0.55 || !room(x, z, 4.5)) continue;
    const young = next() < 0.45;
    if (!young && off < 3.6) continue;
    add(any(!young && next() < 0.7 ? 'birch' : fir(), place, young ? 0.16 + 0.22 * next() : 0.55 + 0.4 * next(), false));
  }

  const rocks = [];
  const stone = (s, off, size, sink) => rocks.push({ kind: `rock${Math.floor(next() * 4)}`, ...spot(s, off), size, turn: next() * 6.283, tint: next(), sink });
  for (let k = 0; k < 1000; k++) { // along the water's edge
    const s = next() * LENGTH_M;
    const shore = shoreM(angle(s));
    const { x, z } = spot(s, shore);
    if (noise(x / 9, z / 9) < 0.36) continue;
    const size = 0.35 + 2.4 * next() ** 2.6;
    const off = shore + (next() - 0.55) * 2.4 + size * 0.3;
    if (off - size > 1.7) stone(s, off, size, 0.12);
  }
  for (let k = 0; k < 790; k++) { // on the slope
    const off = -(2.4 + next() ** 1.3 * 38);
    const size = 0.4 + 3.4 * next() ** 3;
    const s = next() * LENGTH_M;
    if (thin() < 0.85 * parts(s).meadow) continue;
    if (-off - size * 0.7 > 1.8) stone(s, off, size, 0.16);
  }
  return { trees, rocks };
}

// tend keeps live, a map from a piece to what make(piece) made of it, to the pieces of the stretches whose middle is less
// than behind meters behind the walker, s meters into the walk, or less than ahead meters ahead. It makes those that
// are missing and gives the others to free. The pieces of the stretches up to lead meters farther ahead are made
// early, one a call, so that walking makes no more than that.
export function tend(live, s, behind, ahead, lead, make, free) {
  const wanted = new Map(); // piece: whether it must be there now
  for (let k = Math.floor((s - behind) / STRETCH_M - 0.5) + 1; (k + 0.5) * STRETCH_M < s + ahead + lead; k++) {
    const n = ((k % STRETCHES) + STRETCHES) % STRETCHES;
    for (let p = 0; p < PIECES; p++) wanted.set(n * PIECES + p, (k + 0.5) * STRETCH_M < s + ahead);
  }
  for (const [piece, made] of live) {
    if (wanted.has(piece)) continue;
    free(made);
    live.delete(piece);
  }
  let early = 1;
  for (const [piece, now] of wanted) {
    if (live.has(piece) || (!now && early-- <= 0)) continue;
    live.set(piece, make(piece));
  }
}

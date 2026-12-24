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

// Between the parts' meadow and the lap's end the path climbs to a viewpoint above the lake and comes back down.
const CLIMB_M = [808, 890, 910, 992]; // where it starts up, is at the top, starts down and is down
export const VIEW_M = (CLIMB_M[1] + CLIMB_M[2]) / 2;
export const TOP_Y = 15; // the path's height at the top
export const climbed = (m) => smooth(CLIMB_M[0], CLIMB_M[1], m) * (1 - smooth(CLIMB_M[2], CLIMB_M[3], m));
// The viewpoint's level clearing, a few meters toward the water at the top.
const clearingAt = (m) => smooth(876, 890, m) * (1 - smooth(910, 924, m));

// share is how much of the part from the first meter of the lap to the second there is m meters into a lap.
const share = (m, [from, to]) => smooth(from - BLEND_M / 2, from + BLEND_M / 2, m) * (1 - smooth(to - BLEND_M / 2, to + BLEND_M / 2, m));

// parts gives how much of each part there is s meters into the walk, on any lap, from 0 to 1; what is left is shore.
// Trees, small plants and ground all go by it.
export function parts(s) {
  const m = ((s % LENGTH_M) + LENGTH_M) % LENGTH_M;
  return { birch: share(m, PARTS_M.birch), meadow: share(m, PARTS_M.meadow) };
}

// A stream comes down from the wood and runs into the lake, and the path crosses it BRIDGE_AT_M into the lap on a
// wooden bridge.
export const BRIDGE_AT_M = 500;
export const BRIDGE_M = 10; // long
const DECK_M = 2.8; // wide
export const STREAM_FROM = -115; // meters off the path: inland, the stream starts hidden among the trees
const BED_M = 1.2; // from the stream's middle the bed is flat this far,
const BANK_M = 4.4; // and the banks are as high as the land this far from it

// Growing steps from a to b: fine meters near 0, wider by grow for each meter more than still away from it.
export function steps(a, b, fine, grow, still = 0) {
  const out = [];
  const step = (x) => fine + grow * Math.max(0, Math.abs(x) - still);
  for (let x = 0; x < b; x += step(x)) out.push(x);
  out.push(b);
  for (let x = -fine; x > a; x -= step(x)) out.unshift(x);
  out.unshift(a);
  return out;
}

// loop gives a path that goes once round a middle in LENGTH_M, an oval with bends: each of waves is [how high, how many
// a lap, where it starts].
export function loop(waves) {
  // The path's distance from the middle, before it is sized to LENGTH_M.
  const shape = (a) => waves.reduce((sum, [high, n, from]) => sum + high * Math.sin(n * a + from), 1);
  const slant = (a) => waves.reduce((sum, [high, n, from]) => sum + high * n * Math.cos(n * a + from), 0) / shape(a);
  // How much longer a line towards the middle is than one straight across the path.
  const skew = (a) => Math.hypot(1, slant(a));

  // The angles at every STEP_M walked, found by going round in small steps.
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

  // angle is how far round s meters of walking lead, from 0 to ROUND on every lap.
  const angle = (s) => {
    const at = (((s % LENGTH_M) + LENGTH_M) % LENGTH_M) / STEP_M;
    const i = Math.min(angles.length - 2, Math.floor(at));
    return angles[i] + (angles[i + 1] - angles[i]) * (at - i);
  };
  // at is the place off meters right of the path at the angle a, and lie the [a, off] of a place.
  const at = (a, off) => {
    const r = size * shape(a) - off * skew(a);
    return [-r * Math.cos(a), -r * Math.sin(a)];
  };
  const lie = (x, z) => {
    const a = (Math.atan2(-z, -x) + ROUND) % ROUND;
    return [a, (size * shape(a) - Math.hypot(x, z)) / skew(a)];
  };
  // How many meters of the lap are walked at the angle a.
  const walked = (a) => {
    const k = (((a / ROUND) * SUMS) % SUMS + SUMS) % SUMS;
    const i = Math.floor(k);
    return (sums[i] + (sums[i + 1] - sums[i]) * (k - i)) * size;
  };
  return { angle, at, lie, walked, middleM: (a) => (size * shape(a)) / skew(a) };
}
const STEP_M = 0.5;
const SUMS = 8000;

// The lake's path: longer the way the walk sets out, with bends.
const round = loop([[0.25, 2, -Math.PI / 2], [0.03, 5, 0.4], [0.016, 11, 1.3]]);
export const { angle, at, lie } = round;
const walked = round.walked;

// along is the place s meters into the walk, on any lap.
export const along = (s) => at(angle(s), 0);

// middleM is how far right of the path the lake's middle is, and shoreM how far the water starts.
export const middleM = round.middleM;
// In the birch wood it is at least WOOD_SHORE_M, for the birches that hide the lake.
const WOOD_SHORE_M = 8.5;
// Up the climb it is this much farther off, for a slope down to the water rather than a cliff.
const SLOPE_M = 22;
const flatShoreM = (a) => {
  const wide = 6.6 + 2.6 * Math.sin(8 * a + 0.6) + 1.1 * Math.sin(21 * a);
  return wide + Math.max(0, WOOD_SHORE_M - wide) * share(walked(a), PARTS_M.birch);
};
export const shoreM = (a) => flatShoreM(a) + SLOPE_M * climbed(walked(a));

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

// The path's height at the angle a, m meters into the lap. It is level over the bridge and a little way off it.
const rise = (a) => 1.35 + 0.35 * Math.sin(4 * a) + 0.2 * Math.sin(10 * a);
const LEVEL = rise(angle(BRIDGE_AT_M));
const pathY = (a, m) => {
  const y = LEVEL + (rise(a) - LEVEL) * smooth(8, 14, Math.abs(m - BRIDGE_AT_M));
  return y + (TOP_Y - y) * climbed(m);
};
export const DECK_Y = LEVEL - 0.05; // as high as the ground in the middle of the path

// The land as it would be without the stream.
function land(x, z, a, off) {
  const m = walked(a);
  const path = pathY(a, m);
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
  const clearing = clearingAt(m);
  const edge = 1.7 + 2.8 * clearing; // where the ground starts down to the water
  const t = (off - edge) / (shore - edge);
  // the clearing is flat
  const flat = clearing * (1 - smooth(edge, edge + 3, off));
  // down the climb the slope is steepest at its top, so that it never comes between the viewpoint and the lake
  const down = Math.max(0, t);
  const fall = smooth(0, 1, t) * 0.55 + 0.45 * down ** 2;
  if (t < 1) return path * (1 - fall - (1 - (1 - down) ** 1.4 - fall) * climbed(m)) + bumps * Math.min(1.1, 1 - t) * (1 - flat) - 0.05 * (1 - rough);
  return Math.max(-4, -0.28 * (off - shore) + 0.25 * bumps);
}

// The stream winds as it comes down, but runs straight where the path crosses it.
const wander = (off) => 5 * smooth(3, 25, Math.abs(off)) * Math.sin(off / 11);
const centreM = (off) => BRIDGE_AT_M + wander(off);
// streamPlace is the place d meters along the path from the stream's middle, off meters right of the path.
export function streamPlace(off, d) {
  const middle = middleM(angle(centreM(off)));
  return at(angle(centreM(off) + (d * middle) / (middle - off)), off);
}
// The way the path heads s meters into the walk, a meter long.
const tangent = (s) => {
  const [[x, z], [bx, bz]] = [along(s - 0.5), along(s + 0.5)];
  const long = Math.hypot(bx - x, bz - z);
  return [(bx - x) / long, (bz - z) / long];
};
// square is the place off meters right of the path, square to it, s meters into the walk.
export function square(s, off) {
  const [[x, z], [tx, tz]] = [along(s), tangent(s)];
  return [x - tz * off, z + tx * off];
}
// onDeck says whether x, z is within reach meters of the deck, which lies square to the path.
function onDeck(x, z, reach) {
  const [a, off] = lie(x, z);
  let m = walked(a);
  if (Math.abs(m - BRIDGE_AT_M) > 20) return false;
  const [[px, pz], [tx, tz]] = [along(m), tangent(m)];
  const side = (z - pz) * tx - (x - px) * tz;
  m += (x - px) * tx + (z - pz) * tz;
  return Math.abs(side) <= DECK_M / 2 + reach && Math.abs(m - BRIDGE_AT_M) <= BRIDGE_M / 2 + reach;
}
// How far the place at the angle a, off meters off the path, is from the stream's middle.
function fromStream(a, off) {
  const m = walked(a) - centreM(off);
  if (Math.abs(m) > 40 || off < STREAM_FROM) return Infinity;
  const middle = middleM(a);
  return Math.abs(m) * ((middle - off) / middle);
}
export const streamD = (x, z) => fromStream(...lie(x, z));

// The water's height every WATER_STEP meters from the spring to the lake: under the land all the way, and never level.
const MOUTH_M = shoreM(angle(BRIDGE_AT_M));
const WATER_STEP = 0.5;
const levels = [];
for (let off = STREAM_FROM, y = Infinity; off < MOUTH_M + WATER_STEP; off += WATER_STEP) {
  const [x, z] = streamPlace(off, 0);
  // at most this high: gently up into the wood, and down to the lake's own level at the shore
  const most = off < -2 ? 0.55 + 0.07 * (-2 - off) : (0.55 * (MOUTH_M - off)) / (MOUTH_M + 2);
  y = Math.max(0, Math.min(y - 0.002, most, off < -4 ? land(x, z, ...lie(x, z)) - 0.6 : most));
  levels.push(y);
}
// waterY is the height of the stream's water off meters right of the path.
export function waterY(off) {
  const k = Math.min(levels.length - 1.001, Math.max(0, (off - STREAM_FROM) / WATER_STEP));
  const i = Math.floor(k);
  return levels[i] + (levels[i + 1] - levels[i]) * (k - i);
}

// ground is the land's height at x, z, with the stream's bed cut into it; below 0 it is under the lake.
export function ground(x, z) {
  const [a, off] = lie(x, z);
  const y = land(x, z, a, off);
  const d = fromStream(a, off);
  if (d > BANK_M + 3 || off >= MOUTH_M + 1) return y;
  const water = waterY(off);
  // the bed is deeper up in the wood, where the land is drawn with fewer corners
  const bed = water - 0.22 - 0.3 * smooth(8, 30, -off);
  // low ground is raised to hold the water, but not out in the lake
  const bank = y + Math.max(0, water + 0.25 - y) * smooth(MOUTH_M, MOUTH_M - 3, off) * (1 - smooth(BANK_M, BANK_M + 3, d));
  const cut = bed + (bank - bed) * smooth(BED_M, BANK_M, d);
  // the bed starts gently up in the wood, and runs out into the lake's
  return y + (cut - y) * smooth(STREAM_FROM, STREAM_FROM + 12, off) * smooth(MOUTH_M + 1, MOUTH_M - 1, off);
}

// The land is drawn as a mesh: a column of points for each of COLUMNS meters right of the path, out into the lake as far
// as the water lets the bed be seen, and a row for each of ROWS meters into the lap, closer together by the stream.
export const COLUMNS = steps(-190, 56, 0.36, 0.07, 1.5);
const ROW_M = 1.1;
export const ROWS = [];
for (let s = 0; s < LENGTH_M - ROW_M / 2; s += Math.abs(s - BRIDGE_AT_M) < 16 ? 0.4 : ROW_M) ROWS.push(s);
// The columns are meters apart up in the wood, so near the stream the rows bend with it: each then meets the stream's
// middle at the same place across, and no flat stretch of the mesh spans from bed to bank over the water.
export const landPoint = (s, off) => at(angle(s + wander(off) * (1 - smooth(10, 40, Math.abs(s - BRIDGE_AT_M)))), off);
// triangles joins rows of width points each into a mesh, the last row to the first.
export function triangles(rows, width) {
  const index = [];
  for (let j = 0; j < rows; j++) {
    const ahead = ((j + 1) % rows) * width;
    for (let i = 1; i < width; i++) {
      const [a, b, c, d] = [ahead + i - 1, ahead + i, j * width + i, j * width + i - 1];
      index.push(a, d, c, a, c, b);
    }
  }
  return index;
}
// The meters off the path of the stream's water's rows: the land's columns, down to where it meets the lake.
export const STREAM_ROWS = [...COLUMNS.filter((off) => off > STREAM_FROM && off < MOUTH_M), MOUTH_M];

// height is what the walker stands on at x, z: the bridge's deck or the ground.
export function height(x, z) {
  return onDeck(x, z, 0) ? DECK_Y : ground(x, z);
}

// clear says whether a thing at x, z is out of the stream, whose middle it keeps wet meters from, and off the bridge,
// which it keeps reach meters from.
function clear(x, z, wet, reach) {
  return streamD(x, z) > wet && !onDeck(x, z, reach);
}

// Wooden beams: each len meters along the path, wide across it and high, with its middle at x, y, z, s meters into the
// lap and off meters right of the path, and turned by yaw. Those that run along the path reach from one place beside it
// to the next, so that they meet on its bends.
function beamsAt(beams, at) {
  return (kind, m, off, y, len, wide, high) => {
    const s = at + m;
    const lengthwise = len > 1;
    const [x, z] = square(s, off);
    const [[ax, az], [bx, bz]] = lengthwise ? [square(s - 1, off), square(s + 1, off)] : [square(s - 0.5, 0), square(s + 0.5, 0)];
    const yaw = Math.atan2(ax - bx, az - bz);
    beams.push({ kind, s, off, y, wide, high, yaw, ...(lengthwise
      ? { x: (ax + bx) / 2, z: (az + bz) / 2, len: Math.hypot(bx - ax, bz - az) + 0.02 }
      : { x, z, len }) });
  };
}

// bridge gives the wooden beams of the bridge.
export function bridge() {
  const beams = [];
  const beam = beamsAt(beams, BRIDGE_AT_M);
  for (let k = 0; k < 40; k++) beam('plank', -BRIDGE_M / 2 + (k + 0.5) / 4, 0, DECK_Y - 0.03, 0.235, DECK_M, 0.08);
  for (const off of [-1.33, 1.33]) {
    for (let k = 0; k <= 5; k++) beam('post', -BRIDGE_M / 2 + 2 * k, off, DECK_Y + 0.46, 0.12, 0.12, 1.16);
    for (let k = 0; k < 5; k++) {
      const m = -BRIDGE_M / 2 + 2 * k + 1;
      beam('rail', m, off, DECK_Y + 1.06, 2.02, 0.14, 0.09);
      beam('rail', m, off, DECK_Y + 0.6, 2.02, 0.06, 0.1);
      beam('stringer', m, off * 0.82, DECK_Y - 0.18, 2.02, 0.18, 0.22);
    }
    // the trestles stand in the banks, either side of the water
    for (const m of [-2.7, 2.7]) beam('trestle', m, off * 0.82, DECK_Y - 1, 0.22, 0.22, 1.5);
  }
  for (const m of [-2.7, 2.7]) beam('trestle', m, 0, DECK_Y - 0.36, 0.24, DECK_M - 0.2, 0.16);
  return beams;
}

// railing gives the beams of the rail at the edge of the viewpoint's clearing.
const RAIL_OFF = 4.2; // meters right of the path
export function railing() {
  const beams = [];
  const beam = beamsAt(beams, VIEW_M);
  for (let m = -10; m <= 10; m += 2) beam('post', m, RAIL_OFF, TOP_Y + 0.41, 0.12, 0.12, 0.98);
  for (let m = -9; m <= 9; m += 2) {
    beam('rail', m, RAIL_OFF, TOP_Y + 0.93, 2.02, 0.12, 0.08);
    beam('rail', m, RAIL_OFF, TOP_Y + 0.5, 2.02, 0.05, 0.08);
  }
  return beams;
}

// view gives how the walker's eyes look s meters into the walk, on any lap: pitch is how far up, following the slope,
// and turn how far round to the right of the way ahead, negative, toward the lake at the top. Both are radians.
const TILT = 0.6; // of the path's own slope
const TURN = -1.2;
export function view(s) {
  const m = ((s % LENGTH_M) + LENGTH_M) % LENGTH_M;
  const y = (at) => pathY(angle(at), ((at % LENGTH_M) + LENGTH_M) % LENGTH_M);
  const slope = (y(m + 4) - y(m - 4)) / 8;
  return {
    pitch: -0.035 + TILT * Math.atan(slope),
    turn: TURN * smooth(VIEW_M - 22, VIEW_M - 6, m) * (1 - smooth(VIEW_M + 6, VIEW_M + 22, m)) || 0, // 0, not -0
  };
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
      }).filter((p) => clear(p.x, p.z, 2.2, 0.2)),
    };
  }
  const grass = [];
  const found = {};
  const [flower, inPatch, often, least, not] = BLOOMS[part] ?? [];
  const [wild, inWild, wildOften, wildLeast] = MEADOW[part] ?? [];
  // Up the climb the shore is wide: as many tries again as fall on the water's side go to the usual width of it, or the
  // verge there would be thin.
  const verge = Math.round(GRASS_TRIES * 0.38 * climbed((n + 0.5) * STRETCH_M));
  for (let k = 0; k < GRASS_TRIES + verge; k++) {
    const extra = k >= GRASS_TRIES;
    const left = !extra && next() < 0.62;
    const s = anywhere();
    const a = angle(s);
    if (extra && clearingAt(walked(a)) > 0) continue; // not where the viewpoint looks over it
    const share = parts(s);
    const { birch, meadow } = share;
    // the meadow's grass reaches farther up its slope
    const off = left ? -(1.25 + (17 + 17 * meadow) * next() ** (1.7 - 0.5 * meadow)) : 1.25 + next() ** 1.15 * ((extra ? flatShoreM(a) : shoreM(a)) - 1.5);
    const [x, z] = at(a, off);
    const patch = noise(x / 2.6 + 11, z / 2.6) * 0.65 + noise(x / 9 + 5, z / 9) * 0.5;
    // bare spots grow with the meters up the slope; the meadow has fewer, the wood more
    const bare = (left ? 0.017 * Math.max(0, -off - 6) * (1 - meadow) : 0) + 0.27 * birch - 0.08 * meadow;
    if (patch < 0.38 + bare - 0.1 * next()) continue;
    if (!clear(x, z, 2.3, 0.3)) continue;
    const y = height(x, z);
    if (y < 0.13) continue;
    const near = Math.min(1, 0.42 + (Math.abs(off) - 1.25) * 0.4); // trodden short beside the path
    const clearing = left ? 0 : clearingAt(walked(a)); // trodden short where the viewpoint looks over it
    const tall = near * (0.6 + 0.75 * patch * (0.6 + 0.6 * next())) * (1 - 0.25 * meadow) * (1 - 0.6 * clearing); // flowers show over it
    grass.push({ ...item([x, z], tall, 0), y });
    const grow = (kind, size) => (found[kind] ??= []).push({ ...item([x + 0.1, z], size, 0), y }); // on the clump's ground
    const bloom = noise(x / 4.2 + 60, z / 4.2);
    if (flower && clearing < 0.5 && Math.abs(off) >= 1.7 && Math.abs(off) <= 11 && inPatch(bloom) && next() < often * not.reduce((r, p) => r * (1 - share[p]), 1)) {
      grow(flower, least + 0.6 * next());
    }
    // more of them up the slope than by the water, where the grass stands closer together
    if (wild && meadow > 0 && Math.abs(off) >= 1.6 && inWild(noise(x / 5.5 + 20, z / 5.5)) && next() < wildOften * meadow * (left ? 1.5 : 0.6)) {
      grow(wild, wildLeast + 0.7 * next());
    }
  }
  // Far off and on a slow chip only the first of each list are drawn: the verge's extra ones must be among them.
  if (verge) for (const list of [grass, ...Object.values(found)]) list.sort((a, b) => a.turn - b.turn);
  return { [`grass${part}`]: grass, ...found };
}

const TREE_M = 19; // the tallest a tree of size 1 grows
// Above the lake: of the trees planted with the rest, those on the slope below the viewpoint that top this are taken out.
// The scrub added there may reach higher, and keeps under the sight lines instead.
const LOW_M = 8;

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
    const wide = flatShoreM(angle(s)); // not the climb's: it would reshuffle all that is placed after it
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
    const a = angle(s);
    const shore = flatShoreM(a);
    const { x, z } = spot(s, shore);
    if (noise(x / 9, z / 9) < 0.36) continue;
    const size = 0.35 + 2.4 * next() ** 2.6;
    const off = shore + (next() - 0.55) * 2.4 + size * 0.3;
    if (off - size > 1.7) stone(s, off + shoreM(a) - shore, size, 0.12);
  }
  for (let k = 0; k < 790; k++) { // on the slope
    const off = -(2.4 + next() ** 1.3 * 38);
    const size = 0.4 + 3.4 * next() ** 3;
    const s = next() * LENGTH_M;
    if (thin() < 0.85 * parts(s).meadow) continue;
    if (-off - size * 0.7 > 1.8) stone(s, off, size, 0.16);
  }
  // Stones line the stream's banks.
  const bank = random(500);
  for (let off = -45; off < MOUTH_M; off += 1.3) {
    for (const side of [-1, 1]) {
      const size = 0.18 + 0.65 * bank() ** 2.5;
      const [x, z] = streamPlace(off + bank(), side * (2.2 + size + 0.7 * bank()));
      rocks.push({ kind: `rock${Math.floor(bank() * 4)}`, s: walked(lie(x, z)[0]), x, z, size, turn: bank() * 6.283, tint: bank(), sink: 0.25 });
    }
  }
  // The slope below the viewpoint is opened: beside the climb only trees that stay low down it are left on the water's
  // side, and none close by the clearing on the other.
  const inView = (t) => {
    const [a, off] = lie(t.x, t.z);
    const m = walked(a);
    if (off <= 0) return off > -7 && clearingAt(m) > 0.5;
    return climbed(m) > 0 && ground(t.x, t.z) + TREE_M * t.size > LOW_M;
  };
  // Bushy young birches, firs and rocks cover the opened slope, each low enough to stay under the sight lines from the top.
  const low = random(900);
  const scrub = [];
  const taken = []; // by the scrub and its rocks
  for (let k = 0; k < 3000; k++) {
    const s = CLIMB_M[0] + low() * (CLIMB_M[3] - CLIMB_M[0]);
    const wide = shoreM(angle(s));
    const off = 7 + low() * (wide - 9);
    if (wide < 10) continue; // at the climb's ends there is no slope to cover
    const place = spot(s, off);
    // a sight line comes down from the eye to the water, sooner for one that looks ahead than straight across
    const room = (TOP_Y + 1.68) * (1 - off / 33) - ground(place.x, place.z);
    const pick = low();
    const kind = pick < 0.75 ? 'sapling' : 'broad';
    const size = Math.min(kind === 'sapling' ? 0.2 + 0.35 * low() : 0.12 + 0.2 * low(), room / (kind === 'sapling' ? 10 : TREE_M));
    if (size < 0.08 || taken.some((t) => Math.hypot(t.x - place.x, t.z - place.z) < 1.8)) continue;
    const look = { ...place, turn: low() * 6.283, tint: low() };
    taken.push(place);
    if (pick > 0.9) rocks.push({ kind: `rock${Math.floor(low() * 4)}`, ...look, size: size * 5, sink: 0.3 });
    else scrub.push({ kind, ...look, size, far: false });
  }
  // Taken out only now, so that the rest stand where they would without the stream and the viewpoint.
  return {
    trees: [...trees.filter((t) => clear(t.x, t.z, 3, 3.8 * t.size) && !inView(t)), ...scrub],
    rocks: rocks.filter((r) => clear(r.x, r.z, 2.1 + 0.85 * r.size, 1.05 * r.size)),
  };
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

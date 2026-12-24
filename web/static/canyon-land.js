// The lie of the canyon's land, made up by hand: a sandy path that goes once round a loop between red rock walls, which
// rise in ledges to a plateau. Over one stretch the wall on the left drops away to a wide view. As in trail-land.js,
// x is right of the walker setting out, y up from the path's floor, z back, and off is meters right of the path. No
// Three.js here, so Node can test it.
import { LENGTH_M, loop, noise, random, steps } from './trail-land.js';

export { LENGTH_M };
export const PATH_M = 1.1; // half the path's width

const round = loop([[0.2, 2, 0.7], [0.07, 5, 2.1], [0.03, 9, 0.4], [0.012, 17, 1.9]]);
export const { angle, at, lie } = round;
export const along = (s) => at(angle(s), 0);

const smooth = (a, b, x) => {
  const t = Math.min(1, Math.max(0, (x - a) / (b - a)));
  return t * t * (3 - 2 * t);
};
const wrap = (s) => ((s % LENGTH_M) + LENGTH_M) % LENGTH_M;

const OPEN_M = [590, 760]; // where the left wall is gone, meters into the lap
export const VIEW_M = (OPEN_M[0] + OPEN_M[1]) / 2;
// open is how far the left wall is gone s meters into the walk, from 0 to 1.
export const open = (s) => smooth(OPEN_M[0] - 30, OPEN_M[0] + 15, wrap(s)) * (1 - smooth(OPEN_M[1] - 15, OPEN_M[1] + 30, wrap(s)));

// Noise along the lap that closes with it: it is taken round a circle.
function around(a, bumps, seed) {
  const r = bumps / (2 * Math.PI);
  return noise(seed + r * Math.cos(a), seed + r * Math.sin(a));
}

// footM is how far off the path the wall of a side (-1 left, 1 right) starts, s meters into the walk, and topM how high
// it gets. The canyon is narrow where the foot comes near.
export function footM(s, side) {
  const a = angle(s);
  const wide = 2.6 + 7.5 * around(a, 13, 20 + side) ** 2 + 1.4 * around(a, 70, 40 + side);
  return side < 0 ? wide + 16 * open(s) : wide;
}
export function topM(s, side) {
  const a = angle(s);
  const high = 10 + 11 * around(a, 9, 60 + 7 * side);
  return side < 0 ? high * (1 - 0.93 * open(s)) : high;
}

// The path climbs and falls a little, in whole waves a lap.
const floorY = (a) => 0.5 * Math.sin(3 * a) + 0.25 * Math.sin(8 * a + 1);

// The wall's shape, from its foot (0 of its height) back to its top (1), RUN_M farther from the path: steep faces and
// the ledges between them, as [meters back, share of the height].
const PROFILE = [[0, 0], [0.7, 0.04], [1.5, 0.3], [3.4, 0.36], [4, 0.62], [6.2, 0.67], [6.9, 0.94], [10, 1]];
export const RUN_M = PROFILE[PROFILE.length - 1][0];
function rise(back) {
  if (back <= 0) return 0;
  const k = PROFILE.findIndex(([m]) => m > back);
  if (k < 0) return 1;
  const [[m0, h0], [m1, h1]] = [PROFILE[k - 1], PROFILE[k]];
  return h0 + ((h1 - h0) * (back - m0)) / (m1 - m0);
}

// ground is the land's height at x, z.
export function ground(x, z) {
  const [a, off] = lie(x, z);
  const s = round.walked(a);
  const side = off < 0 ? -1 : 1;
  const from = Math.abs(off);
  const rough = smooth(PATH_M, PATH_M + 1.5, from);
  const sand = floorY(a) + rough * (0.28 * noise(x / 2.3, z / 2.3) + 0.07 * noise(x / 0.6, z / 0.6) - 0.16);
  // ribs and clefts: the face comes out and goes back along the wall
  const back = from - footM(s, side) + 2.6 * (noise(x / 4.3 + 5, z / 4.3) - 0.5) + 0.9 * (noise(x / 1.3, z / 1.3 + 9) - 0.5);
  if (back <= 0) return sand;
  const top = topM(s, side);
  const worn = 1.1 * (noise(x / 2.1 + 3, z / 2.1) - 0.5) * smooth(0, 1.5, back);
  // the plateau behind the top is uneven
  const plateau = smooth(RUN_M, RUN_M + 12, back) * (4 * noise(x / 17, z / 17) - 1.5) * (top / 16);
  return sand + top * rise(back) + worn + plateau;
}
export const height = ground;

// view gives how the walker's eyes look s meters into the walk: turn is how far round to the left of the way ahead,
// toward the wide view where the wall is gone. Both are radians.
export function view(s) {
  const m = wrap(s);
  return { pitch: 0.02, turn: 0.75 * smooth(VIEW_M - 45, VIEW_M - 10, m) * (1 - smooth(VIEW_M + 10, VIEW_M + 45, m)) };
}

// The land is drawn as a mesh: a column of points for each of COLUMNS meters right of the path and a row for each of
// ROWS meters into the lap. It is made in pieces of PIECE_ROWS rows, so that what is behind the walker isn't drawn.
export const COLUMNS = steps(-75, 75, 0.4, 0.03, 12);
export const ROW_M = 0.8;
export const ROWS = Array.from({ length: Math.round(LENGTH_M / ROW_M) }, (_, k) => k * ROW_M);
export const PIECE_ROWS = 50;

// steep is how much the land rises or falls in a meter round x, z.
export const steep = (x, z) => Math.hypot(ground(x + 0.5, z) - ground(x - 0.5, z), ground(x, z + 0.5) - ground(x, z - 0.5));

const STARTLE_M = 6; // a lizard bolts when the walker comes this near
const SETTLE_M = 25; // and is back where it basked once it is left this far behind
const BOLT_MS = 2.5; // meters a second

// flee gives how far a lizard has run at now (seconds, starting over every hour), with the walker ahead meters short of
// where it basked. It remembers in the lizard when it took fright.
export function flee(p, ahead, now) {
  if (Math.abs(ahead) > SETTLE_M) p.since = null;
  else if (p.since === null && ahead < STARTLE_M && ahead > -1) p.since = now;
  return p.since === null ? 0 : Math.min(p.run, BOLT_MS * ((now - p.since + 3600) % 3600));
}

// The birds that soar over the canyon, three to every BIRDS_M of the trail, each round its own circle above the walls.
const BIRDS_M = 100;
export function flock() {
  const next = random(41);
  return Array.from({ length: (3 * LENGTH_M) / BIRDS_M }, (_, k) => {
    const s = (Math.floor(k / 3) + 0.5) * BIRDS_M;
    const [x, z] = along(s);
    // whole turns an hour, round one way for those that fly together
    const turns = (k % 6 < 3 ? 1 : -1) * Math.round(130 + 50 * next());
    return { s, x, z, turns, r: 6 + 9 * next(), y: 25 + 8 * next(), phase: next() * 6.283 };
  });
}

// soar gives where a bird is at now (seconds, starting over every hour), which way it heads and leans, and how high it
// holds its wings (radians): it glides, and beats them now and then.
export function soar(b, now) {
  const a = b.phase + (2 * Math.PI * b.turns * now) / 3600;
  const way = Math.sign(b.turns);
  const beating = Math.min(1, Math.max(0, 4 * Math.sin((2 * Math.PI * 300 * now) / 3600 + 2 * b.phase) - 3));
  return {
    x: b.x + b.r * Math.cos(a),
    y: b.y + 1.5 * Math.sin(a + b.phase),
    z: b.z + b.r * Math.sin(a),
    yaw: Math.atan2(-way * Math.sin(a), way * Math.cos(a)),
    roll: 0.3 * way,
    wing: 0.16 + 0.55 * beating * Math.sin(2 * Math.PI * 2.5 * now),
  };
}

// The plants, fallen boulders and lizards: lists of {kind, s, x, z, size, turn, tint, sink}, the same on every walk.
export function plant() {
  const next = random(103);
  const lists = { boulders: [], plants: [], tufts: [], lizards: [] };
  // Puts one on the floor or, up, on a wall's ledges or the plateau; clear meters of the path are left free.
  // taken says whether a boulder or a plant already stands within room meters.
  const near = (list, x, z, room) => list.some((p) => Math.hypot(p.x - x, p.z - z) < room(p));
  const taken = (x, z, room) => near(lists.boulders, x, z, (p) => 0.65 * p.size + room / 2) || near(lists.plants, x, z, () => room);
  const put = (list, kind, size, { sink = 0, clear = 0, up = false, alone = false } = {}) => {
    const s = next() * LENGTH_M;
    const side = next() < 0.5 ? -1 : 1;
    const foot = footM(s, side);
    const off = up ? foot + 2 + next() * 16 : PATH_M + 0.4 + next() ** 0.8 * Math.max(0.5, foot - PATH_M - 0.2);
    const turn = next() * 6.283;
    const tint = next();
    if (off - clear < PATH_M) return;
    const [x, z] = at(angle(s), side * off);
    // nothing grows or lies on a face of the wall
    if (steep(x, z) > 0.6 || (alone && taken(x, z, 0.8))) return;
    lists[list].push({ kind, s, x, z, size, turn, tint, sink });
  };
  for (let k = 0; k < 900; k++) {
    const size = 0.25 + 2.2 * next() ** 3;
    put('boulders', `rock${k % 4}`, size, { sink: 0.14, clear: 0.65 * size + 0.2 });
  }
  for (let k = 0; k < 700; k++) put('plants', 'shrub', 0.5 + 0.7 * next(), { clear: 0.8 });
  for (let k = 0; k < 260; k++) put('plants', 'juniper', 0.6 + 0.6 * next(), { clear: 1.4, up: k % 2 === 0 });
  for (let k = 0; k < 160; k++) put('plants', `saguaro${k % 3}`, 0.75 + 0.55 * next(), { clear: 1.2, alone: true });
  for (let k = 0; k < 130; k++) put('plants', 'barrel', 0.6 + 0.6 * next(), { clear: 0.7, up: k % 4 === 0, alone: true });
  for (let k = 0; k < 180; k++) put('plants', 'pear', 0.7 + 0.7 * next(), { clear: 0.9, up: k % 5 === 0, alone: true });
  for (let k = 0; k < 5200; k++) put('tufts', `grass${k % 3}`, 0.4 + 0.6 * next(), { clear: 0.35 });
  // Lizards bask by the path's edge, in the open, where the walker sees them. Each has its way out, away from the path:
  // run meters toward dx, dz, short of any boulder or wall.
  for (let k = 0; k < 75; k++) {
    const s = next() * LENGTH_M;
    const side = next() < 0.5 ? -1 : 1;
    const off = side * (PATH_M + 0.2 + 0.45 * next());
    const [x, z] = at(angle(s), off);
    const [kind, size, turn] = [k % 3, 0.8 + 0.4 * next(), next() * 6.283];
    if (taken(x, z, 0.6) || near(lists.lizards, x, z, () => 6)) continue;
    const [ox, oz] = at(angle(s), off + side);
    const heading = Math.atan2(ox - x, oz - z) + 1.4 * (next() - 0.5);
    const [dx, dz] = [Math.sin(heading), Math.cos(heading)];
    let run = 0;
    while (run < 2.2) {
      const [px, pz] = [x + dx * (run + 0.1), z + dz * (run + 0.1)];
      if (steep(px, pz) > 0.6 || near(lists.boulders, px, pz, (p) => 0.65 * p.size + 0.15)) break;
      run += 0.1;
    }
    if (run < 0.6) continue;
    lists.lizards.push({ kind, s, x, z, size, turn, dx, dz, run, since: null });
  }
  return lists;
}

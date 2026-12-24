// The desert canyon: the land of the second hand-designed trail, a 1 km loop of winding sandy path between layered red
// rock walls, narrow in places and opening once to a wide view with far mesas. No imports, so that the Node tests can
// concatenate it with their cases: the small helpers are repeated from trail-land.js rather than imported.

export const LENGTH_M = 1000;
export const STRETCH_M = 8; // small plants are made by stretches of the trail this long
export const PIECES = 4; // each stretch in this many pieces, so that no frame has much to make
export const DISTANT_M = 200; // the sky is open: things farther than this keep the simplest shapes
export const GRASS_M = 60;
export const PEBBLES_M = 30;

const ROUND = Math.PI * 2;
const N = 2000; // samples of the middle of the path, close enough that a meter is a meter
const smooth = (a, b, x) => {
  const t = Math.min(1, Math.max(0, (x - a) / (b - a)));
  return t * t * (3 - 2 * t);
};
// A small seeded random number generator (mulberry32), so the trail is the same on every walk.
const random = (seed) => {
  let a = seed | 0;
  return () => {
    a = (a + 0x6d2b79f5) | 0;
    let t = Math.imul(a ^ (a >>> 15), 1 | a);
    t = (t + Math.imul(t ^ (t >>> 7), 61 | t)) ^ t;
    return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
  };
};

// The middle of the path: a loop whose radius wanders, so the walk winds, scaled so that its length is exactly LENGTH_M.
const rad = (a) => 160 + 14 * Math.sin(2 * a + 1.1) + 7 * Math.sin(5 * a + 2.3) + 3 * Math.sin(9 * a + 0.4);
const raw = (a) => [rad(a) * Math.cos(a), rad(a) * Math.sin(a)];
const CT = []; // the path's places, scaled
const CUM = [0];
{
  let total = 0;
  for (let i = 0; i <= N; i++) {
    const p = raw(((i % N) / N) * ROUND);
    if (i) total += Math.hypot(CT[i - 1][0] - p[0], CT[i - 1][1] - p[1]);
    CT.push(p);
  }
  const scale = LENGTH_M / total;
  for (let i = 0; i <= N; i++) CT[i] = [CT[i][0] * scale, CT[i][1] * scale];
  for (let i = 1; i <= N; i++) CUM.push(CUM[i - 1] + Math.hypot(CT[i][0] - CT[i - 1][0], CT[i][1] - CT[i - 1][1]));
}
export function along(s) {
  const m = ((s % LENGTH_M) + LENGTH_M) % LENGTH_M;
  let k = 0;
  while (CUM[k + 1] < m) k++;
  const [a, b] = [CT[k], CT[k + 1]];
  const t = (m - CUM[k]) / (CUM[k + 1] - CUM[k]);
  return [a[0] + (b[0] - a[0]) * t, a[1] + (b[1] - a[1]) * t];
}
// heading is the way the path goes at s, and beside the place off meters right of it.
export function heading(s) {
  const [x, z] = along(s + 0.5);
  const [ax, az] = along(s - 0.5);
  return Math.atan2(x - ax, z - az);
}
export const beside = (s, off) => {
  const [x, z] = along(s);
  const h = heading(s);
  return [x + Math.cos(h) * off, z - Math.sin(h) * off];
};
// angle is only a way round the lap for the engine's sheets: the place takes s itself.
export const angle = (s) => (s / LENGTH_M) * ROUND;

// pathY is the height of the sandy path, gentle enough to walk and to follow with the eyes.
export const pathY = (s) => 1.6 * Math.sin(2 * ROUND * s / LENGTH_M + 0.4) + 0.8 * Math.sin(5 * ROUND * s / LENGTH_M + 1.9);

// The walls stand wallOff meters off the path and wallHigh meters above it: narrow in places, wide in others, and
// around s = 330 m low and far, so the walk opens to a wide view with the far mesas.
export function wallOff(s) {
  const m = ((s % LENGTH_M) + LENGTH_M) % LENGTH_M;
  const wide = smooth(290, 315, m) * (1 - smooth(350, 375, m));
  // the fast terms wander the wall line, so it is not one smooth arc
  const base = 10 + 6 * Math.sin(3 * ROUND * m / LENGTH_M + 0.7) + 3.5 * Math.sin(7 * ROUND * m / LENGTH_M + 2.1)
    + 1.8 * Math.sin(11 * ROUND * m / LENGTH_M + 4.2) + 1.1 * Math.sin(23 * ROUND * m / LENGTH_M + 1.3);
  return Math.max(3, base) * (1 - wide) + 58 * wide;
}
export function wallHigh(s) {
  const m = ((s % LENGTH_M) + LENGTH_M) % LENGTH_M;
  const wide = smooth(290, 315, m) * (1 - smooth(350, 375, m));
  return (10 + 4 * Math.sin(2 * ROUND * m / LENGTH_M + 1.3)) * (1 - wide) + 2.5 * wide;
}

// nearest gives s meters into the lap and d meters off the path of the place x, z: the loop being round about the
// middle, the nearest place is near the angle of x, z, and the walk along it finds it.
export function nearest(x, z) {
  const a = (Math.atan2(z, x) + ROUND) % ROUND;
  const s0 = (a / ROUND) * LENGTH_M;
  const gap = Math.abs(Math.hypot(x, z) - rad(a));
  const w = 2 + 1.5 * gap + 0.03 * gap ** 1.5;
  const dist = (m) => {
    const [px, pz] = along(m);
    return Math.hypot(x - px, z - pz);
  };
  let best = [s0, Infinity];
  for (let m = s0 - w; m <= s0 + w; m += 2) {
    const d = dist(m);
    if (d < best[1]) best = [m, d];
  }
  for (let m = best[0] - 2; m <= best[0] + 2; m += 0.25) {
    const d = dist(m);
    if (d < best[1]) best = [m, d];
  }
  return best;
}

// The sand ripples a little, and the walls rise from the path to their tops and fall away again outside.
const ripple = (x, z) => 0.06 * Math.sin(x * 1.9 + z * 1.3) + 0.04 * Math.sin(x * 4.7 - z * 3.1);
export function ground(x, z) {
  const [s, d] = nearest(x, z);
  const y = pathY(s) + ripple(x, z);
  const w = wallOff(s);
  const h = wallHigh(s);
  if (d < w) return y + 0.1 * (d / w) ** 2;
  // a steep face, not a mound: it rises in a couple of meters, with ledges stepping along its height
  const out = smooth(w + 4, w + 18, d);
  const face = smooth(w, w + 1.5, d) * (1 - 0.8 * out);
  const ledge = 0.7 * Math.sin(d * 2.3 + 3 * Math.sin(s * 0.8)) * face;
  return y + h * face + ledge;
}
export const height = ground;

// view gives how the walker's eyes look s meters into the walk: pitch follows the slope of the path, and turn is none,
// the path's own bends being what the eyes go round.
export function view(s) {
  const m = ((s % LENGTH_M) + LENGTH_M) % LENGTH_M;
  const slope = (pathY(m + 4) - pathY(m - 4)) / 8;
  return { pitch: -0.035 + 0.6 * Math.atan(slope), turn: 0 };
}
// turn goes the share t of the way from the heading yaw to another, the short way round; there may be no yaw yet.
export function turn(yaw, headingAt, t) {
  return yaw === null ? headingAt : yaw + Math.atan2(Math.sin(headingAt - yaw), Math.cos(headingAt - yaw)) * t;
}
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

// The land is drawn as a mesh: a column of points for each of COLUMNS meters off the path and a row for each of
// ROWS meters into the lap, closer together near the path, where the walls are. Columns run far-right to far-left:
// triangles() winds every quad toward the sky only while consecutive columns descend.
export const COLUMNS = [...Array.from({ length: 15 }, (_, k) => 0.6 * 1.34 ** (14 - k)), 0, ...Array.from({ length: 15 }, (_, k) => -0.6 * 1.34 ** k)];
export const ROWS = [];
for (let s = 0; s < LENGTH_M - 0.6; s += 1.2) ROWS.push(s);
export const landPoint = (s, off) => beside(s, off);

// The plants beside the path: junipers and saguaros as trees, boulders as rocks, all where the walls leave room.
export function plant() {
  const next = random(103);
  const trees = [];
  const rocks = [];
  const spot = (off, size, kind) => {
    const side = next() < 0.5 ? -1 : 1;
    const s = next() * LENGTH_M;
    const [x, z] = beside(s, side * off);
    // the wall bends: a spot level with the path at one place can sit on the slope a little further on, and past
    // the wall line the ground hides behind the ridge, so a plant there reads as floating
    const [sn, dn] = nearest(x, z);
    if (dn > wallOff(sn) - 0.5 || ground(x, z) > pathY(sn) + 0.3) return;
    trees.push({ kind, x, z, s, size, turn: next() * ROUND, tint: next() });
  };
  // Trees and cacti stand beside the path, not on it, and never inside the wall's slope.
  for (let k = 0; k < 150; k++) {
    const s = next() * LENGTH_M;
    const room = wallOff(s) - 4.2;
    if (room < 1.2) continue;
    spot(3 + room * next() ** 1.6, 0.7 + 0.9 * next(), k % 3 === 0 ? 'juniper' : 'shrub');
  }
  for (let k = 0; k < 46; k++) {
    const s = next() * LENGTH_M;
    const room = wallOff(s) - 4.2;
    if (room < 1.2) continue;
    spot(3.2 + room * next() ** 1.8, 0.8 + 0.7 * next(), 'saguaro');
  }
  for (let k = 0; k < 26; k++) {
    const s = next() * LENGTH_M;
    if (wallOff(s) < 5) continue;
    spot(2.4 + (wallOff(s) - 3.6) * next(), 0.5 + 0.5 * next(), 'barrel');
  }
  for (let k = 0; k < 34; k++) {
    const s = next() * LENGTH_M;
    if (wallOff(s) < 5) continue;
    spot(2.2 + (wallOff(s) - 3.4) * next(), 0.6 + 0.6 * next(), 'pear');
  }
  for (let k = 0; k < 60; k++) {
    const s = next() * LENGTH_M;
    const side = next() < 0.5 ? -1 : 1;
    const off = side * (0.9 + 5 * next() ** 2);
    const [x, z] = beside(s, off);
    rocks.push({ kind: `rock${k % 4}`, x, z, s, size: 0.3 + 1.3 * next() ** 2, turn: next() * ROUND, tint: next() });
  }
  return { trees, rocks };
}
// The dry grass and the pebbles of a piece of the trail, by kind, the same on every walk.
export function smalls(piece) {
  const next = random(piece + 1);
  const anywhere = () => (Math.floor(piece / PIECES) + next()) * STRETCH_M;
  const item = ([x, z], size, sink) => ({ x, z, size, turn: next() * ROUND, tint: next(), sink });
  const clumps = (kind, count, reach) => Array.from({ length: count }, () => {
    const s = anywhere();
    return item(beside(s, (next() < 0.5 ? -1 : 1) * reach * (0.45 + 0.55 * next())), 0.5 + 0.7 * next(), 0.05);
  });
  // the grass lines the trail's edges, it does not stand in the path
  return {
    grass0: clumps('grass0', 26, 2.4),
    grass1: clumps('grass1', 22, 3.0),
    grass2: clumps('grass2', 18, 3.6),
    pebble: Array.from({ length: 14 }, () => item(beside(anywhere(), (next() < 0.5 ? -1 : 1) * (0.7 + 2.4 * next() ** 1.6)), 0.03 + 0.06 * next() ** 3, 0.1)),
  };
}
// tend keeps live, a map from a piece to what make(piece) made of it, to the pieces of the stretches whose middle is
// less than behind meters behind the walker, s meters into the walk, or less than ahead meters ahead. It makes those
// that are missing and gives the others to free, and makes the pieces up to lead meters farther ahead early, one a call.
const STRETCHES = LENGTH_M / STRETCH_M;
export function tend(live, s, behind, ahead, lead, make, free) {
  const wanted = new Map();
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

// The lizards bask on the warm side of the path, and dart away when the walker nears: dart is where one goes when it is
// startled the count-th time, and stays there until the count changes.
export function lizards() {
  const next = random(77);
  return Array.from({ length: 9 }, (_, k) => {
    const s = (k + 0.35 + 0.3 * next()) * (LENGTH_M / 9);
    const off = (next() < 0.5 ? -1 : 1) * (1.1 + 1.6 * next());
    const [x, z] = beside(s, off);
    return { s, x, z, turn: next() * ROUND, size: 0.9 + 0.3 * next() };
  });
}
export function dartSpot(liz, count) {
  const next = random(liz.s * 1000 + count * 7);
  const s = liz.s + (next() < 0.5 ? -1 : 1) * (7 + 6 * next());
  const [x, z] = beside(s, (next() < 0.5 ? -1 : 1) * (wallOff(s) - 1 - 2 * next()));
  return { x, z };
}
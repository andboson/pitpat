// The land of the desert canyon trail: a 1 km loop along the floor of a winding canyon. The path is the middle of
// the floor; the floor is flat sand, and on both sides the ground rises through layered red rock walls to a rim,
// past which the plateau runs flat. At one place the rim drops low and the floor opens wide, so the walk sees the
// distant mesas there. The shapes only: no renderer, no textures, nothing the tests can't run.

export const LENGTH_M = 1000; // of a lap, as long as the server's walk.TrailM
export const PATH_M = 1.3; // the sandy path's half-width
const STEP_M = 0.25; // of the arc-length table
const WALL_RUN_M = 7; // the wall's horizontal run from the floor's edge to the rim
const OPEN_A = 1.9; // the angle of the wide opening, radians round the loop

const wave = (a) => 1 + 0.085 * Math.sin(3 * a + 0.7) + 0.04 * Math.sin(7 * a + 2.1) + 0.022 * Math.sin(11 * a + 4.0);
// The shapes are self-contained, as trail-land's are, so the node tests can run them from stdin; these three small
// helpers are the same as trail-land's.
export function turn(yaw, heading, t) {
  return yaw === null ? heading : yaw + Math.atan2(Math.sin(heading - yaw), Math.cos(heading - yaw)) * t;
}

const smooth = (a, b, x) => {
  const u = Math.min(Math.max((x - a) / (b - a), 0), 1);
  return u * u * (3 - 2 * u);
};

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

// The centerline is a circle wound by whole waves per lap, so the loop closes. Its length is proportional to its
// radius, so the table is built once at radius 1 and the radius scaled so a lap comes to exactly LENGTH_M.
const N = Math.round(LENGTH_M / STEP_M);
const table = (() => {
  const angles = new Float64Array(N + 1);
  const sums = new Float64Array(N + 1);
  let px = wave(0);
  let pz = 0;
  let s = 0;
  for (let i = 1; i <= N; i++) {
    const a = (i / N) * 2 * Math.PI;
    const r = wave(a);
    const x = r * Math.cos(a);
    const z = r * Math.sin(a);
    s += Math.hypot(x - px, z - pz);
    angles[i] = a;
    sums[i] = s;
    px = x;
    pz = z;
  }
  return { angles, sums, total: s };
})();
const R0 = LENGTH_M / table.total;

const center = (a) => {
  const r = R0 * wave(a);
  return [r * Math.cos(a), r * Math.sin(a)];
};

// The angle at s meters into the lap, from the arc-length table.
export function angle(s) {
  const m = (((s % LENGTH_M) + LENGTH_M) % LENGTH_M) * (table.total / LENGTH_M);
  let lo = 0;
  let hi = N;
  while (lo < hi) {
    const mid = (lo + hi) >> 1;
    if (table.sums[mid] < m) lo = mid + 1;
    else hi = mid;
  }
  const i = Math.max(1, lo);
  const t = (m - table.sums[i - 1]) / (table.sums[i] - table.sums[i - 1]);
  return table.angles[i - 1] + t * (table.angles[i] - table.angles[i - 1]);
}

// The point off meters toward the middle of the loop from the path at angle a, as the lake's land does, so that
// at and lie are exact inverses however far off the path a point is.
export function at(a, off) {
  const r = R0 * wave(a) - off;
  return [r * Math.cos(a), r * Math.sin(a)];
}

export const along = (s) => at(angle(s), 0);

// The angle and the meters off the path of a point on the floor or the plateau.
export function lie(x, z) {
  const a = ((Math.atan2(z, x) % (2 * Math.PI)) + 2 * Math.PI) % (2 * Math.PI);
  return [a, R0 * wave(a) - Math.hypot(x, z)];
}

// How far the floor reaches from the path at angle a: narrow in places, and wide at the opening.
export const width = (a) => Math.max(2.4, 5 + 2.4 * Math.sin(2 * a + 1.1) + 1.9 * Math.sin(5 * a + 0.4) + 1.1 * Math.sin(9 * a + 2.6)) + 26 * opening(a);

// How high the rim stands at angle a: low at the opening, so the floor opens to the mesas there.
export const rim = (a) => 3 + 17 * (1 - opening(a)) + (5 * Math.sin(3 * a + 2.2) + 3 * Math.sin(8 * a + 0.9)) * (1 - opening(a));

const wrap = (d) => Math.atan2(Math.sin(d), Math.cos(d));
const opening = (a) => Math.exp(-(wrap(a - OPEN_A) ** 2) / (2 * 0.42 ** 2));

// The ground: flat sand on the floor, the wall up to the rim, the plateau past it.
export function ground(x, z) {
  const [a, off] = lie(x, z);
  const w = width(a);
  const h = rim(a);
  const t = (Math.abs(off) - w) / WALL_RUN_M;
  if (t <= 0) return 0.28 * noise(x * 0.3, z * 0.3) * (1 - smooth(0, 1, (Math.abs(off) - (w - 2)) / 2));
  if (t <= 1) return h * smooth(0, 1, t);
  return h + 1.2 * noise(x * 0.11, z * 0.11) * smooth(0, 1, (t - 1) / 0.5);
}

// The sheet of the ground: a row for each of ROWS meters along the trail, a column for each of COLUMNS meters off
// the path, dense where the wall rises. The last row joins the first.
export const ROWS = [];
for (let s = 0; s < LENGTH_M; s += 1.25) ROWS.push(s);
export const COLUMNS = [-70, -56, -40, -34, -29, -25, -21, -18, -15, -12.5, -10.5, -9, -7.5, -6.2, -5.2, -4.3, -3.5, -2.8, -2.2, -1.7, -1.2, -0.7, 0, 0.7, 1.2, 1.7, 2.2, 2.8, 3.5, 4.3, 5.2, 6.2, 7.5, 9, 10.5, 12.5, 15, 18, 21, 25, 29, 34, 40, 56, 70];
export const point = (s, off) => at(angle(s), off);

// What grows and lies along the trail: boulders at the wall bases, dry grass and low shrubs on the floor, a few
// cacti and junipers near the opening. The same on every walk.
export function plants() {
  const next = random(7);
  const list = [];
  const put = (kind, s, off, size, tint = next(), sink = 0) => {
    const w = ((s % LENGTH_M) + LENGTH_M) % LENGTH_M;
    const [x, z] = point(w, off);
    list.push({ kind, s: w, off, x, z, size, turn: next() * 6.283, tint, sink });
  };
  for (let k = 0; k < 110; k++) {
    const s = next() * LENGTH_M;
    const side = next() < 0.5 ? -1 : 1;
    const off = side * (width(angle(s)) - 1.2 - next() * 3.5);
    const size = 0.35 + next() * 1.3;
    if (Math.abs(off) < PATH_M + size) continue; // a boulder's own width keeps it off the path, as the grass and shrubs do
    put('boulder', s, off, size, 0.3 + next() * 0.7, 0.18);
  }
  for (let k = 0; k < 300; k++) {
    const s = next() * LENGTH_M;
    const off = (next() * 2 - 1) * (width(angle(s)) - 0.6);
    if (Math.abs(off) < PATH_M + 0.4) continue;
    put('grass', s, off, 0.5 + next() * 0.7);
  }
  for (let k = 0; k < 80; k++) {
    const s = next() * LENGTH_M;
    const off = (next() * 2 - 1) * (width(angle(s)) - 1);
    if (Math.abs(off) < PATH_M + 0.5) continue;
    put('shrub', s, off, 0.5 + next() * 0.9, 0.2 + next() * 0.6, 0.1);
  }
  for (let k = 0; k < 14; k++) {
    const s = next() < 0.6 ? OPEN_A * (LENGTH_M / (2 * Math.PI)) + (next() - 0.5) * 160 : next() * LENGTH_M;
    const side = next() < 0.5 ? -1 : 1;
    put('cactus', s, side * (width(angle(s)) - 2.5 - next() * 3), 0.8 + next() * 0.8);
  }
  for (let k = 0; k < 8; k++) {
    const s = OPEN_A * (LENGTH_M / (2 * Math.PI)) + (next() - 0.5) * 220;
    const side = next() < 0.5 ? -1 : 1;
    put('juniper', s, side * (width(angle(s)) + 6 + next() * 14), 1 + next() * 0.8);
  }
  return list;
}

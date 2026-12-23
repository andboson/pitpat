// The lie of the Trail's land, made up by hand: a path along a lake, wooded slopes on its left, the water on its right.
// Meters: x is right, y up from the water, z back, so the walk goes towards -z. No Three.js here, so Node can test it.

export const LENGTH_M = 200; // as long as the server's walk.TrailM
export const PATH_M = 1.15; // half the path's width

const smooth = (a, b, x) => {
  const t = Math.min(1, Math.max(0, (x - a) / (b - a)));
  return t * t * (3 - 2 * t);
};

// pathX is where the path runs at z.
export const pathX = (z) => 7 * Math.sin(z / 31) + 3.5 * Math.sin(z / 13.7 + 1.3) - 3.5 * Math.sin(1.3);

// shoreM is how far right of the path the water starts at z, and farM where it ends.
export const shoreM = (z) => 6.6 + 2.6 * Math.sin(z / 19 + 0.6) + 1.1 * Math.sin(z / 7.3);
export const farM = (z) => 330 + 45 * Math.sin(z / 70) + 20 * Math.sin(z / 27);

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
  const off = x - pathX(z);
  const path = 1.35 + 0.35 * Math.sin(z / 37) + 0.2 * Math.sin(z / 15.1);
  const rough = smooth(PATH_M, PATH_M + 2, Math.abs(off));
  const bumps = rough * (0.5 * noise(x / 3.1, z / 3.1) + 0.16 * noise(x / 0.9, z / 0.9) - 0.3);
  if (off <= 0) {
    const up = Math.max(0, -off - 2.2);
    // the slope is gentle at first, then steeper, and levels off high in the wood
    const hill = 30 * (1 - Math.exp(-((up / 62) ** 1.35))) * (0.65 + 0.7 * noise(x / 27 + 9, z / 27));
    return path + hill + bumps * (1 + up / 20) - 0.05 * (1 - rough);
  }
  const shore = shoreM(z);
  const far = farM(z);
  if (off > far) return Math.min(40, (off - far) * 0.16) * (0.5 + noise(x / 40, z / 40)) - 0.3;
  const t = (off - 1.7) / (shore - 1.7);
  if (t < 1) return path * (1 - smooth(0, 1, t) * 0.55 - 0.45 * Math.max(0, t) ** 2) + bumps * Math.max(0, 1 - t) - 0.05 * (1 - rough);
  return Math.max(-4, -0.28 * (off - shore) + 0.25 * bumps);
}

// The path's line by the meters walked along it.
const STEP_M = 0.5;
const line = [];
for (let z = 60, s = null, last = null; z > -LENGTH_M - 120; z -= 0.005) {
  const x = pathX(z);
  if (last) s += Math.hypot(x - last[0], z - last[1]);
  else s = 0;
  last = [x, z];
  if (s >= line.length * STEP_M) line.push(last);
}
const start = line.findIndex(([, z]) => z <= 0);

// along is the place s meters into the walk; it goes on a little before the start and past the end.
export function along(s) {
  const at = Math.min(line.length - 2, Math.max(0, start + s / STEP_M));
  const i = Math.floor(at);
  const [ax, az] = line[i];
  const [bx, bz] = line[i + 1];
  return [ax + (bx - ax) * (at - i), az + (bz - az) * (at - i)];
}

// The saguaro of the desert canyon: a column with a rounded top and a few arms that leave it side by side and climb.
// Every geometry has the attributes shade and sway, as trail-plants' do.
import * as THREE from './vendor/three/three.module.min.js';
import { builder } from './trail-plants.js';
import { random } from './trail-land.js';

const v = (x, y, z) => new THREE.Vector3(x, y, z);

// A cactus height meters tall with arms arms many, arms climbing from its side. The ribs are the u coordinate's folds.
export function cactus(height, arms, seed) {
  const b = builder();
  const next = random(seed);
  const sides = 9;
  const tube = (cx, cz, y0, y1, r0, r1) => {
    const rings = Math.max(3, Math.round((y1 - y0) / 0.4));
    const foot = b.point(v(cx, y0, cz), v(0, 1, 0), 0, 0, 1, 0); // a spare vertex, so the rings' indices count from here
    for (let i = 0; i <= rings; i++) {
      const t = i / rings;
      const r = r0 + (r1 - r0) * t;
      for (let k = 0; k <= sides; k++) {
        const a = (k / sides) * 2 * Math.PI;
        const n = v(Math.cos(a), 0.25, Math.sin(a));
        const p = n.clone().setY(0).normalize().multiplyScalar(r).add(v(cx, y0 + (y1 - y0) * t, cz));
        b.point(p, n.normalize(), (k / sides) * 2, t * (y1 - y0) * 0.5, 0.55 + 0.45 * (1 - t), 0);
        if (i && k) b.quad((i - 1) * (sides + 1) + k - 1 + foot, i * (sides + 1) + k - 1 + foot, i * (sides + 1) + k + foot, (i - 1) * (sides + 1) + k + foot);
      }
    }
    // the rounded top: the last ring drawn in to a point above it
    const top = b.point(v(cx, y1 + r1 * 0.9, cz), v(0, 1, 0), 1, (y1 - y0) * 0.5, 1, 0);
    const last = rings * (sides + 1) + foot;
    for (let k = 0; k < sides; k++) b.index.push(last + k, top, last + k + 1);
  };
  tube(0, 0, -0.2, height, 0.24, 0.16);
  for (let k = 0; k < arms; k++) {
    const a = next() * 6.283;
    const y0 = height * (0.28 + 0.25 * next());
    tube(Math.cos(a) * 0.4, Math.sin(a) * 0.4, y0, y0 + height * (0.4 + 0.2 * next()), 0.13, 0.09);
  }
  return b.geometry();
}

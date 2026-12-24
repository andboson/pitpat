// What every Trail shares: the walker's eyes paced by the belt, the quality steps for a slow graphics chip, the shadows
// that go with the walker and the drawing of many plants at once. Each trail (trail.js, canyon.js) builds its own scene.
import * as THREE from './vendor/three/three.module.min.js';
import { keepUp, watch } from './pace.js';
import { rendererFor } from './renderer.js';
import { turn } from './trail-land.js';

const EYE_M = 1.68;
const LOOK_M = 9; // the walker looks at the path this far ahead
const TURN_S = 0.9;
const MAX_PIXELS = 1920 * 1080; // a bigger screen gets this many, stretched
const SHADOW_M = 42; // half the side of the square around the walker that has shadows
const SHADOW_PX = 2048;
export const FINE_M = 38; // nearer plants have all their parts
// What a graphics chip too slow for it all gets instead, step by step: the share of the pixels' width and height, of the
// grass, how near plants have all their parts, and every how many frames the mirror and the shadows are drawn.
const QUALITY = [[1, 1, FINE_M, 2], [0.75, 0.7, 26, 4], [0.55, 0.4, 14, 8], [0.4, 0.2, 0, 32]];

const UP = new THREE.Vector3(0, 1, 0);

// createWalk draws a walk on canvas. build makes the trail's scene with the kit it is given and returns the trail:
// along(s) and height(x, z), where the walker is; view(s), where their eyes go; a sky that follows them; pick(s, thin,
// fine), called each frame; and optionally resize(width, height), reflect() and dispose(). It throws without WebGL.
export function createWalk(canvas, { exposure, toSun, sunColour, sunPower, build }) {
  const renderer = rendererFor(canvas);
  renderer.toneMappingExposure = exposure;
  const time = { value: 0 };
  let loaded = false;
  let failed = false;
  const manager = new THREE.LoadingManager(() => { loaded = true; }, undefined, () => { failed = true; });
  const anisotropy = Math.min(4, renderer.capabilities.getMaxAnisotropy());

  const scene = new THREE.Scene();
  const camera = new THREE.PerspectiveCamera(62, 1, 0.12, 1600);
  camera.rotation.order = 'YXZ';
  const geometries = [];
  const mesh = (geometry, material) => {
    geometries.push(geometry);
    const m = new THREE.Mesh(geometry, material);
    scene.add(m);
    return m;
  };

  const sunlight = new THREE.DirectionalLight(sunColour, sunPower);
  sunlight.castShadow = true;
  sunlight.shadow.mapSize.set(SHADOW_PX, SHADOW_PX);
  Object.assign(sunlight.shadow.camera, { left: -SHADOW_M, right: SHADOW_M, bottom: -SHADOW_M, top: SHADOW_M, near: 1, far: 260 });
  sunlight.shadow.autoUpdate = false;
  sunlight.shadow.normalBias = 0.05;
  sunlight.shadow.bias = -0.0004;
  scene.add(sunlight, sunlight.target);

  const matrix = new THREE.Matrix4();
  const spot = new THREE.Vector3();
  const turned = new THREE.Quaternion();
  const scale = new THREE.Vector3();
  const colour = new THREE.Color();
  // planter gives the put of a trail whose shapes are parts of [geometry, material], by kind and level of detail, and
  // whose ground is as high as height(x, z) says.
  function planter(shapes, height) {
    for (const shape of Object.values(shapes)) for (const [g] of Object.values(shape).flat()) geometries.push(g);
    // One mesh for each part of a shape, with all of list, which stand in one stretch of the trail. The meshes share
    // where and what colour their instances are, also with like, an earlier mesh of the same list.
    return (kind, lod, list, { shadow = false, tint = 0.3, like } = {}) => {
      let first = like;
      return (shapes[kind][lod] ?? shapes[kind].near).map(([geometry, material]) => {
        const m = new THREE.InstancedMesh(geometry, material, first ? 0 : list.length);
        if (first) {
          Object.assign(m, { instanceMatrix: first.instanceMatrix, instanceColor: first.instanceColor, count: list.length });
        } else {
          list.forEach((p, k) => {
            spot.set(p.x, (p.y ?? height(p.x, p.z)) - (p.sink ?? 0) * p.size, p.z);
            matrix.compose(spot, turned.setFromAxisAngle(UP, p.turn), scale.setScalar(p.size));
            m.setMatrixAt(k, matrix);
            m.setColorAt(k, colour.setRGB(1 - tint / 2 + tint * p.tint, 1 - tint / 2 + tint * p.tint * 0.8, 1 - tint / 2 + tint * (1 - p.tint) * 0.6));
          });
          first = m;
        }
        m.computeBoundingSphere();
        m.castShadow = shadow;
        m.receiveShadow = true;
        if (material.shadow) m.customDepthMaterial = material.shadow;
        scene.add(m);
        return m;
      });
    };
  }
  const drop = (meshes) => meshes.forEach((m) => {
    scene.remove(m);
    m.dispose(); // its instances; the shape stays
  });

  const trail = build({ renderer, scene, camera, manager, anisotropy, time, mesh, geometries, planter, drop, sunlight });

  // The shadows' square goes with the walker, a whole texel at a time, so their edges don't crawl.
  const lightRight = new THREE.Vector3().crossVectors(UP, toSun).normalize();
  const lightUp = toSun.clone().cross(lightRight);
  function light(x, y, z, yaw) {
    const { target } = sunlight;
    const texel = (2 * SHADOW_M) / SHADOW_PX;
    target.position.set(x - Math.sin(yaw) * SHADOW_M * 0.6, y, z - Math.cos(yaw) * SHADOW_M * 0.6); // most of it ahead
    for (const axis of [lightRight, lightUp]) {
      const d = target.position.dot(axis);
      target.position.addScaledVector(axis, Math.round(d / texel) * texel - d);
    }
    sunlight.position.copy(target.position).addScaledVector(toSun, 130);
  }

  function fit(shrink) {
    const { clientWidth: w, clientHeight: h } = canvas;
    if (!w || !h) return;
    const ratio = Math.min(window.devicePixelRatio, 1, Math.sqrt(MAX_PIXELS / (w * h))) * shrink;
    const size = renderer.getSize(new THREE.Vector2());
    // The renderer outlives a walk and keeps its size, so a new walk's camera is told apart by its aspect.
    if (size.x === w && size.y === h && renderer.getPixelRatio() === ratio && camera.aspect === w / h) return;
    renderer.setPixelRatio(ratio);
    renderer.setSize(w, h, false);
    trail.resize?.(w * ratio, h * ratio);
    camera.aspect = w / h;
    camera.updateProjectionMatrix();
  }

  let viewM = 0;
  let frame = 0;
  const slow = watch(QUALITY.length - 1);
  let yaw = null;
  let last = performance.now();

  function render(path, walked, speedKmh, speedUp) {
    const now = performance.now();
    const dt = Math.min(0.1, (now - last) / 1000);
    const [shrink, thin, fine, every] = QUALITY[loaded ? slow(now - last) : 0];
    last = now;
    const before = viewM;
    viewM = Math.min(keepUp(viewM, walked, speedKmh, speedUp, dt), path[path.length - 1].cumM);
    time.value = now / 1000 % 3600;

    const [x, z] = trail.along(viewM);
    const [ax, az] = trail.along(viewM + LOOK_M);
    const heading = Math.atan2(x - ax, z - az);
    if (viewM - before > 10 * speedUp) yaw = null; // keepUp caught up at once: look the new way at once too
    yaw = turn(yaw, heading, 1 - Math.exp(-dt / TURN_S));
    // the mean height of a pace or so, so that bumps don't shake the view
    const ground = [-0.8, -0.4, 0, 0.4, 0.8].reduce((sum, d) => sum + trail.height(...trail.along(viewM + d)), 0) / 5;
    camera.position.set(x, ground + EYE_M, z);
    // turned off the way the path goes, not smoothed with it, so that it swings the same at any speed
    const eyes = trail.view(viewM);
    camera.rotation.set(eyes.pitch, yaw + eyes.turn, 0);
    camera.updateMatrixWorld();
    trail.sky.position.set(x, 0, z);
    light(x, ground - 0.35, z, camera.rotation.y); // the shadows' square is at the walker's feet and where the eyes go
    trail.pick(viewM, thin, fine);
    fit(shrink);
    // The mirror and the shadows take turns, every other frame or less: nobody walks fast enough to see it.
    // While the view turns, a slow chip draws them more often than usual, or the reflection smears at the view's edge.
    const often = eyes.turn ? Math.min(every, 4) : every;
    frame++;
    if (frame % often === 1) trail.reflect?.();
    if (frame % often === often / 2 || frame === 1) sunlight.shadow.needsUpdate = true;
    renderer.render(scene, camera);
  }

  function close() {
    trail.dispose?.();
    sunlight.dispose(); // its shadow map
    scene.children.forEach((m) => { if (m.isInstancedMesh) m.dispose(); });
    geometries.forEach((g) => g.dispose());
  }

  return { render, close, ready: () => loaded, notice: () => (failed ? "Couldn't load all of the trail's pictures." : '') };
}

// The machinery the Trails share: the quality steps a slow chip falls through, the instancing that draws a trail's
// plants, the shadow square that goes with the walker, and the sizing of the canvas and its mirror. Each trail brings
// its own land shape, plants, pictures, light and sky; this is what they draw them with.
import * as THREE from './vendor/three/three.module.min.js';

export const UP = new THREE.Vector3(0, 1, 0);
export const MIRRORED = 1; // the layer of what the water mirrors
const MAX_PIXELS = 1920 * 1080; // a bigger screen gets this many, stretched
export const SHADOW_M = 42; // half the side of the square around the walker that has shadows
export const SHADOW_PX = 2048;
const MIRROR_SHARE = 0.4; // of the view's width and height, for the picture the water mirrors

// What a graphics chip too slow for it all gets instead, step by step: the share of the pixels' width and height, of the
// grass, how near plants have all their detail, and every how many frames the mirror and the shadows are drawn.
export const QUALITY = [[1, 1, 38, 2], [0.75, 0.7, 26, 4], [0.55, 0.4, 14, 8], [0.4, 0.2, 0, 32]];

// makePut draws a trail's plants: one mesh for each part of a shape, with all of list, which stand in one stretch of
// the trail. The meshes share where and what colour their instances are, also with like, an earlier mesh of the same list.
export function makePut(shapes, ground, scene) {
  const matrix = new THREE.Matrix4();
  const spot = new THREE.Vector3();
  const turned = new THREE.Quaternion();
  const scale = new THREE.Vector3();
  const colour = new THREE.Color();
  return function put(kind, lod, list, { shadow = false, mirrored = false, tint = 0.3, like } = {}) {
    let first = like;
    return (shapes[kind][lod] ?? shapes[kind].near).map(([geometry, material]) => {
      const m = new THREE.InstancedMesh(geometry, material, first ? 0 : list.length);
      if (first) {
        Object.assign(m, { instanceMatrix: first.instanceMatrix, instanceColor: first.instanceColor, count: list.length });
      } else {
        list.forEach((p, k) => {
          spot.set(p.x, (p.y ?? ground(p.x, p.z)) - (p.sink ?? 0) * p.size, p.z);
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
      if (mirrored) m.layers.enable(MIRRORED);
      scene.add(m);
      return m;
    });
  };
}

// chunks groups list by kind and stretch of the trail, long meters each.
export function chunks(list, long, each) {
  const groups = new Map();
  for (const p of list) {
    const key = `${p.kind} ${Math.floor(p.s / long)}`;
    if (!groups.has(key)) groups.set(key, []);
    groups.get(key).push(p);
  }
  for (const [key, group] of groups) {
    const [kind, n] = key.split(' ');
    each(kind, (Number(n) + 0.5) * long, group);
  }
}

// makeShadow moves the shadows' square with the walker, a whole texel at a time, so their edges don't crawl.
export function makeShadow(sunlight, lightDir) {
  const right = new THREE.Vector3().crossVectors(UP, lightDir).normalize();
  const up = lightDir.clone().cross(right);
  return function light(x, y, z, yaw) {
    const { target } = sunlight;
    const texel = (2 * SHADOW_M) / SHADOW_PX;
    target.position.set(x - Math.sin(yaw) * SHADOW_M * 0.6, y, z - Math.cos(yaw) * SHADOW_M * 0.6); // most of it ahead
    for (const axis of [right, up]) {
      const d = target.position.dot(axis);
      target.position.addScaledVector(axis, Math.round(d / texel) * texel - d);
    }
    sunlight.position.copy(target.position).addScaledVector(lightDir, 130);
  };
}

// makeFit keeps the renderer, the camera and the mirror (when there is one) the size the canvas asks for, within what
// the chip can keep up with.
export function makeFit(renderer, camera, canvas, mirror) {
  return function fit(shrink) {
    const { clientWidth: w, clientHeight: h } = canvas;
    if (!w || !h) return;
    const ratio = Math.min(window.devicePixelRatio, 1, Math.sqrt(MAX_PIXELS / (w * h))) * shrink;
    const size = renderer.getSize(new THREE.Vector2());
    // The renderer outlives a walk and keeps its size, so a new walk's camera is told apart by its aspect.
    if (size.x === w && size.y === h && renderer.getPixelRatio() === ratio && camera.aspect === w / h) return;
    renderer.setPixelRatio(ratio);
    renderer.setSize(w, h, false);
    if (mirror) mirror.setSize(Math.ceil(w * ratio * MIRROR_SHARE), Math.ceil(h * ratio * MIRROR_SHARE));
    camera.aspect = w / h;
    camera.updateProjectionMatrix();
  };
}

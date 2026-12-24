// The Trail engine: the pacing, quality steps, shadows and plant drawing that every hand-designed trail shares. The
// trail itself is a trail-<name> module, loaded only for the trail picked: it exports the trail's land (LENGTH_M,
// STRETCH_M, PIECES, ROWS, fine, DISTANT_M, GRASS_M, PEBBLES_M, along, angle, ground, height, view, turn, tend,
// triangles), its looks and light (looks, shapes, lights, LIGHT), its plants (plant, smalls), build() for what only it
// has, and hasWater when its water is mirrored.
import * as THREE from './vendor/three/three.module.min.js';
import { keepUp, watch } from './pace.js';
import { rendererFor } from './renderer.js';

const EYE_M = 1.68;
const LOOK_M = 9; // the walker looks at the path this far ahead
const TURN_S = 0.9;
const MAX_PIXELS = 1920 * 1080; // a bigger screen gets this many, stretched
const SHADOW_M = 42; // half the side of the square around the walker that has shadows
const SHADOW_PX = 2048;
const MIRROR_SHARE = 0.4; // of the view's width and height, for the picture the water mirrors
const CHUNK_M = 16; // trees are drawn by stretches of the trail this long, and small plants this far behind the walker
// What a graphics chip too slow for it all gets instead, step by step: the share of the pixels' width and height, of the
// grass, how near trees have all their boughs, and every how many frames the mirror and the shadows are drawn. The
// first step's "how near" is the trail's own fine.
const MIRRORED = 1; // the layer of what the water mirrors

const UP = new THREE.Vector3(0, 1, 0);

// createTrail draws a walk along the trail called name on canvas, loading its module and pictures as it goes. It
// throws when the browser has no WebGL.
export async function createTrail(canvas, name) {
  const def = await import(`./trail-${name}.js`);
  const renderer = rendererFor(canvas);
  renderer.toneMappingExposure = 1.12;
  const time = { value: 0 };
  let loaded = false;
  let failed = false;
  const manager = new THREE.LoadingManager(() => { loaded = true; }, undefined, () => { failed = true; });
  const look = def.looks(manager, Math.min(4, renderer.capabilities.getMaxAnisotropy()), time);

  const scene = new THREE.Scene();
  const camera = new THREE.PerspectiveCamera(62, 1, 0.12, 1600);
  camera.rotation.order = 'YXZ';
  const geometries = [];
  const mesh = (geometry, material, mirrored) => {
    geometries.push(geometry);
    const m = new THREE.Mesh(geometry, material);
    if (mirrored) m.layers.enable(MIRRORED);
    scene.add(m);
    return m;
  };

  // A sheet all round the trail, one column for each of offs meters right of the path and a row for each of the trail's
  // ROWS. place gives where a column's point of a row is. The last row joins the first.
  const sheet = (offs, place, y, extras) => {
    const position = [];
    const extra = Object.fromEntries(Object.keys(extras).map((n) => [n, []]));
    for (const s of def.ROWS) {
      const a = def.angle(s);
      for (const o of offs) {
        const off = typeof o === 'function' ? o(a) : o;
        const [x, z] = place(s, off);
        position.push(x, y(x, z), z);
        for (const [n, f] of Object.entries(extras)) extra[n].push(f(x, z, off, s));
      }
    }
    const g = new THREE.BufferGeometry().setIndex(def.triangles(def.ROWS.length, offs.length));
    g.setAttribute('position', new THREE.Float32BufferAttribute(position, 3));
    for (const [n, array] of Object.entries(extra)) g.setAttribute(n, new THREE.Float32BufferAttribute(array, 1));
    g.computeVertexNormals();
    return g;
  };

  const sky = mesh(new THREE.SphereGeometry(1200, 48, 32), look.sky, true);
  sky.renderOrder = -1;
  sky.frustumCulled = false;

  def.build({ scene, mesh, sheet, look, geometries, MIRRORED });

  const sunlight = new THREE.DirectionalLight(...def.lights.sun);
  sunlight.castShadow = true;
  sunlight.shadow.mapSize.set(SHADOW_PX, SHADOW_PX);
  Object.assign(sunlight.shadow.camera, { left: -SHADOW_M, right: SHADOW_M, bottom: -SHADOW_M, top: SHADOW_M, near: 1, far: 260 });
  sunlight.shadow.autoUpdate = false;
  sunlight.shadow.normalBias = 0.05;
  sunlight.shadow.bias = -0.0004;
  const skylight = new THREE.HemisphereLight(...def.lights.hemi);
  for (const light of [sunlight, skylight]) light.layers.enable(MIRRORED);
  scene.add(sunlight, sunlight.target, skylight);

  // The shapes: parts of [geometry, material] for a plant beside the path and for one farther off.
  const shapes = def.shapes(look);
  for (const shape of Object.values(shapes)) for (const [g] of Object.values(shape).flat()) geometries.push(g);

  const matrix = new THREE.Matrix4();
  const spot = new THREE.Vector3();
  const turned = new THREE.Quaternion();
  const scale = new THREE.Vector3();
  const colour = new THREE.Color();
  // One mesh for each part of a shape, with all of list, which stand in one stretch of the trail. The meshes share
  // where and what colour their instances are, also with like, an earlier mesh of the same list.
  function put(kind, lod, list, { shadow = false, mirrored = false, tint = 0.3, like } = {}) {
    let first = like;
    return (shapes[kind][lod] ?? shapes[kind].near).map(([geometry, material]) => {
      const m = new THREE.InstancedMesh(geometry, material, first ? 0 : list.length);
      if (first) {
        Object.assign(m, { instanceMatrix: first.instanceMatrix, instanceColor: first.instanceColor, count: list.length });
      } else {
        list.forEach((p, k) => {
          spot.set(p.x, (p.y ?? def.ground(p.x, p.z)) - (p.sink ?? 0) * p.size, p.z);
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
  }
  // Groups list by kind and stretch of the trail, long meters each.
  function chunks(list, long, each) {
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

  const { trees, rocks } = def.plant();
  const switched = []; // [meters into the lap of the stretch, meshes shown near by, meshes shown farther off, kind]
  chunks(trees.filter((t) => !t.far), CHUNK_M, (kind, mid, list) => {
    const near = put(kind, 'near', list, { shadow: true, mirrored: false });
    switched.push([mid, near, put(kind, 'mid', list, { mirrored: true, like: near[0] }), kind]);
  });
  chunks(trees.filter((t) => t.far), 90, (kind, mid, list) => {
    for (const lod of ['far', 'tiny']) {
      const some = list.filter((t) => t.far === lod);
      if (some.length) put(kind, lod, some, { mirrored: true, tint: 0.45 });
    }
  });
  chunks(rocks, CHUNK_M * 2, (kind, mid, list) => {
    for (const [lod, some] of [['near', list.filter((s) => s.size > 1)], ['mid', list.filter((s) => s.size <= 1)]]) {
      if (some.length) put(kind, lod, some, { shadow: true, mirrored: true });
    }
  });
  const live = new Map(); // the meshes of the small plants and pebbles, by piece of the lap
  const grow = (piece) => Object.entries(def.smalls(piece)).filter(([, list]) => list.length).flatMap(([kind, list]) => {
    const meshes = put(kind, 'near', list, { tint: kind.startsWith('grass') ? 0.5 : 0.3 });
    for (const m of meshes) m.userData.pebble = kind === 'pebble';
    return meshes;
  });
  const drop = (meshes) => meshes.forEach((m) => {
    scene.remove(m);
    m.dispose(); // its instances; the shape stays
  });

  // Leaves out what is behind the walker, s meters into the walk, or too far off to tell.
  function pick(s, thin, fine) {
    // how far ahead a stretch is, or behind when that is shorter
    const aheadM = (mid) => mid - s - Math.round((mid - s) / def.LENGTH_M) * def.LENGTH_M;
    for (const [mid, near, far, kind] of switched) {
      const close = Math.abs(aheadM(mid)) < fine;
      near.forEach((m) => { m.visible = close; });
      // what is far off however near it is along the path gets the simpler shapes
      const distant = far[0].boundingSphere.center.distanceTo(camera.position) - far[0].boundingSphere.radius > def.DISTANT_M;
      // the mirrored picture is small: it always gets the simpler trees, which only it sees when close by
      far.forEach((m, k) => {
        m.geometry = shapes[kind][distant ? 'far' : 'mid'][k][0];
        m.layers.mask = close ? 1 << MIRRORED : 1 | (1 << MIRRORED);
      });
    }
    def.tend(live, s, CHUNK_M, def.GRASS_M + def.STRETCH_M, def.STRETCH_M, grow, drop);
    for (const [piece, meshes] of live) {
      const ahead = aheadM((Math.floor(piece / def.PIECES) + 0.5) * def.STRETCH_M);
      // farther grass is thinner, which the haze and the distance hide
      const share = THREE.MathUtils.clamp(1.45 - ahead / def.GRASS_M, 0.3, 1);
      for (const m of meshes) {
        m.visible = ahead < (m.userData.pebble ? def.PEBBLES_M : def.GRASS_M) + def.STRETCH_M;
        if (!m.userData.pebble) m.count = Math.ceil(m.instanceMatrix.count * share * thin);
      }
    }
  }

  // The shadows' square goes with the walker, a whole texel at a time, so their edges don't crawl.
  const lightRight = new THREE.Vector3().crossVectors(UP, def.LIGHT).normalize();
  const lightUp = def.LIGHT.clone().cross(lightRight);
  function light(x, y, z, yaw) {
    const { target } = sunlight;
    const texel = (2 * SHADOW_M) / SHADOW_PX;
    target.position.set(x - Math.sin(yaw) * SHADOW_M * 0.6, y, z - Math.cos(yaw) * SHADOW_M * 0.6); // most of it ahead
    for (const axis of [lightRight, lightUp]) {
      const d = target.position.dot(axis);
      target.position.addScaledVector(axis, Math.round(d / texel) * texel - d);
    }
    sunlight.position.copy(target.position).addScaledVector(def.LIGHT, 130);
  }

  // The water's mirror, only for a trail that has water.
  const mirror = def.hasWater ? new THREE.WebGLRenderTarget(16, 16, { type: THREE.HalfFloatType }) : null;
  if (mirror) look.mirror.value = mirror.texture;
  const below = new THREE.PerspectiveCamera();
  below.rotation.order = 'YXZ';
  below.layers.set(MIRRORED);
  const bias = new THREE.Matrix4().set(0.5, 0, 0, 0.5, 0, 0.5, 0, 0.5, 0, 0, 0.5, 0.5, 0, 0, 0, 1);
  const aboveWater = [new THREE.Plane(UP, 0.03)];
  // Draws what the water mirrors: the view of an eye as far under the water as the walker's is over it.
  function reflect() {
    below.position.set(camera.position.x, -camera.position.y, camera.position.z);
    below.rotation.set(-camera.rotation.x, camera.rotation.y, 0);
    below.projectionMatrix.copy(camera.projectionMatrix);
    below.projectionMatrixInverse.copy(camera.projectionMatrixInverse);
    below.updateMatrixWorld();
    look.mirrorAt.value.copy(bias).multiply(below.projectionMatrix).multiply(below.matrixWorldInverse);
    renderer.clippingPlanes = aboveWater;
    renderer.setRenderTarget(mirror);
    renderer.render(scene, below);
    renderer.setRenderTarget(null);
    renderer.clippingPlanes = [];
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
    mirror?.setSize(Math.ceil(w * ratio * MIRROR_SHARE), Math.ceil(h * ratio * MIRROR_SHARE));
    camera.aspect = w / h;
    camera.updateProjectionMatrix();
  }

  const QUALITY = [[1, 1, def.fine, 2], [0.75, 0.7, 26, 4], [0.55, 0.4, 14, 8], [0.4, 0.2, 0, 32]];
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

    const [x, z] = def.along(viewM);
    const [ax, az] = def.along(viewM + LOOK_M);
    const heading = Math.atan2(x - ax, z - az);
    if (viewM - before > 10 * speedUp) yaw = null; // keepUp caught up at once: look the new way at once too
    yaw = def.turn(yaw, heading, 1 - Math.exp(-dt / TURN_S));
    // the mean height of a pace or so, so that bumps don't shake the view
    const ground = [-0.8, -0.4, 0, 0.4, 0.8].reduce((sum, d) => sum + def.height(...def.along(viewM + d)), 0) / 5;
    camera.position.set(x, ground + EYE_M, z);
    // turned off the way the path goes, not smoothed with it, so that it swings the same at any speed
    const eyes = def.view(viewM);
    camera.rotation.set(eyes.pitch, yaw + eyes.turn, 0);
    camera.updateMatrixWorld();
    sky.position.set(x, 0, z);
    light(x, ground - 0.35, z, camera.rotation.y); // the shadows' square is at the walker's feet and where the eyes go
    pick(viewM, thin, fine);
    def.actors?.(time.value, camera.position);
    fit(shrink);
    // The mirror and the shadows take turns, every other frame or less: nobody walks fast enough to see it.
    // While the view turns, a slow chip draws them more often than usual, or the reflection smears at the view's edge.
    const often = eyes.turn ? Math.min(every, 4) : every;
    frame++;
    if (mirror && frame % often === 1) reflect();
    if (frame % often === often / 2 || frame === 1) sunlight.shadow.needsUpdate = true;
    renderer.render(scene, camera);
  }

  function close() {
    look.dispose();
    mirror?.dispose();
    sunlight.dispose(); // its shadow map
    scene.children.forEach((m) => { if (m.isInstancedMesh) m.dispose(); });
    geometries.forEach((g) => g.dispose());
  }

  return { render, close, ready: () => loaded, notice: () => (failed ? "Couldn't load all of the trail's pictures." : '') };
}
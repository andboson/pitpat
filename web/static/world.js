// The Generated world: the walkable ways around the walker drawn on flat ground, seen from eye height and facing the
// way of travel. The player loads this module only for a Generated walk.
import * as THREE from './vendor/three/three.module.min.js';

const EYE_M = 1.7;
const WAY_M = 3; // drawn width of every way
const SKY = 0xbcd3e6;
const GROUND = 0x55764a;
const PAVING = 0xd9d0bf;
const FOG_M = [40, 180]; // where the haze starts and where it hides everything, within what the server lists
const REFETCH_M = 50; // ask for the ways again this far from where they were last asked for
const RETRY_MS = 5000;
const RETRY_MAX_MS = 60000; // a cell that stays broken mustn't keep the public map service busy
const TURN_S = 0.35; // time constant of a turn of the view
const M_PER_DEG = 111195;

let renderer; // one for the page: a canvas keeps one WebGL context

// createWorld draws a walk starting at origin on canvas. It throws when the browser has no WebGL.
export function createWorld(canvas, origin) {
  renderer ??= new THREE.WebGLRenderer({ canvas, antialias: true });
  renderer.setPixelRatio(Math.min(window.devicePixelRatio, 2));

  const scene = new THREE.Scene();
  scene.background = new THREE.Color(SKY);
  scene.fog = new THREE.Fog(SKY, ...FOG_M);
  const camera = new THREE.PerspectiveCamera(65, 1, 0.5, 500);

  // The ground writes no depth, so ways drawn after it can lie flush with it without flickering.
  const ground = new THREE.Mesh(
    new THREE.PlaneGeometry(1000, 1000).rotateX(-Math.PI / 2),
    new THREE.MeshBasicMaterial({ color: GROUND, depthWrite: false }),
  );
  ground.renderOrder = -1;
  const ways = new THREE.Mesh(new THREE.BufferGeometry(), new THREE.MeshBasicMaterial({ color: PAVING, side: THREE.DoubleSide }));
  ways.frustumCulled = false;
  scene.add(ground, ways);

  // Meters east (x) and south (z) of the origin, which is flat enough for the length of a walk.
  const eastM = M_PER_DEG * Math.cos((origin.lat * Math.PI) / 180);
  const flat = (p) => [(p.lon - origin.lon) * eastM, (origin.lat - p.lat) * M_PER_DEG];

  const abort = new AbortController();
  let loadedAt = null; // where the drawn ways were asked for
  let loading = false;
  let retryAt = 0;
  let retryMs = RETRY_MS;

  // Waits twice as long after each failed or partial answer in a row.
  function retryLater() {
    retryAt = performance.now() + retryMs;
    retryMs = Math.min(retryMs * 2, RETRY_MAX_MS);
  }

  async function load(lat, lon, x, z) {
    loading = true;
    try {
      const res = await fetch(`/api/walk/ways?lat=${lat}&lon=${lon}`, { signal: abort.signal });
      if (!res.ok) throw new Error(`map ways: ${res.status}`);
      const { ways: lines, partial } = await res.json();
      draw(lines);
      loadedAt = partial ? null : [x, z];
      if (partial) retryLater(); // ask again for the missing part
      else retryMs = RETRY_MS;
    } catch {
      retryLater(); // keep what is drawn
    }
    loading = false;
  }

  // Each segment is a flat strip, longer by half its width at both ends so that bends have no gaps.
  function draw(lines) {
    if (abort.signal.aborted) return;
    const xyz = [];
    for (const line of lines) {
      for (let i = 1; i < line.length; i++) {
        const [ax, az] = flat(line[i - 1]);
        const [bx, bz] = flat(line[i]);
        const len = Math.hypot(bx - ax, bz - az);
        if (len === 0) continue;
        const dx = ((bx - ax) / len) * (WAY_M / 2);
        const dz = ((bz - az) / len) * (WAY_M / 2);
        const a1 = [ax - dx - dz, 0, az - dz + dx];
        const a2 = [ax - dx + dz, 0, az - dz - dx];
        const b1 = [bx + dx - dz, 0, bz + dz + dx];
        const b2 = [bx + dx + dz, 0, bz + dz - dx];
        xyz.push(...a1, ...a2, ...b1, ...a2, ...b2, ...b1);
      }
    }
    ways.geometry.dispose();
    ways.geometry = new THREE.BufferGeometry().setAttribute('position', new THREE.Float32BufferAttribute(xyz, 3));
  }

  let viewM = 0; // meters along the path the view is at
  let yaw = null;
  let last = performance.now();

  // The treadmill counts whole meters, a few seconds apart at walking speed, so the belt's speed carries the view
  // between counts, never more than a meter ahead of them; a stopped belt holds it still.
  function advance(walked, speedKmh, dt) {
    if (walked - viewM > 10) viewM = walked; // the page was in the background: catch up at once
    if (speedKmh <= 0) return;
    const speed = speedKmh / 3.6 + (walked + 0.5 - viewM) / 4; // drift towards the count, too gently to be seen
    viewM = Math.min(walked + 1, viewM + Math.max(0, speed) * dt);
  }

  function render(steps, walked, speedKmh) {
    const now = performance.now();
    const dt = Math.min(0.1, (now - last) / 1000);
    last = now;
    advance(walked, speedKmh, dt);
    viewM = Math.min(viewM, steps[steps.length - 1].cumM); // waiting at a junction, the path ends there

    let i = Math.max(0, steps.length - 2); // the segment the view is on
    while (i > 0 && steps[i].cumM > viewM) i--;
    const a = steps[i];
    const b = steps[i + 1] ?? a;
    const span = b.cumM - a.cumM;
    const t = span > 0 ? Math.min(1, Math.max(0, (viewM - a.cumM) / span)) : 0;
    const [ax, az] = flat(a);
    const [bx, bz] = flat(b);
    const x = ax + (bx - ax) * t;
    const z = az + (bz - az) * t;

    // Turn towards the segment's direction the short way round; a Dead end is a half turn.
    if (ax !== bx || az !== bz) {
      const heading = Math.atan2(ax - bx, az - bz);
      const turn = yaw === null ? 0 : Math.atan2(Math.sin(heading - yaw), Math.cos(heading - yaw));
      yaw = yaw === null ? heading : yaw + turn * (1 - Math.exp(-dt / TURN_S));
    }
    camera.position.set(x, EYE_M, z);
    camera.rotation.y = yaw ?? 0;
    ground.position.set(x, 0, z);

    if (!loading && now >= retryAt && (!loadedAt || Math.hypot(x - loadedAt[0], z - loadedAt[1]) > REFETCH_M)) {
      load(a.lat + (b.lat - a.lat) * t, a.lon + (b.lon - a.lon) * t, x, z);
    }

    const { clientWidth: w, clientHeight: h } = canvas;
    const size = renderer.getSize(new THREE.Vector2());
    const aspect = w / Math.max(1, h);
    // The renderer outlives a walk and keeps its size, so a new walk's camera is told apart by its aspect.
    if (w !== size.x || h !== size.y || camera.aspect !== aspect) {
      renderer.setSize(w, h, false);
      camera.aspect = aspect;
      camera.updateProjectionMatrix();
    }
    renderer.render(scene, camera);
  }

  function close() {
    abort.abort();
    for (const mesh of [ground, ways]) {
      mesh.geometry.dispose();
      mesh.material.dispose();
    }
  }

  return { render, close };
}

// The look of the Generated world's plants: flat cards with cut-out leaves (CC0, from ambientCG), drawn instanced and
// swaying in a light wind. Where each stands comes from plants.js.
import * as THREE from './vendor/three/three.module.min.js';

// How far from the walker plants are drawn, in meters: nearer ones in detail, further trees simpler, the rest left out.
const DETAIL_M = 45; // trees with all their branches
const TREE_M = 170;
const BUSH_M = 70;
const GRASS_M = 40;
const REFILL_M = 4; // the walker moves this far before the nearby plants are picked again

// One palm frond, spine up: leaflets hang off it, longest in the middle, in two greens.
function frond() {
  const canvas = document.createElement('canvas');
  canvas.width = 128;
  canvas.height = 256;
  const g = canvas.getContext('2d');
  g.lineCap = 'round';
  for (let y = 252, k = 0; y > 6; y -= 5, k++) {
    const along = y / 256;
    const long = 62 * Math.sin(Math.PI * Math.min(1, 0.12 + 0.88 * (1 - along) ** 0.6)) * (0.9 + 0.1 * ((k * 7) % 3));
    for (const side of [-1, 1]) {
      g.strokeStyle = k % 2 ? '#3f7a2c' : '#5b9a36';
      g.lineWidth = 3;
      g.beginPath();
      g.moveTo(64, y);
      g.quadraticCurveTo(64 + side * long * 0.6, y - 4, 64 + side * long, y + 22); // drooping
      g.stroke();
    }
  }
  g.strokeStyle = '#8a8a4a';
  g.lineWidth = 4;
  g.beginPath();
  g.moveTo(64, 256);
  g.lineTo(64, 0);
  g.stroke();
  const t = new THREE.CanvasTexture(canvas);
  t.colorSpace = THREE.SRGBColorSpace;
  return t;
}

// A texture of one colour, for the parts that have no art.
function solid(r, g, b) {
  const t = new THREE.DataTexture(new Uint8Array([r, g, b, 255]), 1, 1);
  t.colorSpace = THREE.SRGBColorSpace;
  t.needsUpdate = true;
  return t;
}

let textures; // one set for the page
function load(anisotropy) {
  const loader = new THREE.TextureLoader();
  const get = (file, repeat) => {
    const t = loader.load(`plants/${file}`);
    t.colorSpace = THREE.SRGBColorSpace;
    t.anisotropy = anisotropy;
    if (repeat) t.wrapS = t.wrapT = THREE.RepeatWrapping;
    return t;
  };
  return {
    leaves: get('leaves.webp'), ivy: get('ivy.webp'), needles: get('needles.webp'), grass: get('grass.webp'),
    oakBark: get('bark_oak.jpg', true), firBark: get('bark_fir.jpg', true),
    frond: frond(), metal: solid(92, 98, 104), glass: solid(240, 232, 200),
  };
}

const v = (x, y, z) => new THREE.Vector3(x, y, z);
const UP = v(0, 1, 0);

// A geometry of quads, each with its corners (bottom left, bottom right, top right, top left), one normal, and how far
// the wind moves each corner, in meters.
function quads() {
  const xyz = [];
  const normal = [];
  const uv = [];
  const sway = [];
  const add = (corners, n, moves) => {
    for (const k of [0, 1, 2, 0, 2, 3]) {
      xyz.push(corners[k].x, corners[k].y, corners[k].z);
      normal.push(n.x, n.y, n.z);
      uv.push(k === 1 || k === 2 ? 1 : 0, k >= 2 ? 1 : 0);
      sway.push(moves[k]);
    }
  };
  // A card of width w and height h around its middle, spanned by right and up.
  const card = (middle, right, up, w, h, n, move) => {
    const corner = (a, b) => middle.clone().addScaledVector(right, (a * w) / 2).addScaledVector(up, (b * h) / 2);
    add([corner(-1, -1), corner(1, -1), corner(1, 1), corner(-1, 1)], n, [move, move, move, move]);
  };
  const geometry = () => new THREE.BufferGeometry()
    .setAttribute('position', new THREE.Float32BufferAttribute(xyz, 3))
    .setAttribute('normal', new THREE.Float32BufferAttribute(normal, 3))
    .setAttribute('uv', new THREE.Float32BufferAttribute(uv, 2))
    .setAttribute('sway', new THREE.Float32BufferAttribute(sway, 1));
  return { add, card, geometry };
}

// Numbers that look random and are the same every time, for the shapes of the plants.
function spread() {
  let k = 0;
  return () => (k += 0.618034) % 1;
}

// A round crown: count cards of size meters scattered through an ellipsoid at height y, lit as if they were its skin.
function crown(count, size, y, radius, tall) {
  const q = quads();
  const next = spread();
  for (let k = 0; k < count; k++) {
    const high = 1 - (2 * (k + 0.5)) / count;
    const around = k * 2.39996; // the golden angle
    const flat = Math.sqrt(1 - high * high);
    const out = v(Math.cos(around) * flat, high, Math.sin(around) * flat);
    const depth = 0.45 + 0.55 * next();
    const middle = v(out.x * radius * depth, y + out.y * tall * depth, out.z * radius * depth);
    const face = v(out.x + next() - 0.5, out.y + next() - 0.5, out.z + next() - 0.5).normalize();
    const right = v(0, 1, 0).cross(face).normalize();
    q.card(middle, right, face.clone().cross(right), size, size, out.setY(out.y + 0.7).normalize(), 0.09);
  }
  return q.geometry();
}

// Sprays of needles around a trunk, from height low to high, each reach(0..1) meters long and rising by lift for each
// meter out.
function sprays(tiers, around, low, high, reach, lift) {
  const q = quads();
  const next = spread();
  for (let t = 0; t < tiers; t++) {
    const up = t / Math.max(1, tiers - 1);
    for (let k = 0; k < around; k++) {
      const a = ((k + next() * 0.5) / around) * 2 * Math.PI + t * 2.39996;
      const long = reach(up) * (0.8 + 0.4 * next());
      const dir = v(Math.cos(a), lift, Math.sin(a)).normalize();
      const side = UP.clone().cross(dir).normalize().applyAxisAngle(dir, (next() - 0.5) * 1.2);
      const from = v(0, low + (high - low) * up + next() * 0.3, 0);
      const to = from.clone().addScaledVector(dir, long);
      const wide = long * 0.3;
      q.add([
        from.clone().addScaledVector(side, -wide), to.clone().addScaledVector(side, -wide),
        to.clone().addScaledVector(side, wide), from.clone().addScaledVector(side, wide),
      ], v(dir.x, 0.9, dir.z).normalize(), [0, 0.1, 0.1, 0]);
    }
  }
  // the tip: two sprays standing up
  for (const side of [v(1, 0, 0), v(0, 0, 1)]) {
    q.add([
      v(0, high, 0).addScaledVector(side, -0.5), v(0, high + 1.6, 0).addScaledVector(side, -0.12),
      v(0, high + 1.6, 0).addScaledVector(side, 0.12), v(0, high, 0).addScaledVector(side, 0.5),
    ], v(0, 1, 0), [0, 0.12, 0.12, 0]);
  }
  return q.geometry();
}

function trunk(bottom, top, height, sides) {
  const geometry = new THREE.CylinderGeometry(top, bottom, height, sides, 1, true).translate(0, height / 2, 0);
  const uv = geometry.attributes.uv;
  for (let k = 0; k < uv.count; k++) uv.setY(k, uv.getY(k) * (height / 2));
  geometry.setAttribute('sway', new THREE.Float32BufferAttribute(new Float32Array(uv.count), 1));
  return geometry;
}

// A palm's crown: count fronds out from its top at height y, the upper ones raised, the lower ones drooping.
function palmCrown(count, y, length) {
  const q = quads();
  for (let k = 0; k < count; k++) {
    const a = k * 2.39996;
    const rise = 0.9 - 1.5 * (k / count); // radians above level, from the top down
    const dir = v(Math.cos(a), 0, Math.sin(a));
    const side = UP.clone().cross(dir);
    const base = v(0, y, 0);
    const tip = base.clone().addScaledVector(dir, length * Math.cos(rise)).addScaledVector(UP, length * Math.sin(rise));
    q.add([
      base.clone().addScaledVector(side, -0.1), base.clone().addScaledVector(side, 0.1),
      tip.clone().addScaledVector(side, 0.95), tip.clone().addScaledVector(side, -0.95),
    ], v(0, 1, 0), [0, 0, 0.12, 0.12]);
  }
  return q.geometry();
}

// A closed cylinder standing on the ground, r0 wide at its foot and r1 at its top.
function post(r0, r1, height, sides) {
  const geometry = new THREE.CylinderGeometry(r1, r0, height, sides).translate(0, height / 2, 0);
  return geometry.setAttribute('sway', new THREE.Float32BufferAttribute(new Float32Array(geometry.attributes.position.count), 1));
}

// A street lamp: a pole, an arm along +x over the road and a shade under its end.
function lamp(t) {
  const arm = post(0.035, 0.035, 1.3, 5).rotateZ(-Math.PI / 2).translate(0, 6.4, 0);
  return [[post(0.09, 0.05, 6.5, 8), t.metal], [arm, t.metal], [post(0.28, 0.12, 0.22, 8).translate(1.25, 6.22, 0), t.glass]];
}

function tuft() {
  const q = quads();
  for (let k = 0; k < 3; k++) {
    const a = (k / 3) * Math.PI;
    const side = v(Math.cos(a) * 0.45, 0, Math.sin(a) * 0.45);
    const out = v(-Math.sin(a) * 0.15, 0, Math.cos(a) * 0.15);
    const tip = v(out.x, 0.75, out.z);
    q.add([side.clone().negate(), side, side.clone().add(tip), side.clone().negate().add(tip)], UP, [0, 0, 0.07, 0.07]);
  }
  return q.geometry();
}

// The shapes of each kind of plant: parts of [geometry, texture], near and far (none: not drawn far off).
function shapes(t) {
  const fir = (up) => 3.2 - 2.4 * up;
  const pine = (up) => 2.6 - 1.4 * up;
  return {
    oak: {
      near: [[trunk(0.32, 0.18, 5, 9), t.oakBark], [crown(90, 1.9, 6.2, 3.1, 2.6), t.leaves]],
      far: [[trunk(0.32, 0.2, 5, 4), t.oakBark], [crown(14, 3.6, 6.2, 2.6, 2.2), t.leaves]],
    },
    poplar: {
      near: [[trunk(0.22, 0.1, 6, 8), t.oakBark], [crown(80, 1.5, 7, 1.7, 4.4), t.leaves]],
      far: [[trunk(0.22, 0.12, 6, 4), t.oakBark], [crown(14, 2.6, 7, 1.3, 3.8), t.leaves]],
    },
    fir: {
      near: [[trunk(0.24, 0.05, 10, 8), t.firBark], [sprays(12, 7, 1.4, 9.6, fir, -0.25), t.needles]],
      far: [[trunk(0.24, 0.08, 9, 4), t.firBark], [sprays(5, 4, 1.8, 9.4, (up) => fir(up) * 1.15, -0.3), t.needles]],
    },
    pine: {
      near: [[trunk(0.28, 0.1, 10, 8), t.firBark], [sprays(8, 7, 6, 10.4, pine, 0.2), t.needles]],
      far: [[trunk(0.28, 0.12, 9, 4), t.firBark], [sprays(4, 5, 6.3, 10.3, (up) => pine(up) * 1.15, 0.15), t.needles]],
    },
    palm: {
      near: [[trunk(0.3, 0.17, 7.5, 8), t.oakBark], [palmCrown(16, 7.4, 3.4), t.frond]],
      far: [[trunk(0.3, 0.2, 7.5, 4), t.oakBark], [palmCrown(8, 7.4, 3.4), t.frond]],
    },
    lamp: { near: lamp(t) },
    bush: { near: [[crown(22, 0.6, 0.5, 0.65, 0.45), t.ivy]] },
    grass: { near: [[tuft(), t.grass]] },
  };
}

// Moves a shader's vertices with the wind where the geometry says.
function windy(time) {
  return (shader) => {
    shader.uniforms.time = time;
    shader.vertexShader = `uniform float time;\nattribute float sway;\n${shader.vertexShader.replace(
      '#include <begin_vertex>',
      `#include <begin_vertex>
      float phase = instanceMatrix[3].x * 0.37 + instanceMatrix[3].z * 0.23 + position.y * 0.8 + position.x;
      transformed.x += sway * (sin(time * 1.7 + phase) + 0.4 * sin(time * 4.1 + phase * 2.0));
      transformed.z += sway * 0.6 * sin(time * 1.3 + phase);`,
    )}`;
  };
}

// Leaves and grass keep the normals given them on both faces, and move with the wind.
function material(texture, time) {
  const m = new THREE.MeshLambertMaterial({ map: texture, side: THREE.DoubleSide, alphaTest: 0.4, alphaToCoverage: true });
  const wind = windy(time);
  m.onBeforeCompile = (shader) => {
    wind(shader);
    shader.fragmentShader = shader.fragmentShader.replace(
      '#include <normal_fragment_begin>',
      '#include <normal_fragment_begin>\nnormal = normalize(vNormal);',
    );
  };
  return m;
}

// createVegetation draws a walk's plants in scene.
export function createVegetation(scene, anisotropy) {
  textures ??= load(anisotropy);
  const time = { value: 0 };
  const materials = new Map();
  // A shadow has to move as its plant does, or swaying leaves flicker in their own. three.js gives these the plant's
  // cut-out when it draws the shadow.
  const depths = new Map();
  const depthOf = (texture) => {
    if (!depths.has(texture)) {
      const depth = new THREE.MeshDepthMaterial({ depthPacking: THREE.RGBADepthPacking });
      depth.onBeforeCompile = windy(time);
      depths.set(texture, depth);
    }
    return depths.get(texture);
  };
  const materialOf = (texture) => {
    if (!materials.has(texture)) materials.set(texture, material(texture, time));
    return materials.get(texture);
  };
  const kinds = shapes(textures);
  const batches = new Map(); // "oak near" to the meshes of its parts, one instance for each plant
  const matrix = new THREE.Matrix4();
  const turn = new THREE.Quaternion();
  const at = new THREE.Vector3();
  const scale = new THREE.Vector3();
  const colour = new THREE.Color();

  // Gives the batch meshes with room for count plants.
  function batch(name, parts, count) {
    let meshes = batches.get(name);
    if (meshes && meshes[0].instanceMatrix.count >= count) return meshes;
    meshes?.forEach((mesh) => { scene.remove(mesh); mesh.dispose(); });
    const room = Math.ceil(count * 1.5) + 16;
    meshes = parts.map(([geometry, texture]) => {
      const mesh = new THREE.InstancedMesh(geometry, materialOf(texture), room);
      mesh.frustumCulled = false; // the instances are all around
      // Grass is too small and too much to cast shadows, and far trees are many and their shadows lost in the haze.
      mesh.customDepthMaterial = depthOf(texture);
      mesh.castShadow = name.endsWith('near') && !name.startsWith('grass');
      mesh.receiveShadow = true;
      scene.add(mesh);
      return mesh;
    });
    batches.set(name, meshes);
    return meshes;
  }

  let filled = null; // where the walker was when the plants were last picked

  // Picks what to draw from the tiles' plants for a walker at x, z. flat gives a plant's x and z, heightAt the ground
  // under it. Call it again with changed set when the plants or the ground are no longer what they were.
  function fill(x, z, changed, tiles, flat, heightAt) {
    if (!changed && filled && Math.hypot(x - filled[0], z - filled[1]) < REFILL_M) return;
    filled = [x, z];
    const picked = new Map();
    for (const tile of tiles) {
      for (const plant of tile.plants) {
        const [px, pz] = flat(plant);
        const d = Math.hypot(px - x, pz - z);
        const { type } = plant;
        if (d > (type === 'grass' ? GRASS_M : type === 'bush' ? BUSH_M : TREE_M)) continue;
        const lod = d > DETAIL_M && kinds[type].far ? 'far' : 'near';
        const name = `${type} ${lod}`;
        if (!picked.has(name)) picked.set(name, []);
        picked.get(name).push([plant, px, pz]);
      }
    }
    for (const meshes of batches.values()) meshes.forEach((mesh) => { mesh.count = 0; });
    for (const [name, plants] of picked) {
      const [type, lod] = name.split(' ');
      const meshes = batch(name, kinds[type][lod], plants.length);
      plants.forEach(([plant, px, pz], k) => {
        at.set(px, heightAt(plant.lat, plant.lon) - 0.05, pz);
        matrix.compose(at, turn.setFromAxisAngle(UP, plant.turn), scale.setScalar(plant.size));
        colour.setRGB(0.8 + 0.3 * plant.tint, 0.85 + 0.2 * plant.tint, 0.8);
        for (const mesh of meshes) {
          mesh.setMatrixAt(k, matrix);
          mesh.setColorAt(k, colour);
        }
      });
      for (const mesh of meshes) {
        mesh.count = plants.length;
        mesh.instanceMatrix.needsUpdate = true;
        mesh.instanceColor.needsUpdate = true;
      }
    }
  }

  function dispose() {
    for (const meshes of batches.values()) meshes.forEach((mesh) => { scene.remove(mesh); mesh.dispose(); });
    for (const kind of Object.values(kinds)) {
      for (const [geometry] of [...kind.near, ...(kind.far ?? [])]) geometry.dispose();
    }
    materials.forEach((m) => m.dispose());
    depths.forEach((m) => m.dispose());
  }

  return { fill, sway: (seconds) => { time.value = seconds; }, dispose };
}

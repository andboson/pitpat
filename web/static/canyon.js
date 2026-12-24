// The canyon Trail: a hand-designed walk between red rock walls, the same on every visit and needing no map data. The
// player loads this module only for a walk through the canyon. Its land is in canyon-land.js; what it shares with the
// lake Trail is in trail-kit.js.
import * as THREE from './vendor/three/three.module.min.js';
import {
  along, angle, at, COLUMNS, flee, flock, ground, height, LENGTH_M, PATH_M, PIECE_ROWS, plant, ROWS, soar, view,
} from './canyon-land.js';
import { bird, cacti, lizard } from './canyon-life.js';
import { createWalk } from './trail-kit.js';
import { noise, triangles } from './trail-land.js';
import { birchCrown, grassClump, rock, trunk } from './trail-plants.js';

// Where the light comes from: the bearing (clockwise from -z) and height of the sun in the pictures of tools/trail/art.py.
// It shines from higher than it is seen, or the walls would leave the whole floor in shade.
const direction = (height) => new THREE.Vector3().setFromSphericalCoords(1, THREE.MathUtils.degToRad(90 - height), THREE.MathUtils.degToRad(105));
const SUN = direction(20.9);
const LIGHT = direction(40);
const HAZE = 0xc99c82;
const CHUNK_M = 32; // plants are drawn by stretches of the trail this long
const TUFTS_M = 55;
const PLANTS_M = 190;
const LIZARDS_M = 40;
const BIRDS_AHEAD_M = 220;
const BIRDS_BEHIND_M = 40;

// createTrail draws a walk through the canyon on canvas. It throws when the browser has no WebGL.
export function createTrail(canvas) {
  return createWalk(canvas, { exposure: 1.05, toSun: LIGHT, sunColour: 0xffc489, sunPower: 4.6, build: canyon });
}

// Rock where the land is steep, in the layers it was laid down in, and sand where it is flat. The pictures are laid on
// from three sides, so they stretch on no face, and at two sizes, so that their repeats don't show.
function stone(uniforms) {
  const material = new THREE.MeshLambertMaterial();
  material.shadowSide = THREE.DoubleSide; // the land is one sheet, and it casts shadows
  material.customProgramCacheKey = () => 'canyon stone';
  material.onBeforeCompile = (shader) => {
    Object.assign(shader.uniforms, uniforms);
    shader.vertexShader = `attribute float path; // 1 on the path; the boulders have none, which reads as 0
      varying float vPath;
      varying vec3 vAt, vUp;\n${shader.vertexShader.replace('#include <project_vertex>', `#include <project_vertex>
      vec4 at = vec4(transformed, 1.0);
      vec3 up = objectNormal;
      #ifdef USE_INSTANCING
        at = instanceMatrix * at;
        up = mat3(instanceMatrix) * up;
      #endif
      vPath = path;
      vAt = (modelMatrix * at).xyz;
      vUp = normalize(mat3(modelMatrix) * up);`)}`;
    shader.fragmentShader = `uniform sampler2D rockMap, rockBumps, sandMap, sandBumps;
      varying float vPath;
      varying vec3 vAt, vUp;
      vec3 sides;
      float flatness;
      vec3 around(sampler2D map, vec3 p) {
        return sides.x * texture2D(map, p.zy).rgb + sides.y * texture2D(map, p.xz).rgb + sides.z * texture2D(map, p.xy).rgb;
      }
      ${shader.fragmentShader
    .replace('#include <map_fragment>', `
      vec3 up = normalize(vUp);
      sides = pow(abs(up), vec3(4.0));
      sides /= sides.x + sides.y + sides.z;
      // farther off the picture is larger, or its repeats would show as a grid
      vec3 rock = mix(around(rockMap, vAt / 5.5), around(rockMap, vAt.yzx / 21.0), smoothstep(25.0, 90.0, distance(vAt, cameraPosition)));
      rock *= 0.55 + 0.9 * around(rockMap, vAt.zyx / 47.0).g;
      // the layers: bands of red, orange and pale stone, not quite level
      float level = vAt.y + 0.5 * sin(vAt.x * 0.11) + 0.4 * sin(vAt.z * 0.17 + vAt.x * 0.05);
      float band = sin(level * 2.1) + 0.7 * sin(level * 5.3 + 1.0) + 0.5 * sin(level * 0.8 + 2.0);
      rock *= mix(vec3(0.92, 0.6, 0.48), vec3(1.25, 1.0, 0.8), smoothstep(-0.9, 1.3, band));
      // weathered, or the low sun makes the walls glow
      rock = mix(rock, vec3(dot(rock, vec3(0.3, 0.55, 0.15))) * vec3(1.18, 0.96, 0.82), 0.58);
      vec3 sand = texture2D(sandMap, vAt.xz / 2.6).rgb * (0.75 + 0.6 * texture2D(sandMap, vAt.zx / 17.0).r) * vec3(1.2, 1.2, 1.1);
      sand = mix(sand, vec3(dot(sand, vec3(0.3, 0.55, 0.15))) * vec3(1.55, 1.3, 0.95), 0.25);
      // the path is trodden paler, with ragged edges
      sand *= 1.0 + 0.45 * smoothstep(0.25, 0.75, vPath + 2.0 * (texture2D(sandMap, vAt.xz / 3.3).r - 0.3));
      flatness = smoothstep(0.72, 0.9, up.y) * (1.0 - smoothstep(2.0, 3.5, vAt.y));
      diffuseColor.rgb = mix(rock, sand, flatness);`)
    .replace('#include <normal_fragment_begin>', `#include <normal_fragment_begin>
      {
        vec3 p = vAt / 5.5;
        vec2 bx = texture2D(rockBumps, p.zy).xy * 2.0 - 1.0, by = texture2D(rockBumps, p.xz).xy * 2.0 - 1.0, bz = texture2D(rockBumps, p.xy).xy * 2.0 - 1.0;
        vec3 rough = 1.3 * (sides.x * vec3(0.0, bx.y, bx.x) + sides.y * vec3(by.x, 0.0, by.y) + sides.z * vec3(bz.x, bz.y, 0.0));
        vec2 grain = texture2D(sandBumps, vAt.xz / 2.6).xy * 2.0 - 1.0;
        vec3 lie = inverseTransformDirection(normal, viewMatrix) + mix(rough, vec3(grain.x, 0.0, -grain.y), flatness);
        normal = normalize((viewMatrix * vec4(lie, 0.0)).xyz);
      }`)}`;
  };
  return material;
}

// The sky with its sun, and far mesas standing on a plain.
function heavens(sky, mesas) {
  return new THREE.ShaderMaterial({
    uniforms: { sky, mesas, sun: { value: SUN } }, side: THREE.BackSide, depthWrite: false, toneMapped: false,
    vertexShader: `varying vec3 ray;
      void main() {
        ray = (modelMatrix * vec4(position, 1.0)).xyz - cameraPosition;
        gl_Position = projectionMatrix * modelViewMatrix * vec4(position, 1.0);
      }`,
    fragmentShader: `uniform sampler2D sky, mesas;
      uniform vec3 sun;
      varying vec3 ray;
      void main() {
        vec3 d = normalize(ray);
        float round = atan(d.x, -d.z) / 6.2831853;
        float high = degrees(asin(clamp(d.y, -1.0, 1.0)));
        // sky.webp reaches from the zenith to 2.8 degrees below the horizon, mesas.webp from 16 to -0.6
        vec3 colour = texture2D(sky, vec2(round, clamp((high + 2.8125) / 92.8125, 0.002, 0.998))).rgb;
        float near = max(dot(d, sun), 0.0);
        colour += vec3(1.0, 0.72, 0.4) * (1.4 * pow(near, 2600.0) + 0.4 * pow(near, 220.0) + 0.12 * pow(near, 18.0));
        vec4 far = texture2D(mesas, vec2(round, clamp((high + 0.6) / 16.6, 0.002, 0.998)));
        vec3 worn = mix(far.rgb, vec3(dot(far.rgb, vec3(0.3, 0.55, 0.15))) * vec3(1.18, 0.96, 0.82), 0.3) * 0.93; // as weathered as the walls
        colour = mix(colour, worn, far.a * step(high, 15.9));
        colour = mix(colour, vec3(0.55, 0.34, 0.22), smoothstep(-0.3, -1.2, high)); // the plain
        gl_FragColor = vec4(colour, 1.0);
        #include <colorspace_fragment>
      }`,
  });
}

// A blade of dry grass, dark at its foot and pale at the tip.
function straw() {
  const canvas = document.createElement('canvas');
  canvas.width = 4;
  canvas.height = 64;
  const g = canvas.getContext('2d');
  const fade = g.createLinearGradient(0, 64, 0, 0);
  fade.addColorStop(0, '#5a4526');
  fade.addColorStop(1, '#e6cd86');
  g.fillStyle = fade;
  g.fillRect(0, 0, 4, 64);
  const t = new THREE.CanvasTexture(canvas);
  t.colorSpace = THREE.SRGBColorSpace;
  return t;
}

function canyon({ scene, camera, manager, anisotropy, time, mesh, geometries, planter, sunlight }) {
  const loader = new THREE.TextureLoader(manager);
  const textures = [];
  const load = (path, { colour = true, repeat = true } = {}) => {
    const t = loader.load(path);
    if (colour) t.colorSpace = THREE.SRGBColorSpace;
    if (repeat) t.wrapS = t.wrapT = THREE.RepeatWrapping;
    t.anisotropy = anisotropy;
    textures.push(t);
    return t;
  };
  const map = (name, options) => ({ value: load(`canyon/${name}.webp`, options) });
  const rocky = stone({
    rockMap: map('rock'), rockBumps: map('rock_n', { colour: false }), sandMap: map('sand'), sandBumps: map('sand_n', { colour: false }),
  });
  const sky = map('sky', { repeat: false });
  const mesas = map('mesas', { repeat: false });
  for (const { value } of [sky, mesas]) {
    value.wrapS = THREE.RepeatWrapping;
    value.generateMipmaps = false; // a mip would show as a seam where the picture closes round
    value.minFilter = THREE.LinearFilter;
  }

  scene.fog = new THREE.FogExp2(HAZE, 0.0022);
  scene.add(new THREE.HemisphereLight(0xb5c4e8, 0xa0603c, 2.8));
  const dome = mesh(new THREE.SphereGeometry(1200, 48, 32), heavens(sky, mesas));
  dome.renderOrder = -1;
  dome.frustumCulled = false;

  // The land: one sheet of points, so that the light on it has no seams, drawn in pieces.
  const width = COLUMNS.length;
  const position = [];
  const path = [];
  for (const s of ROWS) {
    const a = angle(s);
    for (const off of COLUMNS) {
      const [x, z] = at(a, off);
      position.push(x, ground(x, z), z);
      path.push(1 - THREE.MathUtils.smoothstep(Math.abs(off) + 0.7 * (noise(x / 1.3, z / 1.3) - 0.5), PATH_M - 0.4, PATH_M + 0.3));
    }
  }
  const whole = new THREE.BufferGeometry().setIndex(triangles(ROWS.length, width));
  const points = new THREE.Float32BufferAttribute(position, 3);
  whole.setAttribute('position', points);
  whole.computeVertexNormals();
  const trodden = new THREE.Float32BufferAttribute(path, 1);
  const index = whole.index.array;
  const perRow = (width - 1) * 6;
  for (let j = 0; j < ROWS.length; j += PIECE_ROWS) {
    const rows = Math.min(PIECE_ROWS, ROWS.length - j);
    const piece = new THREE.BufferGeometry().setIndex(new THREE.BufferAttribute(index.slice(j * perRow, (j + rows) * perRow), 1));
    piece.setAttribute('position', points);
    piece.setAttribute('path', trodden);
    piece.setAttribute('normal', whole.getAttribute('normal'));
    const box = new THREE.Box3();
    const corner = new THREE.Vector3();
    for (const i of piece.index.array) box.expandByPoint(corner.fromBufferAttribute(points, i));
    piece.boundingSphere = box.getBoundingSphere(new THREE.Sphere());
    const m = mesh(piece, rocky);
    m.castShadow = true;
    m.receiveShadow = true;
  }

  const leaves = load('trail/leaves.webp', { repeat: false });
  const cut = (color) => new THREE.MeshLambertMaterial({ map: leaves, color, emissive: color, emissiveIntensity: 0.06, side: THREE.DoubleSide, alphaTest: 0.35, alphaToCoverage: true });
  const bark = new THREE.MeshLambertMaterial({ map: load('trail/bark.webp'), color: 0x9a7e68 });
  const sage = cut(0xb9c49a);
  const green = cut(0x6f8a68);
  const skin = new THREE.MeshLambertMaterial({ vertexColors: true });
  const blade = straw();
  textures.push(blade);
  const hay = new THREE.MeshLambertMaterial({ map: blade, side: THREE.DoubleSide, emissive: 0x2a1e0c });
  const materials = [rocky, dome.material, sage, green, bark, skin, hay];

  const shapes = {
    shrub: { near: [[birchCrown(130, 0.3, 0.4, 0.65, 0.42, 7), sage]], mid: [[birchCrown(45, 0.5, 0.4, 0.65, 0.42, 7), sage]] },
    juniper: {
      near: [[trunk(0.16, 0.05, 1.8, 7, 9), bark], [birchCrown(420, 0.36, 1.7, 0.65, 1.35, 11), green]],
      mid: [[trunk(0.16, 0.05, 1.8, 5, 9), bark], [birchCrown(130, 0.62, 1.7, 0.65, 1.35, 11), green]],
    },
  };
  for (const [name, { near, mid }] of Object.entries(cacti())) shapes[name] = { near: [[near, skin]], mid: [[mid, skin]] };
  for (let k = 0; k < 4; k++) shapes[`rock${k}`] = { near: [[rock(4, 60 + k), rocky]], mid: [[rock(2, 60 + k), rocky]] };
  for (let k = 0; k < 3; k++) shapes[`grass${k}`] = { near: [[grassClump(16, 0.22, 0.45, 70 + k), hay]] };
  const put = planter(shapes, height);

  const lists = plant();
  // The lizards are meshes of their own, for they run. Theirs are too small for the shadows.
  const hides = [[0x6b5740, 0x94805e], [0x66604c, 0x878066], [0x59463a, 0x7d604a]].map(([back, band]) => lizard(back, band));
  const lizards = lists.lizards.map((p) => {
    const m = mesh(hides[p.kind], skin);
    m.scale.setScalar(p.size);
    m.receiveShadow = true;
    return [p, m];
  });
  const feathers = new THREE.MeshBasicMaterial({ color: 0x241a14, side: THREE.DoubleSide });
  materials.push(feathers);
  const vulture = bird();
  const birds = flock().map((b) => {
    const whole = mesh(vulture.body, feathers);
    whole.rotation.order = 'YXZ';
    whole.scale.setScalar(1.5);
    whole.add(new THREE.Mesh(vulture.tail, feathers));
    const wings = [1, -1].map((side) => {
      const wing = new THREE.Mesh(vulture.wing, feathers);
      wing.scale.x = side;
      whole.add(wing);
      return wing;
    });
    return [b, whole, wings];
  });
  geometries.push(vulture.tail, vulture.wing);
  const stretches = []; // [meters into the lap of the stretch, its meshes, how far ahead they are shown, is it grass]
  for (const [list, far, shadow] of [[lists.boulders, PLANTS_M, true], [lists.plants, PLANTS_M, true], [lists.tufts, TUFTS_M, false]]) {
    const groups = Map.groupBy(list, (p) => `${p.kind} ${Math.floor(p.s / CHUNK_M)}`);
    for (const [key, group] of groups) {
      const [kind, n] = key.split(' ');
      const near = put(kind, 'near', group, { shadow });
      const mid = shapes[kind].mid ? put(kind, 'mid', group, { shadow, like: near[0] }) : null;
      stretches.push([(Number(n) + 0.5) * CHUNK_M, near, mid, far, far === TUFTS_M]);
    }
  }

  // Leaves out what is far behind the walker, s meters into the walk, or too far ahead to tell.
  function pick(s, thin, fine) {
    for (const [middle, near, mid, far, grass] of stretches) {
      const ahead = middle - s - Math.round((middle - s) / LENGTH_M) * LENGTH_M;
      const shown = ahead > -CHUNK_M && ahead < far;
      const close = !mid || Math.abs(ahead) < fine;
      for (const m of near) m.visible = shown && close;
      for (const m of mid ?? []) m.visible = shown && !close;
      if (grass) for (const m of near) m.count = Math.ceil(m.instanceMatrix.count * thin);
    }
    for (const [b, whole, wings] of birds) {
      const ahead = b.s - s - Math.round((b.s - s) / LENGTH_M) * LENGTH_M;
      whole.visible = ahead > -BIRDS_BEHIND_M && ahead < BIRDS_AHEAD_M;
      if (!whole.visible) continue;
      const { x, y, z, yaw, roll, wing } = soar(b, time.value);
      whole.position.set(x, y, z);
      whole.rotation.set(0, yaw, roll);
      for (const w of wings) w.rotation.z = w.scale.x * wing;
    }
    for (const [p, m] of lizards) {
      const ahead = p.s - s - Math.round((p.s - s) / LENGTH_M) * LENGTH_M;
      const run = flee(p, ahead, time.value);
      m.visible = ahead > -CHUNK_M && ahead < LIZARDS_M;
      if (!m.visible) continue;
      const [x, z] = [p.x + p.dx * run, p.z + p.dz * run];
      m.position.set(x, height(x, z), z);
      // it wriggles as it runs
      m.rotation.y = run ? Math.atan2(p.dx, p.dz) + (run < p.run ? 0.3 * Math.sin(run * 25) : 0) : p.turn;
    }
  }

  function dispose() {
    materials.forEach((m) => m.dispose());
    textures.forEach((t) => t.dispose());
  }

  return { along, height, view, sky: dome, pick, dispose };
}

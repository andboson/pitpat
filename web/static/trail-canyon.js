// The canyon: a 1 km loop of winding sand between layered red rock walls, for the engine in trail.js. Its land is in
// trail-canyon-land.js, its plants in trail-canyon-plants.js; nothing of the lake's loads for it.
import * as THREE from './vendor/three/three.module.min.js';
import {
  COLUMNS, along, angle, dartSpot, ground, height, landPoint, LENGTH_M, nearest, PIECES, plant, ROWS, smalls, STRETCH_M,
  tend, triangles, turn, view, wallOff, lizards,
} from './trail-canyon-land.js';
import { barrel, boulder, dryClump, juniper, pear, saguaro, shrub } from './trail-canyon-plants.js';

export { along, angle, ground, height, view, turn, tend, triangles, plant, smalls, LENGTH_M, STRETCH_M, PIECES, ROWS };
export { DISTANT_M, GRASS_M, PEBBLES_M } from './trail-canyon-land.js';
export const fine = 38; // nearer plants have all their parts
export const lights = { sun: [0xffb377, 4.8], hemi: [0x9ec4e8, 0x8a5a3a, 1.5] };

// Where the light comes from: low and warm, from the left, so one side of the walls stands in shade.
const SUN_BEARING = 100;
const direction = (high) => new THREE.Vector3().setFromSphericalCoords(
  1, THREE.MathUtils.degToRad(90 - high), THREE.MathUtils.degToRad(180 - SUN_BEARING));
export const LIGHT = direction(16);

const air = `
  uniform vec3 sun;
  varying vec3 vWorld;
  vec3 hazy(vec3 colour) {
    vec3 ray = vWorld - cameraPosition;
    float far = length(ray);
    float glow = pow(max(dot(ray / max(far, 0.01), sun), 0.0), 6.0);
    vec3 haze = mix(vec3(0.55, 0.42, 0.33), vec3(1.0, 0.72, 0.42), 0.8 * glow);
    return mix(colour, haze, 1.0 - exp(-pow(far * 0.0013, 1.2)));
  }`;

const wind = `
  float phase = 0.0;
  #ifdef USE_INSTANCING
    phase = instanceMatrix[3].x * 0.37 + instanceMatrix[3].z * 0.23;
  #endif
  phase += position.y * 0.8 + position.x;
  float gust = 0.65 + 0.35 * sin(time * 0.43 + phase * 0.15);
  transformed.x += sway * gust * (sin(time * 1.6 + phase) + 0.4 * sin(time * 3.7 + phase * 2.0));
  transformed.z += sway * gust * 0.6 * sin(time * 1.25 + phase);`;

const world = `
  vec4 inWorld = vec4(transformed, 1.0);
  #ifdef USE_INSTANCING
    inWorld = instanceMatrix * inWorld;
  #endif
  vWorld = (modelMatrix * inWorld).xyz;`;

// Changes how a Lambert material is drawn: by gives GLSL for its declarations, colour, normal and light.
function drawn(material, uniforms, name, by = {}) {
  material.fog = false;
  material.customProgramCacheKey = () => `canyon ${name}`;
  material.onBeforeCompile = (shader) => {
    Object.assign(shader.uniforms, uniforms);
    shader.vertexShader = `uniform float time;
      attribute float shade, sway;
      varying float vShade;
      varying vec3 vWorld;
      ${by.vertex ?? ''}
      ${shader.vertexShader
    .replace('#include <begin_vertex>', `#include <begin_vertex>\nvShade = shade;${by.still ? '' : wind}${by.place ?? ''}`)
    .replace('#include <project_vertex>', `#include <project_vertex>${world}`)}`;
    shader.fragmentShader = `${air}
      varying float vShade;
      ${by.declare ?? ''}
      ${shader.fragmentShader
    .replace('#include <map_fragment>', by.colour ?? '#include <map_fragment>\ndiffuseColor.rgb *= mix(0.35, 1.0, vShade);')
    .replace('#include <normal_fragment_begin>', `#include <normal_fragment_begin>\n${by.normal ?? ''}`)
    .replace('#include <opaque_fragment>', `${by.light ?? ''}\noutgoingLight = hazy(outgoingLight);\n#include <opaque_fragment>`)}
      `;
  };
  return material;
}

// Triplanar lookups, so the walls hold up close from every side without stretched pictures.
const tri = `
  vec3 tri(sampler2D map, vec3 p, float size) {
    vec3 w = pow(abs(normalize(cross(dFdx(p), dFdy(p)))), vec3(3.0));
    w /= w.x + w.y + w.z;
    return w.x * texture2D(map, p.zy / size).rgb + w.y * texture2D(map, p.xz / size).rgb + w.z * texture2D(map, p.xy / size).rgb;
  }
  vec3 triB(sampler2D map, vec3 p, float size) {
    vec3 w = pow(abs(normalize(cross(dFdx(p), dFdy(p)))), vec3(3.0));
    w /= w.x + w.y + w.z;
    vec2 bx = texture2D(map, p.zy / size).xy * 2.0 - 1.0;
    vec2 by = texture2D(map, p.xz / size).xy * 2.0 - 1.0;
    vec2 bz = texture2D(map, p.xy / size).xy * 2.0 - 1.0;
    return w.x * vec3(0.0, bx.y, bx.x) + w.y * vec3(by.x, 0.0, by.y) + w.z * vec3(bz.x, bz.y, 0.0);
  }`;

// Smooth noise, 0 to 1, for breaking pictures and bands apart.
const spotsGlsl = `
  float spots(vec2 p) {
    vec2 i = floor(p), f = fract(p);
    f = f * f * (3.0 - 2.0 * f);
    vec4 q = fract(sin(vec4(0.0, 1.0, 57.0, 58.0) + dot(i, vec2(1.0, 57.0))) * 43758.5453);
    return mix(mix(q.x, q.y, f.x), mix(q.z, q.w, f.x), f.y);
  }`;
const groundDeclares = `
  uniform sampler2D sandMap, sandBumps, rockMap, rockBumps;
  varying float vOff, vRock;
  ${tri}
  vec2 at, alongX, alongY;
  ${spotsGlsl}`;
const groundColour = `
  at = vec2(vWorld.x, -vWorld.z);
  alongX = dFdx(at);
  alongY = dFdy(at);
  float blot = texture2D(sandMap, at / 9.0).g + texture2D(rockMap, at.yx / 3.7).g;
  blot = clamp((blot - 0.3) * 1.6, 0.0, 1.0);
  vec3 stone = tri(rockMap, vWorld, 2.9);
  vec3 sand = texture2D(sandMap, at / 2.2).rgb * vec3(1.08, 0.95, 0.8);
  vec3 ground = mix(sand, stone, vRock) * (0.72 + 0.55 * blot);
  // the path is beaten: closer sand, and the ripples stop at its edges
  float beaten = 1.0 - smoothstep(1.1, 2.2, abs(vOff) + 0.8 * (blot - 0.5));
  ground = mix(ground, texture2D(sandMap, at / 3.5).rgb * vec3(1.02, 0.88, 0.72) * 0.92, beaten * 0.75);
  ground *= 1.0 - (0.1 - 0.09 * beaten) * sin(vOff * 7.0 + 4.0 * blot);
  ground *= mix(1.0, 0.55, smoothstep(0.0, 6.0, vWorld.y) * vRock); // the walls' feet stay in their own shade
  diffuseColor.rgb = ground;`;
const groundNormal = `
  float near = 1.0 - smoothstep(12.0, 60.0, distance(vWorld, cameraPosition));
  if (near > 0.0) {
    vec3 bumps = (1.0 - vRock) * (texture2D(sandBumps, at / 2.2).rgb * 2.0 - 1.0)
      + vRock * triB(rockBumps, vWorld, 1.7);
    vec3 lie = inverseTransformDirection(normal, viewMatrix) + vec3(bumps.x, 0.0, -bumps.y) * 1.4 * near;
    normal = normalize((viewMatrix * vec4(lie, 0.0)).xyz);
  }`;

// looks gives the canyon's materials. manager follows the loading of their pictures.
export function looks(manager, anisotropy, time) {
  const loader = new THREE.TextureLoader(manager);
  const textures = [];
  const load = (name, { colour = true } = {}) => {
    const t = loader.load(`trail/${name}.webp`);
    if (colour) t.colorSpace = THREE.SRGBColorSpace;
    t.wrapS = t.wrapT = THREE.RepeatWrapping;
    t.anisotropy = anisotropy;
    textures.push(t);
    return { value: t };
  };
  const all = { sun: { value: LIGHT }, time };
  const materials = {};
  const sand = load('canyon-sand');
  const sandBumps = load('canyon-sand_n', { colour: false });
  const rock = load('canyon-rock');
  const rockBumps = load('canyon-rock_n', { colour: false });

  materials.ground = drawn(new THREE.MeshLambertMaterial(), {
    ...all,
    sandMap: sand, sandBumps, rockMap: rock, rockBumps,
  }, 'ground', {
    vertex: 'attribute float off, rock;\nvarying float vOff, vRock;',
    place: 'vOff = off; vRock = rock;', still: true,
    declare: groundDeclares, colour: groundColour, normal: groundNormal,
  });
  materials.rock = drawn(new THREE.MeshLambertMaterial(), { ...all, rockMap: rock, rockBumps }, 'rock',
    { still: true, declare: `uniform sampler2D rockMap, rockBumps;\n${tri}\n${spotsGlsl}`, colour: `
      // the picture at its own scale, strata along the height broken by noise, so no picture repeats as a checker
      vec3 stone = tri(rockMap, vWorld, 2.9);
      float n = clamp(spots(vWorld.xz * 0.23) + 0.6 * spots(vWorld.xz * 0.06), 0.0, 1.0);
      stone *= 0.78 + 0.3 * sin(vWorld.y * 2.2 + 3.2 * spots(vWorld.xz * 0.31) + 1.6 * spots(vWorld.xz * 0.09));
      stone *= mix(vec3(1.0, 0.96, 0.9), vec3(1.14, 0.9, 0.74), n);
      diffuseColor.rgb *= stone * mix(0.55, 1.2, vShade);`, normal: `
      vec3 lie = inverseTransformDirection(normal, viewMatrix) + triB(rockBumps, vWorld, 2.9) * 0.5;
      normal = normalize((viewMatrix * vec4(lie, 0.0)).xyz);` });

  const plain = (colour, name) => drawn(new THREE.MeshLambertMaterial({ color: colour }), all, name, { still: true });
  materials.cactus = plain(0x5f7d4a, 'cactus');
  // Trees and shrubs wear cut-out leaf cards, like the Trail's trees: the leaf picture tinted to the desert.
  const leaves = load('leaves');
  const leafy = (colour, name) => {
    const m = drawn(new THREE.MeshLambertMaterial({ map: leaves.value, color: colour, side: THREE.DoubleSide, alphaTest: 0.35, alphaToCoverage: true }),
      all, name, { normal: 'normal = normalize(vNormal);' });
    // A shadow has to move and cut as its plant does.
    m.shadow = new THREE.MeshDepthMaterial({ depthPacking: THREE.RGBADepthPacking });
    m.shadow.customProgramCacheKey = () => `canyon ${name} shadow`;
    m.shadow.onBeforeCompile = (shader) => {
      shader.uniforms.time = time;
      shader.vertexShader = `uniform float time;\nattribute float sway;\n${shader.vertexShader.replace('#include <begin_vertex>', `#include <begin_vertex>\n${wind}`)}`;
    };
    return m;
  };
  materials.juniper = leafy(0xa9ab97, 'juniper');
  materials.shrub = leafy(0xb3ab8d, 'shrub');
  materials.lizard = plain(0x8a6a4a, 'lizard');
  materials.bird = drawn(new THREE.MeshLambertMaterial({ color: 0x33291f, side: THREE.DoubleSide }), all, 'bird', { still: true });

  materials.dry = drawn(new THREE.MeshLambertMaterial({ side: THREE.DoubleSide }), { ...all }, 'dry', {
    vertex: 'varying vec2 vHue;', place: 'vHue = uv;',
    declare: 'varying vec2 vHue;',
    colour: `
      vec3 blade = mix(vec3(0.42, 0.33, 0.14), vec3(0.78, 0.64, 0.33), vHue.x * vHue.x);
      diffuseColor.rgb *= blade * mix(0.3, 1.2, vShade);`,
    normal: 'normal = normalize(vNormal);',
    light: `
      float through = pow(max(dot(normalize(vWorld - cameraPosition), sun), 0.0), 3.0);
      outgoingLight += reflectedLight.directDiffuse * vec3(1.15, 1.0, 0.5) * vShade * (0.2 + 0.8 * through);`,
  });

  // The sky, drawn: warm dust over the horizon, a low sun with a wide glow, blue only high up.
  materials.sky = new THREE.ShaderMaterial({
    uniforms: { sun: all.sun, time }, side: THREE.BackSide, depthWrite: false, toneMapped: false,
    vertexShader: `varying vec3 ray;
      void main() {
        ray = (modelMatrix * vec4(position, 1.0)).xyz - cameraPosition;
        gl_Position = projectionMatrix * modelViewMatrix * vec4(position, 1.0);
      }`,
    fragmentShader: `uniform vec3 sun;
      uniform float time;
      varying vec3 ray;
      float hash(vec2 p) { return fract(sin(dot(p, vec2(127.1, 311.7))) * 43758.5453); }
      float noise(vec2 p) {
        vec2 i = floor(p), f = fract(p);
        f = f * f * (3.0 - 2.0 * f);
        return mix(mix(hash(i), hash(i + vec2(1.0, 0.0)), f.x), mix(hash(i + vec2(0.0, 1.0)), hash(i + vec2(1.0, 1.0)), f.x), f.y);
      }
      float fbm(vec2 p) {
        float a = 0.5, r = 0.0;
        for (int k = 0; k < 4; k++) { r += a * noise(p); p = p * 2.1 + 17.0; a *= 0.5; }
        return r;
      }
      void main() {
        vec3 d = normalize(ray);
        float high = clamp(d.y, 0.0, 1.0);
        vec3 colour = mix(vec3(0.93, 0.76, 0.58), vec3(0.36, 0.55, 0.78), pow(high, 0.55));
        colour = mix(colour, vec3(0.92, 0.8, 0.66), pow(1.0 - high, 6.0));
        // soft banks of cloud over the loop, drifting, lit warm from the low sun
        vec2 uv = d.xz / (d.y + 0.12) * 0.55 + vec2(time * 0.003, time * 0.0012);
        float c = fbm(uv * 1.4);
        float bank = smoothstep(0.40, 0.70, c) * smoothstep(0.0, 0.05, d.y);
        float lit = pow(max(dot(d, sun), 0.0), 3.0);
        vec3 cloud = mix(vec3(0.62, 0.47, 0.40), vec3(1.05, 0.88, 0.72), clamp(0.25 + 0.75 * lit + 0.3 * (c - 0.5), 0.0, 1.0));
        colour = mix(colour, cloud, bank * 0.9);
        float near = max(dot(d, sun), 0.0);
        colour += vec3(1.0, 0.75, 0.45) * (2.2 * pow(near, 1400.0) + 0.6 * pow(near, 110.0) + 0.22 * pow(near, 9.0));
        gl_FragColor = vec4(colour, 1.0);
        #include <colorspace_fragment>
      }`,
  });

  function dispose() {
    for (const m of Object.values(materials)) m.dispose();
    textures.forEach((t) => t.dispose());
  }
  return { ...materials, dispose };
}

export function shapes(look) {
  // Every tree the engine switches on has near, mid and far: the walker's own view, and the simpler one the mirror
  // and the distance use.
  const juniperNear = juniper(11, 1);
  const juniperMid = juniper(11, 0)[1];
  const shapes = {
    juniper: { near: [[juniperNear[0], look.juniper], [juniperNear[1], look.juniper]], mid: [[juniperMid, look.juniper]], far: [[juniperMid, look.juniper]] },
    shrub: { near: [[shrub(21)[0], look.shrub]], mid: [[shrub(22)[0], look.shrub]], far: [[shrub(22)[0], look.shrub]] },
    saguaro: { near: saguaro(31, 2).map((g) => [g, look.cactus]), mid: [[saguaro(32, 1)[0], look.cactus]], far: [[saguaro(32, 1)[0], look.cactus]] },
    barrel: { near: [[barrel(41)[0], look.cactus]], mid: [[barrel(42)[0], look.cactus]], far: [[barrel(42)[0], look.cactus]] },
    pear: { near: pear(51).map((g) => [g, look.cactus]), mid: [[pear(52)[0], look.cactus]], far: [[pear(52)[0], look.cactus]] },
    pebble: { near: [[boulder(1, 9)[0], look.rock]] },
  };
  for (let k = 0; k < 4; k++) shapes[`rock${k}`] = { near: [[boulder(2, 20 + k)[0], look.rock]], mid: [[boulder(1, 20 + k)[0], look.rock]] };
  for (let k = 0; k < 3; k++) shapes[`grass${k}`] = { near: [[dryClump(11, 0.22, 0.55, 30 + k), look.dry]] };
  return shapes;
}

// The lizards and the birds: two instanced meshes of their own, moved by actors() as the walk goes on.
function lizardParts(look, geometries) {
  const body = new THREE.SphereGeometry(0.06, 8, 6);
  body.scale(1, 0.7, 2.2);
  const tail = new THREE.ConeGeometry(0.028, 0.24, 6);
  tail.rotateX(-Math.PI / 2);
  tail.translate(0, 0.01, -0.22);
  for (const g of [body, tail]) {
    g.setAttribute('shade', new THREE.Float32BufferAttribute(Array(g.attributes.position.count).fill(1), 1));
    g.setAttribute('sway', new THREE.Float32BufferAttribute(Array(g.attributes.position.count).fill(0), 1));
    geometries.push(g);
  }
  return [body, tail];
}

function birdGeometry() {
  const g = new THREE.BufferGeometry();
  const p = [];
  for (const e of [-1, 1]) {
    p.push(0, 0, 0.28, e * 1.15, 0.3, -0.1, e * 0.95, 0.12, -0.4, 0, 0, -0.16);
  }
  const idx = [0, 1, 2, 0, 2, 3, 4, 5, 6, 4, 6, 7];
  g.setAttribute('position', new THREE.Float32BufferAttribute(p, 3));
  g.setIndex(idx);
  g.computeVertexNormals();
  g.setAttribute('shade', new THREE.Float32BufferAttribute(Array(8).fill(1), 1));
  g.setAttribute('sway', new THREE.Float32BufferAttribute(Array(8).fill(0), 1));
  return g;
}

export let actors = null;

export function build({ scene, mesh, sheet, look, geometries }) {
  const land = mesh(sheet(COLUMNS, landPoint, ground, {
    off: (x, z, off) => off,
    rock: (x, z) => {
      const [s, d] = nearest(x, z);
      return THREE.MathUtils.smoothstep(d, wallOff(s) - 3, wallOff(s) + 1);
    },
    shade: () => 1, sway: () => 0,
  }), look.ground, true);
  land.receiveShadow = true;
  land.renderOrder = 1; // after the plants, which hide much of it

  // Mesas: flat-topped prisms far off, seen over the walls where the loop opens to a wide view.
  for (let k = 0; k < 7; k++) {
    const a = k * 0.9 + 0.4;
    const dist = 300 + 90 * ((k * 0.618) % 1);
    const high = 34 + 26 * ((k * 0.377) % 1);
    const mesa = mesh(new THREE.CylinderGeometry(high * 0.26, high * 0.42, high, 7), look.rock, false);
    mesa.position.set(Math.cos(a) * dist, high / 2 - 8, Math.sin(a) * dist);
    mesa.rotation.y = a;
  }

  // The lizards bask beside the path and dart away as the walker nears; the birds soar above the walls.
  const liz = lizards().map((l) => ({ ...l, count: 0 }));
  const [body, tail] = lizardParts(look, geometries);
  const lizardMeshes = [body, tail].map((g) => {
    const m = new THREE.InstancedMesh(g, look.lizard, liz.length);
    m.receiveShadow = true;
    scene.add(m);
    return m;
  });
  const birdGeo = birdGeometry();
  geometries.push(birdGeo);
  const birds = new THREE.InstancedMesh(birdGeo, look.bird, 4);
  birds.frustumCulled = false;
  scene.add(birds);

  const matrix = new THREE.Matrix4();
  const turned = new THREE.Quaternion();
  const spot = new THREE.Vector3();
  const scale = new THREE.Vector3(1, 1, 1);
  const euler = new THREE.Euler(0, 0, 0, 'YXZ');
  const up = new THREE.Vector3(0, 1, 0);
  actors = (t, walker) => {
    liz.forEach((l, k) => {
      if ((walker.x - l.x) ** 2 + (walker.z - l.z) ** 2 < 16) {
        l.count += 1;
        const dart = dartSpot(l, l.count);
        l.x = dart.x;
        l.z = dart.z;
      }
      matrix.compose(spot.set(l.x, height(l.x, l.z) + 0.04, l.z), turned.setFromAxisAngle(up, l.turn), scale.setScalar(l.size));
      lizardMeshes.forEach((m) => m.setMatrixAt(k, matrix));
    });
    lizardMeshes.forEach((m) => { m.instanceMatrix.needsUpdate = true; });
    for (let k = 0; k < 4; k++) {
      const a = 0.05 * t + k * 2.1 + (0.012 * k) * t;
      const r = 60 + 18 * k;
      const yaw = -a;
      matrix.compose(
        spot.set(Math.cos(a) * r, 46 + 7 * k + 2 * Math.sin(0.6 * t + k), Math.sin(a) * r),
        turned.setFromEuler(euler.set(0, yaw, 0.3)),
        scale.setScalar(1.4),
      );
      birds.setMatrixAt(k, matrix);
    }
    birds.instanceMatrix.needsUpdate = true;
  };
}
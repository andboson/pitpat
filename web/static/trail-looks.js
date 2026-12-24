// The materials of the Trail: photographed ground and rock, leaves that glow against the sun, water that mirrors the
// far shore, and one sunlit haze over all of it.
import * as THREE from './vendor/three/three.module.min.js';
import { angle, BRIDGE_AT_M, PATH_M, shoreM, STREAM_FROM } from './trail-land.js';

// Where the light comes from: the bearing (clockwise from straight ahead at the start, -z) and height of the sun in the pictures of
// tools/trail/art.py. It shines from a little higher than it is seen, so the shadows leave some light on the path.
const SUN_BEARING = 75;
const SUN_HEIGHT = 9.4;
const LIGHT_HEIGHT = 19;
const direction = (height) => new THREE.Vector3().setFromSphericalCoords(
  1, THREE.MathUtils.degToRad(90 - height), THREE.MathUtils.degToRad(180 - SUN_BEARING));
export const SUN = direction(SUN_HEIGHT);
export const LIGHT = direction(LIGHT_HEIGHT);

const air = `
  uniform vec3 sun;
  varying vec3 vWorld;
  vec3 hazy(vec3 colour) {
    vec3 ray = vWorld - cameraPosition;
    float far = length(ray);
    float glow = pow(max(dot(ray / max(far, 0.01), sun), 0.0), 6.0);
    vec3 haze = mix(vec3(0.24, 0.34, 0.43), vec3(1.0, 0.7, 0.38), 0.8 * glow);
    return mix(colour, haze, 1.0 - exp(-pow(far * 0.0011, 1.2)));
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

// Changes how a Lambert material is drawn: by gives GLSL for its declarations, colour, normal and light, and its
// own haze. Both trails' looks share it.
export function drawn(material, uniforms, name, by = {}) {
  material.fog = false;
  material.customProgramCacheKey = () => `trail ${name}`;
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
    shader.fragmentShader = `${by.air ?? air}
      varying float vShade;
      ${by.declare ?? ''}
      ${shader.fragmentShader
    .replace('#include <map_fragment>', by.colour ?? '#include <map_fragment>\ndiffuseColor.rgb *= mix(0.35, 1.0, vShade);')
    .replace('#include <normal_fragment_begin>', `#include <normal_fragment_begin>\n${by.normal ?? ''}`)
    .replace('#include <opaque_fragment>', `${by.light ?? ''}\noutgoingLight = hazy(outgoingLight);\n#include <opaque_fragment>`)}`;
  };
  return material;
}

// Leaves and blades keep the normals they are given on both faces, and let the sun through towards the eye.
export const glowing = (much) => `
  float through = pow(max(dot(normalize(vWorld - cameraPosition), sun), 0.0), 3.0);
  outgoingLight += reflectedLight.directDiffuse * vec3(1.15, 1.1, 0.5) * vShade * (0.25 + ${much} * through);`;
export const facing = 'normal = normalize(vNormal);';

const groundDeclares = `
  uniform sampler2D pathMap, pathBumps, grassMap, grassBumps, forestMap, forestBumps, shoreMap, shoreBumps;
  varying float vOff, vBirch, vMeadow, vStream, vClimb;
  vec4 share;
  vec2 alongX, alongY; // how fast the place changes from pixel to pixel
  // Smooth noise, 0 to 1, with bumps a meter apart.
  float spots(vec2 p) {
    vec2 i = floor(p), f = fract(p);
    f = f * f * (3.0 - 2.0 * f);
    vec4 q = fract(sin(vec4(0.0, 1.0, 57.0, 58.0) + dot(i, vec2(1.0, 57.0))) * 43758.5453);
    return mix(mix(q.x, q.y, f.x), mix(q.z, q.w, f.x), f.y);
  }
  // One kind of ground, looked up only where it shows: eight pictures for every pixel are too much for a small chip.
  vec3 kind(sampler2D map, vec2 at, float size, float much) {
    return much < 0.004 ? vec3(0.0) : much * textureGrad(map, at / size, alongX / size, alongY / size).rgb;
  }`;
const groundColour = `
  vec2 at = vec2(vWorld.x, -vWorld.z);
  alongX = dFdx(at);
  alongY = dFdy(at);
  float blot = texture2D(forestMap, at / 11.0).g + texture2D(forestMap, at.yx / 3.7).g; // uneven edges and tints
  blot = clamp((blot - 0.3) * 1.6, 0.0, 1.0);
  float beaten = 1.0 - smoothstep(${(PATH_M - 0.45).toFixed(2)}, ${(PATH_M + 0.75).toFixed(2)}, abs(vOff) + 0.9 * (blot - 0.5));
  beaten *= 1.0 - vStream;
  // pebbles by the lake and all down the stream's bed
  float wet = max(smoothstep(0.62, 0.2, vWorld.y + 0.35 * (blot - 0.5)) * step(0.0, vOff), smoothstep(0.2, 0.8, vStream + 0.6 * (blot - 0.5)));
  // the forest floor starts beside the path, but behind the meadow where that is, and is all over the birch wood
  float wood = smoothstep(3.5, 9.0, -vOff + 6.0 * (blot - 0.5) - 40.0 * vMeadow);
  float litter = vBirch * (0.55 + 0.45 * blot);
  wood = max(wood, litter);
  share.x = beaten;
  share.y = (1.0 - beaten) * wet;
  share.z = (1.0 - beaten) * (1.0 - wet) * wood;
  share.w = (1.0 - beaten) * (1.0 - wet) * (1.0 - wood);
  vec3 ground = kind(pathMap, at, 2.3, share.x) * vec3(1.12, 0.98, 0.84)
    + kind(shoreMap, at, 1.9, share.y)
    + kind(forestMap, at, 2.1, share.z) * mix(vec3(0.8, 0.78, 0.7), vec3(1.5, 1.3, 0.55), vBirch) // fallen birch leaves
    + kind(grassMap, at, 2.4, share.w) * mix(vec3(0.95, 1.0, 0.7), vec3(0.95, 1.08, 0.5), vMeadow);
  ground *= 0.78 + 0.44 * blot;
  ground *= mix(1.0, 0.45, smoothstep(0.16, 0.02, vWorld.y) * step(0.0, vOff)); // damp beside the water
  ground *= 1.0 - 0.25 * vStream; // and beside the stream
  // the meadow's flowers, in drifts, where they are too far off to be drawn one by one
  float off = distance(vWorld, cameraPosition);
  // past the drawn blades the meadow keeps their dark tufts, fading before they would shimmer
  float tufts = (spots(at * 2.9) + spots(at * 1.1 + 7.0) - 1.0) * (1.0 - smoothstep(40.0, 110.0, off));
  ground *= 1.0 - vMeadow * share.w * smoothstep(8.0, 35.0, off) * (0.18 - 0.55 * tufts);
  float drifts = vMeadow * share.w * smoothstep(14.0, 45.0, off);
  if (drifts > 0.0) {
    // broken into flower heads near by, which blend into one tint farther off, or they would shimmer
    float grain = (spots(at * 2.3) - 0.5) * (1.0 - smoothstep(25.0, 80.0, off));
    ground = mix(ground, vec3(0.6, 0.47, 0.03), 0.55 * drifts * smoothstep(0.4, 0.85, spots(at / 2.6) + 1.1 * grain));
    ground = mix(ground, vec3(0.42, 0.06, 0.02), 0.55 * drifts * smoothstep(0.55, 0.95, spots(at / 3.1 + 31.0) + 1.1 * grain));
  }
  // seen from far off, the open slope below the viewpoint is mottled with low growth
  float growth = min(1.0, 2.0 * vClimb) * share.w * smoothstep(40.0, 110.0, off);
  float thick = 0.65 + 0.5 * spots(at / 7.0 + 17.0) + 0.3 * spots(at / 2.0);
  ground *= mix(vec3(1.0), vec3(0.36, 0.56, 0.42), growth * min(1.0, thick));
  diffuseColor.rgb = ground;`;
const groundNormal = `
  float near = 1.0 - smoothstep(12.0, 60.0, distance(vWorld, cameraPosition));
  if (near > 0.0) {
    vec3 bumps = kind(pathBumps, at, 2.3, share.x) + kind(shoreBumps, at, 1.9, share.y)
      + kind(forestBumps, at, 2.1, share.z) + kind(grassBumps, at, 2.4, share.w);
    bumps = bumps * 2.0 - 1.0;
    vec3 lie = inverseTransformDirection(normal, viewMatrix) + vec3(bumps.x, 0.0, -bumps.y) * 1.5 * near;
    normal = normalize((viewMatrix * vec4(lie, 0.0)).xyz);
  }`;

const rockDeclares = 'uniform sampler2D rockMap, rockBumps;\nvec3 sides, spot;';
const rockColour = `
  spot = vWorld / 1.7;
  vec3 out3 = normalize(cross(dFdx(vWorld), dFdy(vWorld)));
  sides = pow(abs(out3), vec3(3.0));
  sides /= sides.x + sides.y + sides.z;
  vec3 stone = sides.x * texture2D(rockMap, spot.zy).rgb + sides.y * texture2D(rockMap, spot.xz).rgb + sides.z * texture2D(rockMap, spot.xy).rgb;
  diffuseColor.rgb *= stone * mix(0.5, 1.25, vShade) * mix(0.4, 1.0, smoothstep(0.03, 0.22, vWorld.y));`;
const rockNormal = `
  vec2 bx = texture2D(rockBumps, spot.zy).xy * 2.0 - 1.0, by = texture2D(rockBumps, spot.xz).xy * 2.0 - 1.0, bz = texture2D(rockBumps, spot.xy).xy * 2.0 - 1.0;
  vec3 lie = inverseTransformDirection(normal, viewMatrix)
    + 0.9 * (sides.x * vec3(0.0, bx.y, bx.x) + sides.y * vec3(by.x, 0.0, by.y) + sides.z * vec3(bz.x, bz.y, 0.0));
  normal = normalize((viewMatrix * vec4(lie, 0.0)).xyz);`;

// A number from 0 to 1 for each corner of the noise's lattice, good far from 0 too.
const HASH = `float hash(vec2 p) {
        vec3 q = fract(p.xyx * 0.1031);
        q += dot(q, q.yzx + 33.33);
        return fract((q.x + q.y) * q.z);
      }`;

// looks gives the Trail's materials. manager follows the loading of their pictures.
export function looks(manager, anisotropy, time) {
  const loader = new THREE.TextureLoader(manager);
  const textures = [];
  const load = (name, { colour = true, repeat = true } = {}) => {
    const t = loader.load(`trail/${name}.webp`);
    if (colour) t.colorSpace = THREE.SRGBColorSpace;
    if (repeat) t.wrapS = t.wrapT = THREE.RepeatWrapping;
    t.anisotropy = anisotropy;
    textures.push(t);
    return { value: t };
  };
  const bumps = (name) => load(`${name}_n`, { colour: false });
  const all = { sun: { value: SUN }, time };
  const materials = {};

  materials.ground = drawn(new THREE.MeshLambertMaterial(), {
    ...all,
    pathMap: load('path'), pathBumps: bumps('path'), grassMap: load('grass'), grassBumps: bumps('grass'),
    forestMap: load('forest'), forestBumps: bumps('forest'), shoreMap: load('shore'), shoreBumps: bumps('shore'),
  }, 'ground', {
    vertex: 'attribute float off, birch, meadow, stream, climb;\nvarying float vOff, vBirch, vMeadow, vStream, vClimb;',
    place: 'vOff = off; vBirch = birch; vMeadow = meadow; vStream = stream; vClimb = climb;', still: true,
    declare: groundDeclares, colour: groundColour, normal: groundNormal,
  });
  materials.rock = drawn(new THREE.MeshLambertMaterial(), { ...all, rockMap: load('rock'), rockBumps: bumps('rock') }, 'rock',
    { still: true, declare: rockDeclares, colour: rockColour, normal: rockNormal });

  const bark = load('bark').value;
  materials.bark = drawn(new THREE.MeshLambertMaterial({ map: bark, normalMap: bumps('bark').value, color: 0x9c9a94 }), all, 'bark', { still: true });
  const birch = birchBark();
  textures.push(birch);
  materials.birchBark = drawn(new THREE.MeshLambertMaterial({ map: birch, color: 0xd8d4cc }), all, 'birch bark', { still: true });

  const wood = woodGrain();
  textures.push(wood);
  materials.wood = drawn(new THREE.MeshLambertMaterial({ map: wood }), all, 'wood', { still: true });

  const leafy = (map, name, much) => {
    const m = new THREE.MeshLambertMaterial({ map, side: THREE.DoubleSide, alphaTest: 0.35, alphaToCoverage: true });
    drawn(m, all, name, { normal: facing, light: glowing(much) });
    // A shadow has to move as its plant does; three.js gives this one the plant's cut-out.
    m.shadow = new THREE.MeshDepthMaterial({ depthPacking: THREE.RGBADepthPacking });
    m.shadow.customProgramCacheKey = () => 'trail shadow';
    m.shadow.onBeforeCompile = (shader) => {
      shader.uniforms.time = time;
      shader.vertexShader = `uniform float time;\nattribute float sway;\n${shader.vertexShader.replace('#include <begin_vertex>', `#include <begin_vertex>${wind}`)}`;
    };
    return m;
  };
  materials.boughs = leafy(load('boughs', { repeat: false }).value, 'boughs', '1.1');
  materials.leaves = leafy(load('leaves', { repeat: false }).value, 'leaves', '2.2');

  materials.spire = drawn(new THREE.MeshLambertMaterial({ color: 0x2c3a1c, side: THREE.DoubleSide }), all, 'spire', { still: true });

  const blades = (name, colour, uniforms, declares = '') => drawn(new THREE.MeshLambertMaterial({ side: THREE.DoubleSide }), { ...all, ...uniforms }, name, {
    vertex: 'varying vec2 vHue;', place: 'vHue = uv;', declare: `varying vec2 vHue;\n${declares}`, colour, normal: facing, light: glowing('2.4'),
  });
  materials.grass = blades('grass', `
    vec3 blade = mix(vec3(0.12, 0.17, 0.035), vec3(0.3, 0.29, 0.09), vHue.x * vHue.x);
    diffuseColor.rgb *= blade * mix(0.28, 1.25, vShade);`);
  materials.lupin = blades('lupin', `
    vec3 petal = mix(vec3(0.16, 0.07, 0.42), vec3(0.45, 0.25, 0.7), vHue.x * vShade);
    diffuseColor.rgb *= mix(vec3(0.09, 0.15, 0.04), petal, step(0.75, vHue.y));`);
  // The flat flowers differ only by their colours, so they share one shader, made at the start with the daisy's: one
  // made when the first flower of its kind grows would hold a frame up.
  const flat = (heart, petals) => blades('flat flower', `
    vec3 petal = mix(heart, petals, step(0.75, vHue.y));
    diffuseColor.rgb *= mix(vec3(0.09, 0.15, 0.04), petal, step(0.25, vHue.y));`,
  { heart: { value: new THREE.Vector3(...heart) }, petals: { value: new THREE.Vector3(...petals) } }, 'uniform vec3 heart, petals;');
  materials.daisy = flat([0.75, 0.45, 0.03], [0.8, 0.8, 0.74]);
  materials.poppy = flat([0.04, 0.02, 0.01], [0.75, 0.05, 0.02]);
  materials.buttercup = flat([0.8, 0.45, 0.01], [0.9, 0.62, 0.01]);

  const sky = load('sky', { repeat: false });
  const mountains = load('mountains', { repeat: false });
  for (const { value } of [sky, mountains]) {
    value.wrapS = THREE.RepeatWrapping;
    value.generateMipmaps = false; // a mip would show as a seam where the picture closes round
    value.minFilter = THREE.LinearFilter;
  }
  materials.sky = new THREE.ShaderMaterial({
    uniforms: { sky, mountains, sun: all.sun }, side: THREE.BackSide, depthWrite: false, toneMapped: false,
    vertexShader: `varying vec3 ray;
      void main() {
        ray = (modelMatrix * vec4(position, 1.0)).xyz - cameraPosition; // from the eye, and from the mirrored one
        gl_Position = projectionMatrix * modelViewMatrix * vec4(position, 1.0);
      }`,
    fragmentShader: `uniform sampler2D sky, mountains;
      uniform vec3 sun;
      varying vec3 ray;
      void main() {
        vec3 d = normalize(ray);
        float round = atan(d.x, -d.z) / 6.2831853;
        float high = degrees(asin(clamp(d.y, -1.0, 1.0)));
        // sky.webp reaches from the zenith to 2.8 degrees below the horizon, mountains.webp from 21 to -0.6
        vec3 colour = texture2D(sky, vec2(round, clamp((high + 2.8125) / 92.8125, 0.002, 0.998))).rgb;
        float near = max(dot(d, sun), 0.0);
        colour += vec3(1.0, 0.75, 0.4) * (1.6 * pow(near, 2600.0) + 0.45 * pow(near, 220.0) + 0.16 * pow(near, 18.0));
        vec4 peaks = texture2D(mountains, vec2(round, clamp((high + 0.6) / 21.6, 0.002, 0.998)));
        peaks.a *= step(high, 20.9);
        peaks.rgb = mix(peaks.rgb, vec3(1.0, 0.75, 0.45), 0.55 * pow(near, 5.0));
        peaks.rgb = mix(peaks.rgb, vec3(0.5, 0.58, 0.64), 0.3 * smoothstep(2.5, 0.0, high)); // mist in the valley
        gl_FragColor = vec4(mix(colour, peaks.rgb, peaks.a), 1.0);
        #include <colorspace_fragment>
      }`,
  });

  const mirror = { value: null };
  const mirrorAt = { value: new THREE.Matrix4() };
  materials.water = new THREE.ShaderMaterial({
    uniforms: { ...all, mirror, mirrorAt }, transparent: true,
    vertexShader: `uniform mat4 mirrorAt;
      attribute float depth;
      varying float vDepth;
      varying vec4 vMirror;
      varying vec3 vWorld;
      void main() {
        vDepth = depth;
        vWorld = position;
        vMirror = mirrorAt * vec4(position, 1.0);
        gl_Position = projectionMatrix * viewMatrix * vec4(position, 1.0);
      }`,
    fragmentShader: `uniform sampler2D mirror;
      uniform float time;
      varying float vDepth;
      varying vec4 vMirror;
      ${air}
      ${HASH}
      // The slope of smooth noise at p.
      vec2 slope(vec2 p) {
        vec2 i = floor(p), f = fract(p);
        vec2 u = f * f * (3.0 - 2.0 * f), du = 6.0 * f * (1.0 - f);
        float a = hash(i), b = hash(i + vec2(1.0, 0.0)), c = hash(i + vec2(0.0, 1.0)), d = hash(i + 1.0);
        return du * vec2(mix(b - a, d - c, u.y), mix(c - a, d - b, u.x));
      }
      void main() {
        vec3 ray = vWorld - cameraPosition;
        float far = length(ray);
        ray /= far;
        vec2 p = vWorld.xz;
        float calm = 0.35 + 0.65 * smoothstep(0.0, 1.5, vDepth); // no waves on the very edge
        vec2 s = 0.022 * slope(p * 0.55 + time * vec2(0.25, 0.12)) + 0.02 * slope(p.yx * 1.3 - time * vec2(0.3, 0.42));
        s += 0.028 * slope(p * 3.6 + time * vec2(-0.7, 0.5)) * (1.0 - smoothstep(15.0, 60.0, far));
        s *= 0.35 + 1.3 * smoothstep(0.35, 0.75, 0.5 + slope(p * 0.035 + time * 0.02).x); // cat's paws
        s *= calm;
        vec3 n = normalize(vec3(-s.x, 1.0, -s.y));
        float facing = max(dot(-ray, n), 0.0);
        float shine = 0.03 + 0.97 * pow(1.0 - facing, 5.0);
        vec2 at = vMirror.xy / vMirror.w + s * vec2(0.9, 1.6) * min(1.0, 8.0 / far + 0.25);
        vec3 seen = texture2D(mirror, clamp(at, 0.001, 0.999)).rgb;
        vec3 deep = mix(vec3(0.03, 0.09, 0.075), vec3(0.008, 0.035, 0.045), smoothstep(0.3, 2.5, vDepth));
        vec3 colour = mix(deep, seen, shine);
        vec3 bounced = reflect(ray, n);
        bounced.y = abs(bounced.y);
        float glint = max(dot(bounced, sun), 0.0);
        colour += vec3(1.0, 0.78, 0.45) * (7.0 * pow(glint, 700.0) + 0.35 * pow(glint, 40.0));
        float seenThrough = exp(-max(vDepth, 0.0) * 1.7 / max(0.25, -ray.y + 0.15));
        float edge = smoothstep(0.0, 0.05, vDepth);
        gl_FragColor = vec4(hazy(colour), edge * max(shine, 1.0 - 0.85 * seenThrough));
        #include <tonemapping_fragment>
        #include <colorspace_fragment>
      }`,
  });

  // The stream's water, its ripples and streaks of foam running down it to the lake.
  materials.stream = new THREE.ShaderMaterial({
    uniforms: all, transparent: true, side: THREE.DoubleSide,
    vertexShader: `attribute vec2 flow;
      varying vec2 vFlow;
      varying vec3 vWorld;
      void main() {
        vFlow = flow;
        vWorld = position;
        gl_Position = projectionMatrix * viewMatrix * vec4(position, 1.0);
      }`,
    fragmentShader: `uniform float time;
      varying vec2 vFlow;
      ${air}
      ${HASH}
      float spots(vec2 p) {
        vec2 i = floor(p), f = fract(p);
        f = f * f * (3.0 - 2.0 * f);
        vec4 q = vec4(hash(i), hash(i + vec2(1.0, 0.0)), hash(i + vec2(0.0, 1.0)), hash(i + 1.0));
        return mix(mix(q.x, q.y, f.x), mix(q.z, q.w, f.x), f.y);
      }
      void main() {
        vec3 ray = normalize(vWorld - cameraPosition);
        // vFlow.y grows towards the lake, so what is taken time behind it moves that way
        float run = vFlow.y - time * 1.2;
        float ripple = spots(vec2(vFlow.x * 3.2, run * 1.4)) + spots(vec2(vFlow.x * 6.0 + 9.0, (vFlow.y - time * 1.7) * 2.8)) - 1.0;
        float shine = 0.04 + 0.7 * pow(1.0 - clamp(-ray.y + 0.12 * ripple, 0.0, 1.0), 4.0);
        vec3 colour = mix(vec3(0.012, 0.04, 0.03), vec3(0.22, 0.34, 0.45), shine);
        colour *= 1.0 + 0.6 * ripple; // the ripples' own light and shade
        float foam = 0.7 * smoothstep(0.25, 0.65, ripple) * smoothstep(0.35, 0.65, spots(vec2(vFlow.x * 2.6, run * 0.5)));
        colour = mix(colour, vec3(0.65, 0.7, 0.72), foam);
        float ends = smoothstep(${STREAM_FROM.toFixed(1)}, ${(STREAM_FROM + 12).toFixed(1)}, vFlow.y) * (1.0 - smoothstep(${(shoreM(angle(BRIDGE_AT_M)) - 2).toFixed(2)}, ${shoreM(angle(BRIDGE_AT_M)).toFixed(2)}, vFlow.y));
        ends *= 1.0 - smoothstep(2.0, 3.0, abs(vFlow.x)); // and soft at the sides, where no bank hides them
        gl_FragColor = vec4(hazy(colour), ends * clamp(0.6 + 0.35 * shine + foam, 0.0, 0.95));
        #include <tonemapping_fragment>
        #include <colorspace_fragment>
      }`,
  });

  function dispose() {
    for (const m of Object.values(materials)) {
      m.shadow?.dispose();
      m.dispose();
    }
    textures.forEach((t) => t.dispose());
  }
  return { ...materials, mirror, mirrorAt, dispose };
}

// Weathered planks' grain, running along the picture, drawn here.
function woodGrain() {
  const canvas = document.createElement('canvas');
  canvas.width = 256;
  canvas.height = 64;
  const g = canvas.getContext('2d');
  g.fillStyle = '#86694a';
  g.fillRect(0, 0, 256, 64);
  let k = 7;
  const next = () => (k = (k * 16807 + 11) % 2147483647) / 2147483647;
  for (let i = 0; i < 220; i++) {
    g.fillStyle = next() < 0.6 ? `rgba(48,32,20,${0.15 + 0.4 * next()})` : `rgba(178,160,134,${0.15 + 0.3 * next()})`;
    g.fillRect(next() * 300 - 44, next() * 64, 20 + next() * 130, 0.5 + next() * 1.6);
  }
  const t = new THREE.CanvasTexture(canvas);
  t.colorSpace = THREE.SRGBColorSpace;
  return t;
}

// White bark with dark scars, drawn here.
function birchBark() {
  const canvas = document.createElement('canvas');
  canvas.width = 128;
  canvas.height = 256;
  const g = canvas.getContext('2d');
  g.fillStyle = '#cfc8ba';
  g.fillRect(0, 0, 128, 256);
  let k = 0;
  const next = () => (k = (k * 16807 + 11) % 2147483647) / 2147483647;
  for (let i = 0; i < 260; i++) {
    const dark = i < 34;
    g.fillStyle = dark ? `rgba(38,32,28,${0.5 + 0.5 * next()})` : `rgba(${next() > 0.5 ? '245,240,230' : '140,128,112'},.3)`;
    g.beginPath();
    g.ellipse(next() * 128, next() * 256, (dark ? 4 : 8) + next() * 16, 0.6 + next() * (dark ? 3 : 1.6), 0, 0, 7);
    g.fill();
  }
  const t = new THREE.CanvasTexture(canvas);
  t.colorSpace = THREE.SRGBColorSpace;
  t.wrapS = t.wrapT = THREE.RepeatWrapping;
  return t;
}

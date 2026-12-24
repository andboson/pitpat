// The materials of the desert canyon trail: sand and pale path on the floor, layered red rock on the walls, a warm
// dusty haze over all of it, and a sky of dusty blue with the mesas on the horizon. Its own light: a low warm sun,
// so the shaded side of the canyon stays in shadow.
import * as THREE from './vendor/three/three.module.min.js';
import { drawn, facing, glowing } from './trail-looks.js';

// Where the light comes from: the bearing (clockwise from straight ahead at the start, -z) and height of the sun, as
// in tools/trail/art.py. It shines from a little higher than it is seen, so the shadows leave some light on the path.
const SUN_BEARING = 260;
const LIGHT_HEIGHT = 16;
const direction = (height) => new THREE.Vector3().setFromSphericalCoords(
  1, THREE.MathUtils.degToRad(90 - height), THREE.MathUtils.degToRad(180 - SUN_BEARING));
export const LIGHT = direction(LIGHT_HEIGHT);

// The canyon's haze: warm dust, redder towards the sun than the lake's cool air.
const air = `
  uniform vec3 sun;
  varying vec3 vWorld;
  vec3 hazy(vec3 colour) {
    vec3 ray = vWorld - cameraPosition;
    float far = length(ray);
    float glow = pow(max(dot(ray / max(far, 0.01), sun), 0.0), 6.0);
    vec3 haze = mix(vec3(0.55, 0.42, 0.3), vec3(1.0, 0.72, 0.42), 0.85 * glow);
    return mix(colour, haze, 1.0 - exp(-pow(far * 0.0012, 1.2)));
  }`;

export function looks(manager, anisotropy, time) {
  const textures = [];
  const load = (name, { colour = true, repeat = true } = {}) => {
    const t = new THREE.TextureLoader(manager).load(`trail/${name}.webp`);
    t.colorSpace = colour ? THREE.SRGBColorSpace : THREE.NoColorSpace;
    if (repeat) t.wrapS = t.wrapT = THREE.RepeatWrapping;
    t.anisotropy = anisotropy;
    textures.push(t);
    return { value: t }; // as a uniform's value, as the lake's looks does
  };
  const mesas = load('mesas', { repeat: false });
  mesas.value.wrapS = THREE.RepeatWrapping;
  mesas.value.generateMipmaps = false; // a mip would show as a seam where the picture closes round
  mesas.value.minFilter = THREE.LinearFilter;

  const all = { sun: { value: LIGHT.clone() }, time };
  const materials = {};

  materials.ground = drawn(new THREE.MeshLambertMaterial(), { ...all, sandMap: load('sand'), wallMap: load('wall') }, 'canyon ground', {
    air,
    vertex: 'attribute float wall, sand;\nvarying float vWall, vSand;',
    place: 'vWall = wall; vSand = sand;',
    declare: `uniform sampler2D sandMap, wallMap;
      varying float vWall, vSand;`,
    colour: `vec3 floorC = texture2D(sandMap, vWorld.xz * 0.35).rgb;
      floorC = mix(floorC * vec3(0.88, 0.72, 0.56), floorC * vec3(1.12, 1.02, 0.86), vSand); // the path is paler sand
      float grain = texture2D(wallMap, vWorld.xz * 0.6).r;
      float band = 0.5 + 0.5 * sin(vWorld.y * 0.8 + grain * 5.0); // the layers of the red rock
      vec3 wallC = texture2D(wallMap, vec2(vWorld.x * 0.13 + vWorld.z * 0.11, vWorld.y * 0.24)).rgb;
      wallC *= mix(vec3(0.72, 0.5, 0.42), vec3(1.08, 0.9, 0.75), band);
      diffuseColor.rgb *= mix(floorC, wallC, vWall) * mix(0.35, 1.0, vShade);`,
  });

  // The boulders and the juniper's trunk wear the same red rock, in blocks rather than layers.
  const rocky = (name, colour) => drawn(new THREE.MeshLambertMaterial(), { ...all, wallMap: load('wall') }, name, {
    still: true,
    declare: 'uniform sampler2D wallMap;',
    colour: `vec3 tex = texture2D(wallMap, vWorld.xz * 0.5 + vWorld.y * 0.3).rgb;
      diffuseColor.rgb *= tex * ${colour} * mix(0.35, 1.0, vShade);`,
  });
  materials.rock = rocky('canyon rock', 'mix(vec3(0.9, 0.62, 0.5), vec3(1.12, 0.95, 0.8), 0.5 + 0.5 * sin(vWorld.y * 2.0))');
  materials.bark = rocky('canyon bark', 'vec3(0.75, 0.6, 0.5)');

  materials.cactus = drawn(new THREE.MeshLambertMaterial({ color: 0x55703c }), all, 'cactus', { still: true });
  materials.shrub = drawn(new THREE.MeshLambertMaterial({ color: 0x59603a }), all, 'shrub', { still: true });
  materials.crown = drawn(new THREE.MeshLambertMaterial({ color: 0x66745a }), all, 'juniper', { still: true });

  const blades = drawn(new THREE.MeshLambertMaterial({ side: THREE.DoubleSide }), { ...all }, 'canyon grass', {
    vertex: 'varying vec2 vHue;', place: 'vHue = uv;',
    declare: 'varying vec2 vHue;',
    colour: `vec3 blade = mix(vec3(0.42, 0.36, 0.16), vec3(0.6, 0.52, 0.28), vHue.x * vHue.x);
      diffuseColor.rgb *= blade * mix(0.3, 1.2, vShade);`,
    normal: facing, light: glowing('1.2'),
  });
  materials.grass = blades;

  materials.sky = new THREE.ShaderMaterial({
    uniforms: { mesas, sun: all.sun }, side: THREE.BackSide, depthWrite: false, toneMapped: false,
    vertexShader: `varying vec3 ray;
      void main() {
        ray = (modelMatrix * vec4(position, 1.0)).xyz - cameraPosition; // from the eye, and from the mirrored one
        gl_Position = projectionMatrix * modelViewMatrix * vec4(position, 1.0);
      }`,
    fragmentShader: `uniform sampler2D mesas;
      uniform vec3 sun;
      varying vec3 ray;
      void main() {
        vec3 d = normalize(ray);
        float high = degrees(asin(clamp(d.y, -1.0, 1.0)));
        // dusty blue overhead, warm dust at the horizon
        vec3 colour = mix(vec3(0.85, 0.62, 0.42), vec3(0.28, 0.34, 0.42), smoothstep(-2.0, 55.0, high));
        float near = max(dot(d, sun), 0.0);
        colour += vec3(1.0, 0.75, 0.45) * (1.4 * pow(near, 2600.0) + 0.5 * pow(near, 180.0) + 0.2 * pow(near, 16.0));
        // mesas.webp reaches from 13.5 degrees down to below the horizon
        vec4 mesa = texture2D(mesas, vec2(atan(d.x, -d.z) / 6.2831853, clamp((high + 0.6) / 14.1, 0.002, 0.998)));
        mesa.a *= step(high, 13.4);
        mesa.rgb = mix(mesa.rgb, vec3(1.0, 0.72, 0.42), 0.5 * pow(near, 5.0));
        gl_FragColor = vec4(mix(colour, mesa.rgb, mesa.a), 1.0);
        #include <colorspace_fragment>
      }`,
  });

  function dispose() {
    for (const m of Object.values(materials)) m.dispose();
    textures.forEach((t) => t.dispose());
  }
  return { ...materials, dispose };
}

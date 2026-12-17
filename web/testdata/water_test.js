
// A canvas context that writes down what is painted. Path points keep the transform they were added under.
function context(log, side = 112) {
  let path = [];
  let at = [1, 0, 0, 1, 0, 0];
  const g = {
    canvas: { width: side, height: side },
    setTransform: (...m) => { at = m; },
    resetTransform: () => { at = [1, 0, 0, 1, 0, 0]; },
    fillRect: (...box) => log.push(['fillRect', g.fillStyle, at, box]),
    beginPath: () => { path = []; },
    moveTo: (x, y) => path.push([[Math.round(at[0] * x + at[4]), Math.round(at[3] * y + at[5])]]),
    lineTo: (x, y) => path.at(-1).push([Math.round(at[0] * x + at[4]), Math.round(at[3] * y + at[5])]),
    closePath: () => {},
    fill: (rule) => log.push(['fill', g.fillStyle, rule, path]),
    stroke: () => log.push(['stroke', g.strokeStyle, g.lineWidth, path, at[3] / at[0], g.lineCap, g.lineJoin]),
  };
  return g;
}

// the canvas of a tile 100 pixels a side, onto which areas and ways are traced
const trace = (g) => (points) => points.forEach(([x, y], k) => (k ? g.lineTo(x, y) : g.moveTo(x, y)));
const paint = (areas, ways, stretch = 1) => {
  const log = [];
  const g = context(log);
  const wet = paintWater(g, areas, ways, trace(g), { tilePx: 100, width: 6, stretch });
  return { wet, log };
};
const square = (at, size) => [[at, at], [at + size, at], [at + size, at + size], [at, at + size], [at, at]];
const fail = (what) => { console.error(what); process.exitCode = 1; };
const same = (got, want, what) => {
  if (JSON.stringify(got) !== JSON.stringify(want)) fail(`${what}: ${JSON.stringify(got)}, want ${JSON.stringify(want)}`);
};

const lake = { kind: 'water', rings: [square(0, 100), square(40, 20)] }; // with an island
const way = { points: [[0, 50], [100, 50]] };
const { wet, log } = paint([{ kind: 'grass', rings: [square(0, 100)] }, lake], [way]);
same(wet, true, 'a tile with a lake');
same(log.map((l) => l.slice(0, 2)), [['fillRect', '#000'], ['fill', '#fff'], ['stroke', '#000']], 'land, then water, then ways');
same(log[1][2], 'evenodd', 'an island stays land');
// the mask reaches PAD (6%) of a tile past each edge: 100 tile pixels are 100 of its 112
same(log[1][3].map((ring) => [ring[0], ring[2]]), [[[6, 6], [106, 106]], [[46, 46], [66, 66]]], 'the rings, island too');
same(log[2].slice(2), [6, [[[6, 56], [106, 56]]], 1, 'round', 'round'], 'the way across stays land, with no gaps at turns');
same(paint([lake], [way], 2).log[2].slice(3, 5), [[[[6, 56], [106, 56]]], 2], 'the pen is stretched, not the path');
same(paint([lake], [{ ...way, tunnel: true }]).log[2][3], [], 'a tunnel leaves the water whole');
same(paint([lake], [{ ...way, bridge: 'yes' }]).log[2][3], [], 'and so does a bridge');
const pond = { kind: 'water', rings: [square(10, 10)] };
same(paint([lake, pond], []).log[2][3].length, 1, 'each area is filled alone, or overlapping ones would cut holes');
same(paint([lake], [way]).log, paint([lake], [way]).log, 'the same on every visit');
// on a canvas twice the size everything lands twice as far, and the pen is twice as wide
const big = [];
let pen;
const large = context(big, 224);
large.stroke = () => { pen = large.lineWidth; };
const setTransform = large.setTransform;
let scaleX;
large.setTransform = (...m) => { scaleX = m[0]; setTransform(...m); };
paintWater(large, [lake], [way], trace(large), { tilePx: 100, width: 6, stretch: 1 });
same([big[1][3][0][0], big[1][3][0][2], Math.round(pen * scaleX)], [[12, 12], [212, 212], 12], 'the mask fills its canvas');
// a mask canvas is painted again: its black ground has to cover it all, whatever transform was left behind
const reused = [];
const again = context(reused);
for (let n = 0; n < 2; n++) paintWater(again, [lake], [way], trace(again), { tilePx: 100, width: 6, stretch: 1 });
same(reused.filter((l) => l[0] === 'fillRect').map((l) => l[2]), Array(2).fill([1, 0, 0, 1, 0, 0]), 'the whole canvas is cleared');
same(reused[0][3], [0, 0, 112, 112], 'from edge to edge');
same(paint([{ kind: 'grass', rings: [square(0, 100)] }], [way]), { wet: false, log: [] }, 'no water, nothing painted');

// The water goes into the shader three.js really uses, before the haze, so far water fades like the ground.
const THREE = await import('./static/vendor/three/three.module.min.js');
const material = {};
addWater(material, { waterMask: { value: null }, anyWater: { value: false }, time: { value: 0 } });
const { vertexShader, fragmentShader, uniforms } = THREE.ShaderLib.lambert;
const shader = { vertexShader, fragmentShader, uniforms: { ...uniforms } };
material.onBeforeCompile(shader);
const [water, haze] = ['skyColour(r, 2)', '#include <fog_fragment>'].map((s) => shader.fragmentShader.lastIndexOf(s));
if (water < 0 || water > haze) fail('no water before the haze');
if (water < shader.fragmentShader.indexOf('#include <tonemapping_fragment>')) fail('the reflected sky is tone mapped');
// The shader can't run here, so each thing the water does is held to the line that does it.
const lines = {
  'the sky is blue, deeper overhead': 'vec3 blue = mix(horizon, zenith, sqrt(max(dir.y, 0.0)));',
  'clouds drift': '+ time * vec2(0.012, 0.004);',
  'the sky has clouds': 'return mix(blue, white, c);',
  'dry tiles skip the samples': 'if (anyWater) {',
  'the mask is read where it was painted': 'texture2D(waterMask, mask).r',
  'the bank is sampled around': 'texture2D(waterMask, mask + reach * (i % 2 == 0 ? 1.0 : 0.5) * vec2(cos(a), sin(a))).r / 8.0',
  'land beside the water is damp': 'gl_FragColor.rgb *= 1.0 - 0.35 * smoothstep(0.0, 0.4, around) * (1.0 - wet)',
  'ripples move': 'return d * steep * cos(k * dot(d, at) - sqrt(9.8 * k) * time);',
  'ripple crests are crooked': 'vec2 at = waterAt.xz + 0.7 * sin(waterAt.zx * 0.31 + 0.2 * time);',
  'ripples of two sizes cross': 'vec2 slope = ripple(vec2(1.0, 0.3), 4.3, 0.018) + ripple(vec2(-0.4, 1.0), 2.7, 0.015);',
  'only water is drawn over': 'float wet = smoothstep(0.35, 0.65, texture2D(waterMask, mask).r);',
  'the surface is seen from the camera': 'vec3 view = normalize(waterAt - cameraPosition)',
  "a ripple's back reflects sky": 'r.y = abs(r.y);',
  'shallow angles reflect more': 'float fresnel = 0.15 + 0.85 * pow(1.0 - max(dot(-view, n), 0.0), 4.0);',
  'the glint faces the sun': 'float glint = max(dot(r, sun), 0.0);',
  'far ripples flatten': 'steep *= 1.0 - 0.85 * smoothstep(',
  'ripples tilt the surface': 'vec3 n = normalize(vec3(-slope.x, 1.0, -slope.y))',
  'the surface mirrors': 'vec3 r = reflect(view, n)',
  'the sky is reflected': 'skyColour(r, 2), fresnel)',
  'the sun glints': 'colour += vec3(1.0, 0.9, 0.7) * (2.5 * pow(glint, 250.0)',
  'the shallows show the bed': 'mix(gl_FragColor.rgb, colour, wet * mix(0.3, 1.0, smoothstep(0.5, 1.0, around)))',
};
const code = shader.fragmentShader.replace(/\/\/.*$/gm, ''); // a line commented out does nothing
for (const [what, line] of Object.entries(lines)) {
  if (!code.includes(line)) fail(`the fragment shader: not so that ${what}`);
}
// the shader's mask lookup lands where paintWater put the tile's edges, here on a canvas 112 pixels a side
const lookup = new Function('vMapUv', `return ${shader.fragmentShader.match(/vec2 mask = (.+);/)[1]}`);
same([0, 1].map((uv) => Math.round(lookup(uv) * 112)), [log[1][3][0][0][0], log[1][3][0][2][0]], 'the mask lookup');
if (!shader.vertexShader.includes('varying vec3 waterAt;')) fail('the vertex shader does not declare waterAt');
if (!shader.vertexShader.includes('#include <project_vertex>\nwaterAt = (modelMatrix * vec4(transformed, 1.0)).xyz;')) {
  fail('waterAt is not the place in the world');
}
if (!('time' in shader.uniforms && 'waterMask' in shader.uniforms)) fail('uniforms are missing');

// a hook the material already had still runs, and tells its program apart from another hook's
const keyed = (hook) => {
  const m = new THREE.MeshLambertMaterial();
  m.onBeforeCompile = hook;
  addWater(m, {});
  return m;
};
// it keeps its `this` and gets the renderer
function grainy(s, renderer) { s.fragmentShader += `//grainy ${this.isMaterial} ${renderer}`; }
const earlier = { vertexShader, fragmentShader, uniforms: {} };
keyed(grainy).onBeforeCompile(earlier, 'gl');
if (!earlier.fragmentShader.includes('//grainy true gl')) fail('the earlier hook did not run');
same(keyed(grainy).customProgramCacheKey(), keyed(grainy).customProgramCacheKey(), 'one hook, one program');
const unwatered = new THREE.MeshLambertMaterial();
unwatered.onBeforeCompile = grainy;
if (keyed(grainy).customProgramCacheKey() === unwatered.customProgramCacheKey()) fail('water shares a dry program');
if (keyed(grainy).customProgramCacheKey() === keyed(() => {}).customProgramCacheKey()) fail('two hooks share a program');

// a bank at a tile's edge is in its mask up to 75 degrees of latitude, where a tile is narrowest
const tileEastM = 12 * 0.00008 * 111195 * Math.cos((75 * Math.PI) / 180);
if (PAD * tileEastM < BANK_M) fail('PAD is narrower than the bank');

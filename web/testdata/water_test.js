
// A canvas context that writes down what is painted. Path points keep the transform they were added under.
function context(log) {
  let path = [];
  let at = [1, 0, 0, 1, 0, 0];
  const g = {
    canvas: { width: 112, height: 112 },
    setTransform: (...m) => { at = m; },
    resetTransform: () => { at = [1, 0, 0, 1, 0, 0]; },
    fillRect: () => log.push(['fillRect', g.fillStyle, at]),
    beginPath: () => { path = []; },
    moveTo: (x, y) => path.push([[Math.round(at[0] * x + at[4]), Math.round(at[3] * y + at[5])]]),
    lineTo: (x, y) => path.at(-1).push([Math.round(at[0] * x + at[4]), Math.round(at[3] * y + at[5])]),
    closePath: () => {},
    fill: (rule) => log.push(['fill', g.fillStyle, rule, path]),
    stroke: () => log.push(['stroke', g.strokeStyle, g.lineWidth, path, at[3] / at[0]]),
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
same(log[2].slice(2), [6, [[[6, 56], [106, 56]]], 1], 'the way across stays land');
same(paint([lake], [way], 2).log[2].slice(3), [[[[6, 56], [106, 56]]], 2], 'the pen is stretched, not the path');
same(paint([lake], [way]).log, paint([lake], [way]).log, 'the same on every visit');
// a mask canvas is painted again: its black ground has to cover it all, whatever transform was left behind
const reused = [];
const again = context(reused);
for (let n = 0; n < 2; n++) paintWater(again, [lake], [way], trace(again), { tilePx: 100, width: 6, stretch: 1 });
same(reused.filter((l) => l[0] === 'fillRect').map((l) => l[2]), Array(2).fill([1, 0, 0, 1, 0, 0]), 'the whole canvas is cleared');
same(paint([{ kind: 'grass', rings: [square(0, 100)] }], [way]), { wet: false, log: [] }, 'no water, nothing painted');

// The water goes into the shader three.js really uses, before the haze, so far water fades like the ground.
const THREE = await import('./static/vendor/three/three.module.min.js');
const material = {};
addWater(material, { waterMask: { value: null }, anyWater: { value: false }, time: { value: 0 } });
const { vertexShader, fragmentShader, uniforms } = THREE.ShaderLib.lambert;
const shader = { vertexShader, fragmentShader, uniforms: { ...uniforms } };
material.onBeforeCompile(shader);
if (!shader.vertexShader.includes('waterAt =')) fail('the vertex shader does not say where the water is');
const [water, haze] = ['skyColour(r)', '#include <fog_fragment>'].map((s) => shader.fragmentShader.lastIndexOf(s));
if (water < 0 || water > haze) fail('no water before the haze');
for (const name of ['pow(glint', 'time', 'waterMask', 'if (anyWater)']) {
  if (!shader.fragmentShader.includes(name)) fail(`the fragment shader lacks ${name}`);
}
if (!('time' in shader.uniforms && 'waterMask' in shader.uniforms)) fail('uniforms are missing');

// a hook the material already had still runs, and tells its program apart from another hook's
const keyed = (hook) => {
  const m = new THREE.MeshLambertMaterial();
  m.onBeforeCompile = hook;
  addWater(m, {});
  return m;
};
const grainy = (s) => { s.fragmentShader += '//grainy'; };
const earlier = { vertexShader, fragmentShader, uniforms: {} };
keyed(grainy).onBeforeCompile(earlier);
if (!earlier.fragmentShader.includes('//grainy')) fail('the earlier hook did not run');
same(keyed(grainy).customProgramCacheKey(), keyed(grainy).customProgramCacheKey(), 'one hook, one program');
if (keyed(grainy).customProgramCacheKey() === keyed(() => {}).customProgramCacheKey()) fail('two hooks share a program');

// a bank at a tile's edge is in its mask up to 75 degrees of latitude, where a tile is narrowest
const tileEastM = 12 * 0.00008 * 111195 * Math.cos((75 * Math.PI) / 180);
if (PAD * tileEastM < BANK_M) fail('PAD is narrower than the bank');

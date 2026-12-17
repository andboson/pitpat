
// A canvas context that writes down what is painted. Path points keep the transform they were added under.
function context(log) {
  let path = [];
  let at = [1, 0, 0, 1, 0, 0];
  const g = {
    canvas: { width: 106, height: 106 },
    setTransform: (...m) => { at = m; },
    resetTransform: () => { at = [1, 0, 0, 1, 0, 0]; },
    fillRect: () => log.push(['fillRect', g.fillStyle]),
    beginPath: () => { path = []; },
    moveTo: (x, y) => path.push([[Math.round(at[0] * x + at[4]), Math.round(at[3] * y + at[5])]]),
    lineTo: (x, y) => path.at(-1).push([Math.round(at[0] * x + at[4]), Math.round(at[3] * y + at[5])]),
    closePath: () => {},
    fill: (rule) => log.push(['fill', g.fillStyle, rule, path]),
    stroke: () => log.push(['stroke', g.strokeStyle, g.lineWidth, path]),
  };
  return g;
}

// the canvas of a tile 100 pixels a side, onto which areas and ways are traced
const trace = (g) => (points) => points.forEach(([x, y], k) => (k ? g.lineTo(x, y) : g.moveTo(x, y)));
const paint = (areas, ways) => {
  const log = [];
  const g = context(log);
  const wet = paintWater(g, areas, ways, trace(g), { tilePx: 100, width: 6, stretch: 1 });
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
// the mask reaches PAD (3%) of a tile past each edge: 100 tile pixels are 100 of its 106
same(log[1][3].map((ring) => [ring[0], ring[2]]), [[[3, 3], [103, 103]], [[43, 43], [63, 63]]], 'the rings, island too');
same(log[2].slice(2), [6, [[[3, 53], [103, 53]]]], 'the way across stays land');
same(paint([lake], [way]).log, paint([lake], [way]).log, 'the same on every visit');
same(paint([{ kind: 'grass', rings: [square(0, 100)] }], [way]), { wet: false, log: [] }, 'no water, nothing painted');

// The water goes into the shader three.js really uses, before the haze, so far water fades like the ground.
const THREE = await import('./static/vendor/three/three.module.min.js');
const material = {};
addWater(material, { waterMask: { value: null }, time: { value: 0 } });
const { vertexShader, fragmentShader, uniforms } = THREE.ShaderLib.lambert;
const shader = { vertexShader, fragmentShader, uniforms: { ...uniforms } };
material.onBeforeCompile(shader);
if (!shader.vertexShader.includes('waterAt =')) fail('the vertex shader does not say where the water is');
const [water, haze] = ['skyColour(r)', '#include <fog_fragment>'].map((s) => shader.fragmentShader.lastIndexOf(s));
if (water < 0 || water > haze) fail('no water before the haze');
for (const name of ['pow(glint', 'time', 'waterMask']) {
  if (!shader.fragmentShader.includes(name)) fail(`the fragment shader lacks ${name}`);
}
if (!('time' in shader.uniforms && 'waterMask' in shader.uniforms)) fail('uniforms are missing');

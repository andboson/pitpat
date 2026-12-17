// The water of the Generated world: whatever is white in a tile's mask moves, reflects the sky and glints in the sun,
// with a soft bank round it. It is drawn by the ground's own shader, so it keeps the ground's shape and haze.

export const BANK_M = 1.5; // how far the soft bank reaches from the water's edge, both into the water and onto land
export const PAD = 0.06; // a mask reaches this share of a tile past each edge, so a bank carries on into the next one

// The sky in direction dir, clouds and all, for the dome and for what water reflects of it. time drifts the clouds.
export const skyColour = `uniform vec3 horizon, zenith, sun;
  uniform float time;
  float hash(vec2 p) {
    vec3 q = fract(p.xyx * 0.1031);
    q += dot(q, q.yzx + 33.33);
    return fract((q.x + q.y) * q.z);
  }
  float noise(vec2 p) {
    vec2 i = floor(p), f = fract(p);
    f = f * f * (3.0 - 2.0 * f);
    return mix(mix(hash(i), hash(i + vec2(1.0, 0.0)), f.x), mix(hash(i + vec2(0.0, 1.0)), hash(i + 1.0), f.x), f.y);
  }
  // How much of the sky in direction dir is cloud, on a flat layer overhead that thins out into the haze.
  float cloud(vec3 dir, int layers) {
    vec2 p = dir.xz / (max(dir.y, 0.0) + 0.15) * 1.6 + time * vec2(0.012, 0.004);
    // layers left out count as their mean, so fewer of them don't thin the clouds
    float sum = 0.5 * exp2(-float(layers)) - 0.5 * exp2(-5.0), size = 0.5;
    for (int i = 0; i < layers; i++) {
      sum += size * noise(p);
      p = p * 2.03 + 17.0;
      size *= 0.5;
    }
    return smoothstep(0.48, 0.72, sum) * smoothstep(0.02, 0.2, dir.y);
  }
  vec3 skyColour(vec3 dir, int layers) {
    vec3 blue = mix(horizon, zenith, sqrt(max(dir.y, 0.0)));
    float c = cloud(dir, layers);
    // thick middles are greyer than the sunlit rims
    vec3 white = mix(vec3(0.95, 0.96, 0.97), vec3(0.55, 0.6, 0.68), smoothstep(0.5, 1.0, c));
    return mix(blue, white, c);
  }`;

// Paints a tile's mask: water areas white, their islands and all else black, and ways black a bank wider than they are,
// so a way across water stays dry land; a tunnel runs under it, and a bridge over it, and both leave it whole. trace
// adds points to the path in the pixels of a tile tilePx a side; width and stretch are the pen's, in those pixels. It
// reports whether there is any water, and paints nothing when there is none.
export function paintWater(g, areas, ways, trace, { tilePx, width, stretch }) {
  const water = areas.filter((area) => area.kind === 'water');
  if (!water.length) return false;

  const scale = g.canvas.width / (tilePx * (1 + 2 * PAD));
  const edge = PAD * tilePx * scale;
  g.resetTransform();
  g.fillStyle = '#000';
  g.fillRect(0, 0, g.canvas.width, g.canvas.height);
  g.setTransform(scale, 0, 0, scale, edge, edge);
  g.fillStyle = '#fff';
  for (const area of water) {
    g.beginPath();
    for (const ring of area.rings) {
      trace(ring);
      g.closePath();
    }
    g.fill('evenodd'); // holes are rings too
  }
  g.beginPath();
  for (const way of ways) if (!way.tunnel && !way.bridge) trace(way.points);
  g.strokeStyle = '#000';
  g.lineWidth = width;
  g.lineCap = 'round';
  g.lineJoin = 'round';
  g.setTransform(scale, 0, 0, scale * stretch, edge, edge); // the path is laid already: this shapes only the pen
  g.stroke();
  return true;
}

const declarations = `uniform sampler2D waterMask;
uniform vec2 reach; // BANK_M in the mask's coordinates
uniform bool anyWater;
varying vec3 waterAt;
${skyColour}
// The slope of ripples running along dir, crest meters from crest to crest, steep at their steepest.
vec2 ripple(vec2 dir, float crest, float steep) {
  float k = 6.2832 / crest;
  vec2 d = normalize(dir);
  vec2 at = waterAt.xz + 0.7 * sin(waterAt.zx * 0.31 + 0.2 * time); // crooked crests, not ruled lines
  // ripples too far off to tell apart would shimmer, so they flatten out
  steep *= 1.0 - 0.85 * smoothstep(8.0 * crest, 40.0 * crest, distance(cameraPosition, waterAt));
  return d * steep * cos(k * dot(d, at) - sqrt(9.8 * k) * time);
}
`;

const surface = `
  if (anyWater) { // dry tiles skip the samples
  vec2 mask = (vMapUv + ${PAD}) / ${1 + 2 * PAD};
  float around = 0.0; // the share of water within a bank's reach
  for (int i = 0; i < 8; i++) {
    float a = float(i) * 0.7854;
    around += texture2D(waterMask, mask + reach * (i % 2 == 0 ? 1.0 : 0.5) * vec2(cos(a), sin(a))).r / 8.0;
  }
  float wet = smoothstep(0.35, 0.65, texture2D(waterMask, mask).r);
  gl_FragColor.rgb *= 1.0 - 0.35 * smoothstep(0.0, 0.4, around) * (1.0 - wet); // damp land beside the water
  if (wet > 0.0) {
    vec2 slope = ripple(vec2(1.0, 0.3), 4.3, 0.018) + ripple(vec2(-0.4, 1.0), 2.7, 0.015);
    vec3 n = normalize(vec3(-slope.x, 1.0, -slope.y));
    vec3 view = normalize(waterAt - cameraPosition);
    vec3 r = reflect(view, n);
    r.y = abs(r.y); // a ripple's back reflects the sky too, not the ground below
    float fresnel = 0.15 + 0.85 * pow(1.0 - max(dot(-view, n), 0.0), 4.0);
    vec3 colour = mix(vec3(0.015, 0.07, 0.1), skyColour(r, 2), fresnel);
    float glint = max(dot(r, sun), 0.0);
    colour += vec3(1.0, 0.9, 0.7) * (2.5 * pow(glint, 250.0) + 0.2 * pow(glint, 25.0));
    // the bed shows through the shallows
    gl_FragColor.rgb = mix(gl_FragColor.rgb, colour, wet * mix(0.3, 1.0, smoothstep(0.5, 1.0, around)));
  }
  }`;

// Adds the water to a material with a map, after whatever it already does to its shader. uniforms holds waterMask,
// anyWater, reach, time, horizon, zenith and sun.
export function addWater(material, uniforms) {
  const before = material.onBeforeCompile?.bind(material);
  // three.js would key every wrapped material by this wrapper's text, so keep the earlier hook's key in ours
  const key = material.customProgramCacheKey?.() ?? '';
  material.customProgramCacheKey = () => `${key}+water`;
  material.onBeforeCompile = (shader, renderer) => {
    before?.(shader, renderer);
    Object.assign(shader.uniforms, uniforms);
    shader.vertexShader = `varying vec3 waterAt;\n${shader.vertexShader.replace(
      '#include <project_vertex>',
      '#include <project_vertex>\nwaterAt = (modelMatrix * vec4(transformed, 1.0)).xyz;',
    )}`;
    shader.fragmentShader = declarations + shader.fragmentShader.replace(
      // after the tone mapping, which the sky doesn't get either, so water shows the sky in the sky's own colours
      '#include <tonemapping_fragment>',
      `#include <tonemapping_fragment>\n${surface}`,
    );
  };
}

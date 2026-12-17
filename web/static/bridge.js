// The bridges of the Generated world. Ways joined end to end as a bridge make one deck, which runs straight between
// the ground at its ends and, where that is too low, ramps up to clear what is under it. Places are [x, z] in meters,
// as flat() gives them for a point, and ground(x, z) is the height there.

const CLEAR_M = 2.5; // over the highest ground or water under the deck
const RAMP = 1 / 6; // the steepest a ramp is
const SAMPLE_M = 2; // between the heights along a deck, and the posts of its railings
const THICK_M = 0.4;
const RAIL_M = 1.1; // the height of a railing
const LIFT_M = 0.05; // the deck shows over the ground it meets
const LOW = ['boardwalk', 'low_water_crossing', 'culvert']; // bridges never raised

// The ways drawn on the ground: those on a bridge are drawn as its deck instead.
export const grounded = (lines) => lines.filter((line) => !line.bridge);

const key = (p) => `${p.lat},${p.lon}`; // ways that meet share a node, so its numbers are the same in both

// Which way end carries on from which: at every node the straightest two of a kind are joined, and so on for those
// left. An end is "id end", end being 0 for a way's first node and 1 for its last.
function partners(lines, flat) {
  const meeting = new Map(); // kind and node to the ends there, each with its unit vector along its way
  for (const line of lines) {
    const n = line.points.length;
    [[0, 0, 1], [1, n - 1, n - 2]].forEach(([end, at, next]) => {
      const [[x, z], [nx, nz]] = [flat(line.points[at]), flat(line.points[next])];
      const long = Math.hypot(nx - x, nz - z) || 1;
      const node = `${LOW.includes(line.bridge)} ${key(line.points[at])}`;
      if (!meeting.has(node)) meeting.set(node, []);
      meeting.get(node).push({ name: `${line.id} ${end}`, line, end, dx: (nx - x) / long, dz: (nz - z) / long });
    });
  }
  const joined = new Map();
  for (const there of meeting.values()) {
    const pairs = there.flatMap((a, k) => there.slice(k + 1).filter((b) => b.line !== a.line)
      .map((b) => [a.dx * b.dx + a.dz * b.dz, a, b])); // the lower, the straighter on
    for (const [, a, b] of pairs.sort((p, q) => p[0] - q[0])) {
      if (joined.has(a.name) || joined.has(b.name)) continue;
      joined.set(a.name, b);
      joined.set(b.name, a);
    }
  }
  return joined;
}

// Joins bridge ways end to end, the same way however they are listed.
function chains(lines, flat) {
  const sorted = lines.filter((line) => line.bridge && line.points.length > 1).sort((a, b) => a.id - b.id);
  const joined = partners(sorted, flat);
  const used = new Set();
  const out = [];
  function follow(first, from) {
    const chain = { raised: !LOW.includes(first.bridge), ids: new Set(), width: 0, paved: first.paved, points: [] };
    for (let line = first, end = from; line && !used.has(line);) {
      used.add(line);
      chain.ids.add(line.id);
      chain.width = Math.max(chain.width, line.widthM);
      const points = end ? [...line.points].reverse() : line.points;
      chain.points.push(...points.slice(chain.points.length ? 1 : 0));
      const next = joined.get(`${line.id} ${1 - end}`);
      [line, end] = [next?.line, next?.end];
    }
    out.push(chain);
  }
  for (const line of sorted) {
    const from = [0, 1].find((end) => !joined.has(`${line.id} ${end}`));
    if (from !== undefined && !used.has(line)) follow(line, from);
  }
  for (const line of sorted) if (!used.has(line)) follow(line, 0); // rings
  return out;
}

// Points along a course at most SAMPLE_M apart, its corners among them, each with the meters s to it and the unit
// vector (rx, rz) to the right of the way there, lengthened at a bend so the deck keeps its width.
function sample(points, flat) {
  const out = [];
  let s = 0;
  let before = null; // the direction of the leg before
  const corners = points.map(flat);
  const legs = corners.slice(1).map((b, k) => [corners[k], b, Math.hypot(b[0] - corners[k][0], b[1] - corners[k][1])])
    .filter(([, , long]) => long > 0);
  const add = ([x, z], at, [dx, dz], stretch = 1) => out.push({ x, z, s: at, rx: -dz * stretch, rz: dx * stretch });
  for (const [a, b, long] of legs) {
    const d = [(b[0] - a[0]) / long, (b[1] - a[1]) / long];
    if (before) {
      const mid = [d[0] + before[0], d[1] + before[1]];
      const size = Math.hypot(...mid);
      const bend = size > 0.1 ? [mid[0] / size, mid[1] / size] : d; // a hairpin has no miter
      add(a, s, bend, 1 / Math.max(0.5, bend[0] * d[0] + bend[1] * d[1]));
    } else add(a, s, d);
    const n = Math.ceil(long / SAMPLE_M);
    for (let k = 1; k < n; k++) add([a[0] + ((b[0] - a[0]) * k) / n, a[1] + ((b[1] - a[1]) * k) / n], s + (long * k) / n, d);
    s += long;
    before = d;
  }
  if (legs.length) add(legs[legs.length - 1][1], s, before);
  return out;
}

// The decks of the bridges among the lines: {ids of its ways, width, paved, points, samples: {x, z, y, ...}}.
export function decks(lines, flat, ground) {
  const all = chains(lines, flat).map((chain) => ({ ...chain, samples: sample(chain.points, flat) }))
    .filter((deck) => deck.samples.length);
  const length = (deck) => deck.samples[deck.samples.length - 1].s;
  const within = new Map(); // node to the decks it is inside of, not at an end
  for (const deck of all) {
    for (const point of deck.points.slice(1, -1)) within.set(key(point), [...within.get(key(point)) ?? [], deck]);
  }
  // Crossing decks are level where they cross: the first made sets the height. Those never raised go first, then the
  // shorter, as they can rise the least.
  all.sort((a, b) => a.raised - b.raised || length(a) - length(b));
  const left = (deck) => [deck.points[0], deck.points[deck.points.length - 1]].flatMap((p) => within.get(key(p)) ?? []);
  // a branch comes after the deck it leaves, however long each is, to start from its height
  const order = new Set();
  const seen = new Set(); // ends the walk where decks leave one another
  function visit(deck) {
    if (seen.has(deck)) return;
    seen.add(deck);
    left(deck).forEach(visit);
    order.add(deck);
  }
  all.forEach(visit);
  const nodes = new Map(); // the height of each node on a deck made so far
  for (const deck of order) {
    const { samples, width } = deck;
    let high = -Infinity;
    for (const { x, z, rx, rz } of samples) {
      for (const side of [-width / 2, 0, width / 2]) high = Math.max(high, ground(x + rx * side, z + rz * side));
    }
    // the heights fixed along it: its ends, and where it crosses a deck made before
    const fixed = deck.points.flatMap((point, k) => {
      const end = k === 0 || k === deck.points.length - 1;
      const made = nodes.get(key(point));
      if (!end && made === undefined) return [];
      const [x, z] = flat(point);
      const p = k === deck.points.length - 1 ? samples[samples.length - 1] : samples.find((q) => q.x === x && q.z === z);
      return [{ s: p.s, h: made ?? ground(x, z) }];
    });
    let k = 1;
    for (const p of samples) {
      while (k < fixed.length - 1 && p.s > fixed[k].s) k++;
      const [a, b] = [fixed[k - 1], fixed[k]];
      const line = a.h + ((b.h - a.h) * (p.s - a.s)) / (b.s - a.s || 1);
      const ramps = Math.min(high + CLEAR_M, a.h + (p.s - a.s) * RAMP, b.h + (b.s - p.s) * RAMP);
      p.y = deck.raised ? Math.max(line, ramps) : line;
    }
    for (const point of deck.points) nodes.set(key(point), heightAt(samples, flat(point)));
  }
  return [...order];
}

// The deck's height where it is nearest to a place.
function heightAt(samples, [x, z]) {
  let best = Infinity;
  let height = 0;
  for (let k = 1; k < samples.length; k++) {
    const [a, b] = [samples[k - 1], samples[k]];
    const dx = b.x - a.x;
    const dz = b.z - a.z;
    const t = Math.max(0, Math.min(1, ((x - a.x) * dx + (z - a.z) * dz) / (dx * dx + dz * dz || 1)));
    const d = Math.hypot(x - a.x - t * dx, z - a.z - t * dz);
    if (d < best) [best, height] = [d, a.y + (b.y - a.y) * t];
  }
  return height;
}

// How high the walker's feet are: on the deck when the path says the step they are on is on its way, else on the
// ground, which also wins where it rises over a deck.
export function standing(all, way, at, ground) {
  const deck = way && all.find((d) => d.ids.has(way));
  return deck ? Math.max(ground, heightAt(deck.samples, at)) : ground;
}

// The walker's feet at a place between step i of the path and the next: a step's bridge is the way walked to reach it,
// so it is the far step that says, or step i where the path ends.
export const feet = (all, steps, i, at, ground) => standing(all, (steps[i + 1] ?? steps[i]).bridge, at, ground);

// Adds the solid between two cross sections, each its corners [left top, right top, right bottom, left bottom].
// Capped ends are those not hidden against the next piece.
function prism(out, a, b, capA, capB) {
  const quad = (p, q, r, s) => out.push(...p, ...q, ...r, ...p, ...r, ...s);
  for (let k = 0; k < 4; k++) quad(a[k], a[(k + 1) % 4], b[(k + 1) % 4], b[k]);
  if (capA) quad(a[3], a[2], a[1], a[0]);
  if (capB) quad(b[0], b[1], b[2], b[3]);
}

// The cross section at a sample, from left to right meters right of the middle and from low to high above its deck.
function section({ x, y, z, rx, rz }, left, right, low, high) {
  const at = (side, up) => [x + rx * side, y + LIFT_M + up, z + rz * side];
  return [at(left, high), at(right, high), at(right, low), at(left, low)];
}

// Whether a post would stand on a deck's walkway, another's or its own round a sharp bend, where it would bar the way.
const onOther = (all, [x, y, z]) => all.some((other) => other.samples.slice(1).some((b, k) => {
  const a = other.samples[k];
  if (Math.abs(x - a.x) > other.width + SAMPLE_M) return false; // far off, and this runs for every post
  const dx = b.x - a.x;
  const dz = b.z - a.z;
  const t = ((x - a.x) * dx + (z - a.z) * dz) / (dx * dx + dz * dz || 1);
  return t >= 0 && t <= 1 && Math.hypot(x - a.x - t * dx, z - a.z - t * dz) < other.width / 2 - 0.2
    && Math.abs(a.y + (b.y - a.y) * t + RAIL_M - y) < 1;
}));

// The triangles of the decks, as corner positions: the slabs of hard and of other surfaces, and the railings.
export function deckMesh(all) {
  const out = { paved: [], wood: [], rail: [] };
  for (const deck of all) {
    const { samples, width } = deck;
    const slab = deck.paved ? out.paved : out.wood;
    const last = samples.length - 1;
    samples.forEach((p, k) => {
      const next = samples[k + 1];
      if (next) {
        const cut = (q) => section(q, -width / 2, width / 2, -THICK_M, 0);
        prism(slab, cut(p), cut(next), k === 0, k === last - 1);
      }
      for (const side of [-1, 1]) {
        const middle = side * (width / 2 - 0.1);
        const post = [-0.05, 0.05].map((along) => section(
          { ...p, x: p.x + p.rz * along, z: p.z - p.rx * along }, middle - 0.05, middle + 0.05, 0, RAIL_M - 0.1,
        ));
        const top = (q) => section(q, middle - 0.06, middle + 0.06, RAIL_M - 0.1, RAIL_M);
        if (onOther(all, top(p)[0])) continue; // neither a post nor the rail on from it
        prism(out.rail, ...post, true, true);
        if (next && !onOther(all, top(next)[0])) prism(out.rail, top(p), top(next), true, true);
      }
    });
  }
  return out;
}

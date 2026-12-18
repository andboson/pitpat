// Ground textures of the Generated world, drawn by code so there is no artwork to ship. They are seeded, so the ground
// looks the same on every visit.

const PX = 256; // a tile's texture is a whole number of these across, so neighbouring tiles match

// A small seeded random number generator (mulberry32).
function random(seed) {
  let a = seed;
  return () => {
    a = (a + 0x6d2b79f5) | 0;
    let t = Math.imul(a ^ (a >>> 15), 1 | a);
    t = (t + Math.imul(t ^ (t >>> 7), 61 | t)) ^ t;
    return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
  };
}

// A repeating square of base colour speckled with [colour, count, width, height] marks, then lines every grid pixels.
function texture(seed, base, marks, grid) {
  const canvas = document.createElement('canvas');
  canvas.width = canvas.height = PX;
  const g = canvas.getContext('2d');
  const next = random(seed);
  g.fillStyle = base;
  g.fillRect(0, 0, PX, PX);
  for (const [colour, count, w, h] of marks) {
    g.fillStyle = colour;
    for (let i = 0; i < count; i++) {
      const x = Math.floor(next() * PX);
      const y = Math.floor(next() * PX);
      // drawn again across the edges, so that the square repeats without seams
      for (const dx of [0, -PX]) for (const dy of [0, -PX]) g.fillRect(x + dx, y + dy, w, h);
    }
  }
  if (grid) {
    g.fillStyle = grid.colour;
    for (let at = 0; at < PX; at += grid.every) {
      g.fillRect(at, 0, 1, PX);
      g.fillRect(0, at, PX, 1);
    }
  }
  return g.createPattern(canvas, 'repeat');
}

// Fine grain laid over the ground, so that it stays sharp underfoot; far off it averages out to nothing.
export function grain() {
  const canvas = document.createElement('canvas');
  canvas.width = canvas.height = PX;
  const g = canvas.getContext('2d');
  const next = random(8);
  for (let x = 0; x < PX; x += 2) {
    for (let y = 0; y < PX; y += 2) {
      const v = Math.floor(64 + next() * 128);
      g.fillStyle = `rgb(${v},${v},${v})`;
      g.fillRect(x, y, 2, 2);
    }
  }
  return canvas;
}

// The fill of each kind of ground; "ground" is what unmapped land looks like: short turf, with no patch large enough to
// be seen repeating.
export function groundPatterns() {
  return {
    ground: texture(1, '#5f9440', [['#558839', 6000, 1, 3], ['#6aa047', 6000, 1, 3], ['#7cae52', 1200, 1, 2]]),
    grass: texture(2, '#5c8f36', [
      ['rgba(130,170,60,.25)', 200, 16, 12], ['#477528', 4000, 2, 3], ['#7db04a', 3500, 2, 3], ['#97bd55', 600, 2, 2],
    ]),
    forest: texture(3, '#4a4a2c', [
      ['rgba(25,35,15,.4)', 250, 18, 14], ['#5e5030', 1800, 4, 3], ['#38421f', 1800, 3, 3], ['#75602f', 500, 3, 2],
    ]),
    water: texture(4, '#6e6247', [ // the bed and banks; water.js draws the water itself over it
      ['rgba(60,50,30,.35)', 250, 14, 10], ['#574c36', 2000, 2, 2], ['#8a7d5c', 1500, 2, 2], ['#a39a82', 300, 3, 2],
    ]),
    paved: texture(5, '#b9b1a3', [['#a79f92', 1500, 2, 2], ['#c8c1b4', 1500, 2, 2]], { colour: '#8d867a', every: 8 }),
    sand: texture(8, '#e3d3a3', [['#d6c590', 3000, 2, 2], ['#efe2b8', 3000, 2, 2], ['#c9b983', 500, 2, 2]]),
    urban: texture(9, '#a9a79c', [['#9a988e', 3000, 2, 2], ['#b9b7ac', 3000, 2, 2], ['#8c9a6e', 300, 3, 2]]),
    asphalt: texture(6, '#58595d', [
      ['rgba(25,25,28,.22)', 140, 26, 18], ['rgba(120,120,126,.16)', 140, 22, 15], // worn and patched stretches
      ['#48494d', 7000, 1, 1], ['#6c6d72', 6000, 1, 1], ['#8e8f93', 1100, 1, 1], ['#a9aaad', 150, 2, 1], // aggregate
      ['#2f3033', 30, 1, 10], ['#2f3033', 30, 10, 1], // cracks
    ]),
    dirt: texture(7, '#a98559', [
      ['rgba(120,85,50,.35)', 300, 12, 8], ['#8b6a43', 2500, 2, 2], ['#c4a57a', 1500, 2, 2], ['#d8cbb0', 300, 3, 2],
    ]),
  };
}

// One storey of a wall, a window bay wide: it repeats along a wall and up it.
export function wallTexture() {
  const canvas = document.createElement('canvas');
  canvas.width = canvas.height = PX;
  const g = canvas.getContext('2d');
  const next = random(9);
  g.fillStyle = '#c9b8a0';
  g.fillRect(0, 0, PX, PX);
  for (let i = 0; i < 2500; i++) {
    g.fillStyle = next() < 0.5 ? '#bfae96' : '#d2c2ab';
    g.fillRect(Math.floor(next() * (PX - 2)), Math.floor(next() * (PX - 2)), 2, 2);
  }
  g.fillStyle = '#ece6da'; // the frame and sill
  g.fillRect(68, 52, 120, 148);
  g.fillRect(60, 198, 136, 10);
  g.fillStyle = '#41566b'; // the glass
  g.fillRect(76, 60, 104, 132);
  g.fillStyle = 'rgba(190,215,240,.3)';
  g.fillRect(76, 60, 104, 40);
  g.fillStyle = '#ece6da';
  g.fillRect(125, 60, 6, 132);
  return canvas;
}

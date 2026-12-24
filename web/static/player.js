// The walk player, paced by the treadmill's distance. The server owns the path (/api/walk). A Photo walk shows the
// Mapillary photo whose distance the walker has reached, zooming slowly into it until the next one is due and
// cross-fading to that; a Generated walk shows the world around the walker in 3D (world.js). A Photo walk can switch
// to that view and back. Either lets the walker pick a branch at junctions. A Trail walk shows a hand-designed trail
// (trail.js round the lake, canyon.js), which has no junctions, photos or place on the map.
import * as maplibregl from './vendor/maplibre-gl/maplibre-gl.mjs';

const player = document.getElementById('player');
const layers = [...player.querySelectorAll('.photo')];
const status = document.getElementById('player-status');
const turns = document.getElementById('player-turns');
const notice = document.getElementById('notice');
const viewBtn = document.getElementById('hud-view');

const ZOOM = 0.12; // extra scale reached just before the next photo
const POLL_MS = 1000;
const FADE_MS = 600;

const startErrors = {
  no_imagery: 'No imagery at that image, pick another.',
  no_token: 'A Photo walk needs a Mapillary token, add one in Settings.',
  invalid_token: 'Mapillary rejected the saved token, check it in Settings.',
  unreachable: "Couldn't reach Mapillary, check your connection and try again.",
  no_way: 'No path or street there. Zoom in and click closer to one.',
  map_unavailable: "Couldn't get map data, check your connection and try again in a moment.",
  map_server_error: "The map server isn't answering properly, try again in a moment.",
};

let steps = []; // {id, cumM} along the path so far
let baseM = 0; // the events stream's distance when the walk started
let junction = null;
let end = false;
let stalled = false; // the last poll couldn't load more of the path
let walked = 0; // meters along the path, never decreases: the belt's, times the view's speed-up
let realM = 0; // meters the belt has run, which the overlay shows
let speedUp = 1; // how many times faster than the belt the view moves
let shown = -1; // index of the photo on the front layer
let front = 0; // which layer is in front
let picked = null; // branch sequence chosen at the current junction
let session = 0; // bumps on each start so a replaced walk's loops stop
let generated = false; // a walk along mapped paths, shown in 3D
let trail = ''; // the hand-designed trail being walked, in 3D only; empty on the other walks
let want3d = false; // the walker asked for the 3D view; a Photo walk keeps its photo until the view is ready
let in3d = false; // the 3D view is on screen
let world = null; // the 3D view, of a Generated walk or one a Photo walk switched to
let worldFailed = false;
let starting = null; // aborts the start still on its way
let startingOnMap = false; // whether that one is Generated, which a later click or a mode change replaces

// The overlay's numbers. Time is moving time: the sum of the treadmill's elapsed-time increases, so a reset of its
// own counter loses nothing. Whether the counter pauses with a stopped belt is unverified: every capture in
// testdata/frames.csv runs at 1.5 km/h, so a pause adds whatever the treadmill counts.
let units = 'metric';
let speedKmh = 0;
let movedMs = 0;
let lastElapsed = null;

const events = new EventSource('/api/events');
events.addEventListener('metrics', (e) => {
  const m = JSON.parse(e.data);
  const ran = m.distanceM - baseM;
  if (ran > realM) {
    walked += (ran - realM) * speedUp;
    realM = ran;
  }
  speedKmh = m.speedKmh;
  if (lastElapsed !== null) movedMs += m.elapsedMs >= lastElapsed ? m.elapsedMs - lastElapsed : m.elapsedMs;
  lastElapsed = m.elapsedMs;
});

// The server ends the walk after 5 minutes stopped or on End; either way the player goes back to the start screen.
events.addEventListener('walk', (e) => {
  if (JSON.parse(e.data) !== 'ended' || player.hidden) return;
  session++;
  closeWorld();
  player.hidden = true;
  reportUI();
  notice.textContent = 'Walk ended.';
});
events.addEventListener('walksave', () => { notice.textContent = 'Walk ended, but it could not be saved.'; });
document.getElementById('hud-end').addEventListener('click', () => {
  fetch('/api/walk/end', { method: 'POST' }).catch(() => { notice.textContent = 'Could not reach pitpat, is it still running?'; });
});

const KM_PER_MILE = 1.609344;
const unitsBtn = document.getElementById('hud-units');
const speedBtn = document.getElementById('hud-speed');
const mm = (id) => document.getElementById(id);

const clock = (sec) => {
  const s = Math.round(sec);
  return `${Math.floor(s / 60)}:${String(s % 60).padStart(2, '0')}`;
};

let metricsKey = '';

function renderMetrics() {
  // Only touch the DOM when a shown value changes, not on every animation frame.
  const key = `${units}|${speedKmh}|${Math.round(realM)}|${Math.floor(movedMs / 1000)}`;
  if (key === metricsKey) return;
  metricsKey = key;
  const imp = units === 'imperial';
  const speed = imp ? speedKmh / KM_PER_MILE : speedKmh;
  mm('m-speed').textContent = `${speed.toFixed(1)} ${imp ? 'mph' : 'km/h'}`;
  // Pace from the live speed; a stopped belt has none.
  mm('m-pace').textContent = speedKmh > 0 ? `${clock(3600 / speed)} /${imp ? 'mi' : 'km'}` : '--';
  if (imp) mm('m-dist').textContent = `${(realM / 1000 / KM_PER_MILE).toFixed(2)} mi`;
  else mm('m-dist').textContent = realM < 1000 ? `${Math.round(realM)} m` : `${(realM / 1000).toFixed(2)} km`;
  const sec = Math.floor(movedMs / 1000);
  mm('m-time').textContent = sec >= 3600 ? `${Math.floor(sec / 3600)}:${clock(sec % 3600).padStart(5, '0')}` : clock(sec);
  unitsBtn.textContent = imp ? 'mph · mi' : 'km/h · km';
  reportUI();
}

// The phone's remote shows what this page shows, and its commands act through the same handlers as the buttons here.
const lastStart = {}; // the body of the last walk started in each mode, to start again from the remote
const trailNow = () => document.querySelector('input[name=trail]:checked').value;
// A Trail needs no place, so the picked one can always be started.
const startBody = () => (modeNow() === 'trail' ? { trail: trailNow() } : lastStart[modeNow()]);
const modeNow = () => document.querySelector('input[name=mode]:checked').value;
let reported = '';

function reportUI() {
  const body = JSON.stringify({
    mode: player.hidden ? modeNow() : trail ? 'trail' : (want3d ? 'generated' : 'photo'), trail: trail && !player.hidden ? trail : trailNow(), speedUp, canStart: Boolean(startBody()),
    turns: choosingTurns() ? junction.branches.map((b) => ({ branch: b.sequence, label: label(b), picked: b.sequence === picked })) : [],
    speed: mm('m-speed').textContent, pace: mm('m-pace').textContent, distance: mm('m-dist').textContent, time: mm('m-time').textContent,
  });
  if (body === reported) return;
  reported = body;
  fetch('/api/ui', { method: 'PUT', headers: { 'Content-Type': 'application/json' }, body }).catch(() => { reported = ''; });
}
document.querySelectorAll('input[name=mode], input[name=trail]').forEach((r) => r.addEventListener('change', reportUI));

fetch('/api/settings').then((r) => r.json()).then((s) => { if (s.units) units = s.units; }).catch(() => {});

let savingUnits = false;
function setSpeedUp(n) {
  speedUp = n;
  speedBtn.textContent = `Move ×${speedUp}`;
  reportUI();
}
speedBtn.addEventListener('click', () => setSpeedUp(speedUp % 4 + 1));

unitsBtn.addEventListener('click', async () => {
  if (savingUnits) return; // one save at a time, so the UI and the saved choice can't drift apart
  savingUnits = true;
  const prev = units;
  units = units === 'metric' ? 'imperial' : 'metric';
  const res = await fetch('/api/settings/units', {
    method: 'PUT',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ units }),
  }).catch(() => null);
  if (!res?.ok) units = prev; // not saved: keep showing what a restart would
  savingUnits = false;
});

// Mini-map: OSM tiles, the walked trail and a dot for the walker, centred on the dot.
let mini = null;
let trailLen = -1;
let lastPos = null;
const TRAIL = 'trail';

function startMini(first) {
  mini?.remove();
  mini = null;
  trailLen = -1;
  lastPos = null;
  if (trail) return;
  mini = new maplibregl.Map({
    container: 'minimap',
    attributionControl: { compact: false },
    interactive: false,
    center: [first.lon, first.lat],
    zoom: 16,
    style: {
      version: 8,
      sources: {
        osm: {
          type: 'raster', tileSize: 256, maxzoom: 19,
          tiles: ['https://tile.openstreetmap.org/{z}/{x}/{y}.png'],
          attribution: '© <a href="https://www.openstreetmap.org/copyright" target="_blank" rel="noopener">OpenStreetMap</a> contributors',
        },
        [TRAIL]: { type: 'geojson', data: { type: 'LineString', coordinates: [] } },
      },
      layers: [
        { id: 'osm', type: 'raster', source: 'osm' },
        { id: TRAIL, type: 'line', source: TRAIL, paint: { 'line-color': '#05cb63', 'line-width': 4 } },
      ],
    },
  });
  const dot = document.createElement('div');
  dot.style.cssText = 'width:14px;height:14px;border-radius:50%;background:#2563eb;border:2px solid #fff';
  mini.dot = new maplibregl.Marker({ element: dot }).setLngLat([first.lon, first.lat]).addTo(mini);
}

// The walker's position: between the last photo reached and the next, by distance.
function position(i) {
  const a = steps[i];
  const b = steps[i + 1];
  if (!b || b.cumM <= a.cumM) return [a.lon, a.lat];
  const t = Math.min(1, Math.max(0, (walked - a.cumM) / (b.cumM - a.cumM)));
  return [a.lon + (b.lon - a.lon) * t, a.lat + (b.lat - a.lat) * t];
}

function renderMini(i) {
  if (!mini) return;
  const pos = position(i);
  // Re-render the map only when the walker moved, not on every animation frame.
  if (!lastPos || lastPos[0] !== pos[0] || lastPos[1] !== pos[1]) {
    lastPos = pos;
    mini.dot.setLngLat(pos);
    mini.jumpTo({ center: pos });
  }
  if (trailLen !== i && mini.isStyleLoaded()) {
    trailLen = i;
    mini.getSource(TRAIL)?.setData({ type: 'LineString', coordinates: steps.slice(0, i + 1).map((s) => [s.lon, s.lat]) });
  }
  place(pos);
}

// Place name: looked up again only after 100 m of walking, a failed or refused lookup keeps the last name.
const PLACE_EVERY_M = 100;
let placeAt = null;
let placing = false;
let placeNotBefore = 0; // after a failure: 429 waits Retry-After, anything else a few seconds
const PLACE_RETRY_MS = 5000;

const metersApart = ([lon1, lat1], [lon2, lat2]) => {
  const rad = Math.PI / 180;
  const h = Math.sin(((lat2 - lat1) * rad) / 2) ** 2
    + Math.cos(lat1 * rad) * Math.cos(lat2 * rad) * Math.sin(((lon2 - lon1) * rad) / 2) ** 2;
  return 12742000 * Math.asin(Math.sqrt(h));
};

async function place(pos) {
  if (placing || Date.now() < placeNotBefore || (placeAt && metersApart(placeAt, pos) < PLACE_EVERY_M)) return;
  placing = true;
  const id = session;
  try {
    const res = await fetch(`/api/place?lat=${pos[1]}&lon=${pos[0]}`);
    if (res.ok && id === session) {
      const { name } = await res.json();
      placeAt = pos;
      if (name) mm('hud-place').textContent = name;
    } else if (!res.ok) {
      const secs = res.status === 429 ? Number(res.headers.get('Retry-After')) : 0;
      placeNotBefore = Date.now() + (secs > 0 ? secs * 1000 : PLACE_RETRY_MS);
    }
  } catch { placeNotBefore = Date.now() + PLACE_RETRY_MS; /* keep the last name */ }
  placing = false;
}

// start begins a walk and reports whether it did; replacing lets it take over the walk on screen.
async function start(body, replacing = false) {
  if ((!player.hidden && !replacing) || (starting && !startingOnMap)) return false;
  starting?.abort();
  const abort = new AbortController();
  starting = abort;
  // A continued walk names its kind; a new one is Generated when it starts at a point on the map.
  const onMap = body.lat !== undefined || body.kind === 'generated';
  startingOnMap = onMap || Boolean(body.trail);
  notice.textContent = onMap ? 'Looking for a path…' : 'Loading the walk…';
  notice.classList.add('loading');
  try {
    const res = await fetch('/api/walk', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(body),
      signal: abort.signal,
    });
    const answer = await res.json().catch(() => ({}));
    if (abort.signal.aborted) return false;
    if (!res.ok) {
      notice.textContent = startErrors[answer.error] ?? "Couldn't start the walk, try again.";
      return false;
    }
    notice.textContent = '';
    generated = onMap;
    trail = body.trail ?? '';
    if (!body.continue && !trail) lastStart[onMap ? 'generated' : 'photo'] = { ...body, heading: undefined };
    begin(answer);
    return true;
  } catch {
    if (!abort.signal.aborted) notice.textContent = 'Could not reach pitpat, is it still running?';
    return false;
  } finally {
    // A replaced start leaves its successor alone.
    if (starting === abort) {
      starting = null;
      notice.classList.remove('loading');
    }
  }
}

document.addEventListener('pitpat:walk', (e) => start(e.detail));

// Continue in the History opens this page with the walk to carry on. It waits for the app to be shown (start.js,
// which listens first, clears the notice then), and leaves the address so that a reload starts nothing.
const query = new URLSearchParams(location.search);
const resumeWalk = (id, kind) => {
  const resume = () => start({ continue: id, kind });
  if (document.getElementById('app').hidden) document.addEventListener('pitpat:app-shown', resume, { once: true });
  else resume();
};
if (query.has('continue')) {
  history.replaceState(null, '', location.pathname);
  resumeWalk(query.get('continue'), query.get('kind'));
}
// Reverse turns the walker around where they stand: a new walk from here, heading back the way they came. The old
// one is saved to the History as it ends; a failed start leaves it going.
const reverseBtn = document.getElementById('hud-reverse');
reverseBtn.addEventListener('click', async () => {
  const i = current();
  const [a, b] = i + 1 < steps.length ? [steps[i], steps[i + 1]] : [steps[Math.max(i - 1, 0)], steps[i]];
  if (a === b) return; // a path of one step has no direction yet
  const rad = Math.PI / 180;
  const dLon = (b.lon - a.lon) * rad;
  const y = Math.sin(dLon) * Math.cos(b.lat * rad);
  const x = Math.cos(a.lat * rad) * Math.sin(b.lat * rad) - Math.sin(a.lat * rad) * Math.cos(b.lat * rad) * Math.cos(dLon);
  const back = (Math.atan2(y, x) / rad + 540) % 360; // the bearing from a to b, turned half way round
  const [lon, lat] = position(i);
  reverseBtn.disabled = true;
  const ok = await start(generated ? { lat, lon, heading: back } : { imageId: steps[i].id, heading: back }, true);
  reverseBtn.disabled = false;
  if (!ok) {
    reverseBtn.textContent = "Can't reverse here";
    setTimeout(() => { reverseBtn.textContent = '↺ Reverse'; }, 2500);
  }
});

events.addEventListener('command', (e) => {
  const { cmd, value, kind } = JSON.parse(e.data);
  const live = !player.hidden;
  // A walk has its own view button; the start screen's choice is only for the next walk.
  if (cmd === 'mode' && live) { if ((value === 'generated') !== want3d && !viewBtn.hidden) viewBtn.click(); }
  else if (cmd === 'mode') document.dispatchEvent(new CustomEvent('pitpat:set-mode', { detail: value }));
  else if (cmd === 'trail' && !live) document.dispatchEvent(new CustomEvent('pitpat:set-trail', { detail: value }));
  else if (cmd === 'speed') setSpeedUp(Number(value));
  else if (cmd === 'start' && !live && startBody()) start(startBody());
  else if (cmd === 'end' && live) document.getElementById('hud-end').click();
  else if (cmd === 'reverse' && live && !reverseBtn.hidden) reverseBtn.click();
  else if (cmd === 'turn' && live && choosingTurns()) { const b = junction.branches.find((x) => x.sequence === value); if (b) choose(b); }
  else if (cmd === 'continue' && !live) resumeWalk(value, kind || 'photo');
});

document.addEventListener('pitpat:cancel-walk', () => {
  if (startingOnMap) starting?.abort();
});

function begin(view) {
  session++;
  steps = [];
  stalled = false;
  walked = 0;
  realM = 0;
  setSpeedUp(1);
  shown = -1;
  picked = null;
  layers.forEach((l) => { l.style.opacity = 0; l.removeAttribute('src'); });
  apply(view);
  // Counted from the metrics event that arrives after the walk starts: only the change matters, and the server
  // took its baseline at the same moment.
  baseM = view.baseM;
  movedMs = 0;
  lastElapsed = null;
  placeAt = null;
  mm('hud-place').textContent = '';
  want3d = in3d = generated || trail !== '';
  viewBtn.hidden = trail !== '';
  reverseBtn.hidden = trail !== '';
  mm('minimap').hidden = trail !== '';
  nearbyId = null;
  nearbyAtM = null;
  nearbyNone = false;
  syncView();
  player.hidden = false;
  reportUI();
  startMini(steps[0]);
  closeWorld();
  if (want3d) openWorld(session);
  loop(session);
  poll(session);
}

// Three.js is loaded only for a walk that draws with it.
async function openWorld(id) {
  try {
    const canvas = document.getElementById('world');
    // Only the picked trail's module, and with it its pictures, is loaded.
    const trails = { lake: () => import('./trail.js'), canyon: () => import('./canyon.js') };
    const { createWorld, createTrail } = await (trails[trail] ?? (() => import('./world.js')))();
    if (id === session && want3d && !world) world = trail ? createTrail(canvas) : createWorld(canvas, steps[0]);
  } catch (err) {
    console.error(err);
    if (id === session && want3d) {
      worldFailed = true;
      if (!generated && !trail) want3d = false; // a Photo walk stays on its photos
      syncView();
    }
  }
}

// The class `generated` is on while the 3D view is on screen, `opening` while a Photo walk loads it behind the photo.
function syncView() {
  player.classList.toggle('generated', in3d);
  player.classList.toggle('trail', trail !== '');
  player.classList.toggle('opening', want3d && !in3d);
  viewBtn.textContent = want3d ? 'Photos' : '3D view';
  reportUI();
}

viewBtn.addEventListener('click', () => {
  want3d = !want3d;
  nearbyAtM = null; // look for a photo here at once
  closeWorld();
  if (want3d) openWorld(session);
  else {
    in3d = false;
    shown = -2; // the photo on screen is out of date: the loop shows the one for where the walker is now
  }
  syncView();
});

function closeWorld() {
  world?.close();
  world = null;
  worldFailed = false;
}

function apply(view) {
  steps.push(...view.images);
  junction = view.junction;
  end = view.end;
  if (!junction) picked = null;
}

async function poll(id) {
  while (id === session) {
    await new Promise((r) => setTimeout(r, POLL_MS));
    if (id !== session) return;
    try {
      const res = await fetch(`/api/walk/path?from=${steps.length}&speedup=${speedUp}`);
      if (id !== session) return;
      stalled = !res.ok && res.status !== 404; // 404: the walk is gone, not a loading failure
      if (res.ok) apply(await res.json());
    } catch { if (id === session) stalled = true; /* the server may be restarting; the next poll retries */ }
  }
}

// The last step the walker has reached.
function current() {
  let i = 0;
  while (i + 1 < steps.length && steps[i + 1].cumM <= walked) i++;
  return i;
}

// Frames drawn a second by the 3D view, averaged over half a second; nothing for a Photo walk.
let frames = 0;
let countedFrom = 0;
function countFrame() {
  frames++;
  const now = performance.now();
  if (now - countedFrom < 500) return;
  document.getElementById('hud-fps').textContent = world ? `${Math.round((frames * 1000) / (now - countedFrom))} FPS` : '';
  frames = 0;
  countedFrom = now;
}

function loop(id) {
  if (id !== session) return;
  countFrame();
  const i = current();
  if (want3d && !in3d && world?.ready()) {
    in3d = true;
    syncView();
  }
  if (!in3d && generated) nearby(position(i));
  else if (!in3d) {
    if (i !== shown) show(i);
    zoom(i);
  }
  world?.render(steps, walked, speedKmh * speedUp, speedUp);
  hud(i);
  renderMetrics();
  renderMini(i);
  requestAnimationFrame(() => loop(id));
}

let swapping = false;

async function show(i) {
  if (await swap(`/img/${steps[i].id}`)) shown = i;
}

// Fades the photo at url in over the one on screen, and reports whether it did; on a failure the old photo stays.
async function swap(url) {
  if (swapping) return false;
  swapping = true;
  const next = layers[1 - front];
  try {
    next.src = url;
    await next.decode();
  } catch {
    swapping = false;
    return false;
  }
  next.style.transition = 'none';
  next.style.transform = 'scale(1)';
  next.getBoundingClientRect(); // apply that before fading in
  next.style.transition = `opacity ${FADE_MS}ms`;
  next.style.opacity = 1;
  layers[front].style.opacity = 0;
  front = 1 - front;
  swapping = false;
  return true;
}

// The photo view of a Generated walk: the Mapillary photo nearest the walker, asked for again after each NEARBY_M of
// walking. Where there is none, the last photo stays and the status says so.
const NEARBY_M = 10;
let nearbyId = null;
let nearbyAtM = null; // meters walked when it was last asked
let nearbyNone = false;
let nearbyBusy = false;
async function nearby([lon, lat]) {
  if (nearbyBusy || (nearbyAtM !== null && Math.abs(walked - nearbyAtM) < NEARBY_M)) return;
  nearbyBusy = true;
  nearbyAtM = walked;
  const id = session;
  try {
    const res = await fetch(`/api/images/nearest?lat=${lat}&lon=${lon}&radius=30`);
    if (id !== session || in3d) return;
    nearbyNone = !res.ok;
    const image = res.ok ? await res.json() : null;
    if (image && image.id !== nearbyId && (await swap(`/img/${image.id}`))) nearbyId = image.id;
  } catch { /* asked again after the next stretch */ } finally { nearbyBusy = false; }
}

// Zoom in on the front photo as the walker covers the distance to the next one.
function zoom(i) {
  if (shown !== i || i + 1 >= steps.length) return;
  const span = steps[i + 1].cumM - steps[i].cumM;
  const t = span > 0 ? Math.min(1, Math.max(0, (walked - steps[i].cumM) / span)) : 0;
  layers[front].style.transform = `scale(${1 + ZOOM * t})`;
}

function hud(i) {
  let text = end && i === steps.length - 1 ? 'End of the road. No unvisited way on.' : '';
  if (stalled) text = "Couldn't load more of the path, retrying…";
  if (!text && worldFailed) text = `This browser can't draw the 3D view. The walk goes on${trail ? '' : generated ? ', follow it on the mini-map' : ' with photos'}.`;
  // no photo on screen yet, or no map ways in the 3D world, without which a walker on a bridge is shown below it
  const loading = in3d ? !worldFailed && !world?.ready() : (generated ? nearbyId === null && !nearbyNone : shown === -1) && !want3d;
  player.classList.toggle('loading', loading);
  if (!text && loading) text = trail ? 'Loading the trail…' : in3d ? 'Loading the map…' : 'Loading the first photo…';
  if (!text && want3d && !in3d) text = 'Loading the map…'; // the photo stays meanwhile
  if (!text && generated && !in3d && nearbyNone) text = 'No street photo near here. Switch back to the 3D view.';
  if (!text) text = world?.notice() ?? '';
  if (status.textContent !== text) status.textContent = text; // a rewrite would be announced again
  status.hidden = !status.textContent;

  const choosing = choosingTurns();
  turns.hidden = !choosing;
  reportUI();
  if (!choosing) return turns.replaceChildren();
  if (turns.dataset.index === String(junction.index) && turns.dataset.picked === String(picked)) return;
  turns.dataset.index = junction.index;
  turns.dataset.picked = String(picked);
  turns.replaceChildren(...junction.branches.map((b) => {
    const btn = document.createElement('button');
    btn.type = 'button';
    btn.textContent = label(b);
    btn.classList.toggle('picked', b.sequence === picked);
    btn.classList.toggle('default', picked === null && b.default);
    btn.addEventListener('click', () => choose(b));
    return btn;
  }));
}

function choosingTurns() { return Boolean(junction) && !end; }

function label(b) {
  const deg = Math.round(Math.abs(b.turnDeg));
  if (deg < 15) return 'Straight on';
  return `${b.turnDeg < 0 ? '← Left' : 'Right →'} ${deg}°`;
}

async function choose(b) {
  if (!junction) return;
  const res = await fetch('/api/walk/choice', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ index: junction.index, branch: b.sequence }),
  }).catch(() => null);
  if (res?.ok) picked = b.sequence; // a 409 means the walker was there first: the next poll moves on
}

document.addEventListener('keydown', (e) => {
  if (player.hidden || !junction || end) return;
  const bs = junction.branches; // sorted left to right
  const pick = { ArrowLeft: bs[0], ArrowRight: bs[bs.length - 1], ArrowUp: bs.find((b) => b.default) }[e.key];
  if (!pick) return;
  e.preventDefault();
  choose(pick);
});
reportUI();

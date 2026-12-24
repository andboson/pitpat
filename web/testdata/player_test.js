// Runs player.js, opened to continue a walk of KIND (plainly when it is empty), over a stand-in for the page.
// APP_SHOWN says whether the app is already shown when the script runs.
import assert from 'node:assert/strict';

const elements = {};
const element = () => ({
  textContent: '',
  hidden: true,
  dataset: {},
  classList: { toggled: {}, add() {}, remove() {}, toggle(name, on) { this.toggled[name] = on; } },
  addEventListener(type, fn) { if (type === 'click') this.onclick = fn; },
  querySelectorAll: () => [],
  replaceChildren() {},
  click() { this.clicks = (this.clicks ?? 0) + 1; this.onclick?.(); },
  setAttribute() {},
});
const listeners = {};
let pickedTrail = 'lake';
const options = {};
globalThis.document = {
  getElementById: (id) => (elements[id] ??= element()),
  querySelectorAll: () => [],
  querySelector: (sel) => ({ value: sel.includes('name=trail') ? pickedTrail : 'photo' }),
  createElement: () => ({ style: {} }),
  addEventListener: (type, fn, opts) => { listeners[type] = fn; options[type] = opts; },
};
if (APP_SHOWN) elements.app = { hidden: false };
const streamed = {};
globalThis.EventSource = class { addEventListener(type, fn) { streamed[type] = fn; } };
globalThis.location = { search: KIND && `?continue=old&kind=${KIND}`, pathname: '/' };
const replaced = [];
globalThis.history = { replaceState: (_state, _title, url) => replaced.push(url) };
globalThis.maplibregl = {
  Map: class { jumpTo() {} isStyleLoaded() { return false; } remove() {} },
  Marker: class { setLngLat() { return this; } addTo() { return this; } },
};
globalThis.requestAnimationFrame = () => {};
globalThis.setTimeout = () => 0; // the path is never polled
console.error = () => {}; // the 3D view can't load here
const starts = [];
const signals = [];
let answer;
const reports = [];
globalThis.fetch = (url, opts) => {
  if (url === '/api/ui') reports.push(JSON.parse(opts.body).mode);
  if (url !== '/api/walk') return Promise.resolve({ json: async () => ({}) });
  starts.push(JSON.parse(opts.body));
  signals.push(opts.signal);
  return new Promise((r) => { answer = (ok, body) => r({ ok, json: async () => body }); });
};
const settle = () => new Promise((r) => setImmediate(r));

// PAGE
if (!KIND) {
  assert.deepEqual([starts, replaced, listeners['pitpat:app-shown']], [[], [], undefined]);
  process.exit(0);
}
assert.deepEqual(replaced, ['/'], 'a reload would start it again');
if (APP_SHOWN) {
  assert.equal(listeners['pitpat:app-shown'], undefined);
} else {
  assert.deepEqual(starts, [], 'started before the app is shown');
  assert.deepEqual(options['pitpat:app-shown'], { once: true }, 'closing Settings would start it again');
  listeners['pitpat:app-shown']();
}
assert.deepEqual(starts, [{ continue: 'old', kind: KIND }]);
// The kind picks the loader text and the view the walk opens in.
const generatedKind = KIND === 'generated';
assert.equal(elements.notice.textContent, generatedKind ? 'Looking for a path…' : 'Loading the walk…');
answer(true, { images: [{ id: 'a', cumM: 0, lat: 1, lon: 2 }], junction: null, end: false, baseM: 0 });
await settle();
assert.equal(elements.notice.textContent, '');
assert.equal(elements.player.hidden, false);
assert.equal(elements.player.classList.toggled.generated, generatedKind);

// The phone's commands press the page's own buttons and set its speed-up.
const command = (cmd, value) => streamed.command({ data: JSON.stringify({ cmd, value }) });
command('end');
command('reverse');
command('speed', '3');
assert.deepEqual([elements['hud-end'].clicks, elements['hud-reverse'].clicks], [1, 1]);
assert.equal(elements['hud-speed'].textContent, 'Move ×3');
// During a walk the phone's mode is the walk's own view, as the 3D view button flips it, and it is reported.
const lastMode = () => reports.at(-1);
const generatedNow = () => elements.player.classList.toggled.generated;
assert.equal(lastMode(), generatedKind ? 'generated' : 'photo');
const viewClicks = () => elements['hud-view'].clicks ?? 0;
const before = viewClicks();
command('mode', generatedKind ? 'generated' : 'photo');
assert.equal(viewClicks(), before, 'already in that view');
const other = generatedKind ? 'photo' : 'generated';
command('mode', other);
assert.equal(viewClicks(), before + 1);
assert.equal(lastMode(), other);
assert.equal(elements['hud-view'].textContent, other === 'generated' ? 'Photos' : '3D view');
command('mode', generatedKind ? 'generated' : 'photo');
assert.equal(lastMode(), generatedKind ? 'generated' : 'photo');

elements.player.hidden = true;
command('end');
assert.equal(elements['hud-end'].clicks, 1, 'no walk to end');

// A refused continue says why and opens no walk.
elements.player.hidden = true;
listeners['pitpat:walk']({ detail: { continue: 'old', kind: KIND } });
answer(false, { error: 'no_token' });
await settle();
assert.equal(elements.notice.textContent, 'A Photo walk needs a Mapillary token, add one in Settings.');
assert.equal(elements.player.hidden, true);

// Changing the mode cancels a Generated start only, a continued one included.
listeners['pitpat:walk']({ detail: { continue: 'old', kind: KIND } });
listeners['pitpat:cancel-walk']();
assert.equal(signals.at(-1).aborted, generatedKind);

// A new walk still takes its view from where it starts: a point on the map is Generated, an image is Photo.
answer(false, {}); // end the start still pending
await settle();
for (const [detail, onMap] of [[{ lat: 1, lon: 2 }, true], [{ imageId: 'a' }, false]]) {
  elements.player.hidden = true;
  listeners['pitpat:walk']({ detail });
  assert.equal(elements.notice.textContent, onMap ? 'Looking for a path…' : 'Loading the walk…');
  answer(true, { images: [{ id: 'a', cumM: 0, lat: 1, lon: 2 }], junction: null, end: false, baseM: 0 });
  await settle();
  assert.equal(elements.player.classList.toggled.generated, onMap);
  assert.equal(elements.player.classList.toggled.loading, true, 'nothing to show yet');
  const loader = () => {
    hud(0);
    return [elements.player.classList.toggled.loading, elements['player-status'].textContent];
  };
  if (!onMap) {
    shown = 0; // the first photo is up
    assert.deepEqual(loader(), [false, '']);
    continue;
  }
  // A Generated walk waits for the 3D world to have the map ways, so one starting on a bridge appears on its deck.
  worldFailed = false;
  let arrived = false;
  world = { ready: () => arrived, notice: () => 'Flat.', close() {} };
  assert.deepEqual(loader(), [true, 'Loading the map\u2026']);
  arrived = true;
  assert.deepEqual(loader(), [false, 'Flat.']);
  world = null;
  assert.deepEqual(loader(), [true, 'Loading the map\u2026'], 'the 3D view is still on its way');
  worldFailed = true; // no 3D view to wait for
  assert.equal(loader()[0], false);
}

// The Trail opens in its own 3D view, with nothing that needs a place on the map.
elements.player.hidden = true;
listeners['pitpat:walk']({ detail: { trail: 'canyon' } });
assert.deepEqual(starts.at(-1), { trail: 'canyon' });
answer(true, { images: [{ id: '', cumM: 0, lat: 0, lon: 0 }, { id: '', cumM: 1000, lat: 0, lon: 0 }], junction: null, end: false, baseM: 0 });
await settle();
assert.equal(lastMode(), 'trail');
assert.deepEqual(['trail', 'generated'].map((name) => elements.player.classList.toggled[name]), [true, true]);
assert.deepEqual(['hud-view', 'hud-reverse', 'minimap'].map((id) => elements[id].hidden), [true, true, true]);
command('reverse');
assert.equal(elements['hud-reverse'].clicks, 1, 'a Trail has no way back');
assert.equal(mini, null);
worldFailed = false;
world = { ready: () => true, notice: () => '', close() {} };
hud(0);
assert.equal(elements['player-status'].textContent, '');
hud(1);
assert.equal(elements['player-status'].textContent, '', 'a lap is no end');
// The phone's Start takes the picked trail, and its pick goes to the start screen.
elements.player.hidden = true;
globalThis.document.querySelector = (sel) => ({ value: sel.includes('name=trail') ? pickedTrail : 'trail' });
pickedTrail = 'canyon';
command('start');
assert.deepEqual(starts.at(-1), { trail: 'canyon' });
answer(false, {});
await settle();
const dispatched = [];
globalThis.document.dispatchEvent = (e) => dispatched.push([e.type, e.detail]);
command('trail', 'lake');
assert.deepEqual(dispatched, [['pitpat:set-trail', 'lake']]);
globalThis.document.querySelector = (sel) => ({ value: sel.includes('name=trail') ? pickedTrail : 'photo' });

// The next walk gets them back.
elements.player.hidden = true;
listeners['pitpat:walk']({ detail: { imageId: 'a' } });
answer(true, { images: [{ id: 'a', cumM: 0, lat: 1, lon: 2 }], junction: null, end: false, baseM: 0 });
await settle();
assert.equal(elements.player.classList.toggled.trail, false);
assert.deepEqual(['hud-view', 'hud-reverse', 'minimap'].map((id) => elements[id].hidden), [false, false, false]);

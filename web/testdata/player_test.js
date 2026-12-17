// Runs player.js, opened to continue a walk, over a stand-in for the page: just what it touches before the walk
// comes back.
import assert from 'node:assert/strict';

const elements = {};
const element = () => ({
  textContent: '',
  hidden: true,
  classList: { add() {}, remove() {}, toggle() {} },
  addEventListener() {},
  querySelectorAll: () => [],
});
const listeners = {};
globalThis.document = {
  getElementById: (id) => (elements[id] ??= element()),
  addEventListener: (type, fn) => { listeners[type] = fn; },
};
globalThis.EventSource = class { addEventListener() {} };
globalThis.location = { search: `?continue=old&kind=${KIND}`, pathname: '/' };
const replaced = [];
globalThis.history = { replaceState: (_state, _title, url) => replaced.push(url) };
const starts = [];
globalThis.fetch = (url, opts) => {
  if (url !== '/api/walk') return Promise.resolve({ json: async () => ({}) });
  starts.push(JSON.parse(opts.body));
  return new Promise(() => {}); // never answers: the walk itself is not under test
};

// PAGE
assert.deepEqual(replaced, ['/'], 'a reload would start it again');
assert.deepEqual(starts, [], 'started before the app is shown');
listeners['pitpat:app-shown']();
assert.deepEqual(starts, [{ continue: 'old', kind: KIND }]);
// The kind picks the Generated view and its loader text.
const generatedKind = KIND === 'generated';
assert.equal(elements.notice.textContent, generatedKind ? 'Looking for a path…' : 'Loading the walk…');

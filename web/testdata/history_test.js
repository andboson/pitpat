// Runs history.html's script over a stand-in for the page: just the DOM calls it makes.
import assert from 'node:assert/strict';

const element = () => ({
  children: [],
  listeners: {},
  append(child) { this.children.push(child); },
  addEventListener(type, fn) { this.listeners[type] = fn; },
  insertCell() { const cell = element(); this.append(cell); return cell; },
});
const rows = [];
const body = { insertRow() { const row = element(); rows.push(row); return row; } };
globalThis.document = { getElementById: element, createElement: element, querySelector: () => body };
const opened = [];
globalThis.location = { assign: (url) => opened.push(url) };
const walk = { start: '2026-12-01T09:00:00Z', lat: 1, lon: 2, distanceM: 10, movingS: 5, avgKmh: 7 };
const walks = [{ ...walk, id: 'new', kind: 'generated' }, { ...walk, id: 'old', kind: '' }];
globalThis.fetch = async (url) => ({ ok: true, json: async () => (url === '/api/walks' ? { walks } : {}) });

// PAGE
await new Promise((r) => setImmediate(r));

assert.equal(rows.length, 2);
for (const row of rows) {
  const button = row.children.flatMap((cell) => cell.children).find((c) => c.textContent === 'Continue');
  assert.ok(button, 'a row has no Continue button');
  button.listeners.click();
}
assert.deepEqual(opened, ['/?continue=new&kind=generated', '/?continue=old&kind=photo']);

// Runs index.html's inline script, opened to continue a walk while no token is set.
import assert from 'node:assert/strict';

const elements = {};
const element = () => ({ hidden: true, dataset: {}, addEventListener() {} });
const dispatched = [];
globalThis.document = {
  getElementById: (id) => (elements[id] ??= element()),
  addEventListener() {},
  dispatchEvent: (e) => dispatched.push(e.type),
};
globalThis.EventSource = class { addEventListener() {} };
globalThis.location = { search: `?continue=old&kind=${KIND}` };
globalThis.fetch = async () => ({ ok: true, json: async () => ({ mapillaryTokenSet: false }) });

// PAGE
await new Promise((r) => setImmediate(r));

const shown = KIND === 'generated';
assert.equal(elements.app.hidden, !shown);
assert.equal(elements.setup.hidden, shown);
assert.deepEqual(dispatched, shown ? ['pitpat:app-shown'] : []);

// Runs index.html's inline script, while no token is set, opened to continue a walk of KIND, or
// plainly when it is empty.
import assert from 'node:assert/strict';

const elements = {};
const element = () => ({
  hidden: true,
  dataset: {},
  attrs: { 'aria-expanded': 'false' },
  click() { return this.onclick?.(); },
  addEventListener(type, fn) { if (type === 'click') this.onclick = fn; },
  setAttribute(k, v) { this.attrs[k] = v; },
});
const dispatched = [];
globalThis.document = {
  getElementById: (id) => (elements[id] ??= element()),
  addEventListener() {},
  dispatchEvent: (e) => dispatched.push(e.type),
};
globalThis.EventSource = class { addEventListener() {} };
globalThis.location = { search: KIND && `?continue=old&kind=${KIND}` };
globalThis.fetch = async () => ({ ok: true, json: async () => ({ mapillaryTokenSet: false }) });

// PAGE
location.search = ''; // player.js takes the query off before the settings answer
await new Promise((r) => setImmediate(r));

const shown = KIND === 'generated';
assert.equal(elements.app.hidden, !shown);
assert.equal(elements.setup.hidden, shown);
assert.deepEqual(dispatched, shown ? ['pitpat:app-shown'] : []);

// One popup is open at a time: the Cast tip and the phone popover.
const cast = elements['hud-cast'], tip = elements['hud-cast-tip'];
const phone = elements['remote-open'], pop = elements['remote-pop'];
await cast.click();
assert.equal(tip.hidden, false);
assert.equal(cast.attrs['aria-expanded'], 'true');
await phone.click();
assert.equal(pop.hidden, false);
assert.equal(phone.attrs['aria-expanded'], 'true');
assert.equal(tip.hidden, true);
assert.equal(cast.attrs['aria-expanded'], 'false');
await cast.click();
assert.equal(tip.hidden, false);
assert.equal(pop.hidden, true);
assert.equal(phone.attrs['aria-expanded'], 'false');
await cast.click();
assert.equal(tip.hidden, true);
assert.equal(cast.attrs['aria-expanded'], 'false');

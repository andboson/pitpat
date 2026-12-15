// The walk player: full-screen Mapillary photos paced by the treadmill's distance. The server owns the path
// (/api/walk); this page shows the photo whose distance the walker has reached, zooms slowly into it until the
// next one is due, cross-fades to that, and lets the walker pick a branch at junctions.
const player = document.getElementById('player');
const layers = [...player.querySelectorAll('.photo')];
const status = document.getElementById('player-status');
const turns = document.getElementById('player-turns');
const notice = document.getElementById('notice');

const ZOOM = 0.12; // extra scale reached just before the next photo
const POLL_MS = 1000;
const FADE_MS = 600;

const startErrors = {
  no_imagery: 'No imagery at that image, pick another.',
  invalid_token: 'Mapillary rejected the saved token, check it in Settings.',
  unreachable: "Couldn't reach Mapillary, check your connection and try again.",
};

let steps = []; // {id, cumM} along the path so far
let baseM = 0; // the events stream's distance when the walk started
let junction = null;
let end = false;
let walked = 0; // meters, never decreases
let shown = -1; // index of the photo on the front layer
let front = 0; // which layer is in front
let picked = null; // branch sequence chosen at the current junction
let session = 0; // bumps on each start so a replaced walk's loops stop
let polling = false;

const events = new EventSource('/api/events');
events.addEventListener('metrics', (e) => {
  walked = Math.max(walked, JSON.parse(e.data).distanceM - baseM);
});

document.getElementById('start-walk').addEventListener('click', async () => {
  let res;
  try {
    res = await fetch('/api/walk', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ imageId: document.getElementById('start-choice').dataset.imageId }),
    });
  } catch {
    notice.textContent = 'Could not reach pitpat, is it still running?';
    return;
  }
  if (!res.ok) {
    const body = await res.json().catch(() => ({}));
    notice.textContent = startErrors[body.error] ?? "Couldn't start the walk, try again.";
    return;
  }
  begin(await res.json());
});

function begin(view) {
  session++;
  steps = [];
  walked = 0;
  shown = -1;
  picked = null;
  layers.forEach((l) => { l.style.opacity = 0; l.removeAttribute('src'); });
  apply(view);
  // Counted from the metrics event that arrives after the walk starts: only the change matters, and the server
  // took its baseline at the same moment.
  baseM = view.baseM;
  player.hidden = false;
  loop(session);
  poll(session);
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
      const res = await fetch(`/api/walk/path?from=${steps.length}`);
      if (res.ok && id === session) apply(await res.json());
    } catch { /* the server may be restarting; the next poll retries */ }
  }
}

// The last step the walker has reached.
function current() {
  let i = 0;
  while (i + 1 < steps.length && steps[i + 1].cumM <= walked) i++;
  return i;
}

function loop(id) {
  if (id !== session) return;
  const i = current();
  if (i !== shown) show(i);
  zoom(i);
  hud(i);
  requestAnimationFrame(() => loop(id));
}

let swapping = false;

async function show(i) {
  if (swapping) return;
  swapping = true;
  const next = layers[1 - front];
  try {
    next.src = `/img/${steps[i].id}`;
    await next.decode();
  } catch {
    swapping = false; // keep the old photo; the loop retries
    return;
  }
  next.style.transition = 'none';
  next.style.transform = 'scale(1)';
  next.getBoundingClientRect(); // apply that before fading in
  next.style.transition = `opacity ${FADE_MS}ms`;
  next.style.opacity = 1;
  layers[front].style.opacity = 0;
  front = 1 - front;
  shown = i;
  swapping = false;
}

// Zoom in on the front photo as the walker covers the distance to the next one.
function zoom(i) {
  if (shown !== i || i + 1 >= steps.length) return;
  const span = steps[i + 1].cumM - steps[i].cumM;
  const t = span > 0 ? Math.min(1, Math.max(0, (walked - steps[i].cumM) / span)) : 0;
  layers[front].style.transform = `scale(${1 + ZOOM * t})`;
}

function hud(i) {
  status.textContent = end && i === steps.length - 1 ? 'End of the road. No unvisited way on.' : '';
  status.hidden = !status.textContent;

  const choosing = junction && !end;
  turns.hidden = !choosing;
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

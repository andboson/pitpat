// The start screen: an OpenStreetMap map with place search. A Photo walk shows Mapillary coverage lines, and clicking
// one picks the nearest image as the start; a Generated walk starts at a click near a mapped path. Everything but the OSM raster tiles goes through the local server.
import * as maplibregl from './vendor/maplibre-gl/maplibre-gl.mjs';
import { TRAILS } from './trails.js';

const app = document.getElementById('app');
const notice = document.getElementById('notice');
const placesList = document.getElementById('places');

// Mapillary serves coverage from zoom 6; its tiles top out at 14 and MapLibre overzooms past that.
const COVERAGE_MIN_ZOOM = 6;
const COVERAGE_MAX_ZOOM = 14;
// How far from a click, in screen pixels, a line or an image still counts as the click.
const CLICK_PX = 12;

const searchErrors = {
  busy: 'Too many searches, try again in a moment.',
  unreachable: "Couldn't reach the place search, check your connection and try again.",
};

let map;
let pickMarker;
let pickToken = 0;
let hadToken;

const modes = Object.fromEntries([...document.querySelectorAll('input[name=mode]')].map((r) => [r.value, r]));
const hints = {
  photo: 'Click a green line to pick a start.',
  generated: 'Click near a path or street to start walking.',
  trail: 'Pick a trail, then start walking. No map or internet needed.',
};
const mode = () => Object.keys(modes).find((m) => modes[m].checked);
// The menu of trails: each with its picture, label and length; the picked one is what Start walking starts.
const trailMenu = document.getElementById('trail-menu');
let pickedTrail = TRAILS[0].name;
const length = (m) => (m >= 1000 ? `${m / 1000} km` : `${m} m`);
trailMenu.replaceChildren(...TRAILS.map((t) => {
  const b = document.createElement('button');
  b.type = 'button';
  b.dataset.trail = t.name;
  const img = document.createElement('img');
  img.src = t.picture;
  img.alt = '';
  const label = document.createElement('span');
  label.textContent = t.label;
  const len = document.createElement('span');
  len.className = 'len';
  len.textContent = length(t.lengthM);
  b.append(img, label, len);
  b.addEventListener('click', () => {
    pickTrail(t.name);
    document.dispatchEvent(new CustomEvent('pitpat:set-trail', { detail: t.name }));
  });
  return b;
}));

function pickTrail(name) {
  pickedTrail = name;
  for (const b of trailMenu.children) b.setAttribute('aria-pressed', String(b.dataset.trail === name));
}

pickTrail(pickedTrail);
document.addEventListener('pitpat:set-trail', (e) => pickTrail(e.detail));

const trailStart = document.getElementById('trail-start');
trailStart.addEventListener('click', () => document.dispatchEvent(new CustomEvent('pitpat:walk', { detail: { trail: pickedTrail } })));

function applyMode() {
  pickToken++; // a lookup still on its way belongs to the other mode
  clearPick();
  say('');
  showMode();
}

function showMode() {
  document.getElementById('mode-hint').textContent = hints[mode()];
  trailStart.hidden = mode() !== 'trail';
  trailMenu.hidden = mode() !== 'trail';
  // A hidden layer requests no tiles, so no token is needed.
  if (map?.getLayer('coverage')) map.setLayoutProperty('coverage', 'visibility', mode() === 'photo' ? 'visible' : 'none');
}

Object.values(modes).forEach((r) => r.addEventListener('change', () => {
  if (modes.photo.checked && !app.dataset.token) {
    modes.generated.checked = true;
    document.dispatchEvent(new Event('pitpat:need-token'));
  }
  cancelWalk();
  applyMode();
}));

// The phone's remote picks the mode: Photo only with a token, as there is no setup page to send it to.
document.addEventListener('pitpat:set-mode', (e) => {
  if (e.detail === mode() || (e.detail === 'photo' && !app.dataset.token)) return;
  modes[e.detail].checked = true;
  modes[e.detail].dispatchEvent(new Event('change'));
});

// A Generated start still looking for its path is no longer wanted.
function cancelWalk() {
  document.dispatchEvent(new Event('pitpat:cancel-walk'));
}

function say(text) {
  notice.textContent = text;
}

function createMap() {
  const m = new maplibregl.Map({
    container: 'map',
    attributionControl: false,
    center: [10, 30],
    zoom: 2,
    style: {
      version: 8,
      sources: {
        osm: {
          type: 'raster',
          tiles: ['https://tile.openstreetmap.org/{z}/{x}/{y}.png'],
          tileSize: 256,
          maxzoom: 19,
          attribution: '© <a href="https://www.openstreetmap.org/copyright" target="_blank" rel="noopener">OpenStreetMap</a> contributors',
        },
        mapillary: {
          type: 'vector',
          tiles: [`${location.origin}/api/tiles/{z}/{x}/{y}`],
          minzoom: COVERAGE_MIN_ZOOM,
          maxzoom: COVERAGE_MAX_ZOOM,
          attribution: 'Street imagery © <a href="https://www.mapillary.com" target="_blank" rel="noopener">Mapillary</a>, <a href="https://creativecommons.org/licenses/by-sa/4.0/" target="_blank" rel="noopener">CC BY-SA</a>',
        },
      },
      layers: [
        { id: 'osm', type: 'raster', source: 'osm' },
        {
          id: 'coverage', type: 'line', source: 'mapillary', 'source-layer': 'sequence',
          layout: { 'line-cap': 'round', 'line-join': 'round', visibility: mode() === 'photo' ? 'visible' : 'none' },
          paint: { 'line-color': '#05cb63', 'line-width': ['interpolate', ['linear'], ['zoom'], 6, 1, 16, 4] },
        },
      ],
    },
  });
  // Not compact: the attributions stay visible instead of hiding behind an (i) button.
  m.addControl(new maplibregl.AttributionControl({ compact: false }));
  m.addControl(new maplibregl.NavigationControl({ showCompass: false }), 'top-right');
  m.on('click', onMapClick);
  m.on('load', showMode);
  m.on('mouseenter', 'coverage', () => { m.getCanvas().style.cursor = 'pointer'; });
  m.on('mouseleave', 'coverage', () => { m.getCanvas().style.cursor = ''; });
  return m;
}

// Meters per screen pixel at the click, for MapLibre's 512px tiles.
function metersPerPixel(lat, zoom) {
  return (78271.517 * Math.cos((lat * Math.PI) / 180)) / 2 ** zoom;
}

// How far from a click still counts, in meters, within what the server accepts.
function clickRadius(lat) {
  return Math.round(Math.min(300, Math.max(25, CLICK_PX * metersPerPixel(lat, map.getZoom()))));
}

async function onMapClick(e) {
  if (mode() === 'trail') return;
  if (mode() === 'generated') {
    const { lat, lng: lon } = e.lngLat.wrap();
    document.dispatchEvent(new CustomEvent('pitpat:walk', { detail: { lat, lon, radius: clickRadius(lat) } }));
    return;
  }
  const { x, y } = e.point;
  const lines = map.queryRenderedFeatures(
    [[x - CLICK_PX / 2, y - CLICK_PX / 2], [x + CLICK_PX / 2, y + CLICK_PX / 2]],
    { layers: ['coverage'] },
  );
  if (lines.length === 0) return;

  const token = ++pickToken;
  const radius = clickRadius(e.lngLat.lat);
  const q = new URLSearchParams({ lat: e.lngLat.lat, lon: e.lngLat.lng, radius, sequence: lines[0].properties.id ?? '' });
  say('');

  let res;
  try {
    res = await fetch(`/api/images/nearest?${q}`);
  } catch {
    if (token === pickToken) say('Could not reach pitpat, is it still running?');
    return;
  }
  if (token !== pickToken) return;

  clearPick();
  if (res.status === 404) return say('No imagery there. Zoom in and click closer to a line.');
  if (!res.ok) return say("Couldn't look up imagery there, try again.");
  showPick(await res.json());
}

function clearPick() {
  pickMarker?.remove();
  pickMarker = undefined;
}

function showPick(image) {
  const box = document.createElement('div');
  box.className = 'card';
  const label = document.createElement('p');
  label.textContent = `Image ${image.id}`;
  const button = document.createElement('button');
  button.type = 'button';
  button.textContent = 'Start walk here';
  button.addEventListener('click', () => {
    clearPick();
    document.dispatchEvent(new CustomEvent('pitpat:walk', { detail: { imageId: image.id } }));
  });
  box.append(label, button);

  pickMarker = new maplibregl.Marker()
    .setLngLat([image.lon, image.lat])
    .setPopup(new maplibregl.Popup({ closeOnClick: false, offset: 30 }).setDOMContent(box))
    .addTo(map);
  pickMarker.togglePopup();
}

function goTo(place) {
  placesList.replaceChildren();
  say('');
  const [s, n, w, e] = place.bbox ?? [];
  if (place.bbox) map.fitBounds([[w, s], [e, n]], { maxZoom: 15 });
  else map.flyTo({ center: [place.lon, place.lat], zoom: 14 });
}

function showPlaces(places) {
  placesList.replaceChildren(...places.map((p) => {
    const li = document.createElement('li');
    const b = document.createElement('button');
    b.type = 'button';
    b.textContent = p.name;
    b.addEventListener('click', () => goTo(p));
    li.append(b);
    return li;
  }));
}

document.getElementById('search-form').addEventListener('submit', async (e) => {
  e.preventDefault();
  cancelWalk();
  placesList.replaceChildren();
  say('Searching…');
  try {
    const res = await fetch(`/api/places?${new URLSearchParams({ q: document.getElementById('search').value })}`);
    if (!res.ok) {
      const body = await res.json().catch(() => ({}));
      return say(searchErrors[body.error] ?? "Couldn't search for places.");
    }
    const { places } = await res.json();
    say(places.length === 0 ? 'No places found.' : '');
    showPlaces(places);
  } catch {
    say('Could not reach pitpat, is it still running?');
  }
});

// The page shows the app once it knows a token is saved; the map needs a visible container to size itself.
function init() {
  // Photo when a token appears, Generated while there is none.
  const hasToken = Boolean(app.dataset.token);
  if (hasToken !== hadToken) {
    hadToken = hasToken;
    modes[hasToken ? 'photo' : 'generated'].checked = true;
    applyMode(); // otherwise the picked start stays, as after Settings and Cancel
  }
  if (map) map.resize();
  else map = createMap();
}

document.addEventListener('pitpat:app-shown', init);
if (!app.hidden) init();

// The start screen: an OpenStreetMap map with place search and Mapillary coverage lines; clicking a line picks the
// nearest image as the walk's start. Everything but the OSM raster tiles goes through the local server.
import * as maplibregl from './vendor/maplibre-gl/maplibre-gl.mjs';

const app = document.getElementById('app');
const notice = document.getElementById('notice');
const placesList = document.getElementById('places');
const choice = document.getElementById('start-choice');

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
          layout: { 'line-cap': 'round', 'line-join': 'round' },
          paint: { 'line-color': '#05cb63', 'line-width': ['interpolate', ['linear'], ['zoom'], 6, 1, 16, 4] },
        },
      ],
    },
  });
  // Not compact: the attributions stay visible instead of hiding behind an (i) button.
  m.addControl(new maplibregl.AttributionControl({ compact: false }));
  m.addControl(new maplibregl.NavigationControl({ showCompass: false }), 'top-right');
  m.on('click', onMapClick);
  m.on('mouseenter', 'coverage', () => { m.getCanvas().style.cursor = 'pointer'; });
  m.on('mouseleave', 'coverage', () => { m.getCanvas().style.cursor = ''; });
  return m;
}

// Meters per screen pixel at the click, for MapLibre's 512px tiles.
function metersPerPixel(lat, zoom) {
  return (78271.517 * Math.cos((lat * Math.PI) / 180)) / 2 ** zoom;
}

async function onMapClick(e) {
  const { x, y } = e.point;
  const lines = map.queryRenderedFeatures(
    [[x - CLICK_PX / 2, y - CLICK_PX / 2], [x + CLICK_PX / 2, y + CLICK_PX / 2]],
    { layers: ['coverage'] },
  );
  if (lines.length === 0) return;

  const token = ++pickToken;
  const radius = Math.round(Math.min(300, Math.max(25, CLICK_PX * metersPerPixel(e.lngLat.lat, map.getZoom()))));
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
  box.className = 'pick';
  const label = document.createElement('p');
  label.textContent = `Image ${image.id}`;
  const button = document.createElement('button');
  button.type = 'button';
  button.textContent = 'Start walk here';
  button.addEventListener('click', () => {
    document.getElementById('start-image').textContent = image.id;
    choice.dataset.imageId = image.id;
    choice.hidden = false;
    clearPick();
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
  if (map) map.resize();
  else map = createMap();
}

document.addEventListener('pitpat:app-shown', init);
if (!app.hidden) init();

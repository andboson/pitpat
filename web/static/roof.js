// How high a building's flat roof is: measured from the lowest ground under it, but where the ground is highest a
// storey still shows, or all of a building lower than that.
export function roofHeight(low, high, heightM, storeyM) {
  return Math.max(low + heightM, high + Math.min(heightM, storeyM));
}

// The columns and rows (west, east, south, north) of the height samples around an outline, kept to the grid of cols by
// rows loaded at 'loaded': beyond it the ground is as high as its edge, and an outline can be far larger than it.
export function sampleSpan(outline, stepLon, stepLat, loaded, cols, rows) {
  let [west, south, east, north] = [Infinity, Infinity, -Infinity, -Infinity];
  for (const p of outline) {
    west = Math.min(west, Math.floor(p.lon / stepLon));
    east = Math.max(east, Math.ceil(p.lon / stepLon));
    south = Math.min(south, Math.floor(p.lat / stepLat));
    north = Math.max(north, Math.ceil(p.lat / stepLat));
  }
  const keep = (v, first, count) => Math.min(Math.max(v, first), first + count - 1);
  return [keep(west, loaded[0], cols), keep(east, loaded[0], cols), keep(south, loaded[1], rows), keep(north, loaded[1], rows)];
}

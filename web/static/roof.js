// How high a building's flat roof is: measured from the lowest ground under it, but where the ground is highest a
// storey still shows, or all of a building lower than that.
export function roofHeight(low, high, heightM, storeyM) {
  return Math.max(low + heightM, high + Math.min(heightM, storeyM));
}

// How the 3D views keep up: with the belt, and with the graphics chip.

// keepUp moves the view at viewM towards the belt's count. The treadmill counts whole meters, a second or two apart, so
// its speed carries the view between counts, never more than a meter ahead of them; a stopped belt holds it still.
// boost is how many times faster than the belt the view goes.
export function keepUp(viewM, walked, speedKmh, boost, dt) {
  if (walked - viewM > 10 * boost) return walked; // the page was in the background: catch up at once
  if (speedKmh <= 0) return viewM;
  const speed = speedKmh / 3.6 + (walked + 0.5 * boost - viewM) / 4; // drift towards the count, too gently to be seen
  return Math.min(walked + boost, viewM + Math.max(0, speed) * dt);
}

const SLOW_MS = 55; // a frame, on average, that is too slow to walk with
const LOOK_MS = 3000; // how long the average is taken over
const WARM_MS = 4000; // the first frames are slow on any chip: pictures and shaders are on their way to it

// watch gives a function to call with the length of each frame in ms, which answers how many steps to lower the quality
// by, from 0 to most. It never goes back up, or the picture would keep changing.
export function watch(most) {
  let level = 0;
  let warm = WARM_MS;
  let sum = 0;
  let count = 0;
  return (ms) => {
    if (ms > 1000) return level; // the page was in the background
    if (warm > 0) {
      warm -= ms;
      return level;
    }
    sum += ms;
    count++;
    if (sum < LOOK_MS) return level;
    if (sum / count > SLOW_MS) level = Math.min(most, level + 1);
    sum = count = 0;
    return level;
  };
}

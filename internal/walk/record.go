package walk

import (
	"slices"
	"sync"
	"time"

	"github.com/andboson/pitpat/internal/gpx"
	"github.com/andboson/pitpat/internal/mapillary"
)

// sample is one second of walking: when, and the metres walked by then.
type sample struct {
	at time.Time
	m  float64
}

// tracker collects the walk's samples and moving time. It has its own lock because Tick runs on the events loop,
// which must not wait behind View's network calls.
type tracker struct {
	mu      sync.Mutex
	samples []sample
	moved   time.Duration
	dist    float64       // walked at the latest reading: frozen once readings stop, unlike the live counter
	last    time.Duration // the treadmill's elapsed time at the previous reading
	seen    bool
}

// Record is what a walk leaves behind.
type Record struct {
	Start     time.Time // of the first sample; zero when the belt never moved
	Points    []gpx.Point
	Moved     time.Duration // the treadmill's elapsed time, summed over its increases: what the overlay's Time shows
	DistanceM float64
}

// Tick feeds one treadmill reading taken at now: its speed and its elapsed-time counter. It adds the counter's
// increase to the moving time (a counter that went down restarted, so its whole value counts) and, while the belt
// moves, a position sample.
func (s *Session) Tick(now time.Time, kmh float64, elapsed time.Duration) {
	m := s.walked()

	s.track.mu.Lock()
	defer s.track.mu.Unlock()

	if s.track.seen {
		s.track.moved += elapsed
		if elapsed >= s.track.last {
			s.track.moved -= s.track.last
		}
	}

	s.track.seen, s.track.last, s.track.dist = true, elapsed, m

	if kmh > 0 {
		s.track.samples = append(s.track.samples, sample{at: now, m: m})
	}
}

// Record is the walk so far: each sample placed on the path by interpolating between the two images around it.
func (s *Session) Record() Record {
	s.track.mu.Lock()
	samples, moved, dist := slices.Clone(s.track.samples), s.track.moved, s.track.dist
	s.track.mu.Unlock()

	s.mu.Lock()
	defer s.mu.Unlock()

	r := Record{Moved: moved, DistanceM: dist}
	if len(samples) > 0 {
		r.Start = samples[0].at
	}

	for _, sm := range samples {
		lat, lon := positionAt(s.p.Images, sm.m)
		r.Points = append(r.Points, gpx.Point{Lat: lat, Lon: lon, Time: sm.at})
	}

	return r
}

// positionAt is the position m metres along images (sorted by CumM), clamped to the path's ends.
func positionAt(images []mapillary.PathImage, m float64) (lat, lon float64) {
	i, _ := slices.BinarySearchFunc(images, m, func(im mapillary.PathImage, t float64) int {
		switch {
		case im.CumM < t:
			return -1
		case im.CumM > t:
			return 1
		}

		return 0
	})

	if i == 0 {
		return images[0].Lat, images[0].Lon
	}

	if i == len(images) {
		return images[i-1].Lat, images[i-1].Lon
	}

	a, b := images[i-1], images[i]
	f := (m - a.CumM) / (b.CumM - a.CumM)

	return a.Lat + (b.Lat-a.Lat)*f, a.Lon + (b.Lon-a.Lon)*f
}

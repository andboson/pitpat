package walk

import (
	"sync"
	"time"
)

// StopTimeout is how long the belt may stay stopped before the walk ends.
const StopTimeout = 5 * time.Minute

// maxGap is the longest silence between readings (about 1 s apart) that still counts as stopped time; a longer one
// is a Bluetooth drop, and stopped time before and after it is not added up across it.
const maxGap = 10 * time.Second

// Phase is where a walk is in its life.
type Phase int

// The phases. A walk waits for the belt to move, then walks and pauses until it ends.
const (
	Waiting Phase = iota // started, belt not moved yet
	Walking
	Paused
	Ended
)

func (p Phase) String() string {
	return [...]string{"waiting", "walking", "paused", "ended"}[p]
}

// Lifecycle is the walk's state machine: it starts walking when the belt moves, pauses when it stops, and ends
// after StopTimeout stopped (a walk the belt never started included) or on End. A Bluetooth drop feeds it nothing, so it never ends a walk. Safe for
// concurrent use; time comes from the caller.
type Lifecycle struct {
	mu      sync.Mutex
	phase   Phase
	stopped time.Time // when the belt stopped (or the walk began unmoved), moved on by every Bluetooth gap since
	last    time.Time // of the latest reading
}

// Phase is the current phase.
func (l *Lifecycle) Phase() Phase {
	l.mu.Lock()
	defer l.mu.Unlock()

	return l.phase
}

// Speed feeds one treadmill reading taken at now and returns the phase after it.
func (l *Lifecycle) Speed(kmh float64, now time.Time) Phase {
	l.mu.Lock()
	defer l.mu.Unlock()

	if gap := now.Sub(l.last); !l.last.IsZero() && !l.stopped.IsZero() && gap > maxGap {
		l.stopped = l.stopped.Add(gap)
	}

	l.last = now

	switch {
	case l.phase == Ended:
	case kmh > 0:
		l.phase = Walking
	case l.phase == Walking:
		l.phase, l.stopped = Paused, now
	case l.stopped.IsZero(): // waiting, first reading: the timeout runs from here
		l.stopped = now
	case now.Sub(l.stopped) >= StopTimeout: // waiting or paused
		l.phase = Ended
	}

	return l.phase
}

// End ends the walk now and reports whether it was still live.
func (l *Lifecycle) End() bool {
	l.mu.Lock()
	defer l.mu.Unlock()

	live := l.phase != Ended
	l.phase = Ended

	return live
}

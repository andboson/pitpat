package walk

import (
	"sync"
	"time"
)

// StopTimeout is how long the belt may stay stopped before the walk ends.
const StopTimeout = 5 * time.Minute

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
// after StopTimeout stopped or on End. A Bluetooth drop feeds it nothing, so it never ends a walk. Safe for
// concurrent use; time comes from the caller.
type Lifecycle struct {
	mu      sync.Mutex
	phase   Phase
	stopped time.Time // when the belt stopped, while Paused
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

	switch {
	case l.phase == Ended:
	case kmh > 0:
		l.phase = Walking
	case l.phase == Walking:
		l.phase, l.stopped = Paused, now
	case l.phase == Paused && now.Sub(l.stopped) >= StopTimeout:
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

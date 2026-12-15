package walk_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/andboson/pitpat/internal/walk"
)

var t0 = time.Unix(1000, 0)

// feed gives l one reading a second at kmh from t0+from up to and including t0+to, and returns the last phase.
func feed(l *walk.Lifecycle, kmh float64, from, to time.Duration) walk.Phase {
	p := l.Phase()
	for d := from; d <= to; d += time.Second {
		p = l.Speed(kmh, t0.Add(d))
	}

	return p
}

func TestLifecycle(t *testing.T) {
	t.Run("waits until the belt moves", func(t *testing.T) {
		var l walk.Lifecycle
		assert.Equal(t, walk.Waiting, feed(&l, 0, 0, time.Minute))
		assert.Equal(t, walk.Walking, feed(&l, 1.5, time.Minute+time.Second, time.Minute+time.Second))
	})

	t.Run("a walk the belt never started ends after the timeout", func(t *testing.T) {
		var l walk.Lifecycle
		assert.Equal(t, walk.Waiting, feed(&l, 0, 0, walk.StopTimeout-time.Second))
		assert.Equal(t, walk.Ended, feed(&l, 0, walk.StopTimeout, walk.StopTimeout))
	})

	t.Run("pauses and resumes", func(t *testing.T) {
		var l walk.Lifecycle
		feed(&l, 1.5, 0, 0)
		assert.Equal(t, walk.Paused, feed(&l, 0, time.Second, time.Minute))
		assert.Equal(t, walk.Walking, feed(&l, 1.5, time.Minute+time.Second, time.Minute+time.Second))
	})

	t.Run("ends after the timeout stopped, counted from the first stopped reading", func(t *testing.T) {
		var l walk.Lifecycle
		feed(&l, 1.5, 0, 0)
		assert.Equal(t, walk.Paused, feed(&l, 0, time.Second, walk.StopTimeout))
		assert.Equal(t, walk.Ended, feed(&l, 0, walk.StopTimeout+time.Second, walk.StopTimeout+time.Second))
	})

	t.Run("a resume restarts the timeout", func(t *testing.T) {
		var l walk.Lifecycle
		feed(&l, 1.5, 0, 0)
		feed(&l, 0, time.Second, 4*time.Minute)
		feed(&l, 1.5, 4*time.Minute+time.Second, 4*time.Minute+time.Second)
		assert.Equal(t, walk.Paused, feed(&l, 0, 4*time.Minute+2*time.Second, 9*time.Minute))
	})

	t.Run("manual end is final", func(t *testing.T) {
		var l walk.Lifecycle
		feed(&l, 1.5, 0, 0)
		assert.True(t, l.End())
		assert.False(t, l.End())
		assert.Equal(t, walk.Ended, feed(&l, 1.5, time.Second, time.Second), "a moving belt does not revive it")
	})

	t.Run("a Bluetooth drop does not end the walk or count as stopped time", func(t *testing.T) {
		var l walk.Lifecycle
		feed(&l, 1.5, 0, 0)
		feed(&l, 0, time.Second, 2*time.Second)

		back := time.Hour
		assert.Equal(t, walk.Paused, feed(&l, 0, back, back), "reconnects long after the timeout")
		assert.Equal(t, walk.Paused, feed(&l, 0, back+time.Second, back+walk.StopTimeout-4*time.Second))
		assert.Equal(t, walk.Ended, feed(&l, 0, back+walk.StopTimeout-3*time.Second, back+walk.StopTimeout))
	})
}

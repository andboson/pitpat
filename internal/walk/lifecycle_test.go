package walk_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/andboson/pitpat/internal/walk"
)

func TestLifecycle(t *testing.T) {
	t0 := time.Unix(1000, 0)

	t.Run("waits until the belt moves", func(t *testing.T) {
		var l walk.Lifecycle
		assert.Equal(t, walk.Waiting, l.Speed(0, t0))
		assert.Equal(t, walk.Waiting, l.Speed(0, t0.Add(walk.StopTimeout*2)), "never ends before it started")
		assert.Equal(t, walk.Walking, l.Speed(1.5, t0))
	})

	t.Run("pauses and resumes", func(t *testing.T) {
		var l walk.Lifecycle
		l.Speed(1.5, t0)
		assert.Equal(t, walk.Paused, l.Speed(0, t0.Add(time.Second)))
		assert.Equal(t, walk.Walking, l.Speed(1.5, t0.Add(time.Minute)))
	})

	t.Run("ends after the timeout stopped, counted from the first stopped reading", func(t *testing.T) {
		var l walk.Lifecycle
		l.Speed(1.5, t0)
		l.Speed(0, t0)
		assert.Equal(t, walk.Paused, l.Speed(0, t0.Add(walk.StopTimeout-time.Second)))
		assert.Equal(t, walk.Ended, l.Speed(0, t0.Add(walk.StopTimeout)))
	})

	t.Run("a resume restarts the timeout", func(t *testing.T) {
		var l walk.Lifecycle
		l.Speed(1.5, t0)
		l.Speed(0, t0)
		l.Speed(1.5, t0.Add(4*time.Minute))
		l.Speed(0, t0.Add(5*time.Minute))
		assert.Equal(t, walk.Paused, l.Speed(0, t0.Add(9*time.Minute)))
	})

	t.Run("manual end is final", func(t *testing.T) {
		var l walk.Lifecycle
		l.Speed(1.5, t0)
		assert.True(t, l.End())
		assert.False(t, l.End())
		assert.Equal(t, walk.Ended, l.Speed(1.5, t0), "a moving belt does not revive it")
	})

	t.Run("no readings while disconnected leave the phase alone", func(t *testing.T) {
		var l walk.Lifecycle
		l.Speed(1.5, t0)
		assert.Equal(t, walk.Walking, l.Phase())
		l.Speed(0, t0)
		assert.Equal(t, walk.Paused, l.Phase())
	})
}

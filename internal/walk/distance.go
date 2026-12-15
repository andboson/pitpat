// Package walk turns treadmill readings into walk progress.
package walk

// Distance sums changes in the treadmill's distance counter. The counter restarts from zero when the
// treadmill does, so its absolute value says nothing about this walk. The zero value is ready to use.
type Distance struct {
	total uint32
	last  uint32
	seen  bool
}

// Add records a counter reading and returns the metres walked since the first reading.
// A reading below the previous one is a counter reset: it adds nothing and becomes the new baseline.
func (d *Distance) Add(counter uint32) uint32 {
	if d.seen && counter > d.last {
		d.total += counter - d.last
	}

	d.last, d.seen = counter, true

	return d.total
}

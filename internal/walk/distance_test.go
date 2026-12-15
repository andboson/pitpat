package walk

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func Test_Distance_Add(t *testing.T) {
	tests := []struct {
		name     string
		counters []uint32
		want     []uint32 // total after each counter
	}{
		{"first reading is the baseline", []uint32{500}, []uint32{0}},
		{"increase adds the difference", []uint32{100, 130, 190}, []uint32{0, 30, 90}},
		{"repeat adds nothing", []uint32{100, 100}, []uint32{0, 0}},
		{
			"reset adds 0 and rebaselines",
			[]uint32{100, 150, 20, 25, 40},
			[]uint32{0, 50, 50, 55, 70},
		},
		{"reset to zero", []uint32{100, 150, 0, 10}, []uint32{0, 50, 50, 60}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var d Distance

			got := make([]uint32, 0, len(tt.counters))
			for _, c := range tt.counters {
				got = append(got, d.Add(c))
			}

			require.Equal(t, tt.want, got)
		})
	}
}

func Test_Distance_Add_neverDecreases(t *testing.T) {
	var d Distance

	var prev uint32

	for _, c := range []uint32{10, 400, 3, 0, 900, 5, 6} {
		total := d.Add(c)
		require.GreaterOrEqual(t, total, prev)

		prev = total
	}
}

// The counter is kept across a reconnect: Distance never sees the connection state, so distance
// walked while the link was down is credited when the next frame arrives.
func Test_Distance_Add_carriesAcrossReconnect(t *testing.T) {
	var d Distance

	d.Add(1000)
	d.Add(1040) // last frame before the link drops

	require.Equal(t, uint32(100), d.Add(1100)) // 40 before the drop, 60 after
}

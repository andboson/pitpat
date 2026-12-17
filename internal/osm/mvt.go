package osm

import (
	"encoding/binary"
	"fmt"
	"math"
	"strconv"
)

// This file reads the one layer of a Mapbox Vector Tile the walks need. The format is protocol buffers:
// https://github.com/mapbox/vector-tile-spec/tree/master/2.1

const (
	wireVarint = 0
	wire64     = 1
	wireBytes  = 2
	wire32     = 5

	geomLine = 2 // feature types from here on have lines or rings

	// tileUnits is the side of a tile in its own coordinates.
	tileUnits = 4096
)

// grid is a position in a tile's units, or on the world's grid of them.
type grid struct{ x, y int }

type feature struct {
	tags  map[string]string // numbers and booleans as text
	parts [][]grid          // lines, or rings with their first point repeated
}

// field calls do for every field of a protobuf message: num for varints and fixed numbers, data for the rest.
func field(b []byte, do func(id int, num uint64, data []byte) error) error {
	for len(b) > 0 {
		key, n := binary.Uvarint(b)
		if n <= 0 {
			return fmt.Errorf("%w: bad tile", ErrServer)
		}

		b = b[n:]

		num, data, rest, ok := value(int(key&7), b)
		if !ok {
			return fmt.Errorf("%w: bad tile", ErrServer)
		}

		b = rest

		if err := do(int(key>>3), num, data); err != nil {
			return err
		}
	}

	return nil
}

// value takes one field's value of a wire type off b.
func value(wire int, b []byte) (uint64, []byte, []byte, bool) {
	switch wire {
	case wireBytes:
		l, n := binary.Uvarint(b)
		if n <= 0 || l > uint64(max(0, len(b)-n)) {
			return 0, nil, nil, false
		}

		end := n + int(l) //nolint:gosec // G115: l is at most len(b).

		return 0, b[n:end], b[end:], true
	case wire32, wire64:
		return fixed(wire, b)
	}

	v, n := binary.Uvarint(b)
	if wire != wireVarint || n <= 0 {
		return 0, nil, nil, false
	}

	return v, nil, b[n:], true
}

// fixed takes a number of 4 or 8 bytes off b.
func fixed(wire int, b []byte) (uint64, []byte, []byte, bool) {
	switch {
	case wire == wire32 && len(b) >= 4:
		return uint64(binary.LittleEndian.Uint32(b)), nil, b[4:], true
	case wire == wire64 && len(b) >= 8:
		return binary.LittleEndian.Uint64(b), nil, b[8:], true
	}

	return 0, nil, nil, false
}

// layerFeatures returns the features with lines or rings of the tile's layer of that name, none when it has none.
func layerFeatures(tile []byte, name string) ([]feature, error) {
	var out []feature

	err := field(tile, func(id int, _ uint64, data []byte) error {
		if id != 3 { // Tile.layers
			return nil
		}

		found, err := readLayer(data, name)
		out = append(out, found...)

		return err
	})

	return out, err
}

func readLayer(b []byte, name string) ([]feature, error) {
	var (
		got          string
		keys, values []string
		raw          [][]byte
		extent       uint64 = tileUnits
	)

	err := field(b, func(id int, num uint64, data []byte) error {
		switch id {
		case 1:
			got = string(data)
		case 2:
			raw = append(raw, data)
		case 3:
			keys = append(keys, string(data))
		case 4:
			v, err := readValue(data)
			values = append(values, v)

			return err
		case 5:
			extent = num
		}

		return nil
	})
	if err != nil || got != name {
		return nil, err
	}

	if extent != tileUnits {
		return nil, fmt.Errorf("%w: tile extent %d", ErrServer, extent)
	}

	return readFeatures(raw, keys, values)
}

func readFeatures(raw [][]byte, keys, values []string) ([]feature, error) {
	var out []feature

	for _, b := range raw {
		f, ok, err := readFeature(b, keys, values)
		if err != nil {
			return nil, err
		}

		if ok {
			out = append(out, f)
		}
	}

	return out, nil
}

// readValue reads a tag's value as text.
func readValue(b []byte) (string, error) {
	var out string

	err := field(b, func(id int, num uint64, data []byte) error {
		switch id {
		case 1:
			out = string(data)
		case 2:
			out = fmt.Sprint(math.Float32frombits(uint32(num))) //nolint:gosec // G115: a 32-bit field.
		case 3:
			out = fmt.Sprint(math.Float64frombits(num))
		case 4, 5:
			out = strconv.FormatInt(int64(num), 10) //nolint:gosec // G115: protobuf's int64 and uint64 tags.
		case 6:
			out = strconv.FormatInt(zigzag(num), 10)
		case 7:
			out = strconv.FormatBool(num != 0)
		}

		return nil
	})

	return out, err
}

func zigzag(v uint64) int64 {
	return int64(v>>1) ^ -int64(v&1) //nolint:gosec // G115: zigzag decoding.
}

func readFeature(b []byte, keys, values []string) (feature, bool, error) {
	var (
		tags, geometry []byte
		kind           uint64
	)

	err := field(b, func(id int, num uint64, data []byte) error {
		switch id {
		case 2:
			tags = data
		case 3:
			kind = num
		case 4:
			geometry = data
		}

		return nil
	})
	if err != nil || kind < geomLine {
		return feature{}, false, err
	}

	f := feature{tags: map[string]string{}}
	pairs := packed(tags)

	for i := 1; i < len(pairs); i += 2 {
		if k, v := pairs[i-1], pairs[i]; k < uint64(len(keys)) && v < uint64(len(values)) {
			f.tags[keys[k]] = values[v]
		}
	}

	f.parts = lines(packed(geometry))

	return f, true, nil
}

func packed(b []byte) []uint64 {
	var out []uint64

	for len(b) > 0 {
		v, n := binary.Uvarint(b)
		if n <= 0 {
			break
		}

		out, b = append(out, v), b[n:]
	}

	return out
}

// lines follows a geometry's commands: move (1), line (2) and close ring (7).
func lines(commands []uint64) [][]grid {
	var (
		out [][]grid
		at  grid
	)

	for i := 0; i < len(commands); {
		command, count := commands[i]&7, commands[i]>>3
		i++

		if command == 7 {
			if n := len(out) - 1; n >= 0 {
				out[n] = append(out[n], out[n][0])
			}

			continue
		}

		for ; count > 0 && i+1 < len(commands); count, i = count-1, i+2 {
			at.x += int(zigzag(commands[i]))
			at.y += int(zigzag(commands[i+1]))

			if command == 1 || len(out) == 0 {
				out = append(out, nil)
			}

			out[len(out)-1] = append(out[len(out)-1], at)
		}
	}

	return out
}

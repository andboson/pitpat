// Package treadmill finds a PitPat treadmill over Bluetooth LE and decodes its frames.
package treadmill

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"time"
)

// ErrBadFrame means a notification isn't a frame: wrong header or too short.
var ErrBadFrame = errors.New("bad treadmill frame")

const minFrameLen = 24 // through the elapsed-time field

// Frame is one decoded treadmill notification.
type Frame struct {
	SpeedKmh  float64
	TargetKmh float64
	DistanceM uint32
	Elapsed   time.Duration
	Byte19    byte // meaning unknown; see PLAN.md
	Raw       []byte
}

// Decode parses a notification. Field layout is in PLAN.md's treadmill protocol table.
func Decode(raw []byte) (Frame, error) {
	if len(raw) < minFrameLen {
		return Frame{}, fmt.Errorf("%w: %d bytes, want at least %d", ErrBadFrame, len(raw), minFrameLen)
	}

	if raw[0] != 0x66 || raw[1] != 0x35 {
		return Frame{}, fmt.Errorf("%w: header %#02x %#02x", ErrBadFrame, raw[0], raw[1])
	}

	return Frame{
		SpeedKmh:  float64(binary.BigEndian.Uint16(raw[3:5])) / 1000,
		TargetKmh: float64(binary.BigEndian.Uint16(raw[5:7])) / 1000,
		DistanceM: binary.BigEndian.Uint32(raw[7:11]),
		Elapsed:   time.Duration(binary.BigEndian.Uint32(raw[20:24])) * time.Millisecond,
		Byte19:    raw[19],
		Raw:       bytes.Clone(raw),
	}, nil
}

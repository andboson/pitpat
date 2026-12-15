package treadmill

import (
	"encoding/binary"
	"encoding/csv"
	"encoding/hex"
	"os"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func Test_Decode_fixtureRows(t *testing.T) {
	f, err := os.Open("../../testdata/frames.csv")
	require.NoError(t, err)

	t.Cleanup(func() { _ = f.Close() })

	rows, err := csv.NewReader(f).ReadAll()
	require.NoError(t, err)
	require.Greater(t, len(rows), 1)

	cols := map[string]int{}
	for i, name := range rows[0] {
		cols[name] = i
	}

	for _, row := range rows[1:] {
		raw, err := hex.DecodeString(row[cols["raw"]])
		require.NoError(t, err)

		got, err := Decode(raw)
		require.NoError(t, err, row[cols["raw"]])

		speed, err := strconv.ParseFloat(row[cols["speed_kmh"]], 64)
		require.NoError(t, err)

		target, err := strconv.ParseFloat(row[cols["target_kmh"]], 64)
		require.NoError(t, err)

		dist, err := strconv.ParseUint(row[cols["distance_m"]], 10, 32)
		require.NoError(t, err)

		elapsed, err := strconv.ParseFloat(row[cols["elapsed_s"]], 64)
		require.NoError(t, err)

		unk, err := strconv.ParseUint(row[cols["unk19"]], 10, 8)
		require.NoError(t, err)

		require.InDelta(t, speed, got.SpeedKmh, 1e-9)
		require.InDelta(t, target, got.TargetKmh, 1e-9)
		require.Equal(t, uint32(dist), got.DistanceM)
		require.InDelta(t, elapsed, got.Elapsed.Seconds(), 1e-9)
		require.Equal(t, byte(unk), got.Byte19)
		require.Equal(t, raw, got.Raw)
	}
}

func Test_Decode_rejectsBadFrames(t *testing.T) {
	good := make([]byte, 53)
	good[0], good[1] = 0x66, 0x35

	wrongHeader := append([]byte(nil), good...)
	wrongHeader[0] = 0x00

	wrongSecond := append([]byte(nil), good...)
	wrongSecond[1] = 0x00

	tests := map[string][]byte{
		"wrong header": wrongHeader,
		"wrong second": wrongSecond,
		"too short":    good[:10],
		"one short":    good[:minFrameLen-1],
		"empty":        nil,
	}

	for name, raw := range tests {
		t.Run(name, func(t *testing.T) {
			_, err := Decode(raw)
			require.ErrorIs(t, err, ErrBadFrame)
		})
	}
}

func Test_Decode_copiesRaw(t *testing.T) {
	raw := make([]byte, 53)
	raw[0], raw[1] = 0x66, 0x35

	got, err := Decode(raw)
	require.NoError(t, err)

	raw[3] = 0xff // the Bluetooth stack reuses its buffer

	require.Zero(t, got.Raw[3])
}

func Test_Decode_fieldsAtMinLength(t *testing.T) {
	raw := make([]byte, minFrameLen)
	raw[0], raw[1] = 0x66, 0x35
	binary.BigEndian.PutUint16(raw[3:5], 1500) // speed differs from target
	binary.BigEndian.PutUint16(raw[5:7], 2500)
	binary.BigEndian.PutUint32(raw[7:11], 123456)
	raw[19] = 7
	binary.BigEndian.PutUint32(raw[20:24], 90_000)

	got, err := Decode(raw)
	require.NoError(t, err)
	require.InDelta(t, 1.5, got.SpeedKmh, 1e-9)
	require.InDelta(t, 2.5, got.TargetKmh, 1e-9)
	require.Equal(t, uint32(123456), got.DistanceM)
	require.Equal(t, byte(7), got.Byte19)
	require.Equal(t, 90*time.Second, got.Elapsed)
}

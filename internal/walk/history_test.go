package walk

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/andboson/pitpat/internal/gpx"
	"github.com/andboson/pitpat/internal/mapillary"
)

func summary(start time.Time) Summary {
	return Summary{ID: start.Format(idLayout), Start: start, Place: "Park", DistanceM: 100}
}

func Test_History(t *testing.T) {
	t0 := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	pts := []gpx.Point{{Lat: 51.5, Lon: 0, Time: t0}}

	t.Run("a missing index is empty", func(t *testing.T) {
		all, err := NewHistory(filepath.Join(t.TempDir(), "walks")).List()
		require.NoError(t, err)
		require.Empty(t, all)
	})

	t.Run("walks of one day get their own files and list newest first", func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "walks")
		h := NewHistory(dir)
		first, second := summary(t0), summary(t0.Add(3*time.Hour))

		require.NoError(t, h.Add(first, pts))
		require.NoError(t, h.Add(second, pts))

		all, err := h.List()
		require.NoError(t, err)
		require.Equal(t, []string{second.ID, first.ID}, []string{all[0].ID, all[1].ID})
		require.FileExists(t, filepath.Join(dir, first.ID+".gpx"))
		require.FileExists(t, filepath.Join(dir, second.ID+".gpx"))
		require.NoFileExists(t, filepath.Join(dir, "index.json.tmp"))

		data, err := h.GPX(first.ID)
		require.NoError(t, err)
		require.Contains(t, string(data), "<trkpt")
	})

	t.Run("walks starting in the same second get distinct ids", func(t *testing.T) {
		h := NewHistory(t.TempDir())
		require.NoError(t, h.Add(summary(t0), pts))
		require.NoError(t, h.Add(summary(t0), pts))

		all, err := h.List()
		require.NoError(t, err)
		require.Equal(t, []string{summary(t0).ID + "-2", summary(t0).ID}, []string{all[0].ID, all[1].ID})
		require.FileExists(t, filepath.Join(h.dir, all[0].ID+".gpx"))
	})

	t.Run("an id that is not a saved walk is refused", func(t *testing.T) {
		dir := t.TempDir()
		h := NewHistory(dir)
		require.NoError(t, h.Add(summary(t0), pts))
		require.NoError(t, os.WriteFile(filepath.Join(dir, "secret.gpx"), []byte("x"), 0o600))

		for _, id := range []string{"secret", "../secret", "", "../index"} {
			_, err := h.GPX(id)
			require.ErrorIs(t, err, ErrNoWalk, id)
		}
	})

	t.Run("a broken index is kept, not replaced", func(t *testing.T) {
		dir := t.TempDir()
		require.NoError(t, os.WriteFile(filepath.Join(dir, "index.json"), []byte("{"), 0o600))

		require.Error(t, NewHistory(dir).Add(summary(t0), pts))

		data, err := os.ReadFile(filepath.Join(dir, "index.json"))
		require.NoError(t, err)
		require.Equal(t, "{", string(data))
	})
}

func Test_NewSummary_noMovingTime(t *testing.T) {
	t0 := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	s := NewSummary(Record{Start: t0, DistanceM: 50, Points: []gpx.Point{{Lat: 1, Lon: 2, Time: t0}}}, "")

	require.InDelta(t, 0, s.AvgKmh, 0)
	_, err := json.MarshalIndent(s, "", "  ")
	require.NoError(t, err)
}

func Test_History_write_failedRenameLeavesNoTempFile(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.Mkdir(filepath.Join(dir, "index.json"), 0o700))

	err := NewHistory(dir).write("index.json", []byte("x"))
	require.Error(t, err)

	_, statErr := os.Stat(filepath.Join(dir, "index.json.tmp"))
	require.ErrorIs(t, statErr, os.ErrNotExist)
}

func Test_History_End_savedWalk(t *testing.T) {
	at := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	pt := func(lat, lon float64) gpx.Point { return gpx.Point{Lat: lat, Lon: lon, Time: at} }

	for name, tc := range map[string]struct {
		kind    Kind
		points  []gpx.Point
		want    Kind
		heading *float64
	}{
		"a stray last metre doesn't turn the walk around": {
			Photo, []gpx.Point{pt(50.999, 0.001), pt(51.00001, 0.001), pt(51, 0.001)}, Photo, new(0.0),
		},
		"a track shorter than 10 m is measured from its farthest point": {
			Photo, []gpx.Point{pt(50.99995, 0.001), pt(51.00001, 0.001), pt(51, 0.001)}, Photo, new(0.0),
		},
		"the latest point 10 m back gives the direction": {
			Generated, []gpx.Point{pt(50, 0), pt(51, 0), pt(51, 0.001), pt(51, 0.001)}, Generated, new(90.0),
		},
		"an entry with no kind is a Photo walk": {"", []gpx.Point{pt(51, 0.001)}, Photo, nil},
		"one spot has no direction":             {Photo, []gpx.Point{pt(51, 0.001), pt(51, 0.001)}, Photo, nil},
	} {
		t.Run(name, func(t *testing.T) {
			h := NewHistory(t.TempDir())
			require.NoError(t, h.Add(Summary{ID: "w", Kind: tc.kind, Start: at}, tc.points))
			// Another walk's kind must not leak into this one.
			require.NoError(t, h.Add(Summary{ID: "other", Kind: Generated, Start: at}, tc.points))

			end, err := h.End("w")
			require.NoError(t, err)
			require.Equal(t, tc.want, end.Kind)
			require.Equal(t, mapillary.Point{Lat: 51, Lon: 0.001}, end.At)

			if tc.heading == nil {
				require.Nil(t, end.Heading)

				return
			}

			require.NotNil(t, end.Heading)
			require.InDelta(t, *tc.heading, *end.Heading, 0.01)
		})
	}

	t.Run("an unknown walk, or one with no track", func(t *testing.T) {
		h := NewHistory(t.TempDir())
		_, err := h.End("nope")
		require.ErrorIs(t, err, ErrNoWalk)

		require.NoError(t, h.Add(Summary{ID: "w", Start: at}, nil))
		_, err = h.End("w")
		require.ErrorIs(t, err, errEmptyTrack)
	})
}

package walk

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/andboson/pitpat/internal/gpx"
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

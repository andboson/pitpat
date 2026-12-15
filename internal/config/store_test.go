package config

import (
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
)

func Test_Store_SetToken(t *testing.T) {
	t.Run("saves to disk and updates memory", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "config.json")
		s := NewStore(path, Default())

		require.NoError(t, s.SetToken("tok"))

		require.Equal(t, "tok", s.Get().MapillaryToken)

		onDisk, err := Load(path)
		require.NoError(t, err)
		require.Equal(t, "tok", onDisk.MapillaryToken)
	})

	t.Run("keeps the old token when the save fails", func(t *testing.T) {
		dir := t.TempDir()
		path := filepath.Join(dir, "config.json")
		s := NewStore(path, Config{MapillaryToken: "old"})
		// A directory in place of the temp file makes the write fail.
		require.NoError(t, os.Mkdir(path+".tmp", 0o700))

		require.Error(t, s.SetToken("new"))
		require.Equal(t, "old", s.Get().MapillaryToken)
	})

	t.Run("is safe against concurrent readers", func(t *testing.T) {
		s := NewStore(filepath.Join(t.TempDir(), "config.json"), Default())

		var wg sync.WaitGroup

		wg.Go(func() { _ = s.SetToken("a") })
		wg.Go(func() { _ = s.Get() })
		wg.Wait()
	})
}

func Test_Store_SetUnits(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	s := NewStore(path, Config{MapillaryToken: "tok", Units: UnitsMetric})

	require.NoError(t, s.SetUnits(UnitsImperial))
	require.Equal(t, UnitsImperial, s.Get().Units)

	onDisk, err := Load(path)
	require.NoError(t, err)
	require.Equal(t, Config{MapillaryToken: "tok", Units: UnitsImperial}, onDisk)

	require.ErrorIs(t, s.SetUnits("furlongs"), ErrUnknownUnits)
	require.Equal(t, UnitsImperial, s.Get().Units)
}

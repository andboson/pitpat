package main

import (
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/stretchr/testify/require"
)

func Test_loadConfig_createsDefaultsWhenMissing(t *testing.T) {
	path := filepath.Join(t.TempDir(), "pitpat", "config.json")

	cfg, err := loadConfig(path)
	require.NoError(t, err)
	require.Equal(t, defaultConfig(), cfg)

	if runtime.GOOS == "windows" {
		return // no Unix permission bits
	}

	info, err := os.Stat(path)
	require.NoError(t, err)
	require.Equal(t, fs.FileMode(0o600), info.Mode().Perm(), "config holds the token")

	dirInfo, err := os.Stat(filepath.Dir(path))
	require.NoError(t, err)
	require.Equal(t, fs.FileMode(0o700), dirInfo.Mode().Perm())
}

func Test_loadConfig_rereadsSavedFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	want := config{MapillaryToken: "tok", Units: unitsImperial, CacheMaxMB: 500}
	require.NoError(t, want.save(path))

	got, err := loadConfig(path)
	require.NoError(t, err)
	require.Equal(t, want, got)
}

func Test_loadConfig_fillsMissingFieldsWithDefaults(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	require.NoError(t, os.WriteFile(path, []byte(`{"mapillary_token":"tok"}`), 0o600))

	got, err := loadConfig(path)
	require.NoError(t, err)
	require.Equal(t, "tok", got.MapillaryToken)
	require.Equal(t, defaultConfig().Units, got.Units)
	require.Equal(t, defaultConfig().CacheMaxMB, got.CacheMaxMB)
}

func Test_loadConfig_rejectsBrokenJSON(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	require.NoError(t, os.WriteFile(path, []byte(`{`), 0o600))

	_, err := loadConfig(path)
	require.Error(t, err)
}

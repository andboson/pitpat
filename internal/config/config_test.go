package config

import (
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/stretchr/testify/require"
)

func Test_Load_createsDefaultsWhenMissing(t *testing.T) {
	path := filepath.Join(t.TempDir(), "pitpat", "config.json")

	cfg, err := Load(path)
	require.NoError(t, err)
	require.Equal(t, Default(), cfg)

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

func Test_Load_rereadsSavedFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	want := Config{MapillaryToken: "tok", Units: UnitsImperial, CacheMaxMB: 500}
	require.NoError(t, want.Save(path))

	got, err := Load(path)
	require.NoError(t, err)
	require.Equal(t, want, got)
}

func Test_Load_fillsMissingFieldsWithDefaults(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	require.NoError(t, os.WriteFile(path, []byte(`{"mapillary_token":"tok"}`), 0o600))

	got, err := Load(path)
	require.NoError(t, err)
	require.Equal(t, "tok", got.MapillaryToken)
	require.Equal(t, Default().Units, got.Units)
	require.Equal(t, Default().CacheMaxMB, got.CacheMaxMB)
}

func Test_Load_unknownUnitsFallBackToDefault(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	require.NoError(t, os.WriteFile(path, []byte(`{"units":"furlongs"}`), 0o600))

	got, err := Load(path)
	require.NoError(t, err)
	require.Equal(t, Default().Units, got.Units)
}

func Test_Load_rejectsBrokenJSON(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	require.NoError(t, os.WriteFile(path, []byte(`{`), 0o600))

	_, err := Load(path)
	require.Error(t, err)
}

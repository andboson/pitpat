// Package config loads and saves the app's settings file.
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// Units values for Config.Units.
const (
	UnitsMetric   = "metric"
	UnitsImperial = "imperial"
)

// Config is the content of config.json.
type Config struct {
	MapillaryToken string `json:"mapillary_token"`
	Units          string `json:"units"`
	CacheMaxMB     int    `json:"cache_max_mb"`
}

// Default is the config written on first run.
func Default() Config {
	return Config{Units: UnitsMetric, CacheMaxMB: 2048}
}

// Path is config.json in the OS user config dir.
func Path() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("find user config dir: %w", err)
	}

	return filepath.Join(dir, "pitpat", "config.json"), nil
}

// Load reads path, writing defaults there first if it doesn't exist.
func Load(path string) (Config, error) {
	data, err := os.ReadFile(path) //nolint:gosec // G304: path is the app's own config file.
	if errors.Is(err, fs.ErrNotExist) {
		cfg := Default()
		if err := cfg.Save(path); err != nil {
			return Config{}, err
		}

		return cfg, nil
	}

	if err != nil {
		return Config{}, fmt.Errorf("read config: %w", err)
	}

	cfg := Default()
	if err := json.Unmarshal(data, &cfg); err != nil {
		return Config{}, fmt.Errorf("parse config %s: %w", path, err)
	}

	if cfg.Units != UnitsMetric && cfg.Units != UnitsImperial {
		cfg.Units = Default().Units
	}

	return cfg, nil
}

// Save writes c to path, creating its directory.
func (c Config) Save(path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("create config dir: %w", err)
	}

	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return fmt.Errorf("encode config: %w", err)
	}
	// 0600: the file holds the Mapillary token. Temp file + rename so a crash never leaves it half-written.
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return fmt.Errorf("write config: %w", err)
	}

	if err := os.Rename(tmp, path); err != nil {
		return fmt.Errorf("replace config: %w", err)
	}

	return nil
}

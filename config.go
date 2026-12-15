package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

const (
	unitsMetric   = "metric"
	unitsImperial = "imperial"
)

type config struct {
	MapillaryToken string `json:"mapillary_token"`
	Units          string `json:"units"`
	CacheMaxMB     int    `json:"cache_max_mb"`
}

func defaultConfig() config {
	return config{Units: unitsMetric, CacheMaxMB: 2048}
}

func configPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("find user config dir: %w", err)
	}

	return filepath.Join(dir, "pitpat", "config.json"), nil
}

// loadConfig reads path, writing defaults there first if it doesn't exist.
func loadConfig(path string) (config, error) {
	data, err := os.ReadFile(path) //nolint:gosec // G304: path is the app's own config file.
	if errors.Is(err, fs.ErrNotExist) {
		cfg := defaultConfig()
		if err := cfg.save(path); err != nil {
			return config{}, err
		}

		return cfg, nil
	}

	if err != nil {
		return config{}, fmt.Errorf("read config: %w", err)
	}

	cfg := defaultConfig()
	if err := json.Unmarshal(data, &cfg); err != nil {
		return config{}, fmt.Errorf("parse config %s: %w", path, err)
	}

	return cfg, nil
}

func (c config) save(path string) error {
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

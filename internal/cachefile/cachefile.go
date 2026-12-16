// Package cachefile writes files of the on-disk caches.
package cachefile

import (
	"fmt"
	"os"
	"path/filepath"
)

// Write puts data at path through a temp file, so a reader never sees half of it; the dir is created if missing.
// Writers of one path must take turns.
func Write(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("create cache dir: %w", err)
	}

	if err := os.WriteFile(path+".tmp", data, 0o600); err != nil {
		return fmt.Errorf("write cache file: %w", err)
	}

	if err := os.Rename(path+".tmp", path); err != nil {
		return fmt.Errorf("save cache file: %w", err)
	}

	return nil
}

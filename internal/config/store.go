package config

import (
	"errors"
	"fmt"
	"sync"
)

// Store is the running app's config: safe to read while a request replaces the token.
type Store struct {
	mu   sync.RWMutex
	path string
	cfg  Config
}

// NewStore wraps cfg, which was loaded from path.
func NewStore(path string, cfg Config) *Store {
	return &Store{path: path, cfg: cfg}
}

// Get returns a copy of the current config.
func (s *Store) Get() Config {
	s.mu.RLock()
	defer s.mu.RUnlock()

	return s.cfg
}

// SetToken saves the Mapillary token through Config.Save, then uses it in memory; a failed save changes nothing.
func (s *Store) SetToken(token string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	next := s.cfg
	next.MapillaryToken = token

	if err := next.Save(s.path); err != nil {
		return err
	}

	s.cfg = next

	return nil
}

// ErrUnknownUnits is why SetUnits refused a value.
var ErrUnknownUnits = errors.New("unknown units")

// SetUnits saves the units choice (UnitsMetric or UnitsImperial) like SetToken; anything else is refused.
func (s *Store) SetUnits(units string) error {
	if units != UnitsMetric && units != UnitsImperial {
		return fmt.Errorf("%w: %q", ErrUnknownUnits, units)
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	next := s.cfg
	next.Units = units

	if err := next.Save(s.path); err != nil {
		return err
	}

	s.cfg = next

	return nil
}

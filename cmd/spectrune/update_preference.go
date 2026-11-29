//go:build linux || windows

package main

import (
	"errors"
	"io/fs"
	"log"
	"os"
	"path/filepath"
)

func (s *Service) GetAutoUpdateEnabled(_ struct{}, enabled *bool) error {
	var err error
	*enabled, err = readAutoUpdatePreference()
	return err
}

func readAutoUpdatePreference() (bool, error) {
	path, err := autoUpdatePreferencePath()
	if err != nil {
		return false, err
	}
	_, err = os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return true, nil
	}
	return false, err
}

func (s *Service) SetAutoUpdateEnabled(enabled bool, _ *struct{}) error {
	path, err := autoUpdatePreferencePath()
	if err != nil {
		return err
	}
	if enabled {
		err := os.Remove(path)
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, nil, 0o600)
}

func automaticUpdatesEnabled() bool {
	enabled, err := readAutoUpdatePreference()
	if err != nil {
		log.Printf("auto-update preference: %v", err)
	}
	return enabled
}

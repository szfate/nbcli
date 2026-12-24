// Package config stores the user's default printer and label settings.
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// Config holds the defaults used when a flag is not given.
type Config struct {
	Printer string `json:"printer,omitempty"`
	Size    string `json:"size,omitempty"`
	Density int    `json:"density,omitempty"`
	Timeout int    `json:"timeout,omitempty"` // seconds
}

// Path returns the config file location. NBCLI_CONFIG overrides it.
func Path() (string, error) {
	if p := os.Getenv("NBCLI_CONFIG"); p != "" {
		return p, nil
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "nbcli", "config.json"), nil
}

// Load reads the config. A missing file is an empty config.
func Load() (Config, error) {
	var c Config
	path, err := Path()
	if err != nil {
		return c, err
	}
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return c, nil
	}
	if err != nil {
		return c, err
	}
	if err := json.Unmarshal(b, &c); err != nil {
		return c, fmt.Errorf("read %s: %w", path, err)
	}
	return c, nil
}

// Save writes the config.
func (c Config) Save() error {
	path, err := Path()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(b, '\n'), 0o644)
}

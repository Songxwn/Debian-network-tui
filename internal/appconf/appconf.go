// Package appconf loads optional local settings for debian-network-tui.
package appconf

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const (
	// FileName is the optional settings file, expected next to the binary.
	FileName = "debian-network-tui.conf"

	// EnvAutoRestartNetworking overrides the config file value when set.
	EnvAutoRestartNetworking = "AUTO_RESTART_NETWORKING"

	// DefaultAutoRestartNetworking is used when no config file value is present.
	DefaultAutoRestartNetworking = true
)

// Config holds settings loaded from FileName plus environment overrides.
type Config struct {
	// Path is the settings file that was read; empty when it does not exist.
	Path string
	// AutoRestartNetworking restarts the networking service after a save.
	AutoRestartNetworking bool
}

// Load reads FileName from dir. A missing file is not an error: defaults apply
// (AutoRestartNetworking is on by default).
// Environment variables override file values, e.g. AUTO_RESTART_NETWORKING=0.
func Load(dir string) (Config, error) {
	cfg := Config{AutoRestartNetworking: DefaultAutoRestartNetworking}
	path := filepath.Join(dir, FileName)

	data, err := os.ReadFile(path)
	switch {
	case err == nil:
		cfg.Path = path
		if err := cfg.parse(string(data)); err != nil {
			return cfg, fmt.Errorf("%s: %w", path, err)
		}
	case os.IsNotExist(err):
		// No settings file: defaults only.
	default:
		return cfg, fmt.Errorf("read %s: %w", path, err)
	}

	if v := strings.TrimSpace(os.Getenv(EnvAutoRestartNetworking)); v != "" {
		b, err := ParseBool(v)
		if err != nil {
			return cfg, fmt.Errorf("%s: %w", EnvAutoRestartNetworking, err)
		}
		cfg.AutoRestartNetworking = b
	}
	return cfg, nil
}

func (c *Config) parse(data string) error {
	sc := bufio.NewScanner(strings.NewReader(data))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") {
			continue
		}
		key, val, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		val = strings.TrimSpace(val)
		if i := strings.IndexAny(val, "#;"); i >= 0 {
			val = strings.TrimSpace(val[:i])
		}
		val = strings.Trim(val, `"'`)

		switch normalizeKey(key) {
		case "autorestartnetworking", "autorestartnetwork", "restartnetworkingonsave":
			b, err := ParseBool(val)
			if err != nil {
				return fmt.Errorf("%s: %w", strings.TrimSpace(key), err)
			}
			c.AutoRestartNetworking = b
		}
	}
	return sc.Err()
}

// ParseBool accepts true/false, yes/no, on/off and 1/0 (case-insensitive).
func ParseBool(s string) (bool, error) {
	switch strings.ToLower(strings.Trim(strings.TrimSpace(s), `"'`)) {
	case "1", "true", "yes", "on", "enable", "enabled":
		return true, nil
	case "0", "false", "no", "off", "disable", "disabled":
		return false, nil
	}
	return false, fmt.Errorf("invalid boolean %q (use true/false, yes/no, on/off, 1/0)", s)
}

// normalizeKey lowercases a key and drops separators so "AutoRestartNetworking",
// "auto-restart-networking" and "auto_restart_networking" all match.
func normalizeKey(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	return strings.NewReplacer("-", "", "_", "", " ", "", ".", "").Replace(s)
}
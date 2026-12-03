package appconf

import (
	"os"
	"path/filepath"
	"testing"
)

func writeConf(t *testing.T, dir, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, FileName), []byte(body), 0o644); err != nil {
		t.Fatalf("write config: %v", err)
	}
}

func TestLoadMissingFile(t *testing.T) {
	t.Setenv(EnvAutoRestartNetworking, "")
	cfg, err := Load(t.TempDir())
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if !cfg.AutoRestartNetworking {
		t.Fatal("AutoRestartNetworking should default to true")
	}
	if cfg.Path != "" {
		t.Fatalf("Path = %q, want empty", cfg.Path)
	}
}

func TestLoadFileValues(t *testing.T) {
	cases := []struct {
		name string
		body string
		want bool
	}{
		{"true", "AutoRestartNetworking=true\n", true},
		{"yes", "autorestartnetworking = yes\n", true},
		{"one", "AUTO_RESTART_NETWORKING=1\n", true},
		{"kebab", "auto-restart-networking = on\n", true},
		{"false", "AutoRestartNetworking=false\n", false},
		{"comments", "# AutoRestartNetworking=false\n; ignored\n\n", true},
		{"inline comment", "AutoRestartNetworking=false # restart after save\n", false},
		{"unknown keys", "SomethingElse=1\n", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv(EnvAutoRestartNetworking, "")
			dir := t.TempDir()
			writeConf(t, dir, tc.body)
			cfg, err := Load(dir)
			if err != nil {
				t.Fatalf("Load: %v", err)
			}
			if cfg.AutoRestartNetworking != tc.want {
				t.Fatalf("AutoRestartNetworking = %v, want %v", cfg.AutoRestartNetworking, tc.want)
			}
		})
	}
}

func TestLoadEnvOverride(t *testing.T) {
	dir := t.TempDir()
	writeConf(t, dir, "AutoRestartNetworking=false\n")
	t.Setenv(EnvAutoRestartNetworking, "1")

	cfg, err := Load(dir)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if !cfg.AutoRestartNetworking {
		t.Fatal("env var should override the config file")
	}

	dir = t.TempDir()
	writeConf(t, dir, "AutoRestartNetworking=true\n")
	t.Setenv(EnvAutoRestartNetworking, "0")
	cfg, err = Load(dir)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.AutoRestartNetworking {
		t.Fatal("env var should be able to disable the default")
	}
}

func TestLoadInvalidValue(t *testing.T) {
	t.Setenv(EnvAutoRestartNetworking, "")
	dir := t.TempDir()
	writeConf(t, dir, "AutoRestartNetworking=maybe\n")
	if _, err := Load(dir); err == nil {
		t.Fatal("expected an error for an invalid boolean")
	}
	t.Setenv(EnvAutoRestartNetworking, "maybe")
	if _, err := Load(t.TempDir()); err == nil {
		t.Fatal("expected an error for an invalid env boolean")
	}
}
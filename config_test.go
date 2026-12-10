// config_test.go
package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// writeConfig writes a config file to a temp dir and returns its path.
func writeConfig(t *testing.T, v interface{}) string {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

const configJSON = `{
  "defaults": {
    "dir_conflict": "rename",
    "file_conflict": "replace",
    "binary": "/opt/proton-drive",
    "verbose": true
  },
  "profiles": {
    "dcim": {
      "local": "D:/DCIM",
      "remote": "/my-files"
    },
    "projects": {
      "local": "C:/Projects",
      "remote": "/my-files/projects",
      "file_conflict": "create-new-revision",
      "exclude": "*.tmp,*.log"
    }
  },
  "default_profile": "dcim"
}`

func TestResolveConfigPriority(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(configJSON), 0o644); err != nil {
		t.Fatal(err)
	}

	// 1. Built-ins only (no config found, no flags).
	rt := &RuntimeConfig{Subcommand: "push", ConfigPath: "/nonexistent/config.json"}
	cfg, err := resolveConfig(rt)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.DirConflict != defaultDirConflict || cfg.FileConflict != defaultFileConflict {
		t.Errorf("built-ins: dir=%q file=%q, want %q/%q",
			cfg.DirConflict, cfg.FileConflict, defaultDirConflict, defaultFileConflict)
	}

	// 2. Defaults section applied.
	rt = &RuntimeConfig{Subcommand: "push", ConfigPath: path}
	cfg, err = resolveConfig(rt)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.DirConflict != "rename" || cfg.FileConflict != "replace" {
		t.Errorf("defaults: dir=%q file=%q, want rename/replace", cfg.DirConflict, cfg.FileConflict)
	}
	if cfg.ProtonExe != "/opt/proton-drive" || !cfg.Verbose {
		t.Errorf("defaults: binary=%q verbose=%v, want /opt/proton-drive/true", cfg.ProtonExe, cfg.Verbose)
	}

	// 3. Named profile overrides defaults.
	rt = &RuntimeConfig{Subcommand: "push", ConfigPath: path, ProfileName: "projects"}
	cfg, err = resolveConfig(rt)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Local != "C:/Projects" || cfg.Remote != "/my-files/projects" {
		t.Errorf("profile paths: %q -> %q", cfg.Local, cfg.Remote)
	}
	if cfg.FileConflict != "create-new-revision" {
		t.Errorf("profile file-conflict = %q, want create-new-revision", cfg.FileConflict)
	}
	if cfg.DirConflict != "rename" {
		t.Errorf("profile inherits defaults dir-conflict = %q, want rename", cfg.DirConflict)
	}
	if cfg.Exclude != "*.tmp,*.log" {
		t.Errorf("profile exclude = %q", cfg.Exclude)
	}

	// 4. Explicit flags beat profile and defaults.
	rt = &RuntimeConfig{
		Subcommand: "push", ConfigPath: path, ProfileName: "projects",
		Local: "E:/override", DirConflict: "skip",
		Explicit: explicitFlags{Local: true, DirConflict: true},
	}
	cfg, err = resolveConfig(rt)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Local != "E:/override" || cfg.DirConflict != "skip" {
		t.Errorf("flags: local=%q dir=%q, want E:/override/skip", cfg.Local, cfg.DirConflict)
	}
	// Un-flagged profile value still applies.
	if cfg.FileConflict != "create-new-revision" {
		t.Errorf("flags: file-conflict = %q, want create-new-revision (from profile)", cfg.FileConflict)
	}

	// 5. Default profile used when no --profile given.
	rt = &RuntimeConfig{Subcommand: "push", ConfigPath: path}
	cfg, err = resolveConfig(rt)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Local != "D:/DCIM" || cfg.Remote != "/my-files" {
		t.Errorf("default profile: %q -> %q, want D:/DCIM -> /my-files", cfg.Local, cfg.Remote)
	}
}

func TestResolveConfigUnknownProfile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(configJSON), 0o644); err != nil {
		t.Fatal(err)
	}
	rt := &RuntimeConfig{Subcommand: "push", ConfigPath: path, ProfileName: "does-not-exist"}
	if _, err := resolveConfig(rt); err == nil {
		t.Fatal("unknown profile should error")
	}
}

func TestDefaultProfileMissing(t *testing.T) {
	// default_profile names a profile that doesn't exist -> must not
	// error, must fall through to defaults only.
	cf := map[string]interface{}{
		"defaults":        map[string]string{"browser": "firefox"},
		"default_profile": "ghost",
	}
	path := writeConfig(t, cf)
	rt := &RuntimeConfig{Subcommand: "push", ConfigPath: path}
	cfg, err := resolveConfig(rt)
	if err != nil {
		t.Fatalf("missing default profile should not error: %v", err)
	}
	if cfg.BrowserPath != "firefox" {
		t.Errorf("browser = %q, want firefox", cfg.BrowserPath)
	}
}

func TestLoadConfigFileParses(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	if err := os.WriteFile(path, []byte(`{"profiles":{"x":{"local":"a","remote":"b"}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	cf, err := loadConfigFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if cf.Profiles["x"].Local != "a" || cf.Profiles["x"].Remote != "b" {
		t.Errorf("parsed profile = %+v", cf.Profiles["x"])
	}
}

func TestLoadConfigFileEmptyAndBad(t *testing.T) {
	cf, err := loadConfigFile("")
	if err != nil || len(cf.Profiles) != 0 {
		t.Errorf("empty path should yield empty config with initialized map, got %+v, %v", cf, err)
	}
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := loadConfigFile(path); err == nil {
		t.Error("bad JSON should error")
	}
}

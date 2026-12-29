package main

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func writeProjectConfig(t *testing.T, contents string) string {
	t.Helper()

	path := filepath.Join(t.TempDir(), "kopdev.toml")
	if err := os.WriteFile(path, []byte(contents), 0o644); err != nil {
		t.Fatalf("write config: %v", err)
	}
	return path
}

func TestLoadProjectConfigSharedSelection(t *testing.T) {
	path := writeProjectConfig(t, `[plugin]
name = "demo_plugin"
source_dir = "."
version = "0.1.0"
include = ["main.lua", "modules"]
exclude = ["*.md"]

[package]
output_dir = "out"
`)

	config, err := loadProjectConfig(path)
	if err != nil {
		t.Fatalf("loadProjectConfig() error = %v", err)
	}

	if config.Plugin.Name != "demo_plugin" {
		t.Errorf("Plugin.Name = %q, want %q", config.Plugin.Name, "demo_plugin")
	}
	if config.Plugin.SourceDir != "." {
		t.Errorf("Plugin.SourceDir = %q, want %q", config.Plugin.SourceDir, ".")
	}
	if want := []string{"main.lua", "modules"}; !reflect.DeepEqual(config.Plugin.Include, want) {
		t.Errorf("Plugin.Include = %v, want %v", config.Plugin.Include, want)
	}
	if want := []string{"*.md"}; !reflect.DeepEqual(config.Plugin.Exclude, want) {
		t.Errorf("Plugin.Exclude = %v, want %v", config.Plugin.Exclude, want)
	}
	if config.Package.OutputDir != "out" {
		t.Errorf("Package.OutputDir = %q, want %q", config.Package.OutputDir, "out")
	}
}

func TestLoadProjectConfigRejectsRemovedSelectionSections(t *testing.T) {
	tests := []struct {
		name   string
		config string
	}{
		{
			name: "package exclude",
			config: `[plugin]
name = "demo_plugin"
source_dir = "src"

[package]
output_dir = "dist"
exclude = ["*.md"]
`,
		},
		{
			name: "deploy section",
			config: `[plugin]
name = "demo_plugin"
source_dir = "src"

[deploy]
exclude = []
`,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			path := writeProjectConfig(t, test.config)
			_, err := loadProjectConfig(path)
			if err == nil {
				t.Fatal("loadProjectConfig() error = nil, want an error for a removed config key")
			}
			if !strings.Contains(err.Error(), "invalid keys") {
				t.Fatalf("loadProjectConfig() error = %v, want an invalid keys error", err)
			}
		})
	}
}

func TestPluginTemplateConfigIsValid(t *testing.T) {
	contents, err := os.ReadFile(filepath.Join("templates", "plugin", "kopdev.toml"))
	if err != nil {
		t.Fatalf("read template config: %v", err)
	}

	path := filepath.Join(t.TempDir(), "kopdev.toml")
	if err := os.WriteFile(path, contents, 0o644); err != nil {
		t.Fatalf("write config: %v", err)
	}

	if _, err := loadProjectConfig(path); err != nil {
		t.Fatalf("template kopdev.toml is not a valid project config: %v", err)
	}
}

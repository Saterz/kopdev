package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func readProjectFile(t *testing.T, path string) string {
	t.Helper()

	contents, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %q: %v", path, err)
	}
	return string(contents)
}

func requireGit(t *testing.T) {
	t.Helper()

	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not available")
	}
}

func TestValidateProjectName(t *testing.T) {
	tests := []struct {
		name        string
		projectName string
		wantErr     string
	}{
		{name: "simple name", projectName: "my_plugin"},
		{name: "camel case", projectName: "MyPlugin"},
		{name: "leading underscore", projectName: "_private"},
		{name: "empty", projectName: "", wantErr: "required"},
		{name: "hyphen", projectName: "my-plugin", wantErr: "valid Lua identifier"},
		{name: "leading digit", projectName: "1plugin", wantErr: "valid Lua identifier"},
		{name: "koplugin suffix", projectName: "my_plugin.koplugin", wantErr: ".koplugin"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := validateProjectName(test.projectName)
			if test.wantErr == "" {
				if err != nil {
					t.Fatalf("validateProjectName(%q) = %v, want nil", test.projectName, err)
				}
				return
			}

			if err == nil || !strings.Contains(err.Error(), test.wantErr) {
				t.Fatalf("validateProjectName(%q) = %v, want an error containing %q", test.projectName, err, test.wantErr)
			}
		})
	}
}

func TestRunInitCreatesPluginProject(t *testing.T) {
	requireGit(t)

	parentDir := t.TempDir()
	if err := runInit([]string{"MyPlugin", parentDir}); err != nil {
		t.Fatalf("runInit() error = %v", err)
	}

	projectDir := filepath.Join(parentDir, "MyPlugin.koplugin")

	for _, path := range []string{"kopdev.toml", ".gitignore", "src/main.lua", "src/_meta.lua"} {
		if _, err := os.Stat(filepath.Join(projectDir, path)); err != nil {
			t.Errorf("expected template file %q: %v", path, err)
		}
	}

	mainLua := readProjectFile(t, filepath.Join(projectDir, "src", "main.lua"))
	if strings.Contains(mainLua, "TEMP_PLUGIN_NAME") {
		t.Errorf("src/main.lua still contains template placeholders")
	}
	if !strings.Contains(mainLua, "MyPlugin") {
		t.Errorf("src/main.lua does not contain the upper-case project name")
	}

	config := readProjectFile(t, filepath.Join(projectDir, "kopdev.toml"))
	if !strings.Contains(config, `name="myPlugin"`) {
		t.Errorf("kopdev.toml does not contain the lower-case project name:\n%s", config)
	}

	if _, err := os.Stat(filepath.Join(projectDir, ".git")); err != nil {
		t.Errorf("expected Git repository to be initialized: %v", err)
	}
}

func TestRunInitCreatesPatchProject(t *testing.T) {
	requireGit(t)

	parentDir := t.TempDir()
	if err := runInit([]string{"--project", "patch", "MyPatch", parentDir}); err != nil {
		t.Fatalf("runInit() error = %v", err)
	}

	projectDir := filepath.Join(parentDir, "MyPatch.patches")
	if _, err := os.Stat(filepath.Join(projectDir, "2-user-patch.lua")); err != nil {
		t.Errorf("expected patch template file: %v", err)
	}
	if _, err := os.Stat(filepath.Join(projectDir, "src")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("patch project should not contain plugin template files")
	}
}

func TestRunInitRefusesNonEmptyProjectDirectory(t *testing.T) {
	parentDir := t.TempDir()
	projectDir := filepath.Join(parentDir, "my_plugin.koplugin")
	if err := os.MkdirAll(projectDir, 0o755); err != nil {
		t.Fatal(err)
	}

	markerPath := filepath.Join(projectDir, "notes.txt")
	if err := os.WriteFile(markerPath, []byte("keep me"), 0o644); err != nil {
		t.Fatal(err)
	}

	err := runInit([]string{"my_plugin", parentDir})
	if err == nil || !strings.Contains(err.Error(), "--force") {
		t.Fatalf("runInit() error = %v, want an error mentioning --force", err)
	}

	if contents := readProjectFile(t, markerPath); contents != "keep me" {
		t.Errorf("existing file was modified: %q", contents)
	}
	if _, err := os.Stat(filepath.Join(projectDir, "src")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("init wrote project files into a non-empty directory")
	}
}

func TestRunInitForceOverwritesExistingProject(t *testing.T) {
	requireGit(t)

	parentDir := t.TempDir()
	projectDir := filepath.Join(parentDir, "my_plugin.koplugin")
	if err := os.MkdirAll(filepath.Join(projectDir, "src"), 0o755); err != nil {
		t.Fatal(err)
	}

	mainLuaPath := filepath.Join(projectDir, "src", "main.lua")
	if err := os.WriteFile(mainLuaPath, []byte("-- old contents"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := runInit([]string{"--force", "my_plugin", parentDir}); err != nil {
		t.Fatalf("runInit() error = %v", err)
	}

	mainLua := readProjectFile(t, mainLuaPath)
	if strings.Contains(mainLua, "old contents") || !strings.Contains(mainLua, "my_plugin") {
		t.Errorf("src/main.lua was not overwritten by --force")
	}
}

func TestRunInitAllowsExistingEmptyProjectDirectory(t *testing.T) {
	requireGit(t)

	parentDir := t.TempDir()
	projectDir := filepath.Join(parentDir, "my_plugin.koplugin")
	if err := os.MkdirAll(projectDir, 0o755); err != nil {
		t.Fatal(err)
	}

	if err := runInit([]string{"my_plugin", parentDir}); err != nil {
		t.Fatalf("runInit() error = %v", err)
	}

	if _, err := os.Stat(filepath.Join(projectDir, "kopdev.toml")); err != nil {
		t.Errorf("expected template files in the existing empty directory: %v", err)
	}
}

func TestRunInitCleansUpOnGitFailure(t *testing.T) {
	parentDir := t.TempDir()
	projectDir := filepath.Join(parentDir, "my_plugin.koplugin")

	t.Setenv("PATH", "")

	if err := runInit([]string{"my_plugin", parentDir}); err == nil {
		t.Fatal("runInit() error = nil, want an error when git is unavailable")
	}

	if _, err := os.Stat(projectDir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("project directory was not cleaned up after the failure: %v", err)
	}
}

func TestRunInitRejectsUnknownTemplate(t *testing.T) {
	err := runInit([]string{"--project", "unknown", "my_plugin", t.TempDir()})
	if err == nil || !strings.Contains(err.Error(), "unknown template") {
		t.Fatalf("runInit() error = %v, want an unknown template error", err)
	}
}

func TestRunInitArgumentErrors(t *testing.T) {
	tests := [][]string{
		{},
		{"one", "two", "three"},
	}

	for _, args := range tests {
		if err := runInit(args); err == nil {
			t.Errorf("runInit(%q) error = nil, want a usage error", args)
		}
	}
}

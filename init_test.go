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

func assertNoPlaceholders(t *testing.T, dir string) {
	t.Helper()

	err := filepath.WalkDir(dir, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			if entry.Name() == ".git" {
				return filepath.SkipDir
			}
			return nil
		}

		contents, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if strings.Contains(string(contents), "__PROJECT_NAME") {
			t.Errorf("%s still contains a template placeholder", path)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk %q: %v", dir, err)
	}
}

func TestProjectNamePlaceholders(t *testing.T) {
	tests := []struct {
		name   string
		pascal string
		snake  string
		title  string
	}{
		{name: "my_plugin", pascal: "MyPlugin", snake: "my_plugin", title: "My Plugin"},
		{name: "MyPlugin", pascal: "MyPlugin", snake: "my_plugin", title: "My Plugin"},
		{name: "myPlugin", pascal: "MyPlugin", snake: "my_plugin", title: "My Plugin"},
		{name: "HTTPServer", pascal: "HttpServer", snake: "http_server", title: "Http Server"},
		{name: "_private", pascal: "Private", snake: "private", title: "Private"},
		{name: "plugin2", pascal: "Plugin2", snake: "plugin2", title: "Plugin2"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			placeholders := projectNamePlaceholders(test.name)
			values := make(map[string]string, len(placeholders)/2)
			for i := 0; i < len(placeholders); i += 2 {
				values[placeholders[i]] = placeholders[i+1]
			}

			want := map[string]string{
				"__PROJECT_NAME__":        test.name,
				"__PROJECT_NAME_PASCAL__": test.pascal,
				"__PROJECT_NAME_SNAKE__":  test.snake,
				"__PROJECT_NAME_TITLE__":  test.title,
			}
			for placeholder, expected := range want {
				if values[placeholder] != expected {
					t.Errorf("%s = %q, want %q", placeholder, values[placeholder], expected)
				}
			}
		})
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
		{name: "underscores only", projectName: "__", wantErr: "letter or digit"},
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

	for _, path := range []string{"kopdev.toml", ".gitignore", ".editorconfig", ".luacheckrc", "README.md", "src/main.lua", "src/_meta.lua"} {
		if _, err := os.Stat(filepath.Join(projectDir, path)); err != nil {
			t.Errorf("expected template file %q: %v", path, err)
		}
	}

	assertNoPlaceholders(t, projectDir)

	mainLua := readProjectFile(t, filepath.Join(projectDir, "src", "main.lua"))
	if !strings.Contains(mainLua, "local MyPlugin = WidgetContainer:extend") {
		t.Errorf("src/main.lua does not use the PascalCase project name for the plugin class")
	}
	if !strings.Contains(mainLua, `name = "MyPlugin"`) {
		t.Errorf("src/main.lua does not use the exact project name for the plugin name")
	}
	if !strings.Contains(mainLua, `Dispatcher:registerAction("my_plugin_action"`) {
		t.Errorf("src/main.lua does not use the snake_case project name for the dispatcher action")
	}

	metaLua := readProjectFile(t, filepath.Join(projectDir, "src", "_meta.lua"))
	if !strings.Contains(metaLua, `fullname = _("My Plugin")`) {
		t.Errorf("src/_meta.lua does not use the title-case project name")
	}
	if !strings.Contains(metaLua, `version = "0.1.0"`) {
		t.Errorf("src/_meta.lua does not define a version")
	}

	config := readProjectFile(t, filepath.Join(projectDir, "kopdev.toml"))
	if !strings.Contains(config, `name = "MyPlugin"`) {
		t.Errorf("kopdev.toml does not use the exact project name as plugin name:\n%s", config)
	}

	readme := readProjectFile(t, filepath.Join(projectDir, "README.md"))
	for _, want := range []string{"# My Plugin", "MyPlugin.koplugin"} {
		if !strings.Contains(readme, want) {
			t.Errorf("README.md does not contain %q", want)
		}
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
	patchPath := filepath.Join(projectDir, "2-user-patch.lua")
	if _, err := os.Stat(patchPath); err != nil {
		t.Errorf("expected patch template file: %v", err)
	}
	if _, err := os.Stat(filepath.Join(projectDir, "src")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("patch project should not contain plugin template files")
	}

	assertNoPlaceholders(t, projectDir)

	patch := readProjectFile(t, patchPath)
	if !strings.Contains(patch, "My Patch") {
		t.Errorf("patch template does not contain the project name")
	}
	for _, want := range []string{"early_once", "before exit", "registerPatchPluginFunc"} {
		if !strings.Contains(patch, want) {
			t.Errorf("patch template does not mention %q", want)
		}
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
	if strings.Contains(mainLua, "old contents") || !strings.Contains(mainLua, "local MyPlugin = WidgetContainer:extend") {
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

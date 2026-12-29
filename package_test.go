package main

import (
	"archive/zip"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeTestFile(t *testing.T, path string, contents string) {
	t.Helper()

	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("create directory for %q: %v", path, err)
	}
	if err := os.WriteFile(path, []byte(contents), 0o644); err != nil {
		t.Fatalf("write %q: %v", path, err)
	}
}

func readZipFiles(t *testing.T, path string) map[string]string {
	t.Helper()

	reader, err := zip.OpenReader(path)
	if err != nil {
		t.Fatalf("open zip %q: %v", path, err)
	}
	defer reader.Close()

	files := make(map[string]string, len(reader.File))
	for _, file := range reader.File {
		handle, err := file.Open()
		if err != nil {
			t.Fatalf("open %q in zip: %v", file.Name, err)
		}

		contents, err := io.ReadAll(handle)
		handle.Close()
		if err != nil {
			t.Fatalf("read %q in zip: %v", file.Name, err)
		}

		files[file.Name] = string(contents)
	}

	return files
}

func TestCreatePluginZipMinifiesOnlyLuaFiles(t *testing.T) {
	sourceDir := t.TempDir()
	outputDir := t.TempDir()

	luaSource := "-- This comment should be removed by the minifier.\nlocal value = 1\nreturn value\n"
	jsonSource := "{\n  \"key\": \"value\"\n}\n"
	textSource := "not lua: {{{{\n"

	writeTestFile(t, filepath.Join(sourceDir, "main.lua"), luaSource)
	writeTestFile(t, filepath.Join(sourceDir, "data", "config.json"), jsonSource)
	writeTestFile(t, filepath.Join(sourceDir, "notes.txt"), textSource)

	if err := createPluginZip("demo", sourceDir, outputDir, nil, nil, true); err != nil {
		t.Fatalf("createPluginZip() error = %v", err)
	}

	files := readZipFiles(t, filepath.Join(outputDir, "demo.zip"))

	if got := files["demo.koplugin/data/config.json"]; got != jsonSource {
		t.Errorf("JSON file was modified:\n%s", got)
	}
	if got := files["demo.koplugin/notes.txt"]; got != textSource {
		t.Errorf("text file was modified:\n%s", got)
	}

	minified, ok := files["demo.koplugin/main.lua"]
	if !ok {
		t.Fatal("demo.koplugin/main.lua is missing from the ZIP")
	}
	if minified == luaSource {
		t.Errorf("main.lua was not minified")
	}
	if strings.Contains(minified, "should be removed") {
		t.Errorf("comments were not removed from main.lua: %q", minified)
	}
	if len(minified) >= len(luaSource) {
		t.Errorf("minified main.lua (%d bytes) is not smaller than the source (%d bytes)", len(minified), len(luaSource))
	}
}

func TestCreatePluginZipWithoutMinify(t *testing.T) {
	sourceDir := t.TempDir()
	outputDir := t.TempDir()

	luaSource := "-- Comment kept when minify is disabled.\nlocal value = 1\nreturn value\n"
	writeTestFile(t, filepath.Join(sourceDir, "main.lua"), luaSource)

	if err := createPluginZip("demo", sourceDir, outputDir, nil, nil, false); err != nil {
		t.Fatalf("createPluginZip() error = %v", err)
	}

	files := readZipFiles(t, filepath.Join(outputDir, "demo.zip"))
	if got := files["demo.koplugin/main.lua"]; got != luaSource {
		t.Errorf("main.lua was modified with minify disabled:\n%s", got)
	}
}

func TestCreatePluginZipWithInclude(t *testing.T) {
	sourceDir := t.TempDir()
	outputDir := t.TempDir()

	files := map[string]string{
		"main.lua":         "return {}\n",
		"_meta.lua":        "return {}\n",
		"README.md":        "# readme\n",
		"modules/init.lua": "return {}\n",
		"modules/notes.md": "notes\n",
		"modules/global/kindle_restore_screen.sh": "#!/bin/sh\n",
		"modules/global/unused.sh":                "#!/bin/sh\n",
		"images/ornate-cover-frame.svg":           "<svg/>\n",
		"images/other.png":                        "png\n",
		"docs/guide.md":                           "# guide\n",
		"src/ignored.lua":                         "return {}\n",
	}
	for relativePath, contents := range files {
		writeTestFile(t, filepath.Join(sourceDir, relativePath), contents)
	}

	include := []string{
		"main.lua",
		"_meta.lua",
		"modules",
		"modules/global/kindle_restore_screen.sh",
		"images/ornate-cover-frame.svg",
	}
	exclude := []string{"*.md", "*.sh"}

	if err := createPluginZip("demo", sourceDir, outputDir, include, exclude, false); err != nil {
		t.Fatalf("createPluginZip() error = %v", err)
	}

	zipped := readZipFiles(t, filepath.Join(outputDir, "demo.zip"))

	expected := []string{
		"demo.koplugin/main.lua",
		"demo.koplugin/_meta.lua",
		"demo.koplugin/modules/init.lua",
		"demo.koplugin/modules/global/kindle_restore_screen.sh",
		"demo.koplugin/images/ornate-cover-frame.svg",
	}
	if len(zipped) != len(expected) {
		t.Errorf("ZIP contains %d files, want %d: %v", len(zipped), len(expected), zipped)
	}
	for _, name := range expected {
		if _, ok := zipped[name]; !ok {
			t.Errorf("expected %q in the ZIP", name)
		}
	}
}

func TestCreatePluginZipRejectsInvalidIncludeEntries(t *testing.T) {
	tests := []struct {
		name    string
		include []string
		wantErr string
	}{
		{name: "missing path", include: []string{"missing.lua"}, wantErr: "include entry"},
		{name: "parent directory", include: []string{"../outside.lua"}, wantErr: "invalid include entry"},
		{name: "current directory", include: []string{"."}, wantErr: "invalid include entry"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			sourceDir := t.TempDir()
			outputDir := t.TempDir()
			writeTestFile(t, filepath.Join(sourceDir, "main.lua"), "return {}\n")

			err := createPluginZip("demo", sourceDir, outputDir, test.include, nil, false)
			if err == nil || !strings.Contains(err.Error(), test.wantErr) {
				t.Fatalf("createPluginZip() error = %v, want an error containing %q", err, test.wantErr)
			}

			if _, statErr := os.Stat(filepath.Join(outputDir, "demo.zip")); !errors.Is(statErr, os.ErrNotExist) {
				t.Errorf("ZIP file should not have been created: %v", statErr)
			}
		})
	}
}

func TestSelectSourceFilesIncludeInsideExcludedDirectory(t *testing.T) {
	sourceDir := t.TempDir()

	writeTestFile(t, filepath.Join(sourceDir, "main.lua"), "main\n")
	writeTestFile(t, filepath.Join(sourceDir, "docs", "guide.md"), "guide\n")
	writeTestFile(t, filepath.Join(sourceDir, "docs", "keep.md"), "keep\n")

	files, err := selectSourceFiles(sourceDir, []string{"main.lua", "docs/keep.md"}, []string{"docs"})
	if err != nil {
		t.Fatalf("selectSourceFiles() error = %v", err)
	}

	got := make(map[string]bool, len(files))
	for _, file := range files {
		got[file.RelativePath] = true
	}

	for _, want := range []string{"main.lua", filepath.Join("docs", "keep.md")} {
		if !got[want] {
			t.Errorf("expected %q to be selected", want)
		}
	}
	if len(got) != 2 {
		t.Errorf("selected %d files, want 2: %v", len(got), got)
	}
}

func TestCopyFilteredFilesWithInclude(t *testing.T) {
	sourceDir := t.TempDir()
	outputDir := t.TempDir()

	writeTestFile(t, filepath.Join(sourceDir, "main.lua"), "main\n")
	writeTestFile(t, filepath.Join(sourceDir, "modules", "a.lua"), "a\n")
	writeTestFile(t, filepath.Join(sourceDir, "modules", "b.sh"), "b\n")
	writeTestFile(t, filepath.Join(sourceDir, "docs", "guide.md"), "guide\n")

	if err := copyFilteredFiles(sourceDir, outputDir, []string{"main.lua", "modules"}, []string{"*.sh"}); err != nil {
		t.Fatalf("copyFilteredFiles() error = %v", err)
	}

	for _, path := range []string{"main.lua", filepath.Join("modules", "a.lua")} {
		if _, err := os.Stat(filepath.Join(outputDir, path)); err != nil {
			t.Errorf("expected %q to be copied: %v", path, err)
		}
	}
	for _, path := range []string{filepath.Join("modules", "b.sh"), filepath.Join("docs", "guide.md")} {
		if _, err := os.Stat(filepath.Join(outputDir, path)); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%q should not have been copied: %v", path, err)
		}
	}
}

package main

import (
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"unicode"
)

func commandError(err error, output []byte) error {
	message := strings.TrimSpace(string(output))
	if message != "" {
		return fmt.Errorf("%w: %s", err, message)
	}
	return err
}

func setUsage(flags *flag.FlagSet, usage, description, arguments, examples string) {
	flags.Usage = func() {
		fmt.Fprintf(flags.Output(), "Usage: %s\n\n%s\n", usage, description)

		if arguments != "" {
			fmt.Fprintf(flags.Output(), "\nArguments:\n%s\n", arguments)
		}

		fmt.Fprintln(flags.Output(), "\nOptions:")
		flags.PrintDefaults()

		if examples != "" {
			fmt.Fprintf(flags.Output(), "\nExamples:\n%s\n", examples)
		}
	}
}

func upperFirst(value string) string {
	characters := []rune(value)
	if len(characters) > 0 {
		characters[0] = unicode.ToUpper(characters[0])
	}
	return string(characters)
}

func lowerFirst(value string) string {
	characters := []rune(value)
	if len(characters) > 0 {
		characters[0] = unicode.ToLower(characters[0])
	}
	return string(characters)
}

func shellQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", `'"'"'`) + "'"
}

func matchesExclude(path string, exclude []string) (bool, error) {
	path = filepath.Clean(path)
	fileName := filepath.Base(path)

	for _, pattern := range exclude {
		pattern = filepath.Clean(pattern)

		pathMatched, err := filepath.Match(pattern, path)
		if err != nil {
			return false, fmt.Errorf("invalid exclusion pattern %q: %w", pattern, err)
		}

		if pathMatched {
			return true, nil
		}

		nameMatched, err := filepath.Match(pattern, fileName)
		if err != nil {
			return false, fmt.Errorf("invalid exclusion pattern %q: %w", pattern, err)
		}

		if nameMatched {
			return true, nil
		}
	}

	return false, nil
}

// sourceFile is a file selected from a source directory for packaging or deployment.
type sourceFile struct {
	AbsolutePath string
	RelativePath string
}

func isLuaFile(path string) bool {
	return strings.EqualFold(filepath.Ext(path), ".lua")
}

// normalizeIncludeEntries validates and cleans the include entries. Entries must
// be relative paths inside the source directory.
func normalizeIncludeEntries(include []string) ([]string, error) {
	entries := make([]string, 0, len(include))

	for _, entry := range include {
		cleaned := filepath.Clean(filepath.FromSlash(entry))
		if cleaned == "." || filepath.IsAbs(cleaned) || cleaned == ".." || strings.HasPrefix(cleaned, ".."+string(filepath.Separator)) {
			return nil, fmt.Errorf("invalid include entry %q: must be a relative path inside the source directory", entry)
		}
		entries = append(entries, cleaned)
	}

	return entries, nil
}

func isSameOrInside(path string, parent string) bool {
	return path == parent || strings.HasPrefix(path, parent+string(filepath.Separator))
}

// matchesInclude reports whether relativePath is one of the include entries or
// is located inside an included directory.
func matchesInclude(relativePath string, include []string) bool {
	for _, entry := range include {
		if isSameOrInside(relativePath, entry) {
			return true
		}
	}
	return false
}

// isListedInInclude reports whether relativePath is explicitly named in include.
func isListedInInclude(relativePath string, include []string) bool {
	for _, entry := range include {
		if relativePath == entry {
			return true
		}
	}
	return false
}

func hasIncludeUnder(relativePath string, include []string) bool {
	prefix := relativePath + string(filepath.Separator)
	for _, entry := range include {
		if strings.HasPrefix(entry, prefix) {
			return true
		}
	}
	return false
}

func directoryNeededForIncludes(relativePath string, include []string) bool {
	if len(include) == 0 {
		return true
	}

	for _, entry := range include {
		if isSameOrInside(entry, relativePath) || isSameOrInside(relativePath, entry) {
			return true
		}
	}
	return false
}

func shouldSkipDirectory(relativePath string, include []string, exclude []string) (bool, error) {
	if !directoryNeededForIncludes(relativePath, include) {
		return true, nil
	}

	excluded, err := matchesExclude(relativePath, exclude)
	if err != nil {
		return false, err
	}
	if !excluded {
		return false, nil
	}

	// An explicitly included directory, or one containing an included entry,
	// still has to be visited so that the include list can be honoured.
	return !isListedInInclude(relativePath, include) && !hasIncludeUnder(relativePath, include), nil
}

// selectSourceFiles walks sourceDir and returns the files selected by include
// and exclude. An empty include list selects every file. Entries in include are
// paths relative to sourceDir; directories select everything below them. A file
// listed explicitly in include is selected even if it matches an exclude
// pattern.
func selectSourceFiles(sourceDir string, include []string, exclude []string) ([]sourceFile, error) {
	sourceDir = filepath.Clean(sourceDir)

	includeEntries, err := normalizeIncludeEntries(include)
	if err != nil {
		return nil, err
	}

	for _, entry := range includeEntries {
		if _, err := os.Stat(filepath.Join(sourceDir, entry)); err != nil {
			return nil, fmt.Errorf("include entry %q: %w", entry, err)
		}
	}

	var files []sourceFile

	err = filepath.WalkDir(sourceDir, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}

		relativePath, err := filepath.Rel(sourceDir, path)
		if err != nil {
			return fmt.Errorf("calculate relative path for %q: %w", path, err)
		}

		if relativePath == "." {
			return nil
		}

		if entry.IsDir() {
			skip, err := shouldSkipDirectory(relativePath, includeEntries, exclude)
			if err != nil {
				return err
			}
			if skip {
				return filepath.SkipDir
			}
			return nil
		}

		if len(includeEntries) > 0 && !matchesInclude(relativePath, includeEntries) {
			return nil
		}

		excluded, err := matchesExclude(relativePath, exclude)
		if err != nil {
			return err
		}
		if excluded && !isListedInInclude(relativePath, includeEntries) {
			return nil
		}

		if isSymlink(entry) {
			return fmt.Errorf("symbolic links are not supported: %q", path)
		}

		absolutePath, err := filepath.Abs(path)
		if err != nil {
			return fmt.Errorf("resolve path %q: %w", path, err)
		}

		files = append(files, sourceFile{
			AbsolutePath: absolutePath,
			RelativePath: relativePath,
		})

		return nil
	})
	if err != nil {
		return nil, err
	}

	return files, nil
}

func copyFile(sourcePath string, destinationPath string) error {
	source, err := os.Open(sourcePath)
	if err != nil {
		return fmt.Errorf("open source file %q: %w", sourcePath, err)
	}
	defer source.Close()

	destination, err := os.Create(destinationPath)
	if err != nil {
		return err
	}

	if _, err := io.Copy(destination, source); err != nil {
		destination.Close()
		return err
	}

	return destination.Close()
}

// copyFilteredFiles copies the files selected by include and exclude from
// sourceDir to outputDir, preserving relative paths.
func copyFilteredFiles(sourceDir string, outputDir string, include []string, exclude []string) error {
	files, err := selectSourceFiles(sourceDir, include, exclude)
	if err != nil {
		return err
	}

	for _, file := range files {
		destinationPath := filepath.Join(outputDir, file.RelativePath)

		if err := os.MkdirAll(filepath.Dir(destinationPath), 0o755); err != nil {
			return err
		}

		if err := copyFile(file.AbsolutePath, destinationPath); err != nil {
			return err
		}
	}

	return nil
}

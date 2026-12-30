package main

import (
	"embed"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"unicode"
)

//go:embed all:templates
var templateFiles embed.FS

var projectNamePattern = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z0-9_]*$`)

var projectDirSuffixes = map[string]string{
	"plugin": ".koplugin",
	"patch":  ".patches",
}

func runGit(directory string, args ...string) error {
	command := exec.Command("git", append([]string{"-C", directory}, args...)...)
	output, err := command.CombinedOutput()
	if err != nil {
		return commandError(err, output)
	}
	return nil
}

func validateProjectName(projectName string) error {
	if projectName == "" {
		return errors.New("the project name is required")
	}

	if strings.HasSuffix(projectName, ".koplugin") {
		return errors.New(`the project name cannot end with ".koplugin"`)
	}

	if !projectNamePattern.MatchString(projectName) {
		return errors.New("the project name must be a valid Lua identifier: start with a letter or underscore and use only letters, digits, and underscores")
	}

	if len(splitNameWords(projectName)) == 0 {
		return errors.New("the project name must contain at least one letter or digit")
	}

	return nil
}

// projectNamePlaceholders returns the placeholder replacement pairs used by the
// project templates. The placeholders are valid Lua identifiers, so they can be
// used both as identifiers and inside strings.
func projectNamePlaceholders(projectName string) []string {
	words := splitNameWords(projectName)

	return []string{
		"__PROJECT_NAME_PASCAL__", pascalCase(words),
		"__PROJECT_NAME_SNAKE__", snakeCase(words),
		"__PROJECT_NAME_TITLE__", titleCase(words),
		"__PROJECT_NAME__", projectName,
	}
}

// splitNameWords splits a project name such as "my_plugin" or "HTTPServer" into
// lowercase words: ["my", "plugin"], ["http", "server"].
func splitNameWords(name string) []string {
	runes := []rune(name)

	var words []string
	var word []rune

	flush := func() {
		if len(word) > 0 {
			words = append(words, strings.ToLower(string(word)))
			word = word[:0]
		}
	}

	for i, r := range runes {
		if r == '_' {
			flush()
			continue
		}

		if len(word) > 0 && unicode.IsUpper(r) {
			previous := runes[i-1]
			nextIsLower := i+1 < len(runes) && unicode.IsLower(runes[i+1])
			if unicode.IsLower(previous) || unicode.IsDigit(previous) || (unicode.IsUpper(previous) && nextIsLower) {
				flush()
			}
		}

		word = append(word, r)
	}
	flush()

	return words
}

func pascalCase(words []string) string {
	var result strings.Builder
	for _, word := range words {
		result.WriteString(capitalizeWord(word))
	}
	return result.String()
}

func snakeCase(words []string) string {
	return strings.Join(words, "_")
}

func titleCase(words []string) string {
	capitalized := make([]string, len(words))
	for i, word := range words {
		capitalized[i] = capitalizeWord(word)
	}
	return strings.Join(capitalized, " ")
}

func capitalizeWord(word string) string {
	runes := []rune(word)
	if len(runes) == 0 {
		return word
	}
	runes[0] = unicode.ToUpper(runes[0])
	return string(runes)
}

// prepareProjectDir checks that projectDir is safe to initialize and creates it if
// necessary. It reports whether the directory already existed before the call.
func prepareProjectDir(projectDir string, force bool) (bool, error) {
	info, err := os.Stat(projectDir)
	if errors.Is(err, os.ErrNotExist) {
		if err := os.MkdirAll(projectDir, 0o755); err != nil {
			return false, fmt.Errorf("create project directory: %w", err)
		}
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("inspect project directory %q: %w", projectDir, err)
	}

	if !info.IsDir() {
		return false, fmt.Errorf("project path %q already exists and is not a directory", projectDir)
	}

	entries, err := os.ReadDir(projectDir)
	if err != nil {
		return false, fmt.Errorf("read project directory %q: %w", projectDir, err)
	}

	if len(entries) > 0 && !force {
		return false, fmt.Errorf("project directory %q is not empty; use --force to overwrite existing files", projectDir)
	}

	return true, nil
}

func copyTemplate(projectDir string, templateRoot fs.FS, projectName string) error {
	replacer := strings.NewReplacer(projectNamePlaceholders(projectName)...)

	return fs.WalkDir(templateRoot, ".", func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}

		destination := filepath.Join(projectDir, filepath.FromSlash(path))

		if entry.IsDir() {
			return os.MkdirAll(destination, 0o755)
		}

		contents, err := fs.ReadFile(templateRoot, path)
		if err != nil {
			return fmt.Errorf("read template file %q: %w", path, err)
		}

		contents = []byte(replacer.Replace(string(contents)))

		if err := os.WriteFile(destination, contents, 0o644); err != nil {
			return fmt.Errorf("write project file %q: %w", destination, err)
		}

		return nil
	})
}

// initProject populates projectDir from a template and initializes a Git repository
// there. If initProject created projectDir, it removes it again when it fails.
func initProject(projectDir string, templateRoot fs.FS, projectName string, force bool) (err error) {
	dirExisted, err := prepareProjectDir(projectDir, force)
	if err != nil {
		return err
	}

	if !dirExisted {
		defer func() {
			if err != nil {
				os.RemoveAll(projectDir)
			}
		}()
	}

	if err := copyTemplate(projectDir, templateRoot, projectName); err != nil {
		return fmt.Errorf("copy template: %w", err)
	}

	if err := runGit(projectDir, "init", "--initial-branch=main"); err != nil {
		return fmt.Errorf("initialize Git repository: %w", err)
	}

	return nil
}

func runInit(args []string) error {
	flags := flag.NewFlagSet("init", flag.ContinueOnError)

	setUsage(
		flags,
		"kopdev init [options] <plugin-name> [plugin-directory]",
		"Create a new KOReader plugin project.",
		"\tplugin-name       Name of the plugin without the .koplugin suffix. Must be a valid Lua identifier.\n\tplugin-directory  Parent directory for the project. Defaults to \".\".",
		"\tkopdev init my_awesome_plugin\n\tkopdev init --project plugin my_awesome_plugin ./plugins",
	)

	project := flags.String("project", "plugin", "project template to use: plugin or patch")
	force := flags.Bool("force", false, "overwrite existing files in the project directory")

	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}

	dirSuffix, ok := projectDirSuffixes[*project]
	if !ok {
		return fmt.Errorf("unknown template %q: expected plugin or patch", *project)
	}

	positionalArgs := flags.Args()

	if len(positionalArgs) < 1 || len(positionalArgs) > 2 {
		return errors.New("usage: kopdev init [options] <plugin-name> [plugin-directory]")
	}

	projectName := positionalArgs[0]

	if err := validateProjectName(projectName); err != nil {
		return err
	}

	projectDir := "."
	if len(positionalArgs) == 2 {
		projectDir = positionalArgs[1]
	}
	projectDir = filepath.Join(projectDir, strings.ToLower(projectName+dirSuffix))

	templateRoot, err := fs.Sub(templateFiles, "templates/"+*project)
	if err != nil {
		return fmt.Errorf("load %s template: %w", *project, err)
	}

	if err := initProject(projectDir, templateRoot, projectName, *force); err != nil {
		return err
	}

	fmt.Printf("Created %s %q in %s\n", *project, projectName, projectDir)
	return nil
}

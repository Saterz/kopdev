package main

import (
	"archive/zip"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/Saterz/kopdev/internal/luasrcdiet"
)

func createPluginZip(pluginName string, sourceDir string, outputDir string, include []string, exclude []string, minify bool) error {
	sourceDir = filepath.Clean(sourceDir)
	outputDir = filepath.Clean(outputDir)

	archiveName := pluginName + ".zip"
	outputPath := filepath.Join(outputDir, archiveName)

	absoluteOutputPath, err := filepath.Abs(outputPath)
	if err != nil {
		return fmt.Errorf("resolve output path: %w", err)
	}

	files, err := selectSourceFiles(sourceDir, include, exclude)
	if err != nil {
		return fmt.Errorf("select source files: %w", err)
	}

	if err := os.MkdirAll(outputDir, 0o755); err != nil {
		return fmt.Errorf("create output directory: %w", err)
	}

	outputFile, err := os.Create(outputPath)
	if err != nil {
		return fmt.Errorf("create archive: %w", err)
	}

	zipWriter := zip.NewWriter(outputFile)

	fail := func(err error) error {
		zipWriter.Close()
		outputFile.Close()
		os.Remove(outputPath)
		return err
	}

	for _, file := range files {
		if file.AbsolutePath == absoluteOutputPath {
			continue
		}

		zipPath := path.Join(pluginName+".koplugin", filepath.ToSlash(file.RelativePath))

		destination, err := zipWriter.Create(zipPath)
		if err != nil {
			return fail(err)
		}

		source, err := os.Open(file.AbsolutePath)
		if err != nil {
			return fail(fmt.Errorf("open source file %q: %w", file.AbsolutePath, err))
		}

		var copyErr error

		if minify && isLuaFile(file.AbsolutePath) {
			minified, minifyErr := luasrcdiet.Optimize(source)
			source.Close()
			if minifyErr != nil {
				return fail(fmt.Errorf("minify %q: %w", file.AbsolutePath, minifyErr))
			}

			_, copyErr = io.Copy(destination, strings.NewReader(minified))
		} else {
			_, copyErr = io.Copy(destination, source)
			if closeErr := source.Close(); copyErr == nil && closeErr != nil {
				copyErr = closeErr
			}
		}

		if copyErr != nil {
			return fail(fmt.Errorf("copy source file %q into ZIP: %w", file.AbsolutePath, copyErr))
		}
	}

	if err := zipWriter.Close(); err != nil {
		outputFile.Close()
		os.Remove(outputPath)
		return fmt.Errorf("finalize ZIP: %w", err)
	}

	if err := outputFile.Close(); err != nil {
		return fmt.Errorf("close ZIP file: %w", err)
	}

	return nil
}

func runPackage(args []string, config Config) error {
	flags := flag.NewFlagSet("package", flag.ContinueOnError)

	setUsage(
		flags,
		"kopdev package [options] [plugin-directory]",
		"Create a ZIP archive containing the plugin.",
		"\tplugin-directory  Plugin source directory. Defaults to plugin.source_dir in kopdev.toml.",
		"\tkopdev package\n\tkopdev package ./src\n\tkopdev package --output releases",
	)

	output := flags.String("output", config.Package.OutputDir, "output directory of the ZIP file")
	minify := flags.Bool("minify", true, "minify the plugin source code before packaging it")

	// force := flags.Bool("force", false, "overwrite an existing ZIP file")

	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}

	positionalArgs := flags.Args()
	if len(positionalArgs) > 1 {
		return errors.New("usage: kopdev package [options] [plugin-directory]")
	}

	pluginDirectory := config.Plugin.SourceDir

	if len(positionalArgs) == 1 {
		pluginDirectory = positionalArgs[0]
	}

	if pluginDirectory == "" {
		return errors.New("usage: kopdev package [options] [plugin-directory]")
	}

	if err := createPluginZip(config.Plugin.Name, pluginDirectory, *output, config.Plugin.Include, config.Plugin.Exclude, *minify); err != nil {
		return err
	}

	fmt.Printf("Packaged plugin to %s\n", filepath.Join(*output, config.Plugin.Name+".zip"))
	return nil
}

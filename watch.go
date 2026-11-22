package main

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"time"
)

type pluginSnapshot map[string]fs.FileInfo

func snapshotPlugin(srcDir string, excluded []string) (pluginSnapshot, error) {
	files := make(pluginSnapshot)
	err := walkFilteredFiles(srcDir, excluded, func(_ string, relativePath string, entry fs.DirEntry) error {
		info, err := entry.Info()
		if err != nil {
			return err
		}
		files[relativePath] = info
		return nil
	})
	return files, err
}

func (snapshot pluginSnapshot) equal(other pluginSnapshot) bool {
	return maps.EqualFunc(snapshot, other, func(a, b fs.FileInfo) bool {
		return os.SameFile(a, b) && a.Size() == b.Size() && a.Mode() == b.Mode() && a.ModTime().Equal(b.ModTime())
	})
}

func runWatchingPlugin(ctx context.Context, runDir, cloneDir string, kodevArgs []string, config Config) error {
	name := config.Plugin.Name
	// Watch mode removes the installed folder, so its name must be a single path component.
	if !filepath.IsLocal(name) || filepath.Base(name) != name {
		return fmt.Errorf("invalid plugin name %q for watch mode", name)
	}
	srcDir, exclude := config.Plugin.SourceDir, config.Deploy.Exclude
	installedDir := emulatorPluginDir(runDir, name)

	// Snapshot before copying so edits made during a copy are picked up on the next scan.
	current, err := snapshotPlugin(srcDir, exclude)
	if err != nil {
		return fmt.Errorf("watch plugin source: %w", err)
	}
	fmt.Fprintf(os.Stderr, "Watching plugin source: %s\n", srcDir)
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := injectUserPlugin(name, srcDir, runDir, exclude); err != nil {
			return err
		}
		next, err := runUntilPluginChange(ctx, runDir, cloneDir, kodevArgs, srcDir, exclude, current)
		if err != nil || next == nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		fmt.Fprintln(os.Stderr, "Plugin source changed; restarting KOReader")
		if err := os.RemoveAll(installedDir); err != nil {
			return fmt.Errorf("remove installed plugin: %w", err)
		}
		current = next
	}
}

// A nil snapshot means KOReader exited without a reload request.
func runUntilPluginChange(ctx context.Context, runDir, cloneDir string, kodevArgs []string, srcDir string, exclude []string, current pluginSnapshot) (pluginSnapshot, error) {
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- runKOReader(runCtx, runDir, cloneDir, kodevArgs) }()

	ticker := time.NewTicker(250 * time.Millisecond)
	defer ticker.Stop()
	var pending pluginSnapshot
	for {
		select {
		case err := <-done:
			return nil, err
		case <-ticker.C:
			next, err := snapshotPlugin(srcDir, exclude)
			switch {
			case errors.Is(err, fs.ErrNotExist):
				// An editor may remove or replace an entry while the scan is in progress.
				pending = nil
				continue
			case err != nil:
				err = fmt.Errorf("watch plugin source: %w", err)
			case current.equal(next):
				pending = nil
				continue
			case pending == nil || !pending.equal(next):
				// Wait for a second matching scan to group edits from a single save.
				pending = next
				continue
			}

			cancel()
			// Wait for the old process group before the caller replaces the plugin.
			if runErr := <-done; runErr != nil && !errors.Is(runErr, context.Canceled) {
				return nil, errors.Join(err, runErr)
			}
			return next, err
		}
	}
}

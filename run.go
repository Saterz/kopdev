package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"
)

var DefaultKOReaderCloneURL = "https://github.com/koreader/koreader.git"
var DefaultKOReaderVersion = "latest"

func cloneKOReader(ctx context.Context, koreaderCloneURL string, tag string, cloneDir string, debug bool) error {
	parentDir := filepath.Dir(cloneDir)
	if err := os.MkdirAll(parentDir, 0o755); err != nil {
		return err
	}

	// Keep the temporary directory on the same filesystem so rename is atomic.
	stagingDir, err := os.MkdirTemp(parentDir, ".koreader-clone-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stagingDir)

	cloneCommand := exec.Command("git", "clone", "--branch", tag, "--single-branch", "--depth", "1", "--recurse-submodules", "--shallow-submodules", koreaderCloneURL, stagingDir)
	cloneCommand.Stderr = os.Stderr
	if debug {
		cloneCommand.Stdout = os.Stdout
	}

	if err := runProcessGroup(ctx, cloneCommand); err != nil {
		return fmt.Errorf("clone koreader: %w", err)
	}

	// Publish the cache entry only once cloning is complete.
	if err := os.Rename(stagingDir, cloneDir); err != nil {
		return fmt.Errorf("publish KOReader clone: %w", err)
	}

	return nil
}

func buildKOReader(ctx context.Context, cloneDir string, debug bool) error {
	buildCommand := exec.Command("./kodev", "build")
	buildCommand.Dir = cloneDir
	if debug {
		buildCommand.Stdout = os.Stdout
		buildCommand.Stderr = os.Stderr
	}
	if err := runProcessGroup(ctx, buildCommand); err != nil {
		return fmt.Errorf("build: %w", err)
	}
	return nil
}

func emulatorPluginDir(runDir, pluginName string) string {
	return filepath.Join(runDir, "plugins", pluginName+".koplugin")
}

func injectUserPlugin(pluginName string, srcDir string, runDir string, excluded []string) error {
	userPluginDir := emulatorPluginDir(runDir, pluginName)
	if err := os.MkdirAll(userPluginDir, 0o755); err != nil {
		return err
	}

	if err := copyFilteredFiles(srcDir, userPluginDir, excluded); err != nil {
		return fmt.Errorf("copy user plugin: %w", err)
	}

	return nil
}

func runKOReader(ctx context.Context, runDir string, cloneDir string, kodevArgs []string) error {
	args := []string{"run", "--no-build"}
	args = append(args, kodevArgs...)
	runCommand := exec.Command("./kodev", args...)
	runCommand.Env = append(os.Environ(), "KO_HOME="+runDir)
	runCommand.Dir = cloneDir
	runCommand.Stdout = os.Stdout
	runCommand.Stderr = os.Stderr
	if err := runProcessGroup(ctx, runCommand); err != nil {
		return fmt.Errorf("KOReader failed: %w", err)
	}

	return nil
}

// runProcessGroup stops descendants even if the command that launched them exits first.
func runProcessGroup(ctx context.Context, cmd *exec.Cmd) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		return err
	}

	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	pgid := cmd.Process.Pid
	select {
	case err := <-done:
		return errors.Join(err, stopProcessGroup(pgid))
	case <-ctx.Done():
		stopErr := stopProcessGroup(pgid)
		<-done // Reap the launcher before returning to the directory cleanup.
		if stopErr != nil {
			return stopErr
		}
		return ctx.Err()
	}
}

func stopProcessGroup(pgid int) error {
	for _, step := range []struct {
		signal syscall.Signal
		grace  time.Duration
	}{
		{syscall.SIGTERM, 2 * time.Second},
		{syscall.SIGKILL, time.Second},
	} {
		if err := syscall.Kill(-pgid, step.signal); errors.Is(err, syscall.ESRCH) {
			return nil
		} else if err != nil {
			return fmt.Errorf("send %s to process group %d: %w", step.signal, pgid, err)
		}

		exited, err := waitForProcessGroup(pgid, step.grace)
		if exited || err != nil {
			return err
		}
	}

	// A zombie can still be visible until its new parent reaps it. Don't
	// wait indefinitely after sending SIGKILL.
	return fmt.Errorf("process group %d still present after SIGKILL", pgid)
}

func waitForProcessGroup(pgid int, grace time.Duration) (bool, error) {
	timer := time.NewTimer(grace)
	defer timer.Stop()
	ticker := time.NewTicker(20 * time.Millisecond)
	defer ticker.Stop()

	for {
		err := syscall.Kill(-pgid, 0)
		if errors.Is(err, syscall.ESRCH) {
			return true, nil
		}
		if err != nil {
			return false, fmt.Errorf("check process group %d: %w", pgid, err)
		}
		select {
		case <-timer.C:
			return false, nil
		case <-ticker.C:
		}
	}
}

func runRunCommand(args []string, config Config) (runErr error) {
	flags := flag.NewFlagSet("run", flag.ContinueOnError)
	setUsage(flags, "kopdev run [options] [-- kodev arguments...]",
		"Run the plugin in the KOReader emulator.", "", "  kopdev run --watch")

	debug := flags.Bool("debug", false, "Run with debug enabled to troubleshoot issues")
	watch := flags.Bool("watch", false, "Reload the plugin and restart KOReader when source files change")

	koreaderCloneURL := flags.String("koreader-clone-url", DefaultKOReaderCloneURL, "KOReader's clone URL")
	koreaderVersion := flags.String("koreader-version", DefaultKOReaderVersion, "KOReader's version")

	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}

	positionalArgs := flags.Args()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	tempDir, err := os.MkdirTemp("", "kopdev-*")
	if err != nil {
		return err
	}
	defer func() {
		if err := os.RemoveAll(tempDir); err != nil {
			runErr = errors.Join(runErr, fmt.Errorf("remove run directory %q: %w", tempDir, err))
		}
	}()

	kopdevCacheDir, err := getKopdevCacheDir()
	if err != nil {
		return err
	}

	version := koreaderVersion
	if *version == "latest" {
		version, err = getLatestKOReaderReleaseTagName(ctx)
		if err != nil {
			return err
		}
	}
	key := safeFilename(*version)

	cloneDir := filepath.Join(*kopdevCacheDir, "sources", key)

	runDir := filepath.Join(tempDir, "koreader", key)
	if err := os.MkdirAll(runDir, 0o755); err != nil {
		return err
	}

	// Clones KOReader
	info, err := os.Stat(cloneDir)
	switch {
	case os.IsNotExist(err):
		if err := cloneKOReader(
			ctx, *koreaderCloneURL, *version, cloneDir, *debug,
		); err != nil {
			return err
		}
	case err != nil:
		return fmt.Errorf("inspect KOReader cache: %w", err)
	case !info.IsDir():
		return fmt.Errorf("KOReader cache path is not a directory: %s", cloneDir)
	}

	// Builds the cloned KOReader instance
	if err := buildKOReader(ctx, cloneDir, *debug); err != nil {
		return err
	}

	if err := ctx.Err(); err != nil {
		return err
	}

	if *watch {
		if err := runWatchingPlugin(ctx, runDir, cloneDir, positionalArgs, config); err != nil {
			if ctx.Err() != nil && errors.Is(err, ctx.Err()) {
				return nil
			}
			return fmt.Errorf("run: %w", err)
		}
		return nil
	}

	// Injects the user's plugin which will be tested
	if err := injectUserPlugin(config.Plugin.Name, config.Plugin.SourceDir, runDir, config.Deploy.Exclude); err != nil {
		return err
	}

	if err := runKOReader(ctx, runDir, cloneDir, positionalArgs); err != nil {
		return fmt.Errorf("run: %w", err)
	}

	return nil
}

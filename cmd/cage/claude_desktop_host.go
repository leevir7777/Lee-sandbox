package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"syscall"

	"github.com/leevir7777/Lee-sandbox/internal/claudeinject"
	"github.com/leevir7777/Lee-sandbox/internal/managedproxy"
)

// runClaudeDesktopHost launches the isolated, host-side Claude Desktop the same
// way Code Sandbox does: the native client runs on the host (Windows/macOS), the
// split SDK redirects Code/Cowork tool execution into the sandbox, and every
// network request egresses through the per-sandbox loopback SOCKS gateway.
//
// It is the host-side counterpart of Code Sandbox's launcher:
//
//  1. Locate the installed Claude Desktop.
//  2. Read the managed proxy store to obtain the loopback socks5 endpoint
//     (profile.proxy_url), the per-sandbox egress gateway.
//  3. Build the ClaudeProfile pinned to the platform contract (4.23118.1).
//  4. Deploy the injected .cjs modules + profile, patch app.asar, and spawn
//     Claude Desktop with CS_CLAUDE_OWNER_PID/CS_C/CS_CLAUDE_PROFILE.
//
// The launcher stays alive for the Desktop's lifetime because cs.cjs probes the
// owner process with process.kill(owner, 0).
func runClaudeDesktopHost(ctx context.Context, profile string) error {
	install, err := claudeinject.Locate()
	if err != nil {
		return fmt.Errorf("locate Claude Desktop: %w", err)
	}

	// The per-sandbox loopback SOCKS gateway is the managed proxy's mixed
	// listener; this is exactly Code Sandbox's profile.proxy_url model
	// (socks5://127.0.0.1:<port>), differing only by the cage credential that
	// Chromium parses transparently.
	store, err := managedproxy.Load(profile)
	if err != nil {
		return fmt.Errorf("read proxy store: %w", err)
	}
	proxyURL := store.Endpoint()

	sandboxRoot := profile
	managedDir := claudeinject.DefaultManagedDir(sandboxRoot)
	launchID := claudeinject.NewLaunchID()

	// Split SDK config. hostExecutable is the Claude Code CLI the split SDK
	// spawns to execute Code tools (NOT Claude Desktop). workerCommand is the
	// sandbox worker the split SDK runs as its execution peer — the Lee-sandbox
	// equivalent of Code Sandbox's code-sandbox-guestd. Secrets and the worker
	// grant are generated fresh here so admission can never be replayed.
	hostExecutable := claudeCodeCLI(install)
	workerCommand := sandboxWorkerCommand(managedDir)
	split := claudeinject.NewSplitConfig(
		hostExecutable,
		workerCommand,
		workerStopCommand(managedDir),
		launchID,
		"4.23118.1",
		filepath.Join(managedDir, "usage"),
	)

	claudeProfile, err := claudeinject.NewProfile(sandboxRoot, proxyURL, launchID, split)
	if err != nil {
		return fmt.Errorf("build Claude profile: %w", err)
	}
	claudeProfile.UserDataDir = filepath.Join(managedDir, "user-data")

	cmd, err := claudeinject.Launch(install, managedDir, claudeProfile)
	if err != nil {
		return fmt.Errorf("launch Claude Desktop: %w", err)
	}

	if err := cmd.Start(); err != nil {
		return fmt.Errorf("start Claude Desktop: %w", err)
	}

	// The launcher is the owner: cs.cjs requires process.ppid to equal
	// CS_CLAUDE_OWNER_PID and keeps probing this process. Wait until the Desktop
	// exits, then report its status.
	waitErr := cmd.Wait()
	if waitErr == nil {
		return nil
	}
	var exitErr *exec.ExitError
	if errors.As(waitErr, &exitErr) && exitErr.ExitCode() > 0 {
		return fmt.Errorf("Claude Desktop exited with code %d", exitErr.ExitCode())
	}
	return waitErr
}

// claudeDesktopHostCommand is the CLI entry: `lee-sandbox claude-desktop`.
// It keeps the process alive (waiting on the Desktop) and forwards termination
// signals so the owner relationship stays valid.
func claudeDesktopHostCommand(profile string) int {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()

	err := runClaudeDesktopHost(ctx, profile)
	if err != nil {
		fmt.Fprintln(os.Stderr, err.Error())
		return 1
	}
	return 0
}

// claudeCodeCLI returns the Claude Code CLI executable the split SDK spawns to
// execute Code tools. On Windows the sandbox worker runs it inside WSL2; on
// macOS it is the `claude` binary on PATH. The split SDK treats this as the
// pathToClaudeCodeExecutable it hands to the Code/Cowork session surface.
func claudeCodeCLI(install *claudeinject.DesktopInstall) string {
	// The split SDK refuses any spawn whose command is not exactly this value
	// (split_sdk_unqualified_native_spawn). It is resolved by the worker inside
	// the sandbox, so the launcher pins the canonical CLI name rather than a
	// host-absolute path; the worker maps it to the sandboxed Claude Code CLI.
	if claudeinject.IsWindows() {
		return "claude"
	}
	return "/usr/local/bin/claude"
}

// sandboxWorkerCommand returns the argv the split SDK uses to spawn the worker
// peer. The worker is the Lee-sandbox split-sdk-candidate/2 protocol server
// (the equivalent of Code Sandbox's code-sandbox-guestd), re-entered through the
// cage binary's `worker` subcommand.
func sandboxWorkerCommand(managedDir string) []string {
	exe, err := os.Executable()
	if err != nil {
		exe = "lee-sandbox"
	}
	return []string{exe, "worker", "--managed-dir", managedDir}
}

// workerStopCommand returns the argv used to stop a running worker during
// retirement. The worker handles SIGTERM cleanly, so on Unix this is a no-op
// kill; the split SDK falls back to SIGKILL when no stop command is set.
func workerStopCommand(managedDir string) []string {
	// Workers exit on stdin EOF / SIGTERM; a stop command is optional. Return a
	// no-op that the split SDK can invoke without side effects.
	return nil
}

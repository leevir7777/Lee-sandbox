package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	"github.com/leevir7777/Lee-sandbox/internal/cage"
	"github.com/leevir7777/Lee-sandbox/internal/managedproxy"
)

// runFingerprintBrowserHost launches the isolated, host-side fingerprint
// Chromium browser the same way Code Sandbox does: the fingerprint-chromium
// engine runs natively on the host, every network request egresses through the
// per-sandbox loopback SOCKS gateway, and a per-sandbox profile keeps concurrent
// sandboxes isolated. This is the browser counterpart of Code Sandbox's launch
// contract (fingerprint.json + chrome.exe on the host, NOT a guest noVNC
// Firefox).
//
// It mirrors runClaudeDesktopHost's structure:
//
//  1. Read the managed proxy store to obtain the loopback socks5 endpoint
//     (the per-sandbox egress gateway, socks5://127.0.0.1:<port>).
//  2. Derive a per-sandbox base dir under the profile's browser storage.
//  3. Launch the fingerprint engine via cage.LaunchFingerprintBrowser.
//  4. Keep the launcher alive for the browser's lifetime.
func runFingerprintBrowserHost(ctx context.Context, profile, sandboxID, url string) error {
	store, err := managedproxy.Load(profile)
	if err != nil {
		return fmt.Errorf("read proxy store: %w", err)
	}
	proxyURL := store.Endpoint()

	// Per-sandbox base dir mirrors Code Sandbox's browsers/sbx-<id>/ tree,
	// held under the Lee Sandbox profile's browser storage so concurrent
	// sandboxes never collide.
	baseDir := filepath.Join(profile, "browsers", sandboxID)

	cmd, _, _, result, err := cage.LaunchFingerprintBrowserResult(ctx, cage.FingerprintLaunchRequest{
		SandboxID: sandboxID,
		BaseDir:   baseDir,
		ProxyURL:  proxyURL,
		Env:       []string{"LEE_SANDBOX_BROWSER_URL=" + url},
	})
	if err != nil {
		return fmt.Errorf("launch fingerprint browser: %w", err)
	}

	// Drive the browser over CDP exactly as Code Sandbox does: once the engine
	// is up, inject the Claude callback guard into the claude.ai page so the
	// claude:/claude-nest:/... OAuth callbacks never navigate the page away.
	// The guard is re-injected as new claude.ai tabs open during login.
	if result != nil && result.DebugPort > 0 {
		injectCtx, cancel := context.WithCancel(ctx)
		defer cancel()
		go func() {
			if err := cage.RunCDPInjectionLoop(injectCtx, result.DebugPort, 0); err != nil && ctx.Err() == nil {
				fmt.Fprintf(os.Stderr, "fingerprint browser cdp injection: %v\n", err)
			}
		}()
	}

	// The launcher stays alive for the browser's lifetime, matching the
	// owner-process model used by the Claude Desktop launcher.
	waitErr := cmd.Wait()
	if waitErr == nil {
		return nil
	}
	return waitErr
}

// fingerprintBrowserHostCommand is the CLI entry: `lee-sandbox browser
// <sandbox-id> [url]`. It keeps the process alive (waiting on the browser) and
// forwards termination signals.
func fingerprintBrowserHostCommand(profile, sandboxID, url string) int {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()

	if err := runFingerprintBrowserHost(ctx, profile, sandboxID, url); err != nil {
		fmt.Fprintln(os.Stderr, err.Error())
		return 1
	}
	return 0
}

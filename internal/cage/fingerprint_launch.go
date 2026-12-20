// Package cage supplies the fingerprint browser launcher.
//
// LaunchFingerprintBrowser is the Lee Sandbox equivalent of Code Sandbox's
// browser launch path: it materializes the two embedded extensions, resolves
// the fingerprint-chromium engine, stamps the runtime-guardian marker into the
// child process environment, and spawns the engine. The per-sandbox profile
// directory keeps concurrent sandboxes isolated.
package cage

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// FingerprintLaunchRequest carries everything needed to launch a
// fingerprint-Chromium browser for one sandbox.
type FingerprintLaunchRequest struct {
	// SandboxID identifies the owning sandbox (e.g. "sbx-<hex>" or a profile
	// name). It drives the per-sandbox profile directory, fingerprint seed,
	// and process marker, so two sandboxes never collide.
	SandboxID string
	// BaseDir is the per-sandbox working directory; profile and extensions are
	// materialized under it.
	BaseDir string
	// ProxyURL is the per-sandbox socks5 proxy the browser must use, e.g.
	// "socks5://127.0.0.1:<port>".
	ProxyURL string
	// EnginePath overrides engine resolution. When empty, the configurable
	// engine path (LEE_SANDBOX_FINGERPRINT_ENGINE env or a discovered engine)
	// is used.
	EnginePath string
	// Seed overrides the fingerprint seed derived from SandboxID.
	Seed string
	// StartURL is the launch URL(s) appended as positional arguments, matching
	// Code Sandbox's "https://ip.me/ https://ipcheck.ing/" launch contract.
	// Empty falls back to the default IP-echo pair.
	StartURL string
	// DebugPort is the CDP --remote-debugging-port value. When zero, a free
	// loopback port is allocated and returned via the launch result so the
	// caller can dial the browser for login handling (Code Sandbox's CDP
	// injection model).
	DebugPort int
	// Env carries extra environment variables for the child process.
	Env []string
}

// FingerprintLaunchResult reports the resolved CDP debug port so callers can
// dial the browser with DialCDPBrowser after launch.
type FingerprintLaunchResult struct {
	// DebugPort is the --remote-debugging-port the browser was started with.
	DebugPort int
}

// LaunchFingerprintBrowser materializes the extensions and launches the
// fingerprint Chromium engine for the sandbox. It returns the started process
// and the resolved on-disk extension directories. The CDP debug port is
// resolved (from req.DebugPort or allocated) and passed to Chromium; callers
// that need to dial the browser for login handling read it from the returned
// result via LaunchFingerprintBrowserResult.
func LaunchFingerprintBrowser(ctx context.Context, req FingerprintLaunchRequest) (*exec.Cmd, string, string, error) {
	cmd, guardDir, loginDir, _, err := LaunchFingerprintBrowserResult(ctx, req)
	return cmd, guardDir, loginDir, err
}

// LaunchFingerprintBrowserResult is LaunchFingerprintBrowser with the resolved
// CDP debug port returned so callers can dial the browser with DialCDPBrowser.
func LaunchFingerprintBrowserResult(ctx context.Context, req FingerprintLaunchRequest) (*exec.Cmd, string, string, *FingerprintLaunchResult, error) {
	if req.SandboxID == "" {
		return nil, "", "", nil, fmt.Errorf("fingerprint browser: empty sandbox id")
	}
	if req.ProxyURL == "" {
		return nil, "", "", nil, fmt.Errorf("fingerprint browser: empty proxy url")
	}
	if req.BaseDir == "" {
		return nil, "", "", nil, fmt.Errorf("fingerprint browser: empty base dir")
	}
	if err := os.MkdirAll(req.BaseDir, 0o700); err != nil {
		return nil, "", "", nil, fmt.Errorf("fingerprint browser: create base dir: %w", err)
	}

	// Resolve the CDP debug port. A zero value allocates a fresh loopback port
	// (Code Sandbox's AllocateCDPDebugPort contract).
	debugPort := req.DebugPort
	if debugPort == 0 {
		port, err := AllocateCDPDebugPort()
		if err != nil {
			return nil, "", "", nil, err
		}
		debugPort = port
	}

	// Per-sandbox layout mirrors Code Sandbox's browsers/sbx-<id>/ tree.
	profileDir := filepath.Join(req.BaseDir, "fingerprint-profile")
	extDir := filepath.Join(req.BaseDir, "extensions")
	guardDir, loginDir, err := materializeFingerprintExtensions(extDir)
	if err != nil {
		return nil, "", "", nil, err
	}

	enginePath := req.EnginePath
	if enginePath == "" {
		enginePath = fingerprintEnginePath()
	}
	if enginePath == "" {
		return nil, "", "", nil, fmt.Errorf("fingerprint browser: no fingerprint-chromium engine found; set LEE_SANDBOX_FINGERPRINT_ENGINE to the engine binary path")
	}

	seed := req.Seed
	if seed == "" {
		seed = fingerprintSeedFromID(req.SandboxID)
	}

	cfg := &FingerprintBrowserConfig{
		FingerprintSeed:          seed,
		FingerprintPlatform:      fingerprintPlatform(),
		ProfileDir:               profileDir,
		ExtensionDir:             guardDir,
		SessionLoginExtensionDir: loginDir,
		Proxy:                    req.ProxyURL,
		WebRTCPolicy:             "disable_non_proxied_udp",
		Profile: struct {
			SchemaVersion int    `json:"schema_version"`
			Enabled       bool   `json:"enabled"`
			ProfileID     string `json:"profile_id"`
			Engine        struct {
				Name            string `json:"name"`
				Version         string `json:"version"`
				Brand           string `json:"brand"`
				BrandVersion    string `json:"brand_version"`
				Source          string `json:"source"`
				UserAgentPolicy string `json:"user_agent_policy"`
				TLSPolicy       string `json:"tls_policy"`
			} `json:"engine"`
			Identity struct {
				Platform        string   `json:"platform"`
				Locale          string   `json:"locale"`
				Language        string   `json:"language"`
				Languages       []string `json:"languages"`
				AcceptLanguages string   `json:"accept_languages"`
				Timezone        string   `json:"timezone"`
				FingerprintSeed string   `json:"fingerprint_seed"`
			} `json:"identity"`
			Device struct {
				HardwareConcurrency int     `json:"hardware_concurrency"`
				DeviceMemoryGB      int     `json:"device_memory_gb"`
				ScreenWidth         int     `json:"screen_width"`
				ScreenHeight        int     `json:"screen_height"`
				DeviceScaleFactor   float64 `json:"device_scale_factor"`
				ColorDepth          int     `json:"color_depth"`
				PixelDepth          int     `json:"pixel_depth"`
				TouchSupport        bool    `json:"touch_support"`
			} `json:"device"`
			Network struct {
				ProxyMode             string `json:"proxy_mode"`
				ProxyURL              string `json:"proxy_url"`
				DisableWebRTCNonProxy bool   `json:"disable_webrtc_non_proxy"`
				DisableQUIC           bool   `json:"disable_quic"`
				DisableLocalNetAPI    bool   `json:"disable_local_network_api"`
				DNSPolicy             string `json:"dns_policy"`
				DoHMode               string `json:"doh_mode"`
			} `json:"network"`
			FingerprintSurfaces struct {
				Canvas      string `json:"canvas"`
				Audio       string `json:"audio"`
				WebGL       string `json:"webgl"`
				WebGPU      string `json:"webgpu"`
				Fonts       string `json:"fonts"`
				ClientRects string `json:"client_rects"`
				Plugins     string `json:"plugins"`
			} `json:"fingerprint_surfaces"`
			Storage struct {
				ResetOnEgressChange bool   `json:"reset_on_egress_change"`
				ProfileDirectory    string `json:"profile_directory"`
				PromptForDownload   bool   `json:"prompt_for_download"`
				CookiesPolicy       string `json:"cookies_policy"`
			} `json:"storage"`
		}{
			SchemaVersion: 1,
			Enabled:       true,
			ProfileID:     req.SandboxID,
		},
	}

	args := buildFingerprintArgs(cfg, req.ProxyURL, enginePath, debugPort, startURLFor(req.StartURL))

	cmd := exec.CommandContext(ctx, enginePath, args...)
	cmd.Env = append(os.Environ(),
		processDirMarkerEnv+"="+processDirMarker(req.SandboxID),
	)
	cmd.Env = append(cmd.Env, req.Env...)
	cmd.Dir = req.BaseDir

	if err := cmd.Start(); err != nil {
		return nil, "", "", nil, fmt.Errorf("fingerprint browser: start engine: %w", err)
	}
	return cmd, guardDir, loginDir, &FingerprintLaunchResult{DebugPort: debugPort}, nil
}

// startURLFor resolves the launch URL(s): an explicit request value wins, and
// an empty value falls back to Code Sandbox's default IP-echo pair so the
// browser always opens with the egress IP visible.
func startURLFor(requested string) string {
	if strings.TrimSpace(requested) != "" {
		return requested
	}
	return defaultFingerprintStartURL
}

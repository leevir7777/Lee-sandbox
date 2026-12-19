package claudeinject

import (
	"encoding/json"
	"os"
	"path/filepath"
)

// ClaudeProfile is the JSON the launcher writes for CS_CLAUDE_PROFILE. cs.cjs
// reads it, enforces the presence of launch_id, proxy_url, desktop_contract and
// split_sdk, and passes it to bootstrap.cjs which loads the sibling .cjs
// modules from the same directory.
//
// The full field set mirrors what bootstrap.cjs reads at runtime: the persona
// identifiers below (host_platform, hostname, home_dir, temp_dir, owner,
// persona_id, language) are patched over the native os.* reads so the Desktop
// sees the sandbox's identity rather than the host machine's.
type ClaudeProfile struct {
	// LaunchID identifies this launch; every audit line carries it so a
	// failed launch can be correlated to its owner. The split SDK worker grant
	// requires it to be exactly 32 lowercase hex characters.
	LaunchID string `json:"launch_id"`

	// ProxyURL is the per-sandbox egress endpoint the isolated network
	// namespace routes through (sing-box SOCKS/HTTP proxy). bootstrap.cjs
	// requires a loopback socks5 URL here.
	ProxyURL string `json:"proxy_url"`

	// DesktopContract locates and pins the app.asar chunks to rewrite.
	DesktopContract DesktopContract `json:"desktop_contract"`

	// SplitSDK configures the split SDK that takes over Code execution so
	// tools run on the local computer instead of a remote worker.
	SplitSDK *SplitSDKConfig `json:"split_sdk"`

	// AuditLog is the absolute path of the JSON-lines audit file. cs.cjs and
	// bootstrap.cjs append launch/bootstrap events to it.
	AuditLog string `json:"audit_log"`

	// UserDataDir is the isolated Electron user-data directory for this
	// sandbox (its own browser profile, cookies and credentials).
	UserDataDir string `json:"user_data_dir,omitempty"`

	// SessionGroupCatalog, when set, is the absolute path of the session group
	// catalog; its presence enables the session-group sidebar injection.
	SessionGroupCatalog string `json:"session_group_catalog,omitempty"`

	// HostPlatform is the host OS the Desktop runs on: "windows" or "darwin".
	// bootstrap.cjs branches its os.* persona patches on it.
	HostPlatform string `json:"host_platform"`

	// Hostname is the identity the Desktop reports for os.hostname().
	Hostname string `json:"hostname,omitempty"`

	// HomeDir is the identity the Desktop reports for os.homedir().
	HomeDir string `json:"home_dir,omitempty"`

	// TempDir is the identity the Desktop reports for os.tmpdir().
	TempDir string `json:"temp_dir,omitempty"`

	// Owner identifies the sandbox workspace the Desktop reports as its user.
	Owner *ProfileOwner `json:"owner,omitempty"`

	// PersonaID is the stable per-sandbox persona identifier used by the split
	// SDK and audit trail.
	PersonaID string `json:"persona_id,omitempty"`

	// Language is the BCP-47 locale the Desktop reports to its renderer.
	Language string `json:"language,omitempty"`

	// Languages is the list of BCP-47 locales the Desktop reports
	// (navigator.languages). Primary language first.
	Languages []string `json:"languages,omitempty"`

	// AcceptLanguages is the Accept-Language header value the Desktop session
	// sends (e.g. "en-US,en;q=0.9").
	AcceptLanguages string `json:"accept_languages,omitempty"`

	// Timezone is the IANA timezone the Desktop reports (e.g. "America/Los_Angeles").
	Timezone string `json:"timezone,omitempty"`

	// NavigatorPlatform is the platform string the renderer reports for
	// navigator.platform ("Win32" on Windows, "MacIntel" on macOS).
	NavigatorPlatform string `json:"navigator_platform,omitempty"`

	// UserAgent, when set, is the fixed User-Agent the Desktop advertises; an
	// empty value falls back to the upstream user agent with the version slot.
	UserAgent string `json:"user_agent,omitempty"`

	// DownloadDir is the isolated downloads directory; Electron's app.setPath
	// for "downloads" is redirected here so downloads never reach the host.
	DownloadDir string `json:"download_dir,omitempty"`

	// BlockHostProcesses, when true, makes bootstrap.cjs refuse any host
	// process spawn (the strongest isolation posture).
	BlockHostProcesses bool `json:"block_host_processes,omitempty"`

	// LifecycleControl, when set, enables the native-quit drain channel
	// (desktop-lifecycle.cjs) with the given control configuration.
	LifecycleControl *LifecycleControl `json:"lifecycle_control,omitempty"`
}

// ProfileOwner is the workspace identity the Desktop reports for os.userInfo().
// On Windows uid/gid are -1 and shell is null; on darwin they are 501/20 and
// /bin/zsh, matching the Code Sandbox persona patches.
type ProfileOwner struct {
	Username string `json:"username"`
	UID      int    `json:"uid"`
	GID      int    `json:"gid"`
	Shell    string `json:"shell,omitempty"`
	HomeDir  string `json:"homedir"`
}

// LifecycleControl configures the desktop-lifecycle.cjs native-quit drain
// channel. Field names mirror what that module reads from profile.lifecycle_control.
type LifecycleControl struct {
	// ControlSecret authenticates the lifecycle control channel.
	ControlSecret string `json:"controlSecret,omitempty"`
}

// SplitSDKConfig configures the split SDK that takes over Code execution so
// tools run on the local computer instead of a remote worker. Field names and
// camelCase surface follow what split-sdk.cjs reads from profile.split_sdk.
type SplitSDKConfig struct {
	// HostExecutable is the local program the split SDK spawns for native
	// tool execution (e.g. the Claude Code CLI shim).
	HostExecutable string `json:"hostExecutable"`
	// WorkerCommand is the command (argv) the split SDK runs as its worker
	// execution peer. split-sdk.cjs spawns it as spawn(command[0], command.slice(1)),
	// so it must be an array, not a bare string.
	WorkerCommand []string `json:"workerCommand,omitempty"`
	// WorkerStopCommand stops a running worker during retirement; same argv
	// shape as WorkerCommand.
	WorkerStopCommand []string `json:"workerStopCommand,omitempty"`
	// WorkerGrant is the opaque grant frame the owner pipe (fd 0) delivers to
	// the bootstrap synchronously on Windows. May be empty on other platforms.
	WorkerGrant string `json:"workerGrant,omitempty"`
	// WorkerGrantFD selects the fd that carries the grant when it is not fd 0.
	WorkerGrantFD int `json:"workerGrantFD,omitempty"`
	// Secret and ControlSecret are the split-SDK auth secrets; a missing or
	// mismatched secret fails the worker admission.
	Secret        string `json:"secret,omitempty"`
	ControlSecret string `json:"controlSecret,omitempty"`
	// ProfileID is the sandbox/account profile the SDK is bound to.
	ProfileID string `json:"profileId,omitempty"`
	// DesktopVersion is the Claude Desktop version the contract was built for.
	DesktopVersion string `json:"desktopVersion,omitempty"`
	// UsageDir is where the SDK records usage accounting.
	UsageDir string `json:"usageDir,omitempty"`
	// LeaseMs is the worker admission lease duration in milliseconds.
	LeaseMs int64 `json:"leaseMs,omitempty"`
	// AdmissionQueueLimit and AdmissionQueueTimeoutMs bound the admission
	// queue the relay accepts before rejecting new workers.
	AdmissionQueueLimit     int `json:"admissionQueueLimit,omitempty"`
	AdmissionQueueTimeoutMs int `json:"admissionQueueTimeoutMs,omitempty"`
	// RetirementQuarantineMs is the quarantine applied to a retiring worker.
	RetirementQuarantineMs int64 `json:"retirementQuarantineMs,omitempty"`
	// RotateModelCapabilities toggles model-capability rotation.
	RotateModelCapabilities bool `json:"rotateModelCapabilities,omitempty"`
	// Fixture, when non-empty, points the SDK at a fixed worker fixture for
	// testing instead of a live worker.
	Fixture string `json:"fixture,omitempty"`
}

// Write writes the profile as pretty JSON at path, creating parent directories
// with mode 0700. The file is created 0600: it contains launch credentials.
func (p *ClaudeProfile) Write(path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, b, 0o600)
}

// Load reads and decodes a ClaudeProfile from path.
func Load(path string) (*ClaudeProfile, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var p ClaudeProfile
	if err := json.Unmarshal(b, &p); err != nil {
		return nil, err
	}
	return &p, nil
}

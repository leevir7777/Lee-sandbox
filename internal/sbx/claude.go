package sbx

import (
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"text/template"

	"github.com/leevir7777/Lee-sandbox/internal/wsl2"
)

// ClaudeBinary is the Claude Code CLI prebaked in the guest image. The image
// has it under the workspace account's ~/.local/bin, which is also where the
// provisioned account's PATH looks first.
const ClaudeBinary = "/workspace/.local/bin/claude"

// ClaudeWorkDir is the directory Claude Code is started in inside the guest.
const ClaudeWorkDir = "/workspace"

// ClaudeProxyProfile is the profile.d file the proxy environment for the CLI
// is written to. Login shells source it; the launcher starts one.
const ClaudeProxyProfile = "/etc/profile.d/lee-sandbox-claude.sh"

// ClaudeSettings is the content of settings_json: the Claude Code
// settings.json of a sandbox, key for key as Code Sandbox stores it.
type ClaudeSettings struct {
	Schema                string            `json:"$schema"`
	Attribution           ClaudeAttribution `json:"attribution"`
	AutoMemoryEnabled     bool              `json:"autoMemoryEnabled"`
	DisableAutoMode       string            `json:"disableAutoMode"`
	Env                   map[string]string `json:"env"`
	IncludeCoAuthoredBy   bool              `json:"includeCoAuthoredBy"`
	Permissions           ClaudePermissions `json:"permissions"`
	SkipWebFetchPreflight bool              `json:"skipWebFetchPreflight"`
}

// ClaudeAttribution turns off Claude's co-author attribution in commits and
// pull requests.
type ClaudeAttribution struct {
	Commit string `json:"commit"`
	PR     string `json:"pr"`
}

// ClaudePermissions is the permissions block of settings.json.
type ClaudePermissions struct {
	Allow       []string `json:"allow"`
	DefaultMode string   `json:"defaultMode"`
	Deny        []string `json:"deny"`
}

// ClaudeEnvVar is one entry of env_vars: an environment variable injected
// into the Claude Code session beside the env block of settings.json.
type ClaudeEnvVar struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

// ClaudeConfig mirrors claude_config_json. SettingsJSON holds the settings.json
// text; the other members record how the CLI is run in the sandbox.
type ClaudeConfig struct {
	SettingsJSON     string         `json:"settings_json"`
	EnvVars          []ClaudeEnvVar `json:"env_vars"`
	ProxyCommands    []string       `json:"proxy_commands"`
	HotSyncMaxFileMB int            `json:"hot_sync_max_file_mb"`
	DisablePromotion bool           `json:"disable_promotion"`
}

// DefaultClaudeSettings is Code Sandbox's settings.json for a sandbox. The env
// block is its telemetry and update block: Claude's telemetry, error
// reporting, autoupdater, GrowthBook experiments and Statsig are switched
// off, the OTEL exporters are set to none and the SDK disabled, and
// non-essential traffic plus the attribution header are suppressed.
func DefaultClaudeSettings() ClaudeSettings {
	return ClaudeSettings{
		Schema: "https://json.schemastore.org/claude-code-settings.json",
		Attribution: ClaudeAttribution{
			Commit: "",
			PR:     "",
		},
		AutoMemoryEnabled: false,
		DisableAutoMode:   "disable",
		Env: map[string]string{
			"CLAUDE_CODE_ATTRIBUTION_HEADER":           "0",
			"CLAUDE_CODE_DISABLE_EXPERIMENTAL_BETAS":   "1",
			"CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC": "1",
			"CLAUDE_CODE_ENHANCED_TELEMETRY_BETA":      "",
			"CLAUDE_CODE_EXPERIMENTAL_AGENT_TEAMS":     "1",
			"DISABLE_AUTOUPDATER":                      "1",
			"DISABLE_ERROR_REPORTING":                  "1",
			"DISABLE_GROWTHBOOK":                       "1",
			"DISABLE_TELEMETRY":                        "1",
			"DO_NOT_TRACK":                             "1",
			"ENABLE_TOOL_SEARCH":                       "true",
			"OTEL_LOGS_EXPORTER":                       "none",
			"OTEL_METRICS_EXPORTER":                    "none",
			"OTEL_SDK_DISABLED":                        "true",
			"OTEL_TRACES_EXPORTER":                     "none",
			"SENTRY_DSN":                               "",
			"TELEMETRY_DISABLED":                       "1",
		},
		IncludeCoAuthoredBy: false,
		Permissions: ClaudePermissions{
			Allow:       []string{},
			DefaultMode: "acceptEdits",
			Deny:        []string{},
		},
		SkipWebFetchPreflight: true,
	}
}

// NewClaudeConfig is Code Sandbox's claude_config_json: its default
// settings.json, no session env vars, git as the only proxied command, a 50 MiB
// hot-sync limit and promotion enabled.
func NewClaudeConfig() *ClaudeConfig {
	settings, _ := json.MarshalIndent(DefaultClaudeSettings(), "", "  ")
	return &ClaudeConfig{
		SettingsJSON:     string(settings),
		EnvVars:          []ClaudeEnvVar{},
		ProxyCommands:    []string{"git"},
		HotSyncMaxFileMB: 50,
		DisablePromotion: false,
	}
}

// JSON renders the config as claude_config_json stores it.
func (c *ClaudeConfig) JSON() string { return jsonText(c) }

// ParseClaudeConfig reads claude_config_json.
func ParseClaudeConfig(text string) (*ClaudeConfig, error) {
	if strings.TrimSpace(text) == "" {
		return nil, errors.New("sbx: claude_config_json is empty")
	}
	var c ClaudeConfig
	if err := json.Unmarshal([]byte(text), &c); err != nil {
		return nil, fmt.Errorf("sbx: parse claude_config_json: %w", err)
	}
	if strings.TrimSpace(c.SettingsJSON) == "" {
		return nil, errors.New("sbx: claude_config_json has no settings_json")
	}
	return &c, nil
}

// ClaudeConfig returns the sandbox's Claude configuration, or Code Sandbox's
// default when the sandbox has none recorded.
func (s *Sandbox) ClaudeConfig() (*ClaudeConfig, error) {
	if strings.TrimSpace(s.ClaudeConfigJSON) == "" {
		return NewClaudeConfig(), nil
	}
	return ParseClaudeConfig(s.ClaudeConfigJSON)
}

// SetClaudeConfig stores a configuration on the sandbox.
func (s *Sandbox) SetClaudeConfig(c *ClaudeConfig) { s.ClaudeConfigJSON = c.JSON() }

// Settings returns the settings.json of a configuration, as text.
func (c *ClaudeConfig) Settings() (ClaudeSettings, error) {
	var st ClaudeSettings
	if err := json.Unmarshal([]byte(c.SettingsJSON), &st); err != nil {
		return st, fmt.Errorf("sbx: parse settings_json: %w", err)
	}
	return st, nil
}

// claudeSettingsTemplate is the root script that writes settings.json for the
// workspace account. The settings text is one line of JSON inside a quoted
// heredoc, so nothing in it is expanded; the directory is the account's own
// with mode 0700 and the file its own with mode 0600, which is what Claude
// Code expects of its private configuration.
const claudeSettingsTemplate = `set -euo pipefail
user={{.User}}
home="$(getent passwd "$user" | cut -d: -f6)"
[ -n "$home" ] || home=/home/$user
install -d -m 0700 -o "$user" -g "$user" "$home/.claude"
cat >"$home/.claude/settings.json" <<'LEE_SANDBOX_CLAUDE_SETTINGS'
{{.SettingsJSON}}
LEE_SANDBOX_CLAUDE_SETTINGS
chown "$user:$user" "$home/.claude/settings.json"
chmod 0600 "$home/.claude/settings.json"
`

const claudeSettingsDelimiter = "LEE_SANDBOX_CLAUDE_SETTINGS"

// RenderClaudeSettingsScript is the root script that writes settings.json
// into the workspace account's ~/.claude.
func RenderClaudeSettingsScript(settingsJSON string) (string, error) {
	if strings.TrimSpace(settingsJSON) == "" {
		return "", errors.New("sbx: settings_json is empty")
	}
	if strings.Contains(settingsJSON, claudeSettingsDelimiter) {
		return "", errors.New("sbx: settings_json collides with the heredoc delimiter")
	}
	t := template.Must(template.New("claude-settings").Parse(claudeSettingsTemplate))
	var b strings.Builder
	if err := t.Execute(&b, map[string]string{"User": WorkspaceUser, "SettingsJSON": strings.TrimRight(settingsJSON, "\n")}); err != nil {
		return "", err
	}
	return b.String(), nil
}

// InstallClaudeSettings writes the sandbox's settings.json into the guest as
// the workspace user: ~/.claude/settings.json, owned by the account, mode
// 0600. The distribution must be running.
func (r *Runtime) InstallClaudeSettings(sb *Sandbox) error {
	config, err := sb.ClaudeConfig()
	if err != nil {
		return err
	}
	script, err := RenderClaudeSettingsScript(config.SettingsJSON)
	if err != nil {
		return err
	}
	if out, err := wsl2.RunAsRoot(sb.DistroName(), script); err != nil {
		return fmt.Errorf("sbx: install claude settings: %v: %s", err, strings.TrimSpace(out))
	}
	return nil
}

// ClaudeProxyProfileScript renders the profile.d file that points the Claude
// Code CLI at the sandbox proxy. Claude Code and Node honour HTTP(S)_PROXY and
// NO_PROXY only; they cannot use a SOCKS proxy with credentials, so the guest
// needs a plain HTTP proxy on its loopback and the variables name that one.
// An empty proxyURL renders nothing: the guest then reaches the network
// transparently, as Code Sandbox's guest does through its tun interface, and
// no proxy variables are set.
func ClaudeProxyProfileScript(proxyURL string) string {
	proxyURL = strings.TrimSpace(proxyURL)
	if proxyURL == "" {
		return ""
	}
	q := wsl2.ShellQuote(proxyURL)
	noProxy := "localhost,127.0.0.1,::1"
	var b strings.Builder
	fmt.Fprintf(&b, "# Lee Sandbox: network path of the Claude Code CLI.\n")
	for _, name := range []string{"HTTPS_PROXY", "HTTP_PROXY", "https_proxy", "http_proxy"} {
		fmt.Fprintf(&b, "export %s=%s\n", name, q)
	}
	for _, name := range []string{"NO_PROXY", "no_proxy"} {
		fmt.Fprintf(&b, "export %s=%s\n", name, noProxy)
	}
	return b.String()
}

// InstallClaudeProxyEnv writes the proxy profile into the guest and makes the
// workspace account's login shell source it, so the CLI reaches the network
// through the sandbox proxy. It does nothing when proxyURL is empty.
func (r *Runtime) InstallClaudeProxyEnv(sb *Sandbox, proxyURL string) error {
	body := ClaudeProxyProfileScript(proxyURL)
	if body == "" {
		return nil
	}
	script := fmt.Sprintf("set -euo pipefail\ninstall -d -m 0755 /etc/profile.d\ncat >%s <<'LEE_SANDBOX_CLAUDE_PROXY'\n%sLEE_SANDBOX_CLAUDE_PROXY\nchmod 0644 %s\n", ClaudeProxyProfile, body, ClaudeProxyProfile)
	if out, err := wsl2.RunAsRoot(sb.DistroName(), script); err != nil {
		return fmt.Errorf("sbx: install claude proxy env: %v: %s", err, strings.TrimSpace(out))
	}
	return nil
}

// Claude returns the command that starts Claude Code interactively inside the
// distribution, in /workspace, with the caller's terminal. The CLI runs in a
// login shell so that the account's profile (and the proxy profile, when one
// is installed) applies to it. Extra arguments go to the CLI.
func (r *Runtime) Claude(sb *Sandbox, args ...string) *exec.Cmd {
	return r.claudeCommand(sb, ClaudeBinary, args)
}

// ClaudeLogin returns the command that opens Claude Code's interactive login
// inside the distribution. Code Sandbox has no login or doctor flow of its
// own; its isolated mode injects credentials and never shows the login. This
// is the CLI's own `claude auth login`, run the same way as Claude.
func (r *Runtime) ClaudeLogin(sb *Sandbox) *exec.Cmd {
	return r.Claude(sb, "auth", "login")
}

// ClaudeDoctor returns the command that runs the CLI's own `claude doctor`
// inside the distribution, for diagnosing an installation.
func (r *Runtime) ClaudeDoctor(sb *Sandbox) *exec.Cmd {
	return r.Claude(sb, "doctor")
}

// claudeCommand builds the wsl.exe process. Every word of the shell line is
// quoted for POSIX: wsl.exe hands the tail of its command line to a Linux
// shell, which reads it once more before bash -lc does.
func (r *Runtime) claudeCommand(sb *Sandbox, binary string, args []string) *exec.Cmd {
	line := "exec " + wsl2.ShellQuote(binary)
	for _, a := range args {
		line += " " + wsl2.ShellQuote(a)
	}
	cmd, _ := wsl2.StdioCommand("-d", sb.DistroName(), "--cd", ClaudeWorkDir, "--", "bash", "-lc", line)
	return cmd
}

package sbx

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/leevir7777/Lee-sandbox/internal/sbxguest"
	"github.com/leevir7777/Lee-sandbox/internal/wsl2"
)

// Where the guest agent lives inside a sandbox's distribution, mirroring Code
// Sandbox's /usr/local/libexec/code-sandbox/guestd, its unit and its
// /run/code-sandbox/guest-runtime/config.json.
const (
	GuestAgentInstallPath  = "/usr/local/libexec/lee-sandbox/guestd"
	GuestAgentUnitName     = "lee-sandbox-guestd.service"
	GuestAgentUnitPath     = "/etc/systemd/system/" + GuestAgentUnitName
	GuestRuntimeDir        = "/run/lee-sandbox/guest-runtime"
	GuestRuntimeConfigPath = GuestRuntimeDir + "/config.json"
)

// GuestAgentUnit is the systemd unit of the guest agent, the same text as
// scripts/sbx-guestd.service: Code Sandbox's unit with our paths. It only
// starts once the host has written the runtime configuration.
const GuestAgentUnit = `[Unit]
Description=Lee Sandbox Guest Runtime
Wants=network-online.target
After=network-online.target
ConditionPathExists=/run/lee-sandbox/guest-runtime/config.json

[Service]
Type=simple
User=root
Group=root
UMask=0077
StateDirectory=lee-sandbox/guest-runtime
StateDirectoryMode=0700
ExecStartPre=/usr/local/libexec/lee-sandbox/guestd firewall-sync --config /run/lee-sandbox/guest-runtime/config.json
ExecStart=/usr/local/libexec/lee-sandbox/guestd daemon --config /run/lee-sandbox/guest-runtime/config.json
ExecStopPost=/usr/local/libexec/lee-sandbox/guestd firewall-clear
Restart=on-failure
RestartSec=2s
TimeoutStopSec=30s

[Install]
WantedBy=multi-user.target
`

// GuestAgentPath is where the compiled guest agent is kept on the host.
func (p Paths) GuestAgentPath() string {
	return filepath.Join(p.Local, "host-tools", "guestd", "guestd-linux-amd64")
}

// GuestAgent locates the compiled guest agent: LEE_SANDBOX_GUESTD names it
// explicitly, then the copy under host-tools is used, and when there is none it
// is cross-compiled from this repository into host-tools.
func (p Paths) GuestAgent() (string, error) {
	if v := strings.TrimSpace(os.Getenv("LEE_SANDBOX_GUESTD")); v != "" {
		if _, err := os.Stat(v); err != nil {
			return "", fmt.Errorf("sbx: LEE_SANDBOX_GUESTD: %w", err)
		}
		return v, nil
	}
	path := p.GuestAgentPath()
	if _, err := os.Stat(path); err == nil {
		return path, nil
	}
	if err := buildGuestAgent(p); err != nil {
		return "", err
	}
	return path, nil
}

// buildGuestAgent cross-compiles cmd/sbx-guestd for the guest (Linux, amd64,
// no cgo) into host-tools. It needs the go toolchain and this repository's
// source on the host; a release build ships the file instead.
func buildGuestAgent(p Paths) error {
	root, err := sourceRoot()
	if err != nil {
		return err
	}
	goTool, err := exec.LookPath("go")
	if err != nil {
		return fmt.Errorf("sbx: guest agent %s is missing and there is no go toolchain to build it; set LEE_SANDBOX_GUESTD: %w", p.GuestAgentPath(), err)
	}
	path := p.GuestAgentPath()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	cmd := exec.Command(goTool, "build", "-trimpath", "-ldflags", "-s -w", "-o", path, "./cmd/sbx-guestd")
	cmd.Dir = root
	cmd.Env = append(os.Environ(), "GOOS=linux", "GOARCH=amd64", "CGO_ENABLED=0")
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("sbx: build guest agent: %v: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// sourceRoot finds this repository's root: LEE_SANDBOX_SOURCE, the directory
// this file was compiled from, or the working directory.
func sourceRoot() (string, error) {
	if v := strings.TrimSpace(os.Getenv("LEE_SANDBOX_SOURCE")); v != "" {
		return v, nil
	}
	var candidates []string
	if _, file, _, ok := runtime.Caller(0); ok {
		candidates = append(candidates, filepath.Join(filepath.Dir(file), "..", ".."))
	}
	if cwd, err := os.Getwd(); err == nil {
		candidates = append(candidates, cwd)
	}
	for _, dir := range candidates {
		data, err := os.ReadFile(filepath.Join(dir, "go.mod"))
		if err == nil && strings.Contains(string(data), "module github.com/leevir7777/Lee-sandbox") {
			return dir, nil
		}
	}
	return "", errors.New("sbx: cannot find the Lee-sandbox source to build the guest agent; set LEE_SANDBOX_SOURCE or LEE_SANDBOX_GUESTD")
}

// InstallGuestAgent copies the compiled agent into the distribution at
// /usr/local/libexec/lee-sandbox/guestd (mode 0755) and writes its systemd unit.
// The binary travels base64-encoded on the script's standard input through
// wsl.exe; it is only copied when the installed copy differs, which Code
// Sandbox records as already_present. The unit is not started here: it starts
// once the runtime configuration exists.
func (r *Runtime) InstallGuestAgent(sb *Sandbox) error {
	path, err := r.Paths.GuestAgent()
	if err != nil {
		return err
	}
	bin, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("sbx: read guest agent: %w", err)
	}
	sum := sha256.Sum256(bin)
	script := renderGuestAgentInstall(bin, hex.EncodeToString(sum[:]))
	if out, err := wsl2.RunAsRoot(sb.DistroName(), script); err != nil {
		return fmt.Errorf("sbx: install guest agent: %v: %s", err, strings.TrimSpace(out))
	}
	return nil
}

// renderGuestAgentInstall is the root script that installs the agent and its
// unit. Values are hex or constants and need no quoting.
func renderGuestAgentInstall(bin []byte, sha256Hex string) string {
	var b strings.Builder
	b.WriteString("set -euo pipefail\n")
	b.WriteString("install -d -m 0755 /usr/local/libexec/lee-sandbox\n")
	fmt.Fprintf(&b, "if [ \"$(sha256sum %s 2>/dev/null | cut -d' ' -f1)\" != '%s' ]; then\n", GuestAgentInstallPath, sha256Hex)
	fmt.Fprintf(&b, "base64 -d >%s <<'LEE_SANDBOX_GUESTD'\n", GuestAgentInstallPath)
	b.WriteString(base64.StdEncoding.EncodeToString(bin))
	b.WriteString("\nLEE_SANDBOX_GUESTD\n")
	fmt.Fprintf(&b, "chmod 0755 %s\nfi\n", GuestAgentInstallPath)
	fmt.Fprintf(&b, "cat >%s <<'LEE_SANDBOX_UNIT'\n%sLEE_SANDBOX_UNIT\n", GuestAgentUnitPath, GuestAgentUnit)
	fmt.Fprintf(&b, "chmod 0644 %s\nsystemctl daemon-reload\n", GuestAgentUnitPath)
	return b.String()
}

// GuestHostAddress returns the address through which the guest reaches the
// Windows host, where the sandbox's sing-box listens. It is Code Sandbox's
// rule: the guest reports its networking mode and default gateway, and the
// Windows side decides. In WSL's NAT mode the default gateway is the host's
// own vEthernet address, so that is used; in mirrored mode the gateway is the
// physical router and the host is reached on loopback. The guest reports
// nothing when no default route exists, and loopback is the fallback.
func (r *Runtime) GuestHostAddress(sb *Sandbox) (string, error) {
	out, err := wsl2.RunAsRoot(sb.DistroName(), guestNetworkProbe)
	if err != nil {
		return "", fmt.Errorf("sbx: probe guest network: %v: %s", err, strings.TrimSpace(out))
	}
	mode, gateway := parseNetworkProbe(out)
	if mode == "mirrored" || gateway == "" {
		return "127.0.0.1", nil
	}
	if ip := net.ParseIP(gateway); ip == nil {
		return "127.0.0.1", nil
	}
	return gateway, nil
}

// guestNetworkProbe is Code Sandbox's probe: the networking mode when wslinfo
// exists, and the first default route's gateway.
const guestNetworkProbe = `mode="$(if command -v wslinfo >/dev/null 2>&1; then wslinfo --networking-mode 2>/dev/null | tr -d '\r\n' | head -c 64; fi)"
gateway="$(ip -4 route show default 2>/dev/null | awk 'NR == 1 && $1 == "default" && $2 == "via" { print $3; exit }' | head -c 64 || true)"
printf 'mode=%s\ngateway=%s\n' "$mode" "$gateway"
`

// parseNetworkProbe reads the mode= and gateway= lines of the probe.
func parseNetworkProbe(out string) (mode, gateway string) {
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(line, "mode="):
			mode = strings.TrimPrefix(line, "mode=")
		case strings.HasPrefix(line, "gateway="):
			gateway = strings.TrimPrefix(line, "gateway=")
		}
	}
	return mode, gateway
}

// NewGuestConfig is the runtime configuration of a sandbox: its identity, and
// the host proxy endpoint the guest is allowed to reach with the credentials
// of the vm-socks-in inbound. host is GuestHostAddress's result.
func NewGuestConfig(sb *Sandbox, ports Ports, host string) sbxguest.Config {
	user, password := vmSocksCredential(sb)
	return sbxguest.Config{
		SchemaVersion:  sbxguest.SchemaVersion,
		SandboxID:      sb.ID,
		Hostname:       hostnameFor(sb),
		WorkspaceUser:  WorkspaceUser,
		StateDirectory: sbxguest.DefaultStateDir,
		Timezone:       sb.Timezone,
		Locale:         sb.Locale,
		ProxyHost:      host,
		ProxyPort:      ports.VMSocks,
		ProxyUsername:  user,
		ProxyPassword:  password,
	}
}

// WriteGuestRuntimeConfig writes cfg as config.json into
// /run/lee-sandbox/guest-runtime (directory 0700, file 0600), the file the unit
// is conditioned on.
func (r *Runtime) WriteGuestRuntimeConfig(sb *Sandbox, cfg sbxguest.Config) error {
	if err := cfg.Validate(); err != nil {
		return err
	}
	data, err := cfg.JSON()
	if err != nil {
		return err
	}
	var b strings.Builder
	b.WriteString("set -euo pipefail\numask 077\n")
	fmt.Fprintf(&b, "install -d -m 0700 -o root -g root %s\n", GuestRuntimeDir)
	fmt.Fprintf(&b, "cat >%s <<'LEE_SANDBOX_CONFIG'\n%sLEE_SANDBOX_CONFIG\n", GuestRuntimeConfigPath, data)
	fmt.Fprintf(&b, "chmod 0600 %s\n", GuestRuntimeConfigPath)
	return r.rootScript(sb, "write guest runtime config", b.String())
}

// StartGuestAgent enables and restarts the agent's unit and waits until its
// state file reports a running agent of this boot. Units are managed as
// root: the workspace account cannot enable or restart them.
func (r *Runtime) StartGuestAgent(sb *Sandbox) error {
	if out, err := wsl2.RunAsRoot(sb.DistroName(), "systemctl enable "+GuestAgentUnitName); err != nil {
		return fmt.Errorf("sbx: enable guest agent: %v: %s", err, strings.TrimSpace(out))
	}
	if out, err := wsl2.RunAsRoot(sb.DistroName(), "systemctl restart "+GuestAgentUnitName); err != nil {
		return fmt.Errorf("sbx: start guest agent: %v: %s", err, strings.TrimSpace(out))
	}
	return r.WaitGuestAgent(sb, 30*time.Second)
}

// WaitGuestAgent waits until the agent's state file reports a running agent.
// A timeout names the last thing that was wrong, so that a failed start can
// be told apart from an agent that is up but reports another state.
func (r *Runtime) WaitGuestAgent(sb *Sandbox, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	var last string
	for {
		state, err := r.GuestAgentState(sb)
		switch {
		case err == nil && state.State == sbxguest.StateRunning:
			return nil
		case err != nil:
			last = err.Error()
		default:
			last = fmt.Sprintf("agent reports %s, firewall %s", state.State, state.Firewall)
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("sbx: guest agent did not come up in %s: %s", sb.DistroName(), last)
		}
		time.Sleep(500 * time.Millisecond)
	}
}

// GuestAgentState reads the agent's state file from the distribution. The
// file lives in the state directory of the runtime configuration actually
// written for this sandbox, which systemd's StateDirectory provides.
func (r *Runtime) GuestAgentState(sb *Sandbox) (sbxguest.State, error) {
	out, err := wsl2.RunAsRoot(sb.DistroName(), "cat "+GuestRuntimeConfigPath)
	if err != nil {
		return sbxguest.State{}, fmt.Errorf("sbx: read guest agent config: %v: %s", err, strings.TrimSpace(out))
	}
	cfg, err := sbxguest.ParseConfig([]byte(out))
	if err != nil {
		return sbxguest.State{}, fmt.Errorf("sbx: parse guest agent config: %w", err)
	}
	out, err = wsl2.RunAsRoot(sb.DistroName(), "cat "+sbxguest.StatePath(cfg))
	if err != nil {
		return sbxguest.State{}, fmt.Errorf("sbx: read guest agent state: %v: %s", err, strings.TrimSpace(out))
	}
	return sbxguest.ParseState([]byte(out))
}

// EnsureGuestAgent brings the agent of a sandbox up to date and starts it: it
// installs the binary and unit, resolves the host address, writes the runtime
// configuration and restarts the unit. It is called when a sandbox starts.
func (r *Runtime) EnsureGuestAgent(sb *Sandbox) error {
	ports, err := r.Paths.LoadPorts(sb.ID)
	if err != nil {
		return err
	}
	if err := r.InstallGuestAgent(sb); err != nil {
		return err
	}
	host, err := r.GuestHostAddress(sb)
	if err != nil {
		return err
	}
	if err := r.WriteGuestRuntimeConfig(sb, NewGuestConfig(sb, ports, host)); err != nil {
		return err
	}
	return r.StartGuestAgent(sb)
}

// StopGuestAgent stops and removes the agent of a sandbox: its unit, the
// runtime configuration and the binary. A distribution that is not running
// is left alone, as unregistering it removes everything anyway.
func (r *Runtime) StopGuestAgent(sb *Sandbox) error {
	if !r.Running(sb) {
		return nil
	}
	return r.rootScript(sb, "remove guest agent", renderGuestAgentRemove())
}

// renderGuestAgentRemove is the root script that stops and removes the agent.
func renderGuestAgentRemove() string {
	var b strings.Builder
	b.WriteString("set -u\n")
	fmt.Fprintf(&b, "systemctl disable --now %s >/dev/null 2>&1 || true\n", GuestAgentUnitName)
	fmt.Fprintf(&b, "rm -f %s %s %s\n", GuestAgentUnitPath, GuestRuntimeConfigPath, GuestAgentInstallPath)
	fmt.Fprintf(&b, "rmdir %s 2>/dev/null || true\n", GuestRuntimeDir)
	b.WriteString("systemctl daemon-reload 2>/dev/null || true\n")
	return b.String()
}

// rootScript runs a shell script as root in the sandbox's distribution and
// wraps a failure in what was being done.
func (r *Runtime) rootScript(sb *Sandbox, what, script string) error {
	out, err := wsl2.RunAsRoot(sb.DistroName(), script)
	if err != nil {
		return fmt.Errorf("sbx: %s: %v: %s", what, err, strings.TrimSpace(out))
	}
	return nil
}

package sbx

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"text/template"
	"time"

	"github.com/leevir7777/Lee-sandbox/internal/wsl2"
)

// WorkspaceUser is the account the guest is entered as and sshd admits.
const WorkspaceUser = "workspace"

// Runtime manages the WSL2 distribution of a sandbox. Code Sandbox keeps one
// distribution per sandbox, imported straight from the rootfs tar; nothing
// else stands between the host program and the guest.
type Runtime struct {
	Paths Paths
}

// NewRuntime returns the WSL2 runtime. It fails on a host that cannot run a
// distribution at all: no wsl.exe, or no WSL2 kernel and compute service.
func NewRuntime(p Paths) (*Runtime, error) {
	if !wsl2.Available() {
		return nil, wsl2.ErrUnavailable
	}
	return &Runtime{Paths: p}, nil
}

// Running reports whether the sandbox's distribution is up.
func (r *Runtime) Running(sb *Sandbox) bool {
	ok, err := wsl2.IsRunning(sb.DistroName())
	return err == nil && ok
}

// Registered reports whether the sandbox's distribution exists.
func (r *Runtime) Registered(sb *Sandbox) bool {
	ok, err := wsl2.InstalledDistro(sb.DistroName())
	return err == nil && ok
}

// Create imports the sandbox's distribution from the rootfs tar and
// provisions it: hostname, the workspace account and its passwords, and an
// sshd that listens on the sandbox's own port.
func (r *Runtime) Create(ctx context.Context, sb *Sandbox, ports Ports, log io.Writer) error {
	rootfs, err := r.Paths.Rootfs()
	if err != nil {
		return fmt.Errorf("sbx: no rootfs under %s: %w", r.Paths.RootfsDir(), err)
	}
	distro := sb.DistroName()
	if ok, _ := wsl2.InstalledDistro(distro); ok {
		return fmt.Errorf("sbx: distribution %s is already registered", distro)
	}
	installDir := filepath.Join(r.Paths.RuntimeDir(sb.ID), "wsl-instances", "instance-0")
	fmt.Fprintf(log, "importing %s from %s\n", distro, filepath.Base(rootfs))
	if out, err := wsl2.Import(distro, installDir, rootfs); err != nil {
		return fmt.Errorf("sbx: import distribution: %v: %s", err, strings.TrimSpace(out))
	}
	if err := r.waitSystemd(ctx, sb); err != nil {
		return err
	}
	return r.provision(ctx, sb, ports, log)
}

// waitSystemd boots the distribution and waits for systemd to be its service
// manager. Services are enabled and restarted through it.
func (r *Runtime) waitSystemd(ctx context.Context, sb *Sandbox) error {
	distro := sb.DistroName()
	deadline := time.Now().Add(90 * time.Second)
	for {
		if out, err := wsl2.DistroCommand(distro, "sh", "-c", wsl2.SystemdReadyProbe); err == nil && strings.TrimSpace(out) == "" {
			return nil
		}
		if ctx.Err() != nil || time.Now().After(deadline) {
			return fmt.Errorf("sbx: systemd did not come up in %s", distro)
		}
		time.Sleep(time.Second)
	}
}

// provisionTemplate turns a freshly imported rootfs into this sandbox's
// guest: systemd with the workspace account as default, a stable host name,
// passwordless sudo, the two account passwords, and sshd on the sandbox's own
// port. The values are hex or host names, so they need no shell quoting.
const provisionTemplate = `set -euo pipefail
cat >/etc/wsl.conf <<'EOF'
[boot]
systemd=true

[user]
default={{.User}}

[network]
hostname={{.Hostname}}
EOF
echo {{.Hostname}} >/etc/hostname
hostname {{.Hostname}} 2>/dev/null || true
id {{.User}} >/dev/null 2>&1 || useradd -m -s /bin/bash {{.User}}
printf '%s ALL=(ALL) NOPASSWD:ALL\n' {{.User}} >/etc/sudoers.d/{{.User}}
chmod 440 /etc/sudoers.d/{{.User}}
printf 'root:{{.RootPassword}}\n' | chpasswd
printf '{{.User}}:{{.WorkspacePassword}}\n' | chpasswd
mkdir -p /workspace /etc/systemd/system/ssh.socket.d
chown {{.User}}:{{.User}} /workspace
printf '[Socket]\nListenStream=\nListenStream=0.0.0.0:{{.SSHPort}}\nListenStream=[::]:{{.SSHPort}}\n' >/etc/systemd/system/ssh.socket.d/sandbox.conf
ssh-keygen -A >/dev/null 2>&1 || true
systemctl daemon-reload
systemctl restart ssh.socket 2>/dev/null || systemctl restart ssh 2>/dev/null || true
`

func renderProvision(hostname, rootPassword, workspacePassword string, sshPort int) string {
	t := template.Must(template.New("provision").Parse(provisionTemplate))
	var b strings.Builder
	t.Execute(&b, map[string]any{
		"User": WorkspaceUser, "Hostname": hostname, "RootPassword": rootPassword,
		"WorkspacePassword": workspacePassword, "SSHPort": sshPort,
	})
	return b.String()
}

func (r *Runtime) provision(ctx context.Context, sb *Sandbox, ports Ports, log io.Writer) error {
	script := renderProvision(hostnameFor(sb), sb.RootPassword, sb.WorkspacePassword, ports.SSH)
	if out, err := wsl2.RunAsRoot(sb.DistroName(), script); err != nil {
		return fmt.Errorf("sbx: provision guest: %v: %s", err, strings.TrimSpace(out))
	}
	fmt.Fprintf(log, "guest provisioned: user %s, ssh on port %d\n", WorkspaceUser, ports.SSH)
	return nil
}

// hostnameFor is the guest's host name: the sandbox name when it is plain,
// otherwise its id.
func hostnameFor(sb *Sandbox) string {
	if len(sb.Name) <= 63 && isHostname(sb.Name) {
		return sb.Name
	}
	return "sbx-" + strings.TrimPrefix(sb.ID, "sbx_")
}

func isHostname(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-':
		default:
			return false
		}
	}
	return true
}

// Start brings the sandbox up: it keeps a session open on the distribution
// so that WSL does not stop it while idle, waits for systemd, and makes sure
// sshd answers on the sandbox's port.
func (r *Runtime) Start(ctx context.Context, sb *Sandbox, log io.Writer) error {
	if !r.Registered(sb) {
		return fmt.Errorf("sbx: sandbox %s has no distribution; create it again", sb.Name)
	}
	distro := sb.DistroName()
	if !r.Running(sb) {
		if err := r.hold(sb); err != nil {
			return err
		}
	}
	if err := r.waitSystemd(ctx, sb); err != nil {
		return err
	}
	ports, err := r.Paths.LoadPorts(sb.ID)
	if err != nil {
		return err
	}
	if out, err := wsl2.RunAsRoot(distro, "systemctl restart ssh.socket 2>/dev/null || systemctl restart ssh"); err != nil {
		return fmt.Errorf("sbx: start sshd: %v: %s", err, strings.TrimSpace(out))
	}
	deadline := time.Now().Add(30 * time.Second)
	for {
		if portsOpen(ports.SSH) {
			return nil
		}
		if ctx.Err() != nil || time.Now().After(deadline) {
			return fmt.Errorf("sbx: sshd did not answer on port %d", ports.SSH)
		}
		time.Sleep(500 * time.Millisecond)
	}
}

// hold starts a detached session on the distribution. WSL stops a
// distribution some seconds after its last session ends; an idle sleep in a
// session of its own keeps the guest running until it is stopped.
func (r *Runtime) hold(sb *Sandbox) error {
	distro := sb.DistroName()
	cmd, err := wsl2.NewCommand("-d", distro, "-u", "root", "--", "sleep", "infinity")
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("sbx: start distribution %s: %w", distro, err)
	}
	pidFile := filepath.Join(r.Paths.RuntimeDir(sb.ID), "hold.pid")
	os.MkdirAll(filepath.Dir(pidFile), 0o755)
	os.WriteFile(pidFile, []byte(fmt.Sprint(cmd.Process.Pid)), 0o644)
	return cmd.Process.Release()
}

// Stop terminates the sandbox's distribution. The hold session ends with it.
func (r *Runtime) Stop(sb *Sandbox) error {
	if !r.Running(sb) {
		return nil
	}
	if out, err := wsl2.Terminate(sb.DistroName()); err != nil {
		return fmt.Errorf("sbx: stop distribution: %v: %s", err, strings.TrimSpace(out))
	}
	os.Remove(filepath.Join(r.Paths.RuntimeDir(sb.ID), "hold.pid"))
	return nil
}

// Delete unregisters the sandbox's distribution and removes its files.
func (r *Runtime) Delete(sb *Sandbox) error {
	distro := sb.DistroName()
	if ok, _ := wsl2.InstalledDistro(distro); ok {
		wsl2.Terminate(distro)
		if out, err := wsl2.Unregister(distro); err != nil {
			return fmt.Errorf("sbx: unregister distribution: %v: %s", err, strings.TrimSpace(out))
		}
	}
	var first error
	for _, dir := range []string{r.Paths.RuntimeDir(sb.ID), r.Paths.BrowserDir(sb.ID), r.Paths.PersistentDir(sb.ID), filepath.Join(r.Paths.SSHAccessDir(), sb.ID)} {
		if err := os.RemoveAll(dir); err != nil && first == nil {
			first = err
		}
	}
	return first
}

// HostKey returns the guest's public host key, as sshd presents it.
func (r *Runtime) HostKey(sb *Sandbox) (string, error) {
	out, err := wsl2.DistroCommand(sb.DistroName(), "cat", "/etc/ssh/ssh_host_ed25519_key.pub")
	if err != nil {
		return "", fmt.Errorf("sbx: read host key: %v: %s", err, strings.TrimSpace(out))
	}
	return strings.TrimSpace(out), nil
}

// Exec runs a command in the guest as the workspace user and returns its
// output. It is how the guest is inspected without going through SSH.
func (r *Runtime) Exec(sb *Sandbox, args ...string) (string, error) {
	return wsl2.RunCommandOutput(wsl2.Exec(sb.DistroName(), args...)...)
}

// RootExec runs a shell script in the guest as root.
func (r *Runtime) RootExec(sb *Sandbox, script string) (string, error) {
	return wsl2.RunAsRoot(sb.DistroName(), script)
}

// Shell returns the command that opens an interactive shell in the sandbox,
// with the caller's terminal.
func (r *Runtime) Shell(sb *Sandbox) *exec.Cmd {
	cmd, _ := wsl2.StdioCommand("-d", sb.DistroName(), "--cd", "~")
	return cmd
}

// SSH returns the command that enters the sandbox over SSH, with the caller's
// terminal. access is the record written when the sandbox was started.
func (r *Runtime) SSH(access SSHAccessConfig) *exec.Cmd {
	return exec.Command("ssh", "-F", access.Config, access.Alias)
}

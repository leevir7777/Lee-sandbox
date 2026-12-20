package wsl2

import "strings"

// BootstrapScript renders the provisioning script run inside a freshly
// imported distribution, mirroring what Code Sandbox's prebaked image
// carries (etc/wsl.conf, etc/hostname, etc/machine-id): systemd as the
// service manager, a stable hostname and machine-id, and the workspace and
// product directories. The placeholders are filled by BootstrapParams.
//
// The wsl.conf is the one Code Sandbox 0.4.14 ships: systemd on, so guest
// services run as units, and no GUI applications forwarded to the host.
// There is no display server in the guest: the browser is the host's.
//
// The hostname is fixed in wsl.conf: WSL otherwise names a distribution
// after the Windows host on every start, whatever /etc/hostname says.
const BootstrapScript = `set -euo pipefail
cat >/etc/wsl.conf <<'EOF'
[boot]
systemd=true

[user]
default={{.WorkspaceUser}}

[network]
hostname={{.Hostname}}
EOF
echo {{.Hostname}} >/etc/hostname
hostname {{.Hostname}} 2>/dev/null || true
printf '%s\n' {{.MachineID}} >/etc/machine-id
install -d -m 0755 /var/lib/dbus
printf '%s\n' {{.MachineID}} >/var/lib/dbus/machine-id
mkdir -p /workspace /opt/lee-sandbox
`

// BootstrapParams carries the per-sandbox values substituted into
// BootstrapScript. WorkspaceUser is the account wsl.exe enters by default.
type BootstrapParams struct {
	Hostname      string
	MachineID     string
	WorkspaceUser string
}

// RenderBootstrap substitutes the template placeholders with shell-quoted
// parameter values, producing a ready-to-run first-boot script. The account
// name is written into a configuration file, so it must be a plain one.
func RenderBootstrap(p BootstrapParams) string {
	user := p.WorkspaceUser
	if !isPlainAccount(user) {
		user = DefaultWorkspaceUser
	}
	script := BootstrapScript
	script = strings.ReplaceAll(script, "{{.Hostname}}", ShellQuote(p.Hostname))
	script = strings.ReplaceAll(script, "{{.MachineID}}", ShellQuote(p.MachineID))
	script = strings.ReplaceAll(script, "{{.WorkspaceUser}}", user)
	return script
}

// isPlainAccount reports whether s can be written as a user name without
// quoting: letters, digits, a hyphen or an underscore, starting with a
// letter.
func isPlainAccount(s string) bool {
	if s == "" {
		return false
	}
	for i, r := range s {
		letter := r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z'
		switch {
		case letter:
		case i > 0 && (r >= '0' && r <= '9' || r == '-' || r == '_'):
		default:
			return false
		}
	}
	return true
}

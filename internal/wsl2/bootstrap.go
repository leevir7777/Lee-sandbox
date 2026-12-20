package wsl2

import "strings"

// BootstrapScript renders the first-boot provisioning script run inside a
// freshly imported distribution, mirroring Code Sandbox's guest bootstrap
// (wsl.conf, hostname, machine-id, workspace layout, root lockdown). The
// placeholders are filled by BootstrapParams.
//
// Code Sandbox writes guiApplications=false, a stable hostname, and a stable
// machine-id, creates /workspace and /opt/code-sandbox, and locks the root
// account. Lee Sandbox keeps the same layout under its own product path.
const BootstrapScript = `set -euo pipefail
cat >/etc/wsl.conf <<'EOF'
[general]
guiApplications=false
EOF
echo {{.Hostname}} >/etc/hostname
printf '%s\n' {{.MachineID}} >/etc/machine-id
install -d -m 0755 /var/lib/dbus
printf '%s\n' {{.MachineID}} >/var/lib/dbus/machine-id
mkdir -p /workspace /opt/lee-sandbox
usermod -p '*' root
`

// BootstrapParams carries the per-sandbox values substituted into
// BootstrapScript.
type BootstrapParams struct {
	Hostname  string
	MachineID string
}

// RenderBootstrap substitutes the template placeholders with shell-quoted
// parameter values, producing a ready-to-run first-boot script.
func RenderBootstrap(p BootstrapParams) string {
	script := BootstrapScript
	script = strings.ReplaceAll(script, "{{.Hostname}}", ShellQuote(p.Hostname))
	script = strings.ReplaceAll(script, "{{.MachineID}}", ShellQuote(p.MachineID))
	return script
}

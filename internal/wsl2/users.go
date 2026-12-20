package wsl2

import "strings"

// WorkspaceUserScript provisions the low-privilege workspace user and the
// even lower-privilege sandbox user, mirroring Code Sandbox's user model:
// workspace(uid 1000, home /workspace) is the working account, and a second
// account holds the sandbox role. Lee Sandbox maps these onto its own
// guest accounts (cage / cage-browser by default) so the guest script
// ecosystem keeps working unchanged.
const WorkspaceUserScript = `set -euo pipefail
if ! id -u {{.WorkspaceUser}} >/dev/null 2>&1; then
  existing_user="$(getent passwd 1000 | cut -d: -f1 || true)"
  if [ -n "$existing_user" ]; then
    usermod --login {{.WorkspaceUser}} --home /workspace --shell /bin/bash "$existing_user"
  else
    useradd --uid 1000 --create-home --home-dir /workspace --shell /bin/bash {{.WorkspaceUser}}
  fi
fi
workspace_home="$(getent passwd {{.WorkspaceUser}} | cut -d: -f6)"
workspace_shell="$(getent passwd {{.WorkspaceUser}} | cut -d: -f7)"
if [ "$workspace_home" != "/workspace" ] || [ "$workspace_shell" != "/bin/bash" ]; then
  usermod --home /workspace --shell /bin/bash {{.WorkspaceUser}}
fi
if ! id -u {{.SandboxUser}} >/dev/null 2>&1; then
  useradd --uid 1002 --create-home --home-dir /home/{{.SandboxUser}} --shell /bin/bash {{.SandboxUser}}
fi
`

// WorkspaceUserParams names the two guest accounts to provision.
type WorkspaceUserParams struct {
	WorkspaceUser string
	SandboxUser   string
}

// RenderWorkspaceUser substitutes the account names into WorkspaceUserScript.
func RenderWorkspaceUser(p WorkspaceUserParams) string {
	script := WorkspaceUserScript
	script = strings.ReplaceAll(script, "{{.WorkspaceUser}}", ShellQuote(p.WorkspaceUser))
	script = strings.ReplaceAll(script, "{{.SandboxUser}}", ShellQuote(p.SandboxUser))
	return script
}

// PersistentMountScript bind-mounts the host-side persistent source onto
// /workspace, converging the caller's mount namespace with PID 1's so
// systemd services and future commands inherit the durable workspace. This is
// Code Sandbox's immutable-image / persistent-workspace split.
const PersistentMountScript = `set -euo pipefail
persistent_source={{.Source}}
mkdir -p "$persistent_source" /workspace
if mountpoint -q /workspace; then
  current_identity="$(stat -Lc '%d:%i' /workspace 2>/dev/null || true)"
  persistent_identity="$(stat -Lc '%d:%i' "$persistent_source" 2>/dev/null || true)"
  if [ -z "$current_identity" ] || [ "$current_identity" != "$persistent_identity" ]; then umount /workspace; fi
fi
if ! mountpoint -q /workspace; then mount --bind "$persistent_source" /workspace; fi
`

// PersistentMountParams names the host-side source directory to bind onto
// /workspace.
type PersistentMountParams struct {
	Source string
}

// RenderPersistentMount substitutes the source path into PersistentMountScript.
func RenderPersistentMount(p PersistentMountParams) string {
	return strings.ReplaceAll(PersistentMountScript, "{{.Source}}", ShellQuote(p.Source))
}

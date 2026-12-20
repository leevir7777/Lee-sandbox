package wsl2

import "strings"

// DefaultWorkspaceUser is the account every distribution enters by default,
// the one Code Sandbox's image ships: uid 1000, home /workspace, and sudo
// without a password (etc/sudoers.d/code-sandbox-workspace).
const DefaultWorkspaceUser = "workspace"

// WorkspaceUserScript provisions that account. An image that already has a
// uid 1000 account (Ubuntu's "ubuntu") keeps the uid and takes the name, so
// files the image shipped under that uid stay its own.
const WorkspaceUserScript = `set -euo pipefail
workspace_user={{.WorkspaceUser}}
if ! id -u "$workspace_user" >/dev/null 2>&1; then
  existing_user="$(getent passwd 1000 | cut -d: -f1 || true)"
  if [ -n "$existing_user" ]; then
    usermod --login "$workspace_user" --home /workspace --shell /bin/bash "$existing_user"
    groupmod --new-name "$workspace_user" "$(id -gn "$existing_user" 2>/dev/null || echo "$existing_user")" 2>/dev/null || true
  else
    useradd --uid 1000 --create-home --home-dir /workspace --shell /bin/bash "$workspace_user"
  fi
fi
workspace_home="$(getent passwd "$workspace_user" | cut -d: -f6)"
workspace_shell="$(getent passwd "$workspace_user" | cut -d: -f7)"
if [ "$workspace_home" != "/workspace" ] || [ "$workspace_shell" != "/bin/bash" ]; then
  usermod --home /workspace --shell /bin/bash "$workspace_user"
fi
install -d -o "$workspace_user" -g "$(id -gn "$workspace_user")" -m 0750 /workspace
printf '%s ALL=(ALL) NOPASSWD:ALL\n' "$workspace_user" >/etc/sudoers.d/lee-sandbox-workspace
chmod 0440 /etc/sudoers.d/lee-sandbox-workspace
`

// WorkspaceUserParams names the guest account to provision.
type WorkspaceUserParams struct {
	WorkspaceUser string
}

// RenderWorkspaceUser substitutes the account name into WorkspaceUserScript.
func RenderWorkspaceUser(p WorkspaceUserParams) string {
	user := p.WorkspaceUser
	if !isPlainAccount(user) {
		user = DefaultWorkspaceUser
	}
	return strings.ReplaceAll(WorkspaceUserScript, "{{.WorkspaceUser}}", user)
}

// PersistentMountScript bind-mounts a directory onto /workspace, in PID 1's
// mount namespace (see MountNamespaceExec) so systemd services and later
// commands inherit it. This is Code Sandbox's split of an image that is
// never written and a workspace that persists.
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

// PersistentMountParams names the source directory to bind onto /workspace.
type PersistentMountParams struct {
	Source string
}

// RenderPersistentMount substitutes the source path into PersistentMountScript.
func RenderPersistentMount(p PersistentMountParams) string {
	return strings.ReplaceAll(PersistentMountScript, "{{.Source}}", ShellQuote(p.Source))
}

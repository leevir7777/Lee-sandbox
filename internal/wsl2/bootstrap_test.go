package wsl2

import (
	"strings"
	"testing"
)

func TestRenderBootstrap(t *testing.T) {
	out := RenderBootstrap(BootstrapParams{
		Hostname:      "lee-sandbox-abc",
		MachineID:     "0123456789abcdef0123456789abcdef",
		WorkspaceUser: DefaultWorkspaceUser,
	})
	// The wsl.conf Code Sandbox 0.4.14 ships: systemd on, workspace the
	// default account.
	for _, want := range []string{
		"[boot]\nsystemd=true",
		"[user]\ndefault=workspace",
		"[network]\nhostname=lee-sandbox-abc",
		"echo lee-sandbox-abc >/etc/hostname",
		"printf '%s\\n' 0123456789abcdef0123456789abcdef >/etc/machine-id",
		"/var/lib/dbus/machine-id",
		"mkdir -p /workspace /opt/lee-sandbox",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("bootstrap script missing %q\n%s", want, out)
		}
	}
	// The older guest had no systemd and forwarded no GUI: neither is
	// Code Sandbox's image, and the root account is not locked.
	for _, unwanted := range []string{"guiApplications", "usermod -p '*' root"} {
		if strings.Contains(out, unwanted) {
			t.Errorf("bootstrap script still has %q", unwanted)
		}
	}
	if strings.Contains(out, "{{") {
		t.Error("bootstrap script left a placeholder unsubstituted")
	}
}

func TestRenderBootstrapQuotesValues(t *testing.T) {
	out := RenderBootstrap(BootstrapParams{Hostname: "a b", MachineID: "x"})
	if !strings.Contains(out, "'a b'") {
		t.Errorf("hostname with space not shell-quoted:\n%s", out)
	}
}

func TestRenderBootstrapDefaultAccount(t *testing.T) {
	// The account goes into a configuration file: anything but a plain
	// name falls back to the default rather than being written there.
	for _, in := range []string{"", "a b", "workspace\nother=root", "汉字"} {
		out := RenderBootstrap(BootstrapParams{Hostname: "h", MachineID: "m", WorkspaceUser: in})
		if !strings.Contains(out, "default=workspace\n") {
			t.Errorf("WorkspaceUser %q: wsl.conf has no default account:\n%s", in, out)
		}
	}
}

func TestRenderWorkspaceUser(t *testing.T) {
	out := RenderWorkspaceUser(WorkspaceUserParams{WorkspaceUser: "workspace"})
	for _, want := range []string{
		"useradd --uid 1000 --create-home --home-dir /workspace",
		"usermod --login \"$workspace_user\"",
		"%s ALL=(ALL) NOPASSWD:ALL",
		"/etc/sudoers.d/lee-sandbox-workspace",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("workspace user script missing %q\n%s", want, out)
		}
	}
	if strings.Contains(out, "{{") {
		t.Error("workspace user script left a placeholder unsubstituted")
	}
}

func TestRenderPersistentMount(t *testing.T) {
	out := RenderPersistentMount(PersistentMountParams{Source: "/mnt/data"})
	for _, want := range []string{
		"persistent_source=/mnt/data",
		"mount --bind",
		"/workspace",
		"mountpoint -q /workspace",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("persistent mount script missing %q\n%s", want, out)
		}
	}
}

func TestDecodeOutput(t *testing.T) {
	// wsl.exe's own messages are UTF-16LE without a BOM.
	wide := []byte{'U', 0, 'b', 0, 'u', 0, 'n', 0, 't', 0, 'u', 0, '\r', 0, '\n', 0}
	if got := string(decodeOutput(wide)); got != "Ubuntu\r\n" {
		t.Errorf("UTF-16LE output decoded to %q", got)
	}
	// A command's output is left as it was.
	for _, raw := range []string{"hello\n", "caf\xc3\xa9\n", "", "中文输出\n"} {
		if got := string(decodeOutput([]byte(raw))); got != raw {
			t.Errorf("UTF-8 output %q changed to %q", raw, got)
		}
	}
}

func TestOwned(t *testing.T) {
	for name, want := range map[string]bool{
		"lee-sandbox-sbx-1":       true,
		"Lee-Sandbox-sbx-1":       true,
		"code-sandbox-sbx-65b036": false,
		"Ubuntu":                  false,
		"notlee-sandbox-x":        false,
	} {
		if got := Owned(name); got != want {
			t.Errorf("Owned(%q) = %v, want %v", name, got, want)
		}
	}
}

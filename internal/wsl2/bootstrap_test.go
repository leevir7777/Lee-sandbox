package wsl2

import (
	"strings"
	"testing"
)

func TestRenderBootstrap(t *testing.T) {
	out := RenderBootstrap(BootstrapParams{
		Hostname:  "lee-sandbox-abc",
		MachineID: "0123456789abcdef0123456789abcdef",
	})
	for _, want := range []string{
		"guiApplications=false",
		"lee-sandbox-abc",
		"0123456789abcdef0123456789abcdef",
		"mkdir -p /workspace /opt/lee-sandbox",
		"usermod -p '*' root",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("bootstrap script missing %q\n%s", want, out)
		}
	}
	if strings.Contains(out, "{{.Hostname}}") || strings.Contains(out, "{{.MachineID}}") {
		t.Error("bootstrap script left a placeholder unsubstituted")
	}
}

func TestRenderBootstrapQuotesValues(t *testing.T) {
	out := RenderBootstrap(BootstrapParams{Hostname: "a b", MachineID: "x"})
	if !strings.Contains(out, "'a b'") {
		t.Errorf("hostname with space not shell-quoted:\n%s", out)
	}
}

func TestRenderWorkspaceUser(t *testing.T) {
	out := RenderWorkspaceUser(WorkspaceUserParams{
		WorkspaceUser: "cage",
		SandboxUser:   "cage-browser",
	})
	for _, want := range []string{
		"usermod --login cage",
		"useradd --uid 1000",
		"/workspace",
		"useradd --uid 1002",
		"/home/cage-browser",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("workspace user script missing %q\n%s", want, out)
		}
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

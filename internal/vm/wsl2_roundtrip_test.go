package vm

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/leevir7777/Lee-sandbox/internal/wsl2"
)

// TestWSL2RoundTrip runs a distribution through the whole backend against
// the real wsl.exe. It needs a rootfs image, named by
// LEE_SANDBOX_WSL2_TEST_ROOTFS; without one there is nothing to import and
// the test is skipped.
func TestWSL2RoundTrip(t *testing.T) {
	image := os.Getenv("LEE_SANDBOX_WSL2_TEST_ROOTFS")
	if image == "" || !wsl2.IsWSLCommand() {
		t.Skip("set LEE_SANDBOX_WSL2_TEST_ROOTFS to a rootfs tar to run against wsl.exe")
	}
	home := t.TempDir()
	t.Setenv("LEE_SANDBOX_ROOTFS", image)
	backend, err := NewWSL2(home, home)
	if err != nil {
		t.Fatalf("NewWSL2: %v", err)
	}
	const name = "roundtrip-selftest"
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Minute)
	defer cancel()
	// Whatever an earlier run left: only this test's own distribution.
	_ = backend.Delete(ctx, name)

	var log bytes.Buffer
	if err := backend.Create(ctx, name, "", Settings{}, &log); err != nil {
		t.Fatalf("Create: %v\n%s", err, log.String())
	}
	t.Logf("create: %s", log.String())
	defer func() {
		// Only what the steps below did not remove already.
		if err := backend.Delete(ctx, name); err != nil && err != ErrNotFound {
			t.Errorf("cleanup Delete: %v", err)
		}
	}()
	inst, err := backend.Get(ctx, name)
	if err != nil {
		t.Fatalf("Get after create: %v", err)
	}
	if inst.Status != Stopped || inst.VMType != "wsl2" {
		t.Errorf("after create: %+v", inst)
	}
	if !underDir(home, inst.Dir) {
		t.Errorf("disk is not under home: %q", inst.Dir)
	}

	log.Reset()
	if err := backend.Start(ctx, name, &log); err != nil {
		t.Fatalf("Start: %v\n%s", err, log.String())
	}
	inst, err = backend.Get(ctx, name)
	if err != nil || inst.Status != Running {
		t.Fatalf("Get after start: %+v, %v", inst, err)
	}

	for _, c := range []struct {
		name, script, want string
	}{
		{"whoami", "id -un", wsl2.DefaultWorkspaceUser},
		{"systemd", "test -d /run/systemd/system && systemctl is-system-running >/dev/null 2>&1; echo systemd:$?", "systemd:0"},
		{"sudo", "sudo -n true && echo sudo:ok", "sudo:ok"},
		{"wslconf", "cat /etc/wsl.conf", "systemd=true"},
		{"hostname", "cat /etc/hostname", "lee-sandbox-" + name},
		{"machine-id", "grep -E '^[0-9a-f]{32}$' /etc/machine-id", ""},
		{"home", "echo $HOME", "/workspace"},
		{"unicode", "printf '中文'", "中文"},
		{"quoted", "printf '%s' \"a b'c\"", "a b'c"},
	} {
		var out bytes.Buffer
		code, err := backend.Shell(ctx, name, ShellOpts{Args: []string{"sh", "-c", c.script}, Stdout: &out, Stderr: &out})
		if err != nil || code != 0 {
			t.Errorf("%s: exit %d, %v: %s", c.name, code, err, out.String())
			continue
		}
		if got := strings.TrimSpace(out.String()); !strings.Contains(got, c.want) {
			t.Errorf("%s: got %q, want it to contain %q", c.name, got, c.want)
		}
	}
	// A failing command reports its status.
	var out bytes.Buffer
	if code, err := backend.Shell(ctx, name, ShellOpts{Args: []string{"sh", "-c", "exit 7"}, Stdout: &out, Stderr: &out}); err != nil || code != 7 {
		t.Errorf("exit status: got %d, %v; want 7", code, err)
	}

	list, err := backend.List(ctx)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	found := false
	for _, i := range list {
		if i.Name == "lee-sandbox-"+name {
			found = true
		}
		if !wsl2.Owned(i.Name) {
			t.Errorf("List returned a distribution that is not Lee Sandbox's: %q", i.Name)
		}
	}
	if !found {
		t.Errorf("List does not include the test distribution: %+v", list)
	}

	if err := backend.Stop(ctx, name); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	inst, err = backend.Get(ctx, name)
	if err != nil || inst.Status != Stopped {
		t.Errorf("after stop: %+v, %v", inst, err)
	}

	// A second start from stopped, and a clone.
	if err := backend.Start(ctx, name, &log); err != nil {
		t.Fatalf("Start again: %v", err)
	}
	const clone = "roundtrip-selftest-clone"
	defer backend.Delete(ctx, clone)
	if err := backend.Clone(ctx, name, clone); err != nil {
		t.Fatalf("Clone: %v", err)
	}
	if _, err := backend.Get(ctx, clone); err != nil {
		t.Errorf("Get clone: %v", err)
	}
	if err := backend.Delete(ctx, clone); err != nil {
		t.Errorf("Delete clone: %v", err)
	}
	if _, err := backend.Get(ctx, clone); err != ErrNotFound {
		t.Errorf("clone after delete: %v, want ErrNotFound", err)
	}
	if _, err := os.Stat(filepath.Join(home, "lee-sandbox-"+clone+".tar")); err == nil {
		t.Error("clone archive left behind")
	}
	if err := backend.Delete(ctx, name); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if _, err := os.Stat(filepath.Join(home, "lee-sandbox-"+name)); err == nil {
		t.Error("disk folder left behind after Delete")
	}
	// A name that is not Lee Sandbox's is never found.
	if _, err := backend.Get(ctx, "Ubuntu"); err != ErrNotFound {
		t.Errorf("Get(Ubuntu) = %v, want ErrNotFound", err)
	}
}

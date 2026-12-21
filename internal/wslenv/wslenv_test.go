package wslenv

import (
	"bufio"
	"bytes"
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/leevir7777/Lee-sandbox/internal/host"
)

func TestConfigValidate(t *testing.T) {
	good := Config{Distro: nameFor(t.TempDir()), SSHPort: 23456, Rootfs: filepath.Join(t.TempDir(), "rootfs.tar")}
	if err := good.Validate(); err != nil {
		t.Errorf("a valid record refused: %v", err)
	}
	for name, bad := range map[string]Config{
		"other product":   {Distro: "code-sandbox-sbx-1", SSHPort: 23456},
		"no prefix":       {Distro: "abc123", SSHPort: 23456},
		"privileged port": {Distro: good.Distro, SSHPort: 22},
		"ephemeral port":  {Distro: good.Distro, SSHPort: 65536},
		"relative image":  {Distro: good.Distro, SSHPort: 23456, Rootfs: "rootfs.tar"},
	} {
		if err := bad.Validate(); err == nil {
			t.Errorf("%s: record accepted: %+v", name, bad)
		}
	}
}

func TestNameAndPortAreStable(t *testing.T) {
	a, b := t.TempDir(), t.TempDir()
	if nameFor(a) != nameFor(a) || nameFor(a) == nameFor(b) {
		t.Error("distribution names are not stable per profile or are shared")
	}
	if err := (Config{Distro: nameFor(a), SSHPort: portFor(a)}).Validate(); err != nil {
		t.Errorf("the derived record does not validate: %v", err)
	}
}

func TestConfigureThenLoad(t *testing.T) {
	profile := t.TempDir()
	if Configured(profile) {
		t.Fatal("a new profile has a record")
	}
	config, err := NewConfig(profile, filepath.Join(profile, "rootfs.tar"))
	if err != nil {
		t.Fatal(err)
	}
	first, err := Configure(profile, config)
	if err != nil {
		t.Fatal(err)
	}
	if !Configured(profile) {
		t.Fatal("Configure wrote no record")
	}
	again, err := Configure(profile, config)
	if err != nil || again.Distro() != first.Distro() {
		t.Errorf("configuring twice made another environment: %v %+v", err, again)
	}
	other, _ := NewConfig(profile, filepath.Join(profile, "other.tar"))
	if _, err := Configure(profile, other); err == nil {
		t.Error("a record was replaced without a migration")
	}
	loaded, err := Load(profile)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Config() != config {
		t.Errorf("loaded %+v, wrote %+v", loaded.Config(), config)
	}
	if loaded.SSHTargetAlias() != SSHTarget || loaded.SSHConfig() != filepath.Join(profile, "state", "wsl2", "environment", "ssh.config") {
		t.Errorf("unexpected paths: %s %s", loaded.SSHTargetAlias(), loaded.SSHConfig())
	}
	info, err := os.Stat(recordPath(profile))
	if err != nil || info.Size() == 0 {
		t.Errorf("record file: %v", err)
	}
}

func TestRenderSSHService(t *testing.T) {
	out, err := renderSSHService(23456, Username)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Port 23456\n", "AllowUsers workspace\n", "PasswordAuthentication no\n", "PermitRootLogin no\n"} {
		if !strings.Contains(out, want) {
			t.Errorf("drop-in missing %q:\n%s", want, out)
		}
	}
	for _, bad := range []struct {
		port int
		user string
	}{{22, Username}, {65536, Username}, {23456, ""}, {23456, "work space"}, {23456, "a\nb"}} {
		if _, err := renderSSHService(bad.port, bad.user); err == nil {
			t.Errorf("accepted port %d user %q", bad.port, bad.user)
		}
	}
	script, err := renderInstall(23456, Username, "ssh-ed25519 AAAAC3 comment")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"/etc/ssh/sshd_config.d/10-lee-sandbox.conf", ":23456 ", "ssh-ed25519 AAAAC3 comment", "sshd -t"} {
		if !strings.Contains(script, want) {
			t.Errorf("install script missing %q", want)
		}
	}
	if strings.Contains(script, "{{") {
		t.Error("install script left a placeholder")
	}
	if _, err := renderInstall(23456, Username, "key ' quoted"); err == nil {
		t.Error("a key with a quote was accepted")
	}
}

func TestSSHConfigFile(t *testing.T) {
	profile := t.TempDir()
	config, _ := NewConfig(profile, filepath.Join(profile, "r.tar"))
	r, err := Configure(profile, config)
	if err != nil {
		t.Fatal(err)
	}
	if err := host.EnsurePrivateDir(r.InstanceDir()); err != nil {
		t.Fatal(err)
	}
	if err := host.CreatePrivateFile(filepath.Join(r.InstanceDir(), "id_ed25519"), []byte("key")); err != nil {
		t.Fatal(err)
	}
	if err := r.writeSSHConfig(); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(r.SSHConfig())
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Host lee-sandbox-wsl\n", "HostName 127.0.0.1\n", " Port ", "User workspace\n", "StrictHostKeyChecking yes\n", "HostKeyAlias lee-sandbox-wsl-" + config.Distro + "\n"} {
		if !strings.Contains(string(data), want) {
			t.Errorf("ssh.config missing %q:\n%s", want, data)
		}
	}
}

// TestWSL2EnvironmentRoundTrip makes a profile's WSL environment from the
// image LEE_SANDBOX_WSL2_ROOTFS names, starts it, enters it over SSH the way
// the workbench does, and removes it. It runs only where a WSL2 host and an
// image are given: on a machine whose compute service runs distributions.
func TestWSL2EnvironmentRoundTrip(t *testing.T) {
	image := os.Getenv("LEE_SANDBOX_WSL2_ROOTFS")
	if image == "" {
		t.Skip("LEE_SANDBOX_WSL2_ROOTFS is not set")
	}
	profile := t.TempDir()
	// LEE_SANDBOX_WSL2_KEEP keeps the environment under a directory, for
	// looking at it by hand.
	if keep := os.Getenv("LEE_SANDBOX_WSL2_KEEP"); keep != "" {
		profile = keep
	}
	config, err := NewConfig(profile, image)
	if err != nil {
		t.Fatal(err)
	}
	r, err := Configure(profile, config)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	log := testLog{t}
	t.Logf("creating %s", r.Distro())
	if err := r.Create(ctx, log); err != nil {
		t.Fatalf("Create: %v", err)
	}
	t.Cleanup(func() {
		if os.Getenv("LEE_SANDBOX_WSL2_KEEP") != "" {
			return
		}
		if err := r.Delete(context.Background()); err != nil {
			t.Errorf("cleanup Delete: %v", err)
		}
	})
	if state, err := r.State(ctx); err != nil || !state.Exists || state.Running {
		t.Fatalf("after Create: %+v %v", state, err)
	}
	if err := r.Start(ctx, log); err != nil {
		t.Fatalf("Start: %v", err)
	}
	if !IsRunning(r.Distro()) {
		t.Fatal("IsRunning does not see the started distribution")
	}
	if err := r.InstallAccess(ctx); err != nil {
		t.Fatalf("InstallAccess: %v", err)
	}
	if os.Getenv("LEE_SANDBOX_WSL2_KEEP") != "" {
		t.Logf("environment kept: %s, ssh.config %s", r.Distro(), r.SSHConfig())
		return
	}
	checkEntered(t, ctx, r)
	if err := r.Stop(ctx); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	if IsRunning(r.Distro()) {
		t.Fatal("distribution still running after Stop")
	}
}

// enterOverSSH runs script in the environment the way the workbench does:
// over SSH, through the environment's ssh.config, in Bash, with standard
// input.
func enterOverSSH(t *testing.T, ctx context.Context, r *Runtime, script, stdin string) string {
	t.Helper()
	ssh, err := exec.LookPath("ssh")
	if err != nil {
		t.Skip("no ssh client to enter the environment with")
	}
	started := time.Now()
	cmd := exec.CommandContext(ctx, ssh, "-v", "-F", r.SSHConfig(), "-o", "BatchMode=yes", "-o", "ConnectTimeout=10", SSHTarget,
		"exec /bin/bash --noprofile --norc -c "+strings.ReplaceAll(script, "'", `'\''`))
	cmd.Stdin = strings.NewReader(stdin)
	var out, diag bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &diag
	err = cmd.Run()
	if err != nil {
		t.Logf("ssh diagnostics:\n%s", strings.Join(tailLines(diag.String(), 12), "\n"))
		t.Fatalf("enter %q after %s: %v\nstdout: %s", script, time.Since(started).Round(time.Millisecond), err, out.String())
	}
	t.Logf("enter %q took %s", script, time.Since(started).Round(time.Millisecond))
	return out.String()
}

func tailLines(text string, count int) []string {
	lines := strings.Split(strings.TrimSpace(text), "\n")
	if len(lines) > count {
		lines = lines[len(lines)-count:]
	}
	return lines
}

// checkEntered enters the running, configured environment as the workbench
// would: under the workbench account, with passwordless sudo, by hostname,
// and with standard input.
func checkEntered(t *testing.T, ctx context.Context, r *Runtime) {
	t.Helper()
	// The distribution is started and held as the workbench holds it: it
	// stops by itself otherwise, between one connection and the next.
	if err := r.Start(ctx, testLog{t}); err != nil {
		t.Fatalf("Start: %v", err)
	}
	release, err := r.Hold(ctx)
	if err != nil {
		t.Fatalf("Hold: %v", err)
	}
	defer release()
	enter := func(script, stdin string) string { return strings.TrimSpace(enterOverSSH(t, ctx, r, script, stdin)) }
	if got := enter("whoami", ""); got != Username {
		t.Errorf("entered as %q, want %q", got, Username)
	}
	if got := enter("hostname", ""); got != r.Distro() {
		t.Errorf("hostname %q, want %q", got, r.Distro())
	}
	if got := enter("sudo -n id -u", ""); got != "0" {
		t.Errorf("sudo -n id -u = %q, want 0", got)
	}
	if got := enter("cat", "from-the-host\n"); got != "from-the-host" {
		t.Errorf("standard input did not reach the environment: %q", got)
	}
	if got := enter("printf '%s' \"$(readlink /proc/1/exe)\"", ""); !strings.HasSuffix(got, "/systemd") {
		t.Errorf("pid 1 is %q, want systemd", got)
	}
	// A second run keeps the trust record and changes nothing.
	if err := r.InstallAccess(ctx); err != nil {
		t.Fatalf("InstallAccess again: %v", err)
	}
}

// TestWSL2EnvironmentEnter enters the environment an earlier run kept under
// LEE_SANDBOX_WSL2_KEEP.
func TestWSL2EnvironmentEnter(t *testing.T) {
	keep := os.Getenv("LEE_SANDBOX_WSL2_KEEP")
	if keep == "" {
		t.Skip("LEE_SANDBOX_WSL2_KEEP is not set")
	}
	r, err := Load(keep)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	checkEntered(t, ctx, r)
}

type testLog struct{ t *testing.T }

func (l testLog) Write(p []byte) (int, error) {
	sc := bufio.NewScanner(bytes.NewReader(p))
	for sc.Scan() {
		l.t.Log(sc.Text())
	}
	return len(p), nil
}

var _ io.Writer = testLog{}

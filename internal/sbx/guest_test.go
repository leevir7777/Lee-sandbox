package sbx

import (
	"bytes"
	"encoding/base64"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/leevir7777/Lee-sandbox/internal/sbxguest"
)

func TestGuestAgentUnitMatchesShippedServiceFile(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "scripts", "sbx-guestd.service"))
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != GuestAgentUnit {
		t.Errorf("GuestAgentUnit differs from scripts/sbx-guestd.service")
	}
	for _, want := range []string{
		"ConditionPathExists=" + GuestRuntimeConfigPath,
		"StateDirectory=lee-sandbox/guest-runtime",
		"ExecStartPre=" + GuestAgentInstallPath + " firewall-sync --config " + GuestRuntimeConfigPath,
		"ExecStart=" + GuestAgentInstallPath + " daemon --config " + GuestRuntimeConfigPath,
		"ExecStopPost=" + GuestAgentInstallPath + " firewall-clear",
	} {
		if !strings.Contains(GuestAgentUnit, want) {
			t.Errorf("unit lacks %q", want)
		}
	}
}

func TestRenderGuestAgentInstallCarriesBinaryAndUnit(t *testing.T) {
	bin := []byte("fake guest agent binary")
	script := renderGuestAgentInstall(bin, "abc123")
	start := strings.Index(script, "<<'LEE_SANDBOX_GUESTD'\n") + len("<<'LEE_SANDBOX_GUESTD'\n")
	end := strings.Index(script, "\nLEE_SANDBOX_GUESTD\n")
	decoded, err := base64.StdEncoding.DecodeString(script[start:end])
	if err != nil || !bytes.Equal(decoded, bin) {
		t.Errorf("embedded binary does not decode: %v", err)
	}
	for _, want := range []string{
		"install -d -m 0755 /usr/local/libexec/lee-sandbox",
		"chmod 0755 " + GuestAgentInstallPath,
		"!= 'abc123'",
		"cat >" + GuestAgentUnitPath + " <<'LEE_SANDBOX_UNIT'\n" + GuestAgentUnit + "LEE_SANDBOX_UNIT",
		"systemctl daemon-reload",
	} {
		if !strings.Contains(script, want) {
			t.Errorf("install script lacks %q", want)
		}
	}
}

func TestRenderGuestAgentRemove(t *testing.T) {
	script := renderGuestAgentRemove()
	for _, want := range []string{"systemctl disable --now " + GuestAgentUnitName, "rm -f " + GuestAgentUnitPath + " " + GuestRuntimeConfigPath + " " + GuestAgentInstallPath} {
		if !strings.Contains(script, want) {
			t.Errorf("remove script lacks %q", want)
		}
	}
}

func TestParseNetworkProbe(t *testing.T) {
	mode, gateway := parseNetworkProbe("mode=nat\r\ngateway=172.20.32.1\r\n")
	if mode != "nat" || gateway != "172.20.32.1" {
		t.Errorf("mode=%q gateway=%q", mode, gateway)
	}
	if mode, gateway := parseNetworkProbe("mode=\ngateway=\n"); mode != "" || gateway != "" {
		t.Errorf("empty probe: mode=%q gateway=%q", mode, gateway)
	}
}

func TestNewGuestConfigNamesProxyEndpoint(t *testing.T) {
	sb := NewSandbox("demo")
	sb.RootPassword = "a1b2c3"
	ports := Ports{VMSocks: 34617, SSH: 2222}
	cfg := NewGuestConfig(sb, ports, "172.20.32.1")
	if err := cfg.Validate(); err != nil {
		t.Fatal(err)
	}
	if cfg.ProxyHost != "172.20.32.1" || cfg.ProxyPort != 34617 {
		t.Errorf("proxy endpoint = %s:%d", cfg.ProxyHost, cfg.ProxyPort)
	}
	if user, password := vmSocksCredential(sb); cfg.ProxyUsername != user || cfg.ProxyPassword != password {
		t.Errorf("credentials = %s/%s", cfg.ProxyUsername, cfg.ProxyPassword)
	}
	if cfg.SandboxID != sb.ID || cfg.WorkspaceUser != WorkspaceUser || cfg.Hostname != hostnameFor(sb) {
		t.Errorf("identity fields = %+v", cfg)
	}
	data, err := cfg.JSON()
	if err != nil {
		t.Fatal(err)
	}
	if back, err := sbxguest.ParseConfig(data); err != nil || back.ProxyPort != 34617 {
		t.Errorf("config does not round trip: %v %+v", err, back)
	}
}

func TestGuestAgentPathHonoursEnvAndHostTools(t *testing.T) {
	p := Paths{Local: t.TempDir()}
	if p.GuestAgentPath() != filepath.Join(p.Local, "host-tools", "guestd", "guestd-linux-amd64") {
		t.Errorf("path = %s", p.GuestAgentPath())
	}
	env := filepath.Join(t.TempDir(), "custom-guestd")
	if err := os.WriteFile(env, []byte("bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("LEE_SANDBOX_GUESTD", env)
	got, err := p.GuestAgent()
	if err != nil || got != env {
		t.Errorf("GuestAgent() = %q, %v", got, err)
	}
	t.Setenv("LEE_SANDBOX_GUESTD", filepath.Join(t.TempDir(), "missing"))
	if _, err := p.GuestAgent(); err == nil {
		t.Errorf("a missing LEE_SANDBOX_GUESTD was accepted")
	}
}

func TestSourceRootFindsThisRepository(t *testing.T) {
	root, err := sourceRoot()
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(root, "cmd", "sbx-guestd", "main.go"))
	if err != nil || !strings.Contains(string(data), "sbx-guestd firewall-sync") {
		t.Errorf("source root %s does not hold cmd/sbx-guestd: %v", root, err)
	}
}

func TestBuildGuestAgentCrossCompiles(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("no go toolchain on this host")
	}
	p := Paths{Local: t.TempDir()}
	if err := buildGuestAgent(p); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(p.GuestAgentPath())
	if err != nil || len(data) < 1<<20 {
		t.Fatalf("guest agent not built: %v, %d bytes", err, len(data))
	}
	// An ELF64 executable for a Linux amd64 guest: class 2, machine 0x3e.
	if !bytes.Equal(data[:4], []byte{0x7f, 'E', 'L', 'F'}) || data[4] != 2 || data[18] != 0x3e || data[19] != 0 {
		t.Errorf("not a 64-bit x86-64 ELF")
	}
	// A second call finds the file and does not build again.
	if got, err := p.GuestAgent(); err != nil || got != p.GuestAgentPath() {
		t.Errorf("GuestAgent() = %q, %v", got, err)
	}
}

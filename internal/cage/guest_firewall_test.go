package cage

import (
	"strings"
	"testing"
)

func TestGuestFirewallScriptHasCodeSandboxParityRules(t *testing.T) {
	s := GuestFirewallScript()
	// Comment names must match Code Sandbox's nftables chains for 1:1 parity.
	for _, want := range []string{
		"loopback",
		"established-replies",
		"dns-lockdown",
		"host-proxy-only",
		"singbox-upstream",
		"managed-tunnel",
		"host-bridge-allow",
		"guest-runtime-control",
		"default-deny",
	} {
		if !strings.Contains(s, want) {
			t.Errorf("firewall script missing rule %q", want)
		}
	}
	// The table must be inet and default to drop on the output chain.
	if !strings.Contains(s, "inet lee_sandbox") {
		t.Error("firewall table must be inet lee_sandbox")
	}
	if !strings.Contains(s, "policy drop") {
		t.Error("output chain must default to drop")
	}
}

func TestGuestFirewallInstallScriptUnit(t *testing.T) {
	s := GuestFirewallInstallScript("", 0, "", 0)
	if !strings.Contains(s, "lee-sandbox-firewall.service") {
		t.Error("install script must create the firewall unit")
	}
	if !strings.Contains(s, "firewall sync --config /run/lee-sandbox/guest-runtime/config.json") {
		t.Error("ExecStart must sync with the guest-runtime config")
	}
	if !strings.Contains(s, "firewall clear") {
		t.Error("ExecStop must clear the firewall")
	}
	// Empty endpoints must not write a hardcoded environment drop-in.
	if strings.Contains(s, "LEE_SANDBOX_PROXY_IP=") {
		t.Error("empty endpoints must not write a hardcoded environment drop-in")
	}

	// Non-empty endpoints must write the drop-in with the given values.
	s2 := GuestFirewallInstallScript("10.0.2.2", 17896, "10.0.2.2", 53)
	if !strings.Contains(s2, "LEE_SANDBOX_PROXY_PORT=17896") {
		t.Error("drop-in must carry the proxy port")
	}
	if !strings.Contains(s2, "LEE_SANDBOX_DNS_PORT=53") {
		t.Error("drop-in must carry the DNS port")
	}
}

func TestGuestFirewallCommands(t *testing.T) {
	if got := GuestFirewallSyncCommand(""); !strings.Contains(got, "sync --config /run/lee-sandbox/guest-runtime/config.json") {
		t.Errorf("default sync command wrong: %s", got)
	}
	if got := GuestFirewallSyncCommand("/tmp/x.json"); !strings.Contains(got, "/tmp/x.json") {
		t.Errorf("custom config sync command wrong: %s", got)
	}
	if got := GuestFirewallClearCommand(); !strings.HasSuffix(got, "clear") {
		t.Errorf("clear command wrong: %s", got)
	}
}

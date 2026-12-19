// Package cage supplies guest-side network isolation, the Lee Sandbox
// equivalent of Code Sandbox's code-sandbox-guestd firewall-sync /
// firewall-clear.
//
// Code Sandbox enforces per-sandbox egress with an inet nftables table whose
// output chain defaults to DROP; only loopback, established replies, the
// sandbox DNS, and the host proxy are reachable. Lee Sandbox mirrors the same
// table shape and comment names, but names the table lee_sandbox and the
// privileged account "cage" instead of "workspace". This makes the egress gate
// effective on every VM driver (QEMU, VZ, WSL2, HCS), matching Code Sandbox's
// behavior of enforcing isolation inside the guest rather than only on the
// host netstack.
package cage

import (
	_ "embed"
	"fmt"
	"strings"
)

//go:embed guest-firewall.sh
var guestFirewall string

// GuestFirewallScript returns the guest-side firewall script body.
func GuestFirewallScript() string { return guestFirewall }

// GuestFirewallInstallScript installs the firewall script and a systemd
// one-shot unit that syncs the rules before the desktop session starts, and
// clears them on stop — the Lee Sandbox equivalent of Code Sandbox's
// code-sandbox-guestd.service ExecStartPre=firewall-sync /
// ExecStopPost=firewall-clear.
//
// proxyIP/proxyPort/dnsIP/dnsPort are the guest-visible host proxy and DNS
// endpoints the rules whitelist. When empty, the script falls back to its
// own discovery (default gateway + default ports).
func GuestFirewallInstallScript(proxyIP string, proxyPort int, dnsIP string, dnsPort int) string {
	var b strings.Builder
	b.WriteString("sudo install -d -m 0755 /usr/local/libexec /run/lee-sandbox/guest-runtime\n")
	b.WriteString("sudo tee /usr/local/libexec/lee-sandbox-firewall >/dev/null <<'LEE_SANDBOX_FIREWALL'\n")
	b.WriteString(guestFirewall)
	b.WriteString("\nLEE_SANDBOX_FIREWALL\n")
	b.WriteString("sudo chmod 0755 /usr/local/libexec/lee-sandbox-firewall\n")

	// Environment drop-in so the script knows the whitelisted endpoints when
	// they are known at install time. When empty, the script falls back to its
	// own discovery (default gateway + default ports) and, if a guest-runtime
	// config is present, reads the endpoints from it at sync time.
	if proxyIP != "" || proxyPort != 0 || dnsIP != "" || dnsPort != 0 {
		var env strings.Builder
		env.WriteString("[Service]\nEnvironment=")
		env.WriteString(fmt.Sprintf("LEE_SANDBOX_PROXY_IP=%s LEE_SANDBOX_PROXY_PORT=%d LEE_SANDBOX_DNS_IP=%s LEE_SANDBOX_DNS_PORT=%d",
			proxyIP, proxyPort, dnsIP, dnsPort))
		env.WriteString("\n")
		b.WriteString("sudo install -d -m 0755 /etc/systemd/system/lee-sandbox-firewall.service.d\n")
		b.WriteString("sudo tee /etc/systemd/system/lee-sandbox-firewall.service.d/50-guest-runtime.conf >/dev/null <<'LEE_SANDBOX_FW_ENV'\n")
		b.WriteString(env.String())
		b.WriteString("LEE_SANDBOX_FW_ENV\n")
	}

	b.WriteString(`sudo tee /etc/systemd/system/lee-sandbox-firewall.service >/dev/null <<'UNIT'
[Unit]
Description=Lee Sandbox guest egress gate
Wants=network-online.target
After=network-online.target
ConditionPathExists=/run/lee-sandbox/guest-runtime/config.json

[Service]
Type=oneshot
RemainAfterExit=yes
User=root
Group=root
UMask=0077
ExecStart=/usr/local/libexec/lee-sandbox-firewall sync --config /run/lee-sandbox/guest-runtime/config.json
ExecStop=/usr/local/libexec/lee-sandbox-firewall clear

[Install]
WantedBy=multi-user.target
UNIT
`)
	b.WriteString("sudo systemctl daemon-reload\n")
	b.WriteString("sudo systemctl enable --now lee-sandbox-firewall.service >/dev/null 2>&1 || true\n")
	return b.String()
}

// GuestFirewallSyncCommand returns the command to (re)sync the firewall rules
// at runtime, mirroring "guestd firewall-sync --config <path>".
func GuestFirewallSyncCommand(configPath string) string {
	if configPath == "" {
		configPath = "/run/lee-sandbox/guest-runtime/config.json"
	}
	return fmt.Sprintf("/usr/local/libexec/lee-sandbox-firewall sync --config %s", configPath)
}

// GuestFirewallClearCommand returns the command to clear the firewall rules,
// mirroring "guestd firewall-clear".
func GuestFirewallClearCommand() string {
	return "/usr/local/libexec/lee-sandbox-firewall clear"
}

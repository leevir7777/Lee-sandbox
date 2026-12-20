package wsl2

import "strings"

// NetworkNamespaceScript mirrors Code Sandbox's
// /usr/local/libexec/code-sandbox/network-namespace-setup: it creates a
// per-sandbox network namespace so each distribution gets isolated guest
// networking (its own tun interface and socks port). The namespace name and
// tun interface are per-sandbox, matching WSLNetworkNamespaceFor and
// WSLGuestTunInterface.
const NetworkNamespaceScript = `set -euo pipefail
ns_name={{.Namespace}}
tun_iface={{.TunInterface}}
if [ ! -e /run/netns/"$ns_name" ]; then
  ip netns add "$ns_name"
fi
# Bring up a loopback inside the namespace so guest services can bind.
ip netns exec "$ns_name" ip link set lo up
# Create the tun device in the root namespace and move it into the sandbox
# namespace, the same shape Code Sandbox's network-namespace-setup uses.
if ! ip link show "$tun_iface" >/dev/null 2>&1; then
  ip tuntap add dev "$tun_iface" mode tun
fi
ip link set "$tun_iface" netns "$ns_name"
ip netns exec "$ns_name" ip link set "$tun_iface" up
`

// NetworkNamespaceParams carries the per-sandbox namespace and interface
// names.
type NetworkNamespaceParams struct {
	Namespace   string
	TunInterface string
}

// RenderNetworkNamespace substitutes the values into NetworkNamespaceScript.
func RenderNetworkNamespace(p NetworkNamespaceParams) string {
	script := NetworkNamespaceScript
	script = strings.ReplaceAll(script, "{{.Namespace}}", ShellQuote(p.Namespace))
	script = strings.ReplaceAll(script, "{{.TunInterface}}", ShellQuote(p.TunInterface))
	return script
}

// NetnsExec builds the command line to run a command inside a network
// namespace: `ip netns exec <ns> bash -lc <cmd>`, exactly how Code Sandbox
// confines guest commands to their sandbox's netns.
func NetnsExec(ns, cmdline string) string {
	return "ip netns exec " + ShellQuote(ns) + " bash -lc " + ShellQuote(cmdline)
}

// NetnsReadyProbe renders the readiness check Code Sandbox uses before
// running a guest command in the namespace: start the namespace service if
// it is missing, then verify /run/netns/<ns> exists.
func NetnsReadyProbe(ns string) string {
	return "test -r /run/netns/" + ShellQuote(ns) + " || timeout 120 systemctl start lee-sandbox-network-namespace.service; test -r /run/netns/" + ShellQuote(ns)
}

// MountNamespaceExec builds the command to run inside PID 1's mount
// namespace so a durable /workspace bind mount is inherited by future
// commands and systemd services: `nsenter -t 1 -m -- bash -c <cmd>`.
func MountNamespaceExec(cmdline string) string {
	return "nsenter -t 1 -m -- bash -c " + ShellQuote(cmdline)
}

// NetworkNamespaceServiceName is the systemd unit that owns the per-sandbox
// netns, mirroring Code Sandbox's code-sandbox-network-namespace.service
// under the Lee Sandbox product name.
const NetworkNamespaceServiceName = "lee-sandbox-network-namespace.service"

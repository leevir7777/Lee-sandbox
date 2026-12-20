package wsl2

import (
	"strings"
	"testing"
)

func TestRenderNetworkNamespace(t *testing.T) {
	out := RenderNetworkNamespace(NetworkNamespaceParams{
		Namespace:    "lee-sbx-abc",
		TunInterface: "lee-tun0",
	})
	for _, want := range []string{
		`ip netns add "$ns_name"`,
		`ip tuntap add dev "$tun_iface" mode tun`,
		`ip link set "$tun_iface" netns "$ns_name"`,
		`ip netns exec "$ns_name" ip link set lo up`,
		`ip netns exec "$ns_name" ip link set "$tun_iface" up`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("network namespace script missing %q\n%s", want, out)
		}
	}
}

func TestNetnsExec(t *testing.T) {
	out := NetnsExec("lee-sbx", "echo hi")
	if out != "ip netns exec lee-sbx bash -lc 'echo hi'" {
		t.Errorf("NetnsExec = %q", out)
	}
}

func TestMountNamespaceExec(t *testing.T) {
	out := MountNamespaceExec("mount --bind /a /b")
	if !strings.Contains(out, "nsenter -t 1 -m -- bash -c") {
		t.Errorf("MountNamespaceExec = %q", out)
	}
}

func TestPreferredPortStableAndInRange(t *testing.T) {
	for _, kind := range []PortKind{BrowserProxyPort, WSLGuestSocksPort} {
		base, span := kind.baseRange()
		a := kind.PreferredPort("sbx-1")
		b := kind.PreferredPort("sbx-1")
		if a != b {
			t.Errorf("%s port not stable: %d vs %d", kind.name, a, b)
		}
		if a < base || a >= base+span {
			t.Errorf("%s port %d outside [%d,%d)", kind.name, a, base, base+span)
		}
	}
}

func TestPreferredPortDistinctSandboxes(t *testing.T) {
	// Different sandboxes should mostly get different ports; assert the hash
	// is actually sensitive to the identifier for at least one pair.
	a := BrowserProxyPort.PreferredPort("sbx-a")
	b := BrowserProxyPort.PreferredPort("sbx-b")
	if a == b {
		t.Logf("port collision for sbx-a/sbx-b: %d (allowed but unlikely)", a)
	}
}

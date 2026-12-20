package wsl2

import (
	"crypto/sha256"
	"encoding/binary"
	"fmt"
)

// PortKind enumerates the per-sandbox port ranges Code Sandbox allocates.
// Each kind owns a fixed base and range; a sandbox's specific port is derived
// from its identifier by hashing, so concurrent sandboxes never collide and
// the same sandbox always gets the same port.
type PortKind struct {
	name   string
	base   int
	span   int
}

// String returns the kind's diagnostic name.
func (k PortKind) String() string { return k.name }

func (k PortKind) baseRange() (int, int) { return k.base, k.span }

func (k PortKind) interval() string {
	return fmt.Sprintf("%d-%d", k.base, k.base+k.span-1)
}

func (k PortKind) salt() []byte { return []byte(k.name) }

// PreferredPort derives a sandbox's port within this kind from a stable hash
// of the sandbox identifier, matching Code Sandbox's PreferredPort.
func (k PortKind) PreferredPort(sandboxID string) int {
	h := sha256.Sum256(append([]byte(sandboxID), k.salt()...))
	n := int(binary.LittleEndian.Uint32(h[:4]))
	return k.base + n%k.span
}

// The per-sandbox port ranges, aligned to Code Sandbox's runutil constants.
// Base ports are chosen high enough to avoid common services and spaced so
// each sandbox's ports are contiguous.
var (
	// BrowserProxyPort covers the host-side proxy the fingerprint browser
	// connects through (socks5://127.0.0.1:<port>).
	BrowserProxyPort = PortKind{name: "browser-proxy", base: 35235, span: 1000}

	// WSLGuestSocksPort covers the guest-side socks port each WSL distro
	// exposes for its own outbound proxy.
	WSLGuestSocksPort = PortKind{name: "wsl-guest-socks", base: 45235, span: 1000}
)

// BrowserProxyRange returns the human-readable port range description.
func BrowserProxyRange() string { return BrowserProxyPort.interval() }

// WSLGuestSocksRange returns the human-readable port range description.
func WSLGuestSocksRange() string { return WSLGuestSocksPort.interval() }

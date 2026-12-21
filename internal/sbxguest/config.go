// Package sbxguest holds what the host and the guest agent of a sandbox share:
// the guest runtime configuration schema, the nftables ruleset rendered from
// it, and the state file the agent keeps. It follows Code Sandbox 0.4.14: the
// configuration mirrors /run/code-sandbox/guest-runtime/config.json as far as
// its field names are recoverable, and the ruleset carries the same rules and
// comment names as Code Sandbox's nftables.conf, under the table lee_sandbox.
//
// Everything here is a pure function on stdlib types only, so the host (built
// for Windows) and the agent (built for Linux without cgo) can both use it.
package sbxguest

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"strconv"
	"strings"
)

// SchemaVersion is the only configuration schema this package reads.
const SchemaVersion = 1

// Table is the nftables family and table the agent owns. Code Sandbox calls it
// code_sandbox; the rules are listed, verified and deleted under this name.
const Table = "inet lee_sandbox"

// Defaults for the fields the host may leave out.
const (
	DefaultDNSListen     = "127.0.0.1:53"
	DefaultDNSResolver   = "1.1.1.1:53"
	DefaultResolvConf    = "/etc/resolv.conf"
	DefaultRulesPath     = "/etc/lee-sandbox/nftables.conf"
	DefaultStateDir      = "/var/lib/lee-sandbox/guest-runtime"
	DefaultWorkspaceUser = "workspace"
	DefaultHeartbeatMS   = 30000
)

// Config is the guest runtime configuration, written by the host to
// /run/lee-sandbox/guest-runtime/config.json and read by the agent for all of
// its subcommands.
//
// The identity fields (schema_version, sandbox_id, machine_id, hostname,
// workspace_user, state_directory, boot_id_file, timezone, locale) are the
// ones Code Sandbox's agent reads; the network fields name the host proxy the
// guest may reach (proxy_host/proxy_port are Code Sandbox's host-side names,
// vm_username/vm_password its sing-box inbound credentials) and the path DNS
// takes through it.
type Config struct {
	SchemaVersion int    `json:"schema_version"`
	SandboxID     string `json:"sandbox_id,omitempty"`
	MachineID     string `json:"machine_id,omitempty"`
	Hostname      string `json:"hostname,omitempty"`
	WorkspaceUser string `json:"workspace_user"`
	// StateDirectory is where the agent keeps its state file. The unit's
	// StateDirectory entry is the same directory under /var/lib.
	StateDirectory string `json:"state_directory"`
	BootIDFile     string `json:"boot_id_file,omitempty"`
	Timezone       string `json:"timezone,omitempty"`
	Locale         string `json:"locale,omitempty"`

	// ProxyHost and ProxyPort are the host sing-box's vm-socks-in inbound as
	// the guest reaches it: the WSL host address and the sandbox's port. It
	// is the only place outside the guest that traffic may go to.
	ProxyHost     string `json:"proxy_host"`
	ProxyPort     int    `json:"proxy_port"`
	ProxyUsername string `json:"vm_username,omitempty"`
	ProxyPassword string `json:"vm_password,omitempty"`
	// ProxyUID, when set, restricts the proxy endpoint to one account, as
	// Code Sandbox does with its dedicated sing-box account. Without a guest
	// sing-box every application uses the proxy itself, so it stays unset.
	ProxyUID     *int   `json:"proxy_uid,omitempty"`
	TunInterface string `json:"tun_interface,omitempty"`

	// DNSListen is where the agent answers DNS inside the guest; each query is
	// carried through the proxy to one of DNSResolvers. ResolvConf is the
	// file pointed at DNSListen while the agent runs.
	DNSListen    string   `json:"dns_listen,omitempty"`
	DNSResolvers []string `json:"dns_resolvers,omitempty"`
	ResolvConf   string   `json:"resolv_conf,omitempty"`

	// RulesPath is the nftables file firewall-sync writes before applying it.
	RulesPath string `json:"firewall_rules,omitempty"`
	// HeartbeatMS is how often the daemon re-checks the ruleset.
	HeartbeatMS int `json:"heartbeat_interval_ms,omitempty"`
}

// LoadConfig reads and validates a configuration file.
func LoadConfig(path string) (Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Config{}, err
	}
	cfg, err := ParseConfig(data)
	if err != nil {
		return Config{}, fmt.Errorf("%s: %w", path, err)
	}
	return cfg, nil
}

// ParseConfig decodes and validates configuration JSON. Fields the schema does
// not name are rejected, as a misspelt key would otherwise silently disable a
// restriction.
func ParseConfig(data []byte) (Config, error) {
	var cfg Config
	dec := json.NewDecoder(strings.NewReader(string(data)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&cfg); err != nil {
		return Config{}, fmt.Errorf("parse guest runtime config: %w", err)
	}
	if err := cfg.Validate(); err != nil {
		return Config{}, err
	}
	return cfg.WithDefaults(), nil
}

// DefaultConfig is the configuration firewall-clear works with when there is
// no configuration file: the paths alone matter to it.
func DefaultConfig() Config { return Config{SchemaVersion: SchemaVersion}.WithDefaults() }

// WithDefaults returns the configuration with the optional fields filled in.
func (c Config) WithDefaults() Config {
	if c.WorkspaceUser == "" {
		c.WorkspaceUser = DefaultWorkspaceUser
	}
	if c.StateDirectory == "" {
		c.StateDirectory = DefaultStateDir
	}
	if c.DNSListen == "" {
		c.DNSListen = DefaultDNSListen
	}
	if len(c.DNSResolvers) == 0 {
		c.DNSResolvers = []string{DefaultDNSResolver}
	}
	if c.ResolvConf == "" {
		c.ResolvConf = DefaultResolvConf
	}
	if c.RulesPath == "" {
		c.RulesPath = DefaultRulesPath
	}
	if c.HeartbeatMS <= 0 {
		c.HeartbeatMS = DefaultHeartbeatMS
	}
	return c
}

// Validate reports the first problem in a configuration, or nil.
func (c Config) Validate() error {
	if c.SchemaVersion != SchemaVersion {
		return fmt.Errorf("guest runtime config: schema_version %d is not %d", c.SchemaVersion, SchemaVersion)
	}
	if c.WorkspaceUser != "" && !isPlainName(c.WorkspaceUser) {
		return fmt.Errorf("guest runtime config: workspace_user %q is not a plain account name", c.WorkspaceUser)
	}
	if c.StateDirectory != "" && !isGuestPath(c.StateDirectory) {
		return fmt.Errorf("guest runtime config: state_directory %q is not an absolute path", c.StateDirectory)
	}
	if c.BootIDFile != "" && !isGuestPath(c.BootIDFile) {
		return fmt.Errorf("guest runtime config: boot_id_file %q is not an absolute path", c.BootIDFile)
	}
	if c.ProxyHost == "" {
		return errors.New("guest runtime config: proxy_host is required")
	}
	if _, err := netip.ParseAddr(c.ProxyHost); err != nil {
		return fmt.Errorf("guest runtime config: proxy_host %q is not an IP address: %w", c.ProxyHost, err)
	}
	if c.ProxyPort < 1 || c.ProxyPort > 65535 {
		return fmt.Errorf("guest runtime config: proxy_port %d is not 1-65535", c.ProxyPort)
	}
	if c.ProxyUID != nil && *c.ProxyUID < 0 {
		return fmt.Errorf("guest runtime config: proxy_uid %d is negative", *c.ProxyUID)
	}
	if c.TunInterface != "" && !isPlainName(c.TunInterface) {
		return fmt.Errorf("guest runtime config: tun_interface %q is not a plain interface name", c.TunInterface)
	}
	if c.DNSListen != "" {
		if _, _, err := parseHostPort(c.DNSListen, "dns_listen"); err != nil {
			return err
		}
	}
	for _, r := range c.DNSResolvers {
		if _, _, err := parseHostPort(r, "dns_resolvers"); err != nil {
			return err
		}
	}
	if c.ResolvConf != "" && !isGuestPath(c.ResolvConf) {
		return fmt.Errorf("guest runtime config: resolv_conf %q is not an absolute path", c.ResolvConf)
	}
	if c.RulesPath != "" && !isGuestPath(c.RulesPath) {
		return fmt.Errorf("guest runtime config: firewall_rules %q is not an absolute path", c.RulesPath)
	}
	if c.HeartbeatMS != 0 && c.HeartbeatMS < 1000 {
		return fmt.Errorf("guest runtime config: heartbeat_interval_ms %d is under 1000", c.HeartbeatMS)
	}
	return nil
}

// parseHostPort checks an address that must be an IP and a port.
func parseHostPort(s, field string) (host string, port int, err error) {
	h, p, err := net.SplitHostPort(s)
	if err != nil {
		return "", 0, fmt.Errorf("guest runtime config: %s %q is not host:port: %w", field, s, err)
	}
	if _, err := netip.ParseAddr(h); err != nil {
		return "", 0, fmt.Errorf("guest runtime config: %s host %q is not an IP address: %w", field, h, err)
	}
	n, err := strconv.Atoi(p)
	if err != nil || n < 1 || n > 65535 {
		return "", 0, fmt.Errorf("guest runtime config: %s port %q is not 1-65535", field, p)
	}
	return h, n, nil
}

// isGuestPath reports whether s is an absolute path in the guest, a Linux
// system. The host may run on Windows, where filepath.IsAbs would say no.
func isGuestPath(s string) bool { return strings.HasPrefix(s, "/") }

// isPlainName reports whether s is a plain account or interface name: letters,
// digits, a hyphen or an underscore, starting with a letter.
func isPlainName(s string) bool {
	if s == "" || len(s) > 64 {
		return false
	}
	for i, r := range s {
		letter := r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z'
		switch {
		case letter:
		case i > 0 && (r >= '0' && r <= '9' || r == '-' || r == '_'):
		default:
			return false
		}
	}
	return true
}

// JSON renders the configuration as the host writes it.
func (c Config) JSON() ([]byte, error) {
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(data, '\n'), nil
}

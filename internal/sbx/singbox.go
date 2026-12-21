package sbx

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Ports are the TCP ports one sandbox owns on the host. They are allocated
// once when the sandbox is created and then stay with it.
type Ports struct {
	BrowserSocks int `json:"browser_socks"` // sing-box inbound for the sandbox's browser
	VMSocks      int `json:"vm_socks"`      // sing-box inbound for the guest
	ClashAPI     int `json:"clash_api"`     // sing-box control API
	SSH          int `json:"ssh"`           // guest sshd, forwarded by WSL to localhost
	Debug        int `json:"debug"`         // browser remote debugging
}

func (p Ports) list() []int {
	return []int{p.BrowserSocks, p.VMSocks, p.ClashAPI, p.SSH, p.Debug}
}

// AllocatePorts reserves the ports of a new sandbox. Each port is recorded
// with a lock file under browsers/ports so that it is not handed out twice
// while its sandbox exists.
func (p Paths) AllocatePorts() (Ports, error) {
	var ports Ports
	if err := os.MkdirAll(p.PortsDir(), 0o755); err != nil {
		return ports, err
	}
	for _, slot := range []*int{&ports.BrowserSocks, &ports.VMSocks, &ports.ClashAPI, &ports.SSH, &ports.Debug} {
		reserved := false
		for attempt := 0; attempt < 20 && !reserved; attempt++ {
			port, err := FreePort()
			if err != nil {
				return ports, err
			}
			lock := filepath.Join(p.PortsDir(), fmt.Sprintf("%d.lock", port))
			f, err := os.OpenFile(lock, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
			if errors.Is(err, os.ErrExist) {
				continue // owned by another sandbox
			}
			if err != nil {
				return ports, err
			}
			fmt.Fprintln(f, time.Now().UTC().Format(time.RFC3339))
			f.Close()
			*slot, reserved = port, true
		}
		if !reserved {
			return ports, errors.New("sbx: could not reserve a free port")
		}
	}
	return ports, nil
}

// ReleasePorts removes the port lock files of a deleted sandbox.
func (p Paths) ReleasePorts(ports Ports) {
	for _, port := range ports.list() {
		if port != 0 {
			os.Remove(filepath.Join(p.PortsDir(), fmt.Sprintf("%d.lock", port)))
		}
	}
}

func (p Paths) portsPath(id string) string { return filepath.Join(p.BrowserDir(id), "ports.json") }

// LoadPorts reads the ports of a sandbox.
func (p Paths) LoadPorts(id string) (Ports, error) {
	var ports Ports
	data, err := os.ReadFile(p.portsPath(id))
	if err != nil {
		return ports, err
	}
	return ports, json.Unmarshal(data, &ports)
}

func (p Paths) savePorts(id string, ports Ports) error {
	if err := os.MkdirAll(p.BrowserDir(id), 0o755); err != nil {
		return err
	}
	return os.WriteFile(p.portsPath(id), []byte(jsonText(ports)+"\n"), 0o600)
}

// singboxConfig is the shape of host-singbox.json, field for field.
type singboxConfig struct {
	DNS struct {
		CacheCapacity int              `json:"cache_capacity"`
		Final         string           `json:"final"`
		Rules         []singboxDNSRule `json:"rules"`
		Servers       []map[string]any `json:"servers"`
		Strategy      string           `json:"strategy"`
	} `json:"dns"`
	Experimental struct {
		ClashAPI struct {
			ExternalController string `json:"external_controller"`
		} `json:"clash_api"`
	} `json:"experimental"`
	Inbounds []singboxInbound `json:"inbounds"`
	Log      struct {
		Level string `json:"level"`
	} `json:"log"`
	Outbounds []map[string]any `json:"outbounds"`
	Route     struct {
		DefaultDomainResolver map[string]string `json:"default_domain_resolver"`
		Final                 string            `json:"final"`
		RuleSet               []singboxRuleSet  `json:"rule_set"`
		Rules                 []singboxRule     `json:"rules"`
	} `json:"route"`
}

type singboxDNSRule struct {
	Action       string   `json:"action"`
	DomainSuffix []string `json:"domain_suffix"`
	Server       string   `json:"server"`
}

type singboxInbound struct {
	Type       string           `json:"type"`
	Tag        string           `json:"tag"`
	Listen     string           `json:"listen"`
	ListenPort int              `json:"listen_port"`
	Users      []map[string]any `json:"users,omitempty"`
}

type singboxRuleSet struct {
	Type   string `json:"type"`
	Tag    string `json:"tag"`
	Format string `json:"format"`
	Path   string `json:"path"`
}

// singboxRule is one route rule. Only the matchers a rule uses are written,
// so the unused ones carry omitempty.
type singboxRule struct {
	Action       string   `json:"action"`
	Sniffer      []string `json:"sniffer,omitempty"`
	DomainSuffix []string `json:"domain_suffix,omitempty"`
	Protocol     string   `json:"protocol,omitempty"`
	Outbound     string   `json:"outbound,omitempty"`
	IPCidr       []string `json:"ip_cidr,omitempty"`
	IPIsPrivate  bool     `json:"ip_is_private,omitempty"`
	RuleSet      []string `json:"rule_set,omitempty"`
}

// renderSingboxConfig writes the host proxy of a sandbox: a loopback SOCKS
// inbound for the browser, a SOCKS inbound with a password for the guest,
// DNS resolved through the proxy, the telemetry blocks, and the bypass lists.
// outbound is the proxy node the egress resolved to.
func renderSingboxConfig(ports Ports, outbound map[string]any, vmUser, vmPassword, bypassDir string, telemetry []string) []byte {
	var c singboxConfig
	c.DNS.CacheCapacity = 256
	c.DNS.Final = "dns-proxy"
	c.DNS.Rules = []singboxDNSRule{{Action: "route", DomainSuffix: []string{".lan", ".local", ".internal"}, Server: "dns-local"}}
	c.DNS.Servers = []map[string]any{
		{"tag": "dns-local", "type": "local"},
		{"tag": "dns-proxy", "type": "https", "server": "1.1.1.1", "detour": "proxy-out", "domain_resolver": "dns-local"},
	}
	c.DNS.Strategy = "ipv4_only"
	c.Experimental.ClashAPI.ExternalController = fmt.Sprintf("127.0.0.1:%d", ports.ClashAPI)
	c.Inbounds = []singboxInbound{
		{Type: "socks", Tag: "browser-socks-in", Listen: "127.0.0.1", ListenPort: ports.BrowserSocks},
		{Type: "socks", Tag: "vm-socks-in", Listen: "0.0.0.0", ListenPort: ports.VMSocks,
			Users: []map[string]any{{"username": vmUser, "password": vmPassword}}},
	}
	c.Log.Level = "info"
	proxy := make(map[string]any, len(outbound)+1)
	for k, v := range outbound {
		proxy[k] = v
	}
	proxy["tag"] = "proxy-out"
	c.Outbounds = []map[string]any{proxy, {"type": "direct", "tag": "direct"}}
	c.Route.DefaultDomainResolver = map[string]string{"server": "dns-local"}
	c.Route.Final = "proxy-out"
	c.Route.RuleSet = []singboxRuleSet{
		{Type: "local", Tag: "bypass-cidrs", Format: "source", Path: filepath.ToSlash(filepath.Join(bypassDir, "whitelist-cidrs.json"))},
		{Type: "local", Tag: "bypass-domains", Format: "source", Path: filepath.ToSlash(filepath.Join(bypassDir, "whitelist-domains.json"))},
	}
	c.Route.Rules = []singboxRule{
		{Action: "sniff", Sniffer: []string{"tls", "http", "quic", "dns"}},
		{Action: "reject", DomainSuffix: telemetry},
		{Action: "hijack-dns", Protocol: "dns"},
		{Action: "reject", Protocol: "dns"},
	}
	// The proxy server is reached directly: wrapping the tunnel in itself
	// would never connect.
	if server, ok := outbound["server"].(string); ok {
		if addr, err := netip.ParseAddr(server); err == nil {
			c.Route.Rules = append(c.Route.Rules, singboxRule{Action: "route", IPCidr: []string{netip.PrefixFrom(addr, addr.BitLen()).String()}, Outbound: "direct"})
		}
	}
	c.Route.Rules = append(c.Route.Rules,
		singboxRule{Action: "route", IPIsPrivate: true, Outbound: "direct"},
		singboxRule{Action: "route", RuleSet: []string{"bypass-cidrs"}, Outbound: "direct"},
		singboxRule{Action: "route", RuleSet: []string{"bypass-domains"}, Outbound: "direct"},
	)
	data, _ := json.MarshalIndent(c, "", "  ")
	return append(data, '\n')
}

// writeBypassLists writes the two whitelist rule-sets of a sandbox from its
// bypass rules: an entry with a slash is a CIDR, any other a domain suffix.
func writeBypassLists(dir string, rules []string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	var domains, cidrs []map[string]any
	for _, r := range rules {
		r = strings.TrimSpace(r)
		if r == "" {
			continue
		}
		if strings.Contains(r, "/") {
			cidrs = append(cidrs, map[string]any{"ip_cidr": r})
		} else {
			domains = append(domains, map[string]any{"domain_suffix": r})
		}
	}
	for name, body := range map[string]any{
		"whitelist-domains.json": map[string]any{"rules": domains, "version": 3},
		"whitelist-cidrs.json":   map[string]any{"rules": cidrs, "version": 3},
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(jsonText(body)+"\n"), 0o644); err != nil {
			return err
		}
	}
	return nil
}

// ProxyCore returns the sing-box executable on the host.
func ProxyCore(p Paths) (string, error) {
	if v := strings.TrimSpace(os.Getenv("LEE_SANDBOX_SINGBOX")); v != "" {
		return v, nil
	}
	for _, c := range []string{filepath.Join(p.HostToolsDir(), "sing-box.exe"), filepath.Join(p.HostToolsDir(), "sing-box")} {
		if _, err := os.Stat(c); err == nil {
			return c, nil
		}
	}
	return "", errors.New("sbx: sing-box is not installed under host-tools/sing-box; set LEE_SANDBOX_SINGBOX to its path")
}

// Proxy is a running host sing-box of one sandbox.
type Proxy struct {
	cmd    *exec.Cmd
	Ports  Ports
	Config string
}

// WriteProxyConfig renders host-singbox.json for a sandbox. The guest uses the
// credentials it returns on the vm-socks-in inbound.
func WriteProxyConfig(p Paths, sb *Sandbox, egress *Egress) (Ports, string, error) {
	ports, err := p.LoadPorts(sb.ID)
	if err != nil {
		return ports, "", err
	}
	var outbound map[string]any
	if egress != nil {
		json.Unmarshal([]byte(egress.ProxyConfigJSON), &outbound)
	}
	if len(outbound) == 0 {
		return ports, "", errors.New("sbx: the sandbox has no egress; add a share link first")
	}
	var rules []string
	json.Unmarshal([]byte(sb.BypassRulesJSON), &rules)
	dir := p.BrowserDir(sb.ID)
	if err := writeBypassLists(filepath.Join(dir, "bypass"), rules); err != nil {
		return ports, "", err
	}
	user, password := vmSocksCredential(sb)
	config := renderSingboxConfig(ports, outbound, user, password, filepath.Join(dir, "bypass"), sb.TelemetryDomains())
	configPath := filepath.Join(dir, "host-singbox.json")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return ports, "", err
	}
	if err := os.WriteFile(configPath, config, 0o600); err != nil {
		return ports, "", err
	}
	return ports, configPath, nil
}

// vmSocksCredential returns the username and password the guest uses on the
// vm-socks-in inbound. The password is the sandbox's root password, which is
// already stored with the sandbox.
func vmSocksCredential(sb *Sandbox) (user, password string) {
	return "sbx", sb.RootPassword
}

// StartProxy starts sing-box on an already rendered configuration and waits
// until both inbounds accept connections.
func StartProxy(ctx context.Context, core, configPath string, ports Ports) (*Proxy, error) {
	logf, err := os.OpenFile(filepath.Join(filepath.Dir(configPath), "host-singbox.log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return nil, err
	}
	defer logf.Close()
	cmd := exec.Command(core, "run", "-c", configPath)
	cmd.Dir = filepath.Dir(configPath)
	cmd.Stdout, cmd.Stderr = logf, logf
	cmd.SysProcAttr = hideWindow()
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("sbx: start sing-box: %w", err)
	}
	px := &Proxy{cmd: cmd, Ports: ports, Config: configPath}
	// sing-box outlives the program that started it; its id is kept so that a
	// later stop finds it.
	os.WriteFile(proxyPIDPath(filepath.Dir(configPath)), []byte(strconv.Itoa(cmd.Process.Pid)), 0o600)
	if err := waitForPorts(ctx, ports.BrowserSocks, ports.VMSocks); err != nil {
		px.Stop()
		os.Remove(proxyPIDPath(filepath.Dir(configPath)))
		return nil, err
	}
	return px, nil
}

func proxyPIDPath(browserDir string) string { return filepath.Join(browserDir, "host-singbox.pid") }

// StopProxyAt stops the sing-box of the sandbox whose browser directory is
// browserDir, whether this process started it or not. Its ports are what
// decides whether it is still up.
func StopProxyAt(browserDir string) error {
	data, err := os.ReadFile(proxyPIDPath(browserDir))
	if err != nil {
		return nil // never started here
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil {
		os.Remove(proxyPIDPath(browserDir))
		return nil
	}
	if err := killPID(pid); err != nil {
		var ports Ports
		json.Unmarshal([]byte(readFile(filepath.Join(browserDir, "ports.json"))), &ports)
		if portsOpen(ports.BrowserSocks) {
			return fmt.Errorf("sbx: sing-box (pid %d) did not stop: %w", pid, err)
		}
	}
	os.Remove(proxyPIDPath(browserDir))
	return nil
}

func readFile(path string) string {
	data, _ := os.ReadFile(path)
	return string(data)
}

func waitForPorts(ctx context.Context, ports ...int) error {
	deadline := time.Now().Add(20 * time.Second)
	for {
		if portsOpen(ports...) {
			return nil
		}
		if ctx.Err() != nil || time.Now().After(deadline) {
			return errors.New("sbx: sing-box did not start listening")
		}
		time.Sleep(200 * time.Millisecond)
	}
}

func portsOpen(ports ...int) bool {
	for _, port := range ports {
		c, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", port), 300*time.Millisecond)
		if err != nil {
			return false
		}
		c.Close()
	}
	return true
}

// Stop ends the proxy process.
func (px *Proxy) Stop() error {
	if px == nil || px.cmd == nil || px.cmd.Process == nil {
		return nil
	}
	done := make(chan struct{})
	go func() { px.cmd.Wait(); close(done) }()
	px.cmd.Process.Kill()
	select {
	case <-done:
		return nil
	case <-time.After(5 * time.Second):
		return errors.New("sbx: sing-box did not exit")
	}
}

// ProxyRunning reports whether a sing-box answers on the sandbox's control
// API.
func ProxyRunning(ports Ports) bool {
	resp, err := http.Get(fmt.Sprintf("http://127.0.0.1:%d/version", ports.ClashAPI))
	if err != nil {
		return false
	}
	resp.Body.Close()
	return resp.StatusCode == http.StatusOK
}

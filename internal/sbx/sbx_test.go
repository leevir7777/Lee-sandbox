package sbx

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestParseVLESSLinkMatchesCodeSandboxOutbound(t *testing.T) {
	// The outbound shape is the one custom_egresses.proxy_config_json holds:
	// type, tag, server, server_port, uuid, tls{reality, server_name, utls}.
	out, label, err := ParseVLESSLink("vless://11111111-2222-3333-4444-555555555555@example.com:61012?security=reality&sni=dl.google.com&fp=chrome&pbk=PUBKEY&sid=0123456789abcdef&type=tcp#US-OVH")
	if err != nil {
		t.Fatal(err)
	}
	if label != "US-OVH" {
		t.Errorf("label = %q", label)
	}
	for key, want := range map[string]any{
		"type": "vless", "tag": "proxy-out", "server": "example.com", "server_port": 61012,
		"uuid": "11111111-2222-3333-4444-555555555555", "network": "tcp",
	} {
		if out[key] != want {
			t.Errorf("%s = %v, want %v", key, out[key], want)
		}
	}
	tls := out["tls"].(map[string]any)
	if tls["enabled"] != true || tls["server_name"] != "dl.google.com" {
		t.Errorf("tls = %v", tls)
	}
	if reality := tls["reality"].(map[string]any); reality["public_key"] != "PUBKEY" || reality["short_id"] != "0123456789abcdef" {
		t.Errorf("reality = %v", reality)
	}
	if utls := tls["utls"].(map[string]any); utls["fingerprint"] != "chrome" {
		t.Errorf("utls = %v", utls)
	}
}

func TestParseVLESSLinkRejectsOtherSchemes(t *testing.T) {
	if _, _, err := ParseVLESSLink("ss://abc"); err == nil {
		t.Fatal("expected an error for a non-vless link")
	}
	if _, _, err := ParseVLESSLink("vless://u@host"); err == nil {
		t.Fatal("expected an error for a link without a port")
	}
	// A link without security but with a public key is a REALITY node.
	out, _, err := ParseVLESSLink("vless://u@h:1?pbk=k&sid=s")
	if err != nil || out["tls"] == nil {
		t.Fatalf("reality by default: %v %v", out, err)
	}
	// A plain link has no tls block at all.
	out, _, _ = ParseVLESSLink("vless://u@h:1")
	if out["tls"] != nil {
		t.Errorf("plain link must not carry tls: %v", out["tls"])
	}
}

func TestNewSandboxHasCodeSandboxDefaults(t *testing.T) {
	sb := NewSandbox("隔离环境")
	if sb.Mode != "sandbox" || sb.Runtime != "wsl2" || sb.ClaudeIntegrationMode != "isolated" {
		t.Errorf("mode/runtime/claude = %s/%s/%s", sb.Mode, sb.Runtime, sb.ClaudeIntegrationMode)
	}
	if sb.Timezone != "America/Los_Angeles" || sb.Locale != "en_US.UTF-8" {
		t.Errorf("timezone/locale = %s/%s", sb.Timezone, sb.Locale)
	}
	if len(sb.TelemetryDomains()) != 4 {
		t.Errorf("telemetry domains = %v", sb.TelemetryDomains())
	}
	if !strings.HasPrefix(sb.ID, "sbx_") || len(sb.ID) != len("sbx_")+16 {
		t.Errorf("id = %q", sb.ID)
	}
	if sb.DistroName() != DistroPrefix+"sbx-"+sb.ID[4:] {
		t.Errorf("distro = %q", sb.DistroName())
	}
	if sb.RootPassword == sb.WorkspacePassword || sb.RootPassword == "" {
		t.Error("passwords must be set and differ")
	}
}

func TestStoreRoundTrip(t *testing.T) {
	s, err := OpenStore(filepath.Join(t.TempDir(), "state.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	sb := NewSandbox("a")
	sb.Status, sb.ManagedConfigRevision, sb.IdentityEpoch = StatusRunning, 3, 2
	sb.ProxyConfigJSON = `{"type":"vless"}`
	if err := s.CreateSandbox(sb); err != nil {
		t.Fatal(err)
	}
	got, err := s.GetSandbox(sb.ID)
	if err != nil {
		t.Fatal(err)
	}
	if *got != *sb {
		t.Errorf("round trip changed the sandbox:\n got %+v\nwant %+v", *got, *sb)
	}
	got.Name, got.Status = "b", StatusError
	if err := s.SaveSandbox(got); err != nil {
		t.Fatal(err)
	}
	again, _ := s.GetSandbox(sb.ID)
	if again.Name != "b" || again.Status != StatusError {
		t.Errorf("save did not persist: %+v", again)
	}
	if _, err := s.GetSandbox("sbx_missing"); err != ErrNotFound {
		t.Errorf("missing sandbox: %v", err)
	}
	e, err := NewEgress("", "vless://u@h:1#lab")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.CreateEgress(e); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.GetEgress(e.ID); got.Name != "lab" || got.ProxyConfigJSON != e.ProxyConfigJSON {
		t.Errorf("egress round trip: %+v", got)
	}
	if err := s.SetSetting("rootfs.version", "0.4.14"); err != nil {
		t.Fatal(err)
	}
	if v, _ := s.Setting("rootfs.version"); v != "0.4.14" {
		t.Errorf("setting = %q", v)
	}
	if err := s.DeleteSandbox(sb.ID); err != nil {
		t.Fatal(err)
	}
	if list, _ := s.ListSandboxes(); len(list) != 0 {
		t.Errorf("sandbox not deleted: %v", list)
	}
}

func TestSingboxConfigMirrorsCodeSandboxFile(t *testing.T) {
	outbound, _, _ := ParseVLESSLink("vless://u@137.131.21.74:48321?security=reality&sni=dl.google.com&fp=chrome&pbk=k&sid=s&type=tcp#x")
	data := renderSingboxConfig(Ports{BrowserSocks: 35235, VMSocks: 34883, ClashAPI: 35241}, outbound, "u", "p",
		`C:\x\bypass`, []string{"statsig.anthropic.com", "sentry.io", "growthbook.io", "datadoghq.com"})
	var c map[string]any
	if err := json.Unmarshal(data, &c); err != nil {
		t.Fatal(err)
	}
	// Top-level sections, as host-singbox.json has them.
	for _, key := range []string{"dns", "experimental", "inbounds", "log", "outbounds", "route"} {
		if _, ok := c[key]; !ok {
			t.Errorf("missing section %s", key)
		}
	}
	dns := c["dns"].(map[string]any)
	if dns["final"] != "dns-proxy" || dns["strategy"] != "ipv4_only" || dns["cache_capacity"] != float64(256) {
		t.Errorf("dns = %v", dns)
	}
	in := c["inbounds"].([]any)
	if len(in) != 2 {
		t.Fatalf("inbounds = %v", in)
	}
	browser := in[0].(map[string]any)
	if browser["tag"] != "browser-socks-in" || browser["listen"] != "127.0.0.1" || browser["listen_port"] != float64(35235) {
		t.Errorf("browser inbound = %v", browser)
	}
	vm := in[1].(map[string]any)
	if vm["tag"] != "vm-socks-in" || vm["listen"] != "0.0.0.0" || vm["listen_port"] != float64(34883) {
		t.Errorf("vm inbound = %v", vm)
	}
	if users := vm["users"].([]any)[0].(map[string]any); users["username"] != "u" || users["password"] != "p" {
		t.Errorf("vm users = %v", users)
	}
	if outs := c["outbounds"].([]any); outs[0].(map[string]any)["tag"] != "proxy-out" || outs[1].(map[string]any)["type"] != "direct" {
		t.Errorf("outbounds = %v", outs)
	}
	route := c["route"].(map[string]any)
	if route["final"] != "proxy-out" {
		t.Errorf("route final = %v", route["final"])
	}
	rules := route["rules"].([]any)
	// Rule order: sniff, reject telemetry, hijack-dns, reject dns, proxy
	// server direct, private direct, bypass cidrs, bypass domains.
	wantActions := []string{"sniff", "reject", "hijack-dns", "reject", "route", "route", "route", "route"}
	if len(rules) != len(wantActions) {
		t.Fatalf("rules = %v", rules)
	}
	for i, want := range wantActions {
		if rules[i].(map[string]any)["action"] != want {
			t.Errorf("rule %d action = %v, want %s", i, rules[i], want)
		}
	}
	if domains := rules[1].(map[string]any)["domain_suffix"].([]any); len(domains) != 4 {
		t.Errorf("telemetry rule = %v", rules[1])
	}
	if cidr := rules[4].(map[string]any)["ip_cidr"].([]any)[0]; cidr != "137.131.21.74/32" {
		t.Errorf("proxy server rule = %v", rules[4])
	}
	sets := route["rule_set"].([]any)
	if sets[0].(map[string]any)["tag"] != "bypass-cidrs" || sets[1].(map[string]any)["tag"] != "bypass-domains" {
		t.Errorf("rule sets = %v", sets)
	}
	if c["experimental"].(map[string]any)["clash_api"].(map[string]any)["external_controller"] != "127.0.0.1:35241" {
		t.Errorf("clash api = %v", c["experimental"])
	}
}

func TestBypassListsSplitDomainsAndCIDRs(t *testing.T) {
	dir := t.TempDir()
	if err := writeBypassLists(dir, []string{"example.com", "192.168.0.0/16", " "}); err != nil {
		t.Fatal(err)
	}
	var domains, cidrs struct {
		Rules   []map[string]any `json:"rules"`
		Version int              `json:"version"`
	}
	load := func(name string, into any) {
		data, _ := os.ReadFile(filepath.Join(dir, name))
		if err := json.Unmarshal(data, into); err != nil {
			t.Fatal(err)
		}
	}
	load("whitelist-domains.json", &domains)
	load("whitelist-cidrs.json", &cidrs)
	if domains.Version != 3 || len(domains.Rules) != 1 || domains.Rules[0]["domain_suffix"] != "example.com" {
		t.Errorf("domains = %+v", domains)
	}
	if len(cidrs.Rules) != 1 || cidrs.Rules[0]["ip_cidr"] != "192.168.0.0/16" {
		t.Errorf("cidrs = %+v", cidrs)
	}
}

func TestFingerprintArgsMatchCodeSandboxLaunch(t *testing.T) {
	// The real launch line of Code Sandbox 0.4.14, with paths elided.
	want := []string{
		"--fingerprint=1248460236", "--fingerprint-platform=windows", "--fingerprint-brand=Chrome",
		"--fingerprint-brand-version=148", "--fingerprint-hardware-concurrency=12",
		"--user-data-dir=<profile>", "--profile-directory=Default", "--new-window", "--no-first-run",
		"--no-default-browser-check", "--disable-background-mode", "--hide-crash-restore-bubble",
		"--disable-background-networking", "--disable-sync", "--metrics-recording-only",
		"--password-store=basic", "--use-mock-keychain", "--install-autogenerated-theme=22,163,74",
		"--disable-extensions-except=<guard>,<login>", "--load-extension=<guard>,<login>",
		"--window-size=1321,880", "--proxy-server=socks5://127.0.0.1:35235", "--remote-debugging-port=52373",
		"--disable-non-proxied-udp", "--force-webrtc-ip-handling-policy=disable_non_proxied_udp",
		"--disable-quic", "--disable-features=DirectSockets", "https://ip.me/", "https://ipcheck.ing/",
	}
	engine := &Engine{Brand: "Chrome", BrandVersion: "148"}
	got := buildFingerprintArgs("<dir>", "<profile>", 52373, "socks5://127.0.0.1:35235", "1248460236", engine)
	for i := range got {
		got[i] = strings.ReplaceAll(got[i], `<dir>\fingerprint-guard-extension`, "<guard>")
		got[i] = strings.ReplaceAll(got[i], `<dir>\claude-session-login-extension`, "<login>")
	}
	if strings.Join(got, " ") != strings.Join(want, " ") {
		t.Errorf("launch line differs:\n got %q\nwant %q", got, want)
	}
}

func TestProvisionScriptSubstitutesEveryValue(t *testing.T) {
	script := renderProvision("sbx-ab12", "rootpw", "userpw", 48000)
	for _, want := range []string{"default=workspace", "hostname=sbx-ab12", "printf 'root:rootpw\\n' | chpasswd",
		"printf 'workspace:userpw\\n' | chpasswd", `ListenStream=0.0.0.0:48000\nListenStream=[::]:48000\n`, "/etc/sudoers.d/workspace"} {
		if !strings.Contains(script, want) {
			t.Errorf("script lacks %q:\n%s", want, script)
		}
	}
	if strings.Contains(script, "{{") {
		t.Error("an unsubstituted placeholder is left in the script")
	}
}

func TestSSHConfigMatchesCodeSandboxBlock(t *testing.T) {
	got := renderSSHConfig("lee-sandbox-sbx_ab12", 0, 48000, "workspace", `C:\k\known_hosts`, true)
	for _, want := range []string{
		"Host lee-sandbox-sbx_ab12\n", "  HostName 127.0.0.1\n", "  Port 48000\n", "  User workspace\n",
		"  PreferredAuthentications publickey,password\n", "  PubkeyAuthentication yes\n",
		"  PasswordAuthentication yes\n", "  StrictHostKeyChecking accept-new\n",
		`  UserKnownHostsFile "C:\k\known_hosts"` + "\n", "  HostKeyAlias lee-sandbox-sbx_ab12-0-48000\n",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("config lacks %q:\n%s", want, got)
		}
	}
	if got := renderSSHConfig("h", 0, 1, "u", "k", false); strings.Contains(got, ",password") || strings.Contains(got, "PasswordAuthentication yes") {
		t.Errorf("password access must be off when disabled:\n%s", got)
	}
}

func TestPortsAreAllocatedOnceAndReleased(t *testing.T) {
	p := Paths{Local: t.TempDir()}
	a, err := p.AllocatePorts()
	if err != nil {
		t.Fatal(err)
	}
	b, err := p.AllocatePorts()
	if err != nil {
		t.Fatal(err)
	}
	seen := map[int]bool{}
	for _, port := range append(a.list(), b.list()...) {
		if port == 0 || seen[port] {
			t.Fatalf("port %d is zero or handed out twice", port)
		}
		seen[port] = true
	}
	if err := p.savePorts("sbx_a", a); err != nil {
		t.Fatal(err)
	}
	if got, err := p.LoadPorts("sbx_a"); err != nil || got != a {
		t.Errorf("load ports = %+v, %v", got, err)
	}
	p.ReleasePorts(a)
	if _, err := os.Stat(filepath.Join(p.PortsDir(), strconv.Itoa(a.SSH)+".lock")); !os.IsNotExist(err) {
		t.Error("released port still has its lock file")
	}
}

func TestWriteSSHAccessWritesConfigKnownHostsAndAliases(t *testing.T) {
	p := Paths{Local: t.TempDir(), Roaming: t.TempDir()}
	sb := NewSandbox("a")
	ports, _ := p.AllocatePorts()
	if err := p.savePorts(sb.ID, ports); err != nil {
		t.Fatal(err)
	}
	access, err := p.WriteSSHAccess(sb, ports.SSH, "ssh-ed25519 AAAAC3 comment")
	if err != nil {
		t.Fatal(err)
	}
	if access.Command != `ssh -F "`+access.Config+`" `+sb.SSHAlias() {
		t.Errorf("command = %q", access.Command)
	}
	known, _ := os.ReadFile(filepath.Join(p.SSHAccessDir(), sb.ID, "known_hosts"))
	if string(known) != sb.SSHAlias()+"-0-"+strconv.Itoa(ports.SSH)+" ssh-ed25519 AAAAC3 comment\n" {
		t.Errorf("known_hosts = %q", known)
	}
	aliases, _ := os.ReadFile(filepath.Join(p.SSHAccessDir(), "aliases.config"))
	if strings.TrimSpace(string(aliases)) != `Include "`+access.Config+`"` {
		t.Errorf("aliases.config = %q", aliases)
	}
	if _, err := p.SSHAccess(sb); err != nil {
		t.Errorf("SSHAccess: %v", err)
	}
}

func TestHostnameForSandbox(t *testing.T) {
	if hostnameFor(&Sandbox{Name: "dev-box"}) != "dev-box" {
		t.Error("plain name should be the host name")
	}
	if hostnameFor(&Sandbox{Name: "隔离环境", ID: "sbx_00112233445566aa"}) != "sbx-00112233445566aa" {
		t.Error("non-ASCII name should fall back to the id")
	}
}

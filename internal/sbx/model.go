package sbx

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

// Status is the lifecycle state of a sandbox, as recorded in the state
// database and shown in the list.
type Status string

const (
	StatusCreating Status = "creating"
	StatusRunning  Status = "running"
	StatusStopped  Status = "stopped"
	StatusError    Status = "error"
)

// The fixed choices a sandbox is created with. Code Sandbox has one mode and
// one Windows runtime; the same values are written here.
const (
	ModeSandbox        = "sandbox"
	RuntimeWSL2        = "wsl2"
	ClaudeModeIsolated = "isolated"

	EgressSourceCustom = "custom"
	BypassModeInherit  = "inherit"

	DefaultTimezone = "America/Los_Angeles"
	DefaultLocale   = "en_US.UTF-8"
)

// DistroPrefix starts every WSL distribution this program registers. Only
// distributions carrying it are listed, stopped or removed.
const DistroPrefix = "lee-sandbox-"

var unsafeNameRe = regexp.MustCompile(`[^A-Za-z0-9-]+`)

// SafeName renders an identifier into the form a distribution name carries
// it: runs of characters other than letters, digits and hyphens become one
// hyphen, so an id such as sbx_ab12 becomes sbx-ab12.
func SafeName(s string) string {
	out := strings.Trim(unsafeNameRe.ReplaceAllString(strings.TrimSpace(s), "-"), "-")
	if out == "" {
		return "sandbox"
	}
	return out
}

// Sandbox is one row of the sandboxes table. Columns that Code Sandbox stores
// as JSON are kept as the JSON text here, empty when unset.
type Sandbox struct {
	ID                            string
	Name                          string
	Status                        Status
	Mode                          string
	ClaudeIntegrationMode         string
	Runtime                       string
	Timezone                      string
	Locale                        string
	EgressLabel                   string
	EgressSource                  string
	ManagedEgressID               string
	ManagedConfigRevision         int
	CustomEgressID                string
	BypassMode                    string
	ProxyConfigJSON               string
	ProxySanitizedJSON            string
	DirectoryMapsJSON             string
	PersistentPortAttachmentsJSON string
	PortMapsJSON                  string
	SSHKeysJSON                   string
	SSHConfigsJSON                string
	GitIdentityJSON               string
	BypassRulesJSON               string
	TelemetryBlockRulesJSON       string
	ClaudeConfigJSON              string
	BrowserProfileJSON            string
	LimaResourcesJSON             string
	RebuildPreservationJSON       string
	RootPassword                  string
	WorkspacePassword             string
	SSHAccessJSON                 string
	IdentityEpoch                 int
	FingerprintSeed               string
	LastEgressJSON                string
	LastError                     string
	CreatedAt                     string
	UpdatedAt                     string
}

// DistroName is the WSL distribution of a sandbox: the product prefix, then
// the id with separators normalised (sbx_ab12 -> sbx-ab12).
func (s *Sandbox) DistroName() string { return DistroPrefix + SafeName(s.ID) }

// TelemetryRule is one entry of telemetry_block_rules_json.
type TelemetryRule struct {
	ID      string `json:"id"`
	Domain  string `json:"domain"`
	BuiltIn bool   `json:"built_in"`
	Enabled bool   `json:"enabled"`
}

// BuiltinTelemetryRules are the domains Code Sandbox blocks in every sandbox
// by default: Claude's statsig, Sentry, GrowthBook and Datadog.
var BuiltinTelemetryRules = []TelemetryRule{
	{ID: "builtin-statsig.anthropic.com", Domain: "statsig.anthropic.com", BuiltIn: true, Enabled: true},
	{ID: "builtin-sentry.io", Domain: "sentry.io", BuiltIn: true, Enabled: true},
	{ID: "builtin-growthbook.io", Domain: "growthbook.io", BuiltIn: true, Enabled: true},
	{ID: "builtin-datadoghq.com", Domain: "datadoghq.com", BuiltIn: true, Enabled: true},
}

// SSHAccess is ssh_access_json: whether the guest's sshd admits the user, and
// how.
type SSHAccess struct {
	Enabled                bool     `json:"enabled"`
	PasswordAuthentication bool     `json:"password_authentication"`
	AllowLAN               bool     `json:"allow_lan"`
	AuthorizedKeys         []string `json:"authorized_keys"`
}

// TelemetryDomains returns the enabled telemetry block domains.
func (s *Sandbox) TelemetryDomains() []string {
	var rules []TelemetryRule
	json.Unmarshal([]byte(s.TelemetryBlockRulesJSON), &rules)
	var out []string
	for _, r := range rules {
		if r.Enabled && r.Domain != "" {
			out = append(out, r.Domain)
		}
	}
	return out
}

func jsonText(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

// NewSandbox returns a sandbox with Code Sandbox's defaults filled in:
// headless WSL2 runtime, isolated Claude integration, the built-in telemetry
// blocks, 4 CPUs and 8 GiB, random root and workspace passwords, and password
// SSH access on.
func NewSandbox(name string) *Sandbox {
	ts := now()
	return &Sandbox{
		ID:                            NewID(),
		Name:                          name,
		Status:                        StatusStopped,
		Mode:                          ModeSandbox,
		ClaudeIntegrationMode:         ClaudeModeIsolated,
		Runtime:                       RuntimeWSL2,
		Timezone:                      DefaultTimezone,
		Locale:                        DefaultLocale,
		EgressSource:                  EgressSourceCustom,
		BypassMode:                    BypassModeInherit,
		DirectoryMapsJSON:             "[]",
		PersistentPortAttachmentsJSON: "[]",
		PortMapsJSON:                  "[]",
		SSHKeysJSON:                   "[]",
		SSHConfigsJSON:                "[]",
		GitIdentityJSON:               "{}",
		BypassRulesJSON:               "[]",
		TelemetryBlockRulesJSON:       jsonText(BuiltinTelemetryRules),
		LimaResourcesJSON:             `{"cpus": 4, "memory_gib": 8}`,
		RebuildPreservationJSON:       `{"cookies": false, "site_logins": false, "git_identity": false, "ssh_keys": false, "workspace_files": false}`,
		RootPassword:                  NewPassword(12),
		WorkspacePassword:             NewPassword(12),
		SSHAccessJSON:                 jsonText(SSHAccess{Enabled: true, PasswordAuthentication: true, AuthorizedKeys: []string{}}),
		FingerprintSeed:               strconv.FormatUint(uint64(randomUint32())&0x7FFFFFFF, 10),
		CreatedAt:                     ts,
		UpdatedAt:                     ts,
	}
}

// Egress is one row of the custom_egresses table: a share link the user
// supplied and the proxy outbound parsed from it.
type Egress struct {
	ID                 string
	Name               string
	NodeLink           string
	ProxyConfigJSON    string
	ProxySanitizedJSON string
	EgressLabel        string
	ExpiresAt          string
	CreatedAt          string
	UpdatedAt          string
}

// NewEgress parses a share link into an egress record. Only vless links are
// accepted: that is the outbound the host sing-box template carries.
func NewEgress(name, nodeLink string) (*Egress, error) {
	nodeLink = strings.TrimSpace(nodeLink)
	out, label, err := ParseVLESSLink(nodeLink)
	if err != nil {
		return nil, err
	}
	if name == "" {
		name = label
	}
	if name == "" {
		name = "egress"
	}
	ts := now()
	return &Egress{
		ID:              NewEgressID(),
		Name:            name,
		NodeLink:        nodeLink,
		ProxyConfigJSON: jsonText(out),
		EgressLabel:     name,
		CreatedAt:       ts,
		UpdatedAt:       ts,
	}, nil
}

// FreePort asks the operating system for a TCP port nothing is listening on.
func FreePort() (int, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port, nil
}

// ParseVLESSLink turns a vless:// share link into the sing-box outbound it
// names, and the link's fragment as its label.
//
//	vless://<uuid>@<host>:<port>?security=reality&sni=<name>&fp=chrome&pbk=<key>&sid=<id>&type=tcp#<label>
func ParseVLESSLink(link string) (map[string]any, string, error) {
	if !strings.HasPrefix(link, "vless://") {
		return nil, "", errors.New("unsupported share link: expected vless://")
	}
	u, err := url.Parse(link)
	if err != nil {
		return nil, "", fmt.Errorf("parse share link: %w", err)
	}
	host, portText := u.Hostname(), u.Port()
	if u.User == nil || host == "" || portText == "" {
		return nil, "", errors.New("share link needs a user, a server and a port")
	}
	port, err := strconv.Atoi(portText)
	if err != nil {
		return nil, "", fmt.Errorf("share link port: %w", err)
	}
	q := u.Query()
	out := map[string]any{
		"type":        "vless",
		"tag":         "proxy-out",
		"uuid":        u.User.Username(),
		"server":      host,
		"server_port": port,
	}
	if network := q.Get("type"); network != "" {
		out["network"] = network
	}
	if flow := q.Get("flow"); flow != "" {
		out["flow"] = flow
	}
	tls := map[string]any{}
	security := q.Get("security")
	if security == "" && q.Get("pbk") != "" {
		security = "reality"
	}
	switch security {
	case "reality":
		tls["enabled"] = true
		tls["reality"] = map[string]any{"enabled": true, "public_key": q.Get("pbk"), "short_id": q.Get("sid")}
	case "tls":
		tls["enabled"] = true
	default:
		// Plain transport: no tls block at all.
	}
	if sni := q.Get("sni"); sni != "" {
		tls["server_name"] = sni
	}
	if fp := q.Get("fp"); fp != "" {
		tls["utls"] = map[string]any{"enabled": true, "fingerprint": fp}
	}
	if _, ok := tls["enabled"]; ok {
		out["tls"] = tls
	}
	label, err := url.PathUnescape(u.Fragment)
	if err != nil {
		label = u.Fragment
	}
	return out, label, nil
}

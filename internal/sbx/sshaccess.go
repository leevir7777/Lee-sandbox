package sbx

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// SSHAlias is the host alias a sandbox is reached under: the distribution
// name, which keeps the id's underscore (lee-sandbox-sbx_ab12...).
func (s *Sandbox) SSHAlias() string { return DistroPrefix + s.ID }

// SSHAccessConfig is a rendered ssh config of a sandbox, with the files it
// names.
type SSHAccessConfig struct {
	Alias   string
	Config  string // path of the config file
	Command string // ssh command line that enters the sandbox
	Port    int
	User    string
	HostKey string // the guest's public host key, as known_hosts records it
}

// renderSSHConfig writes the Host block of a sandbox. The host key is pinned
// to the guest's own key under an alias specific to the sandbox, its identity
// epoch and its port, so that a rebuilt sandbox is noticed rather than
// silently trusted.
func renderSSHConfig(alias string, epoch, port int, user, knownHosts string, passwordAuth bool) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Host %s\n", alias)
	b.WriteString("  HostName 127.0.0.1\n")
	fmt.Fprintf(&b, "  Port %d\n", port)
	fmt.Fprintf(&b, "  User %s\n", user)
	methods := "publickey"
	if passwordAuth {
		methods = "publickey,password"
	}
	fmt.Fprintf(&b, "  PreferredAuthentications %s\n", methods)
	b.WriteString("  PubkeyAuthentication yes\n")
	fmt.Fprintf(&b, "  PasswordAuthentication %s\n", yesNo(passwordAuth))
	b.WriteString("  StrictHostKeyChecking accept-new\n")
	fmt.Fprintf(&b, "  UserKnownHostsFile \"%s\"\n", knownHosts)
	fmt.Fprintf(&b, "  HostKeyAlias %s-%d-%d\n", alias, epoch, port)
	b.WriteString("  IdentitiesOnly yes\n")
	return b.String()
}

func yesNo(b bool) string {
	if b {
		return "yes"
	}
	return "no"
}

// hostKeyAlias is the name a sandbox's host key is stored under.
func hostKeyAlias(alias string, epoch, port int) string {
	return fmt.Sprintf("%s-%d-%d", alias, epoch, port)
}

// WriteSSHAccess writes ssh-access/<alias>/{config,known_hosts} of a sandbox
// and the aliases.config that includes them all. hostKey is the guest's
// public host key line (type and key, without a host name).
func (p Paths) WriteSSHAccess(sb *Sandbox, port int, hostKey string) (SSHAccessConfig, error) {
	var access SSHAccess
	jsonUnmarshal(sb.SSHAccessJSON, &access)
	dir := filepath.Join(p.SSHAccessDir(), sb.ID)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return SSHAccessConfig{}, err
	}
	knownHosts := filepath.Join(dir, "known_hosts")
	alias := sb.SSHAlias()
	config := renderSSHConfig(alias, sb.IdentityEpoch, port, "workspace", knownHosts, access.Enabled && access.PasswordAuthentication)
	configPath := filepath.Join(dir, "config")
	if err := os.WriteFile(configPath, []byte(config), 0o600); err != nil {
		return SSHAccessConfig{}, err
	}
	line := hostKeyAlias(alias, sb.IdentityEpoch, port) + " " + strings.TrimSpace(hostKey) + "\n"
	if err := os.WriteFile(knownHosts, []byte(line), 0o600); err != nil {
		return SSHAccessConfig{}, err
	}
	if err := p.refreshAliasesConfig(); err != nil {
		return SSHAccessConfig{}, err
	}
	return SSHAccessConfig{
		Alias:   alias,
		Config:  configPath,
		Command: fmt.Sprintf("ssh -F \"%s\" %s", configPath, alias),
		Port:    port,
		User:    "workspace",
		HostKey: line,
	}, nil
}

// refreshAliasesConfig rewrites ssh-access/aliases.config: one Include line
// per sandbox that has a config, so that a single Include of this file in the
// user's ~/.ssh/config admits every sandbox.
func (p Paths) refreshAliasesConfig() error {
	dir := p.SSHAccessDir()
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	var b strings.Builder
	for _, e := range entries {
		config := filepath.Join(dir, e.Name(), "config")
		if !e.IsDir() {
			continue
		}
		if _, err := os.Stat(config); err != nil {
			continue
		}
		fmt.Fprintf(&b, "Include \"%s\"\n", config)
	}
	return os.WriteFile(filepath.Join(dir, "aliases.config"), []byte(b.String()), 0o600)
}

// SSHAccess returns the rendered access of a sandbox, or an error saying why
// the sandbox cannot be entered yet.
func (p Paths) SSHAccess(sb *Sandbox) (SSHAccessConfig, error) {
	ports, err := p.LoadPorts(sb.ID)
	if err != nil {
		return SSHAccessConfig{}, err
	}
	alias := sb.SSHAlias()
	configPath := filepath.Join(p.SSHAccessDir(), sb.ID, "config")
	if _, err := os.Stat(configPath); err != nil {
		return SSHAccessConfig{}, fmt.Errorf("sbx: sandbox %s has not been started yet; start it to create its SSH access", sb.Name)
	}
	return SSHAccessConfig{
		Alias:   alias,
		Config:  configPath,
		Command: fmt.Sprintf("ssh -F \"%s\" %s", configPath, alias),
		Port:    ports.SSH,
		User:    "workspace",
	}, nil
}

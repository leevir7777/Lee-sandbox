package sbxguest

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"time"
)

// StateFileName is the agent's state and health file, under StateDirectory.
const StateFileName = "state.json"

// The values of State.State and State.Firewall.
const (
	StateRunning = "running"
	StateStopped = "stopped"
	StateFailed  = "failed"

	FirewallSynced   = "synced"
	FirewallCleared  = "cleared"
	FirewallUnsynced = "unsynced"
)

// State is what the agent records about itself: whether it is running, which
// boot of the guest it belongs to, and whether the firewall is in force. The
// host reads it to tell a live agent from the remains of an earlier one.
type State struct {
	SchemaVersion int    `json:"schema_version"`
	SandboxID     string `json:"sandbox_id,omitempty"`
	State         string `json:"state"`
	Firewall      string `json:"firewall"`
	ProxyHost     string `json:"proxy_host"`
	ProxyPort     int    `json:"proxy_port"`
	DNSListen     string `json:"dns_listen,omitempty"`
	PID           int    `json:"pid"`
	BootID        string `json:"boot_id"`
	StartedAt     string `json:"started_at,omitempty"`
	UpdatedAt     string `json:"updated_at"`
	Syncs         int    `json:"firewall_syncs"`
	Error         string `json:"error,omitempty"`
}

// StatePath is the state file of a configuration.
// StatePath is the state file of an agent under a configuration. It is a
// guest path, so it is always joined with forward slashes: the host, which may
// be Windows, hands it to a guest shell.
func StatePath(c Config) string { return path.Join(c.WithDefaults().StateDirectory, StateFileName) }

// NewState is the state of an agent that has just started under a configuration.
func NewState(c Config, bootID string, pid int) State {
	now := time.Now().UTC().Format(time.RFC3339)
	c = c.WithDefaults()
	return State{
		SchemaVersion: SchemaVersion, SandboxID: c.SandboxID, State: StateRunning,
		Firewall: FirewallSynced, ProxyHost: c.ProxyHost, ProxyPort: c.ProxyPort,
		DNSListen: c.DNSListen, PID: pid, BootID: bootID, StartedAt: now, UpdatedAt: now,
	}
}

// RenderState encodes a state.
func RenderState(s State) []byte {
	if s.UpdatedAt == "" {
		s.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
	}
	data, _ := json.MarshalIndent(s, "", "  ")
	return append(data, '\n')
}

// ParseState decodes a state file.
func ParseState(data []byte) (State, error) {
	var s State
	if err := json.Unmarshal(data, &s); err != nil {
		return s, fmt.Errorf("parse guest runtime state: %w", err)
	}
	return s, nil
}

// WriteState writes a state file atomically with mode 0600.
func WriteState(c Config, s State) error {
	path := StatePath(c)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, RenderState(s), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// ReadState reads the state file of a configuration.
func ReadState(c Config) (State, error) {
	data, err := os.ReadFile(StatePath(c))
	if err != nil {
		return State{}, err
	}
	return ParseState(data)
}

// ErrNotEnforced is what the daemon records when the ruleset is not in force.
var ErrNotEnforced = errors.New("the output chain does not carry the drop policy and every rule")

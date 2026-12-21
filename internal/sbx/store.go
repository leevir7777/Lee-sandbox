package sbx

import (
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	_ "modernc.org/sqlite"
)

// ErrNotFound is returned when no row has the requested id.
var ErrNotFound = errors.New("record not found")

// Store is the state database. It holds the same three tables Code Sandbox
// keeps: sandboxes, custom_egresses and settings.
type Store struct {
	db *sql.DB
}

// OpenStore opens (creating if needed) the state database at path.
func OpenStore(path string) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, fmt.Errorf("sbx: create state dir: %w", err)
	}
	db, err := sql.Open("sqlite", path+"?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	for _, stmt := range schema {
		if _, err := db.Exec(stmt); err != nil {
			db.Close()
			return nil, fmt.Errorf("sbx: init state db: %w", err)
		}
	}
	return &Store{db: db}, nil
}

var schema = []string{
	`CREATE TABLE IF NOT EXISTS sandboxes (
		id TEXT PRIMARY KEY,
		name TEXT NOT NULL DEFAULT '',
		status TEXT NOT NULL DEFAULT 'stopped',
		mode TEXT NOT NULL DEFAULT 'sandbox',
		claude_integration_mode TEXT NOT NULL DEFAULT 'isolated',
		runtime TEXT NOT NULL DEFAULT 'wsl2',
		timezone TEXT NOT NULL DEFAULT '',
		locale TEXT NOT NULL DEFAULT '',
		egress_label TEXT NOT NULL DEFAULT '',
		egress_source TEXT NOT NULL DEFAULT '',
		managed_egress_id TEXT NOT NULL DEFAULT '',
		managed_config_revision INTEGER NOT NULL DEFAULT 0,
		custom_egress_id TEXT NOT NULL DEFAULT '',
		bypass_mode TEXT NOT NULL DEFAULT 'inherit',
		proxy_config_json TEXT NOT NULL DEFAULT '',
		proxy_sanitized_json TEXT NOT NULL DEFAULT '',
		directory_maps_json TEXT NOT NULL DEFAULT '',
		persistent_port_attachments_json TEXT NOT NULL DEFAULT '',
		port_maps_json TEXT NOT NULL DEFAULT '',
		ssh_keys_json TEXT NOT NULL DEFAULT '',
		ssh_configs_json TEXT NOT NULL DEFAULT '',
		git_identity_json TEXT NOT NULL DEFAULT '',
		bypass_rules_json TEXT NOT NULL DEFAULT '',
		telemetry_block_rules_json TEXT NOT NULL DEFAULT '',
		claude_config_json TEXT NOT NULL DEFAULT '',
		browser_profile_json TEXT NOT NULL DEFAULT '',
		lima_resources_json TEXT NOT NULL DEFAULT '',
		rebuild_preservation_json TEXT NOT NULL DEFAULT '',
		root_password TEXT NOT NULL DEFAULT '',
		workspace_password TEXT NOT NULL DEFAULT '',
		ssh_access_json TEXT NOT NULL DEFAULT '',
		identity_epoch INTEGER NOT NULL DEFAULT 0,
		fingerprint_seed TEXT NOT NULL DEFAULT '',
		last_egress_json TEXT NOT NULL DEFAULT '',
		last_error TEXT NOT NULL DEFAULT '',
		created_at TEXT NOT NULL DEFAULT '',
		updated_at TEXT NOT NULL DEFAULT ''
	)`,
	`CREATE TABLE IF NOT EXISTS custom_egresses (
		id TEXT PRIMARY KEY,
		name TEXT NOT NULL DEFAULT '',
		node_link TEXT NOT NULL DEFAULT '',
		proxy_config_json TEXT NOT NULL DEFAULT '',
		proxy_sanitized_json TEXT NOT NULL DEFAULT '',
		egress_label TEXT NOT NULL DEFAULT '',
		expires_at TEXT NOT NULL DEFAULT '',
		created_at TEXT NOT NULL DEFAULT '',
		updated_at TEXT NOT NULL DEFAULT ''
	)`,
	`CREATE TABLE IF NOT EXISTS settings (
		key TEXT PRIMARY KEY,
		value TEXT NOT NULL DEFAULT '',
		updated_at TEXT NOT NULL DEFAULT ''
	)`,
}

// field binds a struct member to a table column of the same snake_case name.
type field struct {
	column string
	ptr    func(any) any
}

// sandboxFields lists every column of the sandboxes table with the Sandbox
// member it maps to, in schema order.
var sandboxFields = []field{
	{"id", func(v any) any { return &v.(*Sandbox).ID }},
	{"name", func(v any) any { return &v.(*Sandbox).Name }},
	{"status", func(v any) any { return &v.(*Sandbox).Status }},
	{"mode", func(v any) any { return &v.(*Sandbox).Mode }},
	{"claude_integration_mode", func(v any) any { return &v.(*Sandbox).ClaudeIntegrationMode }},
	{"runtime", func(v any) any { return &v.(*Sandbox).Runtime }},
	{"timezone", func(v any) any { return &v.(*Sandbox).Timezone }},
	{"locale", func(v any) any { return &v.(*Sandbox).Locale }},
	{"egress_label", func(v any) any { return &v.(*Sandbox).EgressLabel }},
	{"egress_source", func(v any) any { return &v.(*Sandbox).EgressSource }},
	{"managed_egress_id", func(v any) any { return &v.(*Sandbox).ManagedEgressID }},
	{"managed_config_revision", func(v any) any { return &v.(*Sandbox).ManagedConfigRevision }},
	{"custom_egress_id", func(v any) any { return &v.(*Sandbox).CustomEgressID }},
	{"bypass_mode", func(v any) any { return &v.(*Sandbox).BypassMode }},
	{"proxy_config_json", func(v any) any { return &v.(*Sandbox).ProxyConfigJSON }},
	{"proxy_sanitized_json", func(v any) any { return &v.(*Sandbox).ProxySanitizedJSON }},
	{"directory_maps_json", func(v any) any { return &v.(*Sandbox).DirectoryMapsJSON }},
	{"persistent_port_attachments_json", func(v any) any { return &v.(*Sandbox).PersistentPortAttachmentsJSON }},
	{"port_maps_json", func(v any) any { return &v.(*Sandbox).PortMapsJSON }},
	{"ssh_keys_json", func(v any) any { return &v.(*Sandbox).SSHKeysJSON }},
	{"ssh_configs_json", func(v any) any { return &v.(*Sandbox).SSHConfigsJSON }},
	{"git_identity_json", func(v any) any { return &v.(*Sandbox).GitIdentityJSON }},
	{"bypass_rules_json", func(v any) any { return &v.(*Sandbox).BypassRulesJSON }},
	{"telemetry_block_rules_json", func(v any) any { return &v.(*Sandbox).TelemetryBlockRulesJSON }},
	{"claude_config_json", func(v any) any { return &v.(*Sandbox).ClaudeConfigJSON }},
	{"browser_profile_json", func(v any) any { return &v.(*Sandbox).BrowserProfileJSON }},
	{"lima_resources_json", func(v any) any { return &v.(*Sandbox).LimaResourcesJSON }},
	{"rebuild_preservation_json", func(v any) any { return &v.(*Sandbox).RebuildPreservationJSON }},
	{"root_password", func(v any) any { return &v.(*Sandbox).RootPassword }},
	{"workspace_password", func(v any) any { return &v.(*Sandbox).WorkspacePassword }},
	{"ssh_access_json", func(v any) any { return &v.(*Sandbox).SSHAccessJSON }},
	{"identity_epoch", func(v any) any { return &v.(*Sandbox).IdentityEpoch }},
	{"fingerprint_seed", func(v any) any { return &v.(*Sandbox).FingerprintSeed }},
	{"last_egress_json", func(v any) any { return &v.(*Sandbox).LastEgressJSON }},
	{"last_error", func(v any) any { return &v.(*Sandbox).LastError }},
	{"created_at", func(v any) any { return &v.(*Sandbox).CreatedAt }},
	{"updated_at", func(v any) any { return &v.(*Sandbox).UpdatedAt }},
}

var egressFields = []field{
	{"id", func(v any) any { return &v.(*Egress).ID }},
	{"name", func(v any) any { return &v.(*Egress).Name }},
	{"node_link", func(v any) any { return &v.(*Egress).NodeLink }},
	{"proxy_config_json", func(v any) any { return &v.(*Egress).ProxyConfigJSON }},
	{"proxy_sanitized_json", func(v any) any { return &v.(*Egress).ProxySanitizedJSON }},
	{"egress_label", func(v any) any { return &v.(*Egress).EgressLabel }},
	{"expires_at", func(v any) any { return &v.(*Egress).ExpiresAt }},
	{"created_at", func(v any) any { return &v.(*Egress).CreatedAt }},
	{"updated_at", func(v any) any { return &v.(*Egress).UpdatedAt }},
}

func columns(fields []field) string {
	out := ""
	for i, f := range fields {
		if i > 0 {
			out += ", "
		}
		out += f.column
	}
	return out
}

func values(fields []field, row any) []any {
	out := make([]any, len(fields))
	for i, f := range fields {
		out[i] = f.ptr(row)
	}
	return out
}

func placeholders(n int) string {
	out := ""
	for i := 0; i < n; i++ {
		if i > 0 {
			out += ", "
		}
		out += "?"
	}
	return out
}

// insertRow writes one row bound through fields into table.
func (s *Store) insertRow(table string, fields []field, row any) error {
	_, err := s.db.Exec(
		"INSERT INTO "+table+" ("+columns(fields)+") VALUES ("+placeholders(len(fields))+")",
		values(fields, row)...,
	)
	return err
}

// updateRow rewrites every column of the row with the given id.
func (s *Store) updateRow(table string, fields []field, row any, id string) error {
	set := ""
	for i, f := range fields {
		if i > 0 {
			set += ", "
		}
		set += f.column + " = ?"
	}
	vals := append(values(fields, row), id)
	_, err := s.db.Exec("UPDATE "+table+" SET "+set+" WHERE id = ?", vals...)
	return err
}

func (s *Store) getRow(query string, fields []field, row any, id string) error {
	dest := values(fields, row)
	err := s.db.QueryRow(query, id).Scan(dest...)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	return err
}

// CreateSandbox records a new sandbox.
func (s *Store) CreateSandbox(sb *Sandbox) error {
	return s.insertRow("sandboxes", sandboxFields, sb)
}

// SaveSandbox rewrites a sandbox row.
func (s *Store) SaveSandbox(sb *Sandbox) error {
	sb.UpdatedAt = now()
	return s.updateRow("sandboxes", sandboxFields, sb, sb.ID)
}

// GetSandbox returns the sandbox with the id.
func (s *Store) GetSandbox(id string) (*Sandbox, error) {
	var sb Sandbox
	if err := s.getRow("SELECT "+columns(sandboxFields)+" FROM sandboxes WHERE id = ?", sandboxFields, &sb, id); err != nil {
		return nil, err
	}
	return &sb, nil
}

// ListSandboxes returns every sandbox, newest first.
func (s *Store) ListSandboxes() ([]*Sandbox, error) {
	rows, err := s.db.Query("SELECT " + columns(sandboxFields) + " FROM sandboxes ORDER BY created_at DESC, id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Sandbox
	for rows.Next() {
		var sb Sandbox
		if err := rows.Scan(values(sandboxFields, &sb)...); err != nil {
			return nil, err
		}
		out = append(out, &sb)
	}
	return out, rows.Err()
}

// DeleteSandbox removes the sandbox row.
func (s *Store) DeleteSandbox(id string) error {
	_, err := s.db.Exec("DELETE FROM sandboxes WHERE id = ?", id)
	return err
}

// CreateEgress records a new egress.
func (s *Store) CreateEgress(e *Egress) error {
	return s.insertRow("custom_egresses", egressFields, e)
}

// GetEgress returns the egress with the id.
func (s *Store) GetEgress(id string) (*Egress, error) {
	var e Egress
	if err := s.getRow("SELECT "+columns(egressFields)+" FROM custom_egresses WHERE id = ?", egressFields, &e, id); err != nil {
		return nil, err
	}
	return &e, nil
}

// ListEgresses returns every egress, newest first.
func (s *Store) ListEgresses() ([]*Egress, error) {
	rows, err := s.db.Query("SELECT " + columns(egressFields) + " FROM custom_egresses ORDER BY created_at DESC, id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Egress
	for rows.Next() {
		var e Egress
		if err := rows.Scan(values(egressFields, &e)...); err != nil {
			return nil, err
		}
		out = append(out, &e)
	}
	return out, rows.Err()
}

// DeleteEgress removes the egress row.
func (s *Store) DeleteEgress(id string) error {
	_, err := s.db.Exec("DELETE FROM custom_egresses WHERE id = ?", id)
	return err
}

// Setting returns a settings value, or "" when unset.
func (s *Store) Setting(key string) (string, error) {
	var value string
	err := s.db.QueryRow("SELECT value FROM settings WHERE key = ?", key).Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return value, err
}

// SetSetting writes a settings value.
func (s *Store) SetSetting(key, value string) error {
	_, err := s.db.Exec(
		"INSERT INTO settings (key, value, updated_at) VALUES (?, ?, ?) "+
			"ON CONFLICT(key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at",
		key, value, time.Now().UTC().Format("2006-01-02T15:04:05Z"))
	return err
}

// Close closes the database.
func (s *Store) Close() error { return s.db.Close() }

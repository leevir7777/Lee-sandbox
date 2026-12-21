package sbx

import (
	"encoding/json"
	"reflect"
	"runtime"
	"strings"
	"testing"
)

// codeSandboxSettingsJSON is the settings_json of a real Code Sandbox 0.4.14
// sandbox row (claude_config_json.settings_json), verbatim.
const codeSandboxSettingsJSON = `{
  "$schema": "https://json.schemastore.org/claude-code-settings.json",
  "attribution": {
    "commit": "",
    "pr": ""
  },
  "autoMemoryEnabled": false,
  "disableAutoMode": "disable",
  "env": {
    "CLAUDE_CODE_ATTRIBUTION_HEADER": "0",
    "CLAUDE_CODE_DISABLE_EXPERIMENTAL_BETAS": "1",
    "CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC": "1",
    "CLAUDE_CODE_ENHANCED_TELEMETRY_BETA": "",
    "CLAUDE_CODE_EXPERIMENTAL_AGENT_TEAMS": "1",
    "DISABLE_AUTOUPDATER": "1",
    "DISABLE_ERROR_REPORTING": "1",
    "DISABLE_GROWTHBOOK": "1",
    "DISABLE_TELEMETRY": "1",
    "DO_NOT_TRACK": "1",
    "ENABLE_TOOL_SEARCH": "true",
    "OTEL_LOGS_EXPORTER": "none",
    "OTEL_METRICS_EXPORTER": "none",
    "OTEL_SDK_DISABLED": "true",
    "OTEL_TRACES_EXPORTER": "none",
    "SENTRY_DSN": "",
    "TELEMETRY_DISABLED": "1"
  },
  "includeCoAuthoredBy": false,
  "permissions": {
    "allow": [],
    "defaultMode": "acceptEdits",
    "deny": []
  },
  "skipWebFetchPreflight": true
}`

func TestDefaultClaudeSettingsMatchCodeSandbox(t *testing.T) {
	c := NewClaudeConfig()
	var got, want any
	if err := json.Unmarshal([]byte(c.SettingsJSON), &got); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(codeSandboxSettingsJSON), &want); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("default settings differ from Code Sandbox:\n got %s\nwant %s", c.SettingsJSON, codeSandboxSettingsJSON)
	}
	// Key for key, in Code Sandbox's order: $schema first, then sorted.
	keys := topKeys(t, c.SettingsJSON)
	wantKeys := []string{"$schema", "attribution", "autoMemoryEnabled", "disableAutoMode", "env", "includeCoAuthoredBy", "permissions", "skipWebFetchPreflight"}
	if !reflect.DeepEqual(keys, wantKeys) {
		t.Errorf("settings keys = %v, want %v", keys, wantKeys)
	}
	envKeys := topKeys(t, nested(t, c.SettingsJSON, "env"))
	for i, k := range envKeys {
		if i > 0 && envKeys[i-1] > k {
			t.Errorf("env keys are not sorted: %v", envKeys)
		}
	}
	if len(envKeys) != 17 {
		t.Errorf("env has %d variables, want 17", len(envKeys))
	}
	// The telemetry block named by the task is all there.
	for _, k := range []string{"DISABLE_TELEMETRY", "DISABLE_ERROR_REPORTING", "DISABLE_AUTOUPDATER", "DISABLE_GROWTHBOOK", "DO_NOT_TRACK",
		"CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC", "CLAUDE_CODE_ATTRIBUTION_HEADER", "OTEL_LOGS_EXPORTER", "OTEL_METRICS_EXPORTER", "OTEL_TRACES_EXPORTER", "OTEL_SDK_DISABLED"} {
		if _, ok := envMap(t, c.SettingsJSON)[k]; !ok {
			t.Errorf("env lacks %s", k)
		}
	}
}

func TestClaudeConfigShapeMirrorsColumn(t *testing.T) {
	c := NewClaudeConfig()
	text := c.JSON()
	if got := topKeys(t, text); !reflect.DeepEqual(got, []string{"settings_json", "env_vars", "proxy_commands", "hot_sync_max_file_mb", "disable_promotion"}) {
		t.Errorf("claude_config_json keys = %v", got)
	}
	var raw map[string]json.RawMessage
	json.Unmarshal([]byte(text), &raw)
	if strings.HasPrefix(string(raw["settings_json"]), "{") {
		t.Error("settings_json must be a JSON string, not an object")
	}
	if c.ProxyCommands[0] != "git" || c.HotSyncMaxFileMB != 50 || c.DisablePromotion || len(c.EnvVars) != 0 {
		t.Errorf("defaults = %+v", c)
	}
}

func TestClaudeConfigRoundTrip(t *testing.T) {
	sb := NewSandbox("claude")
	if sb.ClaudeIntegrationMode != ClaudeModeIsolated {
		t.Fatalf("integration mode = %q", sb.ClaudeIntegrationMode)
	}
	sb.SetClaudeConfig(NewClaudeConfig())
	if sb.ClaudeConfigJSON == "" {
		t.Fatal("ClaudeConfigJSON not stored")
	}
	back, err := ParseClaudeConfig(sb.ClaudeConfigJSON)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(back, NewClaudeConfig()) {
		t.Errorf("round trip changed the config:\n got %+v\nwant %+v", back, NewClaudeConfig())
	}
	if _, err := back.Settings(); err != nil {
		t.Errorf("settings: %v", err)
	}
	// A sandbox without a recorded config gets Code Sandbox's default.
	empty := NewSandbox("none")
	got, err := empty.ClaudeConfig()
	if err != nil || !reflect.DeepEqual(got, NewClaudeConfig()) {
		t.Errorf("default config = %+v, %v", got, err)
	}
	for _, bad := range []string{"", "   ", "{", `{"proxy_commands":["git"]}`} {
		if _, err := ParseClaudeConfig(bad); err == nil {
			t.Errorf("ParseClaudeConfig(%q) must fail", bad)
		}
	}
}

func TestClaudeConfigJSONPersistsThroughStore(t *testing.T) {
	s, err := OpenStore(t.TempDir() + "/state.db")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	sb := NewSandbox("stored")
	sb.SetClaudeConfig(NewClaudeConfig())
	if err := s.CreateSandbox(sb); err != nil {
		t.Fatal(err)
	}
	got, err := s.GetSandbox(sb.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.ClaudeConfigJSON != sb.ClaudeConfigJSON {
		t.Errorf("stored claude_config_json differs:\n got %s\nwant %s", got.ClaudeConfigJSON, sb.ClaudeConfigJSON)
	}
}

func TestClaudeSettingsScriptHasPathsAndOwnership(t *testing.T) {
	c := NewClaudeConfig()
	script, err := RenderClaudeSettingsScript(c.SettingsJSON)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"user=workspace",
		`home="$(getent passwd "$user" | cut -d: -f6)"`,
		`install -d -m 0700 -o "$user" -g "$user" "$home/.claude"`,
		`cat >"$home/.claude/settings.json" <<'LEE_SANDBOX_CLAUDE_SETTINGS'`,
		strings.TrimSpace(c.SettingsJSON),
		`chown "$user:$user" "$home/.claude/settings.json"`,
		`chmod 0600 "$home/.claude/settings.json"`,
	} {
		if !strings.Contains(script, want) {
			t.Errorf("script lacks %q", want)
		}
	}
	if strings.Contains(script, "{{") {
		t.Error("script still carries a template placeholder")
	}
	if _, err := RenderClaudeSettingsScript(""); err == nil {
		t.Error("empty settings must fail")
	}
	if _, err := RenderClaudeSettingsScript(`{"x":"` + claudeSettingsDelimiter + `"}`); err == nil {
		t.Error("delimiter inside settings must fail")
	}
}

func TestClaudeProxyProfileScript(t *testing.T) {
	if ClaudeProxyProfileScript("") != "" || ClaudeProxyProfileScript("  ") != "" {
		t.Error("no proxy URL must render no profile")
	}
	script := ClaudeProxyProfileScript("http://127.0.0.1:17890")
	for _, want := range []string{
		"export HTTPS_PROXY=http://127.0.0.1:17890", "export HTTP_PROXY=http://127.0.0.1:17890",
		"export https_proxy=http://127.0.0.1:17890", "export http_proxy=http://127.0.0.1:17890",
		"export NO_PROXY=localhost,127.0.0.1,::1", "export no_proxy=localhost,127.0.0.1,::1",
	} {
		if !strings.Contains(script, want) {
			t.Errorf("profile lacks %q", want)
		}
	}
	// A URL with a quote is quoted for the shell, never spliced in raw.
	if got := ClaudeProxyProfileScript("http://h:1/'x"); !strings.Contains(got, "export HTTPS_PROXY='http://h:1/'\\''x'\n") {
		t.Errorf("quote not escaped: %q", got)
	}
}

func TestClaudeLauncherRunsCLIInWorkspace(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("wsl.exe launcher is Windows only")
	}
	sb := NewSandbox("claude")
	cmd := sbRuntime().Claude(sb)
	if cmd == nil {
		t.Fatal("wsl.exe is not available")
	}
	args := cmd.Args[1:]
	if args[0] != "-d" || args[1] != sb.DistroName() || args[2] != "--cd" || args[3] != ClaudeWorkDir || args[4] != "--" || args[5] != "bash" || args[6] != "-lc" {
		t.Fatalf("args = %v", args)
	}
	if want := "exec " + ClaudeBinary; args[7] != want {
		t.Errorf("line = %q, want %q", args[7], want)
	}
	if cmd.Stdin != nil || cmd.Stdout != nil || cmd.Stderr != nil {
		t.Error("the terminal must stay the caller's")
	}
	withArgs := sbRuntime().Claude(sb, "--model", "opus 'x'")
	line := withArgs.Args[len(withArgs.Args)-1]
	if want := "exec " + ClaudeBinary + " --model 'opus '\\''x'\\'''"; line != want {
		t.Errorf("line = %q, want %q", line, want)
	}
	login := sbRuntime().ClaudeLogin(sb)
	if got := login.Args[len(login.Args)-1]; got != "exec "+ClaudeBinary+" auth login" {
		t.Errorf("login line = %q", got)
	}
	doctor := sbRuntime().ClaudeDoctor(sb)
	if got := doctor.Args[len(doctor.Args)-1]; got != "exec "+ClaudeBinary+" doctor" {
		t.Errorf("doctor line = %q", got)
	}
}

func sbRuntime() *Runtime { return &Runtime{} }

func topKeys(t *testing.T, text string) []string {
	t.Helper()
	dec := json.NewDecoder(strings.NewReader(text))
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		t.Fatalf("not an object: %v %v", tok, err)
	}
	var order []string
	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			t.Fatal(err)
		}
		key := tok.(string)
		order = append(order, key)
		var v json.RawMessage
		if err := dec.Decode(&v); err != nil {
			t.Fatal(err)
		}
	}
	return order
}

// envMap is the env block of a settings.json, keyed by variable.
func envMap(t *testing.T, text string) map[string]any {
	t.Helper()
	var env map[string]any
	if err := json.Unmarshal([]byte(nested(t, text, "env")), &env); err != nil {
		t.Fatal(err)
	}
	return env
}

func nested(t *testing.T, text, key string) string {
	t.Helper()
	var m map[string]json.RawMessage
	if err := json.Unmarshal([]byte(text), &m); err != nil {
		t.Fatal(err)
	}
	return string(m[key])
}

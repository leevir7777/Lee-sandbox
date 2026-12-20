package cage

import (
	"strings"
	"testing"
)

func TestClaudeCallbackGuardScriptContent(t *testing.T) {
	// The guard script must block the claude:/claude-nest:/... protocol schemes
	// Code Sandbox blocks. Verify the exact protocol list is present.
	for _, scheme := range []string{
		"claude", "claude-dev", "claude-nest", "claude-nest-dev", "claude-nest-prod",
	} {
		if !strings.Contains(claudeCallbackGuardScript, scheme) {
			t.Errorf("guard script missing scheme %q", scheme)
		}
	}
	// The script must hook the navigation surface Code Sandbox hooks.
	for _, hook := range []string{
		"window.navigation",
		"window.open",
		"addEventListener('click'",
		"addEventListener('auxclick'",
		"addEventListener('submit'",
		"preventDefault",
	} {
		if !strings.Contains(claudeCallbackGuardScript, hook) {
			t.Errorf("guard script missing hook %q", hook)
		}
	}
}

func TestIsClaudePage(t *testing.T) {
	cases := []struct {
		url  string
		want bool
	}{
		{"https://claude.ai/login", true},
		{"https://www.claude.ai/", true},
		{"https://claude.com/cai/login", true},
		{"https://CLAUDE.AI/oauth", true},
		{"https://example.com", false},
		{"about:blank", false},
		{"", false},
	}
	for _, c := range cases {
		if got := isClaudePage(c.url); got != c.want {
			t.Errorf("isClaudePage(%q) = %v, want %v", c.url, got, c.want)
		}
	}
}

func TestSetSessionKeyRejectsEmpty(t *testing.T) {
	// No browser is running; the empty-value guard must fire before any dial.
	if err := SetSessionKey(t.Context(), 1, ""); err == nil {
		t.Error("expected error for empty session key")
	}
}

package wsl2

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestSafeName(t *testing.T) {
	cases := map[string]string{
		"my sandbox":      "my-sandbox",
		"  spaced  name ": "spaced-name",
		"café":            "caf", // non-ASCII bytes collapse to a hyphen then trim
		"":                "sandbox",
		"already-safe":    "already-safe",
	}
	for in, want := range cases {
		got := SafeName(in)
		if got != want {
			t.Errorf("SafeName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestSafeNameNeverEmpty(t *testing.T) {
	// SafeName must never return an empty or hyphen-only name: a distribution
	// needs a non-empty identifier.
	for _, in := range []string{"!!!", "___", "---", "   ", "汉字", "ééé"} {
		got := SafeName(in)
		if strings.Trim(got, "-") == "" {
			t.Errorf("SafeName(%q) returned empty-ish %q", in, got)
		}
	}
}

func TestSameWSLDistroName(t *testing.T) {
	if !SameWSLDistroName("Lee-Sandbox-abc", "lee-sandbox-abc") {
		t.Error("distro names should compare case-insensitively")
	}
	if SameWSLDistroName("a", "b") {
		t.Error("distinct distro names must not compare equal")
	}
}

func TestInstanceStorageName(t *testing.T) {
	got := InstanceStorageName("sbx-65b036fc5e34b189")
	if got != "lee-sandbox-sbx-65b036fc5e34b189" {
		t.Errorf("InstanceStorageName = %q", got)
	}
}

func TestDistroNameFor(t *testing.T) {
	got := DistroNameFor("my sandbox")
	if got != "lee-sandbox-my-sandbox" {
		t.Errorf("DistroNameFor = %q", got)
	}
}

func TestPrepareWSLStorageDirectory(t *testing.T) {
	base := t.TempDir()
	dir, err := PrepareWSLStorageDirectory(base, "sbx-1")
	if err != nil {
		t.Fatalf("PrepareWSLStorageDirectory: %v", err)
	}
	want := filepath.Join(base, "lee-sandbox-sbx-1")
	if dir != want {
		t.Errorf("dir = %q, want %q", dir, want)
	}
}

func TestPrepareWSLStorageDirectoryRejectsEmpty(t *testing.T) {
	if _, err := PrepareWSLStorageDirectory("", "sbx"); err == nil {
		t.Error("empty base dir should fail")
	}
	if _, err := PrepareWSLStorageDirectory(t.TempDir(), ""); err == nil {
		t.Error("empty sandbox id should fail")
	}
}

func TestValidateWSLStoragePath(t *testing.T) {
	base := t.TempDir()
	if err := ValidateWSLStoragePath(base, filepath.Join(base, "x")); err != nil {
		t.Errorf("in-base path rejected: %v", err)
	}
	if err := ValidateWSLStoragePath(base, base); err != nil {
		t.Errorf("base path itself rejected: %v", err)
	}
	if err := ValidateWSLStoragePath(base, filepath.Join(t.TempDir(), "other")); err == nil {
		t.Error("path outside base dir should be rejected")
	}
	if err := ValidateWSLStoragePath(base, "relative/path"); err == nil {
		t.Error("relative path should be rejected")
	}
}

func TestShellQuote(t *testing.T) {
	if got := ShellQuote("plain"); got != "plain" {
		t.Errorf("plain value quoted as %q", got)
	}
	if got := ShellQuote("a b"); got != "'a b'" {
		t.Errorf("spaced value quoted as %q", got)
	}
	if got := ShellQuote(""); got != "''" {
		t.Errorf("empty value quoted as %q", got)
	}
	if got := ShellQuote("it's"); got != `'it'\''s'` {
		t.Errorf("quote-containing value quoted as %q", got)
	}
}

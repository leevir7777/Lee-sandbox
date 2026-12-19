package claudeinject

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestScriptsEmbedded(t *testing.T) {
	names := ScriptNames()
	required := []string{
		"cs.cjs", "bootstrap.cjs", "split-sdk.cjs", "desktop-lifecycle.cjs",
		"eipc-policy.cjs", "eipc-policy-table.cjs", "identity-surface.cjs",
	}
	got := map[string]bool{}
	for _, n := range names {
		got[n] = true
	}
	for _, r := range required {
		if !got[r] {
			t.Errorf("missing embedded script %q", r)
		}
	}
	// cs.cjs must authenticate via CS_CLAUDE_OWNER_PID.
	cs, err := Script("cs.cjs")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(cs, "CS_CLAUDE_OWNER_PID") || !strings.Contains(cs, "process.ppid") {
		t.Errorf("cs.cjs lost its launch-guard contract")
	}
	// bootstrap must install the Module._load hook.
	bs, err := Script("bootstrap.cjs")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(bs, "Module._load") {
		t.Errorf("bootstrap.cjs lost its Module._load hook")
	}
}

func TestDeployWritesAllScriptsAndProfile(t *testing.T) {
	dir := t.TempDir()
	p := &ClaudeProfile{
		LaunchID: "launch-1",
		ProxyURL: "socks5://127.0.0.1:1080",
		DesktopContract: DesktopContract{
			MainChunk:              ".vite/build/index.chunk-main.js",
			CodeSessionChunk:       ".vite/build/index.chunk-code.js",
			CodeSessionChunkSHA256: "aabbcc",
		},
		SplitSDK: &SplitSDKConfig{HostExecutable: "/usr/bin/claude"},
		AuditLog: filepath.Join(dir, "audit.log"),
	}
	env, err := Deploy(dir, 12345, p)
	if err != nil {
		t.Fatal(err)
	}
	if env.OwnerPID != 12345 {
		t.Errorf("owner pid = %d, want 12345", env.OwnerPID)
	}
	if env.Bootstrap != filepath.Join(dir, "bootstrap.cjs") {
		t.Errorf("bootstrap path = %q", env.Bootstrap)
	}
	if _, err := os.Stat(env.Bootstrap); err != nil {
		t.Errorf("bootstrap.cjs not deployed: %v", err)
	}
	if _, err := os.Stat(env.Profile); err != nil {
		t.Errorf("profile not deployed: %v", err)
	}
	// Env map must carry the three contract keys.
	m := env.AsEnv()
	if m["CS_CLAUDE_OWNER_PID"] != "12345" {
		t.Errorf("CS_CLAUDE_OWNER_PID = %q", m["CS_CLAUDE_OWNER_PID"])
	}
	if m["CS_C"] == "" || m["CS_CLAUDE_PROFILE"] == "" {
		t.Errorf("env missing CS_C or CS_CLAUDE_PROFILE: %v", m)
	}
}

func TestASARPrepareRevert(t *testing.T) {
	dir := t.TempDir()
	a := DefaultASAR(dir)
	// Build a minimal valid ASAR whose preloader requires ./index.js, so the
	// injection anchor is exercised end to end.
	original := testASAR(t)
	if err := os.WriteFile(a.Asar, original, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := a.Prepare(); err != nil {
		t.Fatal(err)
	}
	if !a.Patched() {
		t.Fatal("asar should be patched after Prepare")
	}
	// Original must be preserved byte-for-byte.
	up, err := os.ReadFile(a.Upstream)
	if err != nil {
		t.Fatalf("upstream not preserved: %v", err)
	}
	if string(up) != string(original) {
		t.Fatalf("upstream differs from original")
	}
	// Patched archive must still parse, and its preloader must carry the stub.
	patched, err := os.ReadFile(a.Asar)
	if err != nil {
		t.Fatal(err)
	}
	header, dataStart, err := parseASAR(patched)
	if err != nil {
		t.Fatalf("patched asar no longer valid: %v", err)
	}
	files, err := walkASAR(header, patched, dataStart)
	if err != nil {
		t.Fatalf("walk patched asar: %v", err)
	}
	var pre []byte
	for _, f := range files {
		if f.Path == preloaderPath {
			pre = f.Data
		}
	}
	if pre == nil {
		t.Fatalf("preloader %q missing after patch", preloaderPath)
	}
	if !strings.Contains(string(pre), injectionStub) {
		t.Errorf("patched preloader missing injection stub %q", injectionStub)
	}
	if !strings.Contains(string(pre), `require("./index.js")`) {
		t.Errorf("patched preloader lost the upstream index.js require anchor")
	}
	// Revert restores the original bytes exactly.
	if err := a.Revert(); err != nil {
		t.Fatal(err)
	}
	restored, err := os.ReadFile(a.Asar)
	if err != nil {
		t.Fatal(err)
	}
	if string(restored) != string(original) {
		t.Errorf("revert did not restore original bytes")
	}
	if a.Patched() {
		t.Errorf("asar should not be patched after Revert")
	}
}

func TestPatchASARIdempotent(t *testing.T) {
	src := testASAR(t)
	once, err := PatchASAR(src, preloaderPath, injectionStub)
	if err != nil {
		t.Fatal(err)
	}
	twice, err := PatchASAR(once, preloaderPath, injectionStub)
	if err != nil {
		t.Fatal(err)
	}
	// A second patch must not add a second stub.
	if strings.Count(string(twice), injectionStub) != 1 {
		t.Errorf("stub injected %d times, want 1", strings.Count(string(twice), injectionStub))
	}
}

// testASAR builds a minimal valid ASAR with a preloader chunk that contains the
// require("./index.js") anchor, mirroring Claude Desktop's .vite/build tree.
func testASAR(t *testing.T) []byte {
	t.Helper()
	header := &asarHeader{Files: map[string]*asarNode{
		".vite": {Files: map[string]*asarNode{
			"build": {Files: map[string]*asarNode{
				"index.pre.js": {
					Size:      int64(len(preloaderSource)),
					Integrity: &asarIntegrity{Algorithm: "SHA256"},
				},
			}},
		}},
	}}
	files := []*asarFile{
		{Path: ".vite/build/index.pre.js", Node: header.Files[".vite"].Files["build"].Files["index.pre.js"], Data: []byte(preloaderSource)},
	}
	out, err := buildASAR(header, files)
	if err != nil {
		t.Fatalf("build test asar: %v", err)
	}
	return out
}

const preloaderSource = `"use strict";require("./index.js");`

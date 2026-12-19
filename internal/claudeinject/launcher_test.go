package claudeinject

import (
	"regexp"
	"strings"
	"testing"
)

func TestLoadContractWin4_23118_1(t *testing.T) {
	c, err := LoadContract("4.23118.1")
	if err != nil {
		t.Fatalf("load contract: %v", err)
	}
	if c.Version != "4.23118.1" {
		t.Errorf("version = %q", c.Version)
	}
	win, ok := c.Platforms["windows"]
	if !ok {
		t.Fatalf("windows platform missing")
	}
	if win.MainChunk != ".vite/build/index.chunk-B4M-ub9T.js" {
		t.Errorf("windows main chunk = %q", win.MainChunk)
	}
	if win.CodeSessionChunk != ".vite/build/index.chunk-CuiHV7Ug.js" {
		t.Errorf("windows code session chunk = %q", win.CodeSessionChunk)
	}
	if win.PackageVersion != "4.23118.1.0" {
		t.Errorf("windows package version = %q", win.PackageVersion)
	}
	if len(win.Executables) == 0 {
		t.Errorf("windows executables empty")
	}
	// darwin must also be present.
	if _, ok := c.Platforms["darwin"]; !ok {
		t.Errorf("darwin platform missing")
	}
}

func TestLoadContract18_35363_2HasBootstrapEntry(t *testing.T) {
	c, err := LoadContract("18.35363.2")
	if err != nil {
		t.Fatalf("load contract: %v", err)
	}
	win := c.Platforms["windows"]
	if win.BootstrapEntry == nil {
		t.Errorf("18.x windows bootstrap_entry missing")
	} else if win.BootstrapEntry.Launcher == "" {
		t.Errorf("18.x bootstrap_entry launcher empty")
	}
	if len(win.SplitSDKChunks) == 0 {
		t.Errorf("18.x windows split_sdk_chunks empty")
	}
}

func TestFlattenProducesSinglePlatformContract(t *testing.T) {
	c, err := LoadContract("4.23118.1")
	if err != nil {
		t.Fatalf("load contract: %v", err)
	}
	contract, err := c.Flatten("windows")
	if err != nil {
		t.Fatalf("flatten windows: %v", err)
	}
	if contract.MainChunk != ".vite/build/index.chunk-B4M-ub9T.js" {
		t.Errorf("main chunk = %q", contract.MainChunk)
	}
	if contract.CodeSessionChunkSHA256 == "" {
		t.Errorf("code session sha256 empty")
	}
	if contract.HostComputer == nil {
		t.Errorf("host_computer missing")
	}
	if contract.CoworkPrompt == nil {
		t.Errorf("cowork_prompt missing")
	}
	if len(contract.CoworkPrompt.Patches) == 0 {
		t.Errorf("cowork_prompt patches empty")
	}
	if contract.ForceLocalFeatureKey == "" {
		t.Errorf("force_local_feature_key empty")
	}
}

func TestNewLaunchIDFormat(t *testing.T) {
	id := NewLaunchID()
	if !regexp.MustCompile(`^[0-9a-f]{32}$`).MatchString(id) {
		t.Errorf("launch id %q is not 32 lowercase hex", id)
	}
	if NewLaunchID() == id {
		t.Errorf("launch ids collided")
	}
}

func TestEnvSliceCarriesContractKeys(t *testing.T) {
	env := Env{OwnerPID: 42, Bootstrap: "/m/bootstrap.cjs", Profile: "/m/profile.json"}
	got := strings.Join(envSlice(env), "\n")
	for _, want := range []string{
		"CS_CLAUDE_OWNER_PID=42",
		"CS_C=/m/bootstrap.cjs",
		"CS_CLAUDE_PROFILE=/m/profile.json",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("env missing %q in:\n%s", want, got)
		}
	}
}

func TestNewProfilePinsPlatformContract(t *testing.T) {
	split := &SplitSDKConfig{HostExecutable: "claude.exe"}
	p, err := NewProfile("/sandbox", "socks5://127.0.0.1:1080", "0123456789abcdef0123456789abcdef", split)
	if err != nil {
		t.Fatalf("NewProfile: %v", err)
	}
	if p.DesktopContract.MainChunk != ".vite/build/index.chunk-B4M-ub9T.js" {
		t.Errorf("default contract main = %q", p.DesktopContract.MainChunk)
	}
	if p.HostPlatform != "windows" {
		t.Errorf("host platform = %q, want windows", p.HostPlatform)
	}

	split18 := &SplitSDKConfig{DesktopVersion: "18.35363.2"}
	p18, err := NewProfile("/sandbox", "socks5://127.0.0.1:1080", "0123456789abcdef0123456789abcdef", split18)
	if err != nil {
		t.Fatalf("NewProfile 18.x: %v", err)
	}
	if p18.DesktopContract.MainChunk != ".vite/build/index.chunk-DY4kCHeu.js" {
		t.Errorf("18.x contract main = %q", p18.DesktopContract.MainChunk)
	}
}

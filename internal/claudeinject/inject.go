package claudeinject

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
)

// Env is the set of environment variables the launcher passes to Claude
// Desktop so cs.cjs and bootstrap.cjs can find and authenticate the injection.
type Env struct {
	// OwnerPID is the launcher's own process id. cs.cjs requires it to equal
	// process.ppid, so only a process spawned directly by the launcher may run
	// the patched Desktop; Finder/taskbar/double-click launches are rejected.
	OwnerPID int
	// Bootstrap is the absolute path of bootstrap.cjs.
	Bootstrap string
	// Profile is the absolute path of the ClaudeProfile JSON.
	Profile string
}

// AsEnv returns the environment variables as a map suitable for cmd.Env.
// The keys are CS_CLAUDE_OWNER_PID, CS_C and CS_CLAUDE_PROFILE.
func (e Env) AsEnv() map[string]string {
	return map[string]string{
		"CS_CLAUDE_OWNER_PID": strconv.Itoa(e.OwnerPID),
		"CS_C":                e.Bootstrap,
		"CS_CLAUDE_PROFILE":   e.Profile,
	}
}

// Deploy writes every embedded .cjs module (except cs.cjs) and the profile
// JSON into dir so that bootstrap.cjs can require() its siblings from
// dirname(profilePath). It returns the resulting Env (bootstrap path + profile
// path).
//
// cs.cjs is NOT written here: it must live in the Electron resources directory
// beside app.asar, because the patched preloader requires it via the
// `require("../../../cs.cjs")` stub (see DeployEntryStub). That split matches
// Code Sandbox: the entry stub sits beside the archive while the bootstrap and
// its sibling modules live in the sandbox-local managed directory.
//
// dir is the sandbox-local managed directory (Code Sandbox uses a path under
// /var/lib/code-sandbox/claude-desktop-managed/). The caller supplies ownerPID
// (usually os.Getpid() of the launching process).
func Deploy(dir string, ownerPID int, profile *ClaudeProfile) (Env, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return Env{}, err
	}
	for _, name := range ScriptNames() {
		if name == "cs.cjs" {
			continue // deployed beside app.asar by DeployEntryStub
		}
		src, err := Script(name)
		if err != nil {
			return Env{}, err
		}
		dst := filepath.Join(dir, name)
		if err := os.WriteFile(dst, []byte(src), 0o644); err != nil {
			return Env{}, fmt.Errorf("deploy %s: %w", name, err)
		}
	}
	profilePath := filepath.Join(dir, "claude-profile.json")
	if err := profile.Write(profilePath); err != nil {
		return Env{}, fmt.Errorf("write profile: %w", err)
	}
	return Env{
		OwnerPID:  ownerPID,
		Bootstrap: filepath.Join(dir, "bootstrap.cjs"),
		Profile:   profilePath,
	}, nil
}

// DeployEntryStub writes cs.cjs into the Electron resources directory so the
// patched preloader can require it via `require("../../../cs.cjs")`. resources
// is the directory that contains app.asar. The stub authenticates the launch
// (CS_CLAUDE_OWNER_PID must match ppid) before require()ing bootstrap.cjs.
func DeployEntryStub(resources string) (string, error) {
	if err := os.MkdirAll(resources, 0o755); err != nil {
		return "", err
	}
	src, err := Script("cs.cjs")
	if err != nil {
		return "", err
	}
	dst := filepath.Join(resources, "cs.cjs")
	if err := os.WriteFile(dst, []byte(src), 0o644); err != nil {
		return "", fmt.Errorf("deploy cs.cjs: %w", err)
	}
	return dst, nil
}

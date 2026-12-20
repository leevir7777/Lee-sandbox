package wsl2

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// safeNameRe keeps the characters Code Sandbox permits in a distribution
// name and storage directory. wsl.exe names must be alphanumeric with
// hyphens and underscores; anything else is collapsed.
var safeNameRe = regexp.MustCompile(`[^A-Za-z0-9_-]+`)

// SafeName renders an arbitrary identifier into a distribution-safe name by
// collapsing runs of non-alphanumeric bytes to a single hyphen, matching the
// intent of Code Sandbox's runutil.SafeName.
func SafeName(s string) string {
	out := safeNameRe.ReplaceAllString(strings.TrimSpace(s), "-")
	out = strings.Trim(out, "-")
	if out == "" {
		out = "sandbox"
	}
	return out
}

// SameWSLDistroName compares two distribution names case-insensitively, as
// WSL treats distribution names case-insensitively. Matching Code Sandbox's
// SameWSLDistroName predicate.
func SameWSLDistroName(a, b string) bool {
	return strings.EqualFold(a, b)
}

// DistroPrefix starts every distribution Lee Sandbox registers. Only
// distributions with it are listed, stopped or removed: a user's own
// distributions are never touched. Code Sandbox keeps the same scheme with
// its own tag.
const DistroPrefix = "lee-sandbox-"

// InstanceStorageName names the per-sandbox storage directory for a sandbox
// identifier, mirroring Code Sandbox's InstanceStorageName which prefixes
// each sandbox's WSL storage with a stable product tag.
func InstanceStorageName(sandboxID string) string {
	return DistroPrefix + SafeName(sandboxID)
}

// DistroNameFor returns the WSL distribution name for a sandbox identifier.
// Code Sandbox names each distribution after its sandbox (sbx-<id>); Lee
// Sandbox keeps the same per-sandbox scheme under its own product tag.
func DistroNameFor(sandboxID string) string {
	return DistroPrefix + SafeName(sandboxID)
}

// Owned reports whether a registered distribution is Lee Sandbox's own: its
// name carries the product prefix. No other distribution is ever listed,
// stopped or unregistered by the WSL2 backend.
func Owned(distroName string) bool {
	return strings.HasPrefix(strings.ToLower(distroName), DistroPrefix)
}

// PrepareWSLStorageDirectory creates (or verifies) the per-sandbox storage
// directory that holds the imported ext4.vhdx, mirroring Code Sandbox's
// PrepareWSLStorageDirectory / createWSLStorageDirectory.
func PrepareWSLStorageDirectory(baseDir, sandboxID string) (string, error) {
	if baseDir == "" {
		return "", errors.New("wsl2: empty storage base dir")
	}
	if sandboxID == "" {
		return "", errors.New("wsl2: empty sandbox id")
	}
	dir := filepath.Join(baseDir, InstanceStorageName(sandboxID))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("wsl2: create storage dir: %w", err)
	}
	return dir, nil
}

// ValidateWSLStoragePath rejects a storage path that is not absolute or that
// escapes the expected base, guarding the import against writing outside the
// sandbox's own tree. Matching Code Sandbox's validateWSLStoragePath.
func ValidateWSLStoragePath(baseDir, path string) error {
	if !filepath.IsAbs(path) {
		return errors.New("wsl2: storage path is not absolute")
	}
	cleanBase := filepath.Clean(baseDir)
	cleanPath := filepath.Clean(path)
	if cleanBase == cleanPath {
		return nil
	}
	if !strings.HasPrefix(cleanPath, cleanBase+string(filepath.Separator)) {
		return errors.New("wsl2: storage path escapes the sandbox base dir")
	}
	return nil
}

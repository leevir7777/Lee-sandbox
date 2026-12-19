package claudeinject

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// ASAR describes the result of preparing (or reverting) the patched app.asar.
// Code Sandbox keeps app.asar as a valid Electron archive and only injects a
// single `require("../../../cs.cjs");` line into the preloader chunk; the
// original archive is preserved as app.asar.upstream so the untouched upstream
// bundle remains available and the patch is reversible.
type ASAR struct {
	// Dir is the Electron resources directory that contains app.asar.
	Dir string
	// Exe is the host executable (claude.exe / Claude) that embeds the ASAR
	// integrity manifest. Empty means no executable patch is attempted (e.g.
	// in tests that only exercise the archive transform).
	Exe string
	// Asar is the path of the (patched) app.asar.
	Asar string
	// Upstream is the path where the original app.asar is preserved.
	Upstream string
}

// DefaultASAR returns the ASAR locations for a Claude Desktop install rooted at
// resourcesDir (the directory that already contains app.asar).
func DefaultASAR(resourcesDir string) ASAR {
	return ASAR{
		Dir:      resourcesDir,
		Asar:     filepath.Join(resourcesDir, "app.asar"),
		Upstream: filepath.Join(resourcesDir, "app.asar.upstream"),
	}
}

// Patched reports whether app.asar is currently patched (i.e. the upstream
// original is preserved beside it).
func (a ASAR) Patched() bool {
	_, err := os.Stat(a.Upstream)
	return err == nil
}

// injectionStub is the exact source line Code Sandbox prepends to the preloader
// chunk so the Electron main process requires cs.cjs before its upstream main
// entry. `../../../` resolves from .vite/build/ inside the asar to the
// resources directory that holds cs.cjs.
const injectionStub = `require("../../../cs.cjs");`

// preloaderPath is the app.asar-relative path of the Electron main preloader.
const preloaderPath = ".vite/build/index.pre.js"

// Prepare patches app.asar in place:
//
//  1. If app.asar.upstream is absent, copy app.asar -> app.asar.upstream
//     (the original bytes are preserved verbatim for Revert and for the
//     source_asar_sha256 contract check).
//  2. Parse the archive, locate .vite/build/index.pre.js, and prepend the
//     cs.cjs require() stub so it runs before the upstream main entry.
//  3. Rebuild the archive, recomputing every file's integrity block so
//     Electron's integrity check passes on the patched bytes.
//  4. If a.Exe is set and embeds an ASAR integrity manifest, rewrite the
//     recorded app.asar header digest in place to the patched header's digest
//     so Electron's embedded-integrity validation (the fuse) passes.
//
// It is idempotent: if app.asar.upstream already exists the original is kept
// and the patch is re-applied from the preserved upstream bytes.
func (a ASAR) Prepare() error {
	if err := os.MkdirAll(a.Dir, 0o755); err != nil {
		return err
	}
	var src []byte
	var err error
	if a.Patched() {
		// Already patched once: re-derive from the preserved upstream so a
		// repeated Prepare is a stable no-op rather than double-injecting.
		src, err = os.ReadFile(a.Upstream)
		if err != nil {
			return fmt.Errorf("read preserved upstream app.asar: %w", err)
		}
	} else {
		src, err = os.ReadFile(a.Asar)
		if err != nil {
			return fmt.Errorf("app.asar not found at %s: %w", a.Asar, err)
		}
		if err := os.WriteFile(a.Upstream, src, 0o644); err != nil {
			return fmt.Errorf("preserve original app.asar: %w", err)
		}
	}

	patched, err := PatchASAR(src, preloaderPath, injectionStub)
	if err != nil {
		return fmt.Errorf("patch app.asar: %w", err)
	}
	if err := os.WriteFile(a.Asar, patched, 0o644); err != nil {
		return fmt.Errorf("write patched app.asar: %w", err)
	}

	// Electron's embedded ASAR integrity validation compares the archive's
	// header digest against the value baked into the executable. Patching the
	// header invalidates it, so rewrite the executable's recorded digest.
	if a.Exe != "" && exeHasAsarIntegrity(a.Exe) {
		newHash, herr := headerJSONSHA256(patched)
		if herr != nil {
			return fmt.Errorf("compute patched asar header digest: %w", herr)
		}
		if err := patchExeAsarHash(a.Exe, newHash); err != nil {
			return fmt.Errorf("patch executable asar digest: %w", err)
		}
	}
	return nil
}

// Revert restores the original app.asar from the preserved upstream copy and
// removes the upstream file. If the executable's ASAR integrity digest was
// patched, it is restored to the original digest as well. It is a no-op when
// the ASAR is not currently patched.
func (a ASAR) Revert() error {
	if !a.Patched() {
		return nil
	}
	upstream, err := os.ReadFile(a.Upstream)
	if err != nil {
		return fmt.Errorf("read preserved upstream app.asar: %w", err)
	}
	if err := os.WriteFile(a.Asar, upstream, 0o644); err != nil {
		return fmt.Errorf("restore original app.asar: %w", err)
	}
	if a.Exe != "" && exeHasAsarIntegrity(a.Exe) {
		origHash, herr := headerJSONSHA256(upstream)
		if herr != nil {
			return fmt.Errorf("compute original asar header digest: %w", herr)
		}
		if err := patchExeAsarHash(a.Exe, origHash); err != nil {
			return fmt.Errorf("restore executable asar digest: %w", err)
		}
	}
	if err := os.Remove(a.Upstream); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("remove upstream copy: %w", err)
	}
	return nil
}

// VerifyAsarSHA256 reports whether the archive at path matches the expected
// hex SHA-256 digest (the contract's source_asar_sha256). It returns the
// actual digest alongside a bool so callers can log a mismatch.
func VerifyAsarSHA256(path, expected string) (string, bool) {
	b, err := os.ReadFile(path)
	if err != nil {
		return "", false
	}
	sum := sha256.Sum256(b)
	actual := hex.EncodeToString(sum[:])
	return actual, strings.EqualFold(actual, expected)
}

// PatchASAR injects the given stub line into the named preloader chunk of an
// ASAR archive and returns the rebuilt archive bytes. The stub is prepended as
// a standalone statement right after the chunk's leading "use strict"; so it
// runs before any upstream main entry (cs.cjs's "required before its upstream
// main entry" contract). Every file's integrity block is recomputed so the
// patched archive passes Electron's integrity verification; all other files
// are preserved byte-for-byte.
func PatchASAR(src []byte, preloader, stub string) ([]byte, error) {
	header, dataStart, err := parseASAR(src)
	if err != nil {
		return nil, err
	}
	files, err := walkASAR(header, src, dataStart)
	if err != nil {
		return nil, err
	}

	var target *asarFile
	for _, f := range files {
		if f.Path == preloader {
			target = f
			break
		}
	}
	if target == nil {
		return nil, fmt.Errorf("preloader chunk %q not found in app.asar", preloader)
	}

	content := string(target.Data)
	if strings.Contains(content, stub) {
		// Already injected; leave the content untouched (idempotent).
	} else {
		content = stub + "\n" + content
	}
	target.Data = []byte(content)

	return buildASAR(header, files)
}

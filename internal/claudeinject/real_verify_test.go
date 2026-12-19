package claudeinject

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestRealASARRoundTrip validates the patcher against the real installed
// Claude Desktop app.asar. Skipped when the install is absent.
func TestRealASARRoundTrip(t *testing.T) {
	path := `C:\Users\ASUS\AppData\Local\AnthropicClaude\app-4.23118.1\resources\app.asar`
	src, err := os.ReadFile(path)
	if err != nil {
		t.Skipf("real app.asar not found: %v", err)
	}
	sum := sha256.Sum256(src)
	t.Logf("original app.asar sha256: %s (size %d)", hex.EncodeToString(sum[:]), len(src))

	patched, err := PatchASAR(src, preloaderPath, injectionStub)
	if err != nil {
		t.Fatalf("PatchASAR: %v", err)
	}
	t.Logf("injected: %d -> %d bytes", len(src), len(patched))

	// Idempotency: a second patch must not add a second stub.
	patched2, err := PatchASAR(patched, preloaderPath, injectionStub)
	if err != nil {
		t.Fatalf("second PatchASAR: %v", err)
	}
	if n := strings.Count(string(patched2), injectionStub); n != 1 {
		t.Errorf("stub appears %d times, want 1", n)
	}

	header, dataStart, err := parseASAR(patched)
	if err != nil {
		t.Fatalf("patched does not parse: %v", err)
	}
	files, _ := walkASAR(header, patched, dataStart)

	header0, ds0, _ := parseASAR(src)
	files0, _ := walkASAR(header0, src, ds0)

	origByPath := map[string][]byte{}
	for _, f := range files0 {
		origByPath[f.Path] = f.Data
	}
	patchedByPath := map[string][]byte{}
	preHasStub := false
	for _, f := range files {
		patchedByPath[f.Path] = f.Data
		if f.Path == preloaderPath {
			preHasStub = strings.Contains(string(f.Data), injectionStub)
		}
	}
	if !preHasStub {
		t.Errorf("index.pre.js was not injected with the stub")
	}

	// Every file except index.pre.js must be byte-identical to the original.
	diffCount := 0
	for p, d0 := range origByPath {
		if p == preloaderPath {
			continue
		}
		d1, ok := patchedByPath[p]
		if !ok {
			t.Errorf("file %s lost", p)
			continue
		}
		if string(d0) != string(d1) {
			diffCount++
			if diffCount <= 5 {
				t.Errorf("file %s modified unexpectedly", p)
			}
		}
	}
	if diffCount > 0 {
		t.Errorf("%d files modified unexpectedly", diffCount)
	} else {
		t.Logf("OK: all %d files byte-identical except index.pre.js", len(origByPath)-1)
	}
}

// TestRealExeHeaderHashPatch validates the executable header-digest patch
// against the real installed Claude Desktop. Skipped when absent. It runs
// Prepare (archive inject + exe patch) and Revert, asserting the recorded
// digest matches the patched header and is restored afterward.
func TestRealExeHeaderHashPatch(t *testing.T) {
	exe := `C:\Users\ASUS\AppData\Local\AnthropicClaude\app-4.23118.1\claude.exe`
	resources := `C:\Users\ASUS\AppData\Local\AnthropicClaude\app-4.23118.1\resources`
	if _, err := os.Stat(exe); err != nil {
		t.Skipf("real claude.exe not found: %v", err)
	}
	if _, err := os.Stat(filepath.Join(resources, "app.asar")); err != nil {
		t.Skipf("real app.asar not found: %v", err)
	}

	oldHash, err := readExeAsarHash(exe)
	if err != nil {
		t.Skipf("exe has no ASAR integrity manifest: %v", err)
	}
	t.Logf("original exe asar header hash: %s", oldHash)

	asar := DefaultASAR(resources)
	asar.Exe = exe

	// Clean any leftover patch first so the test is deterministic.
	_ = asar.Revert()

	if err := asar.Prepare(); err != nil {
		t.Fatalf("Prepare: %v", err)
	}
	defer asar.Revert()

	newHash, err := readExeAsarHash(exe)
	if err != nil {
		t.Fatalf("read patched exe hash: %v", err)
	}
	if newHash == oldHash {
		t.Fatal("exe hash was not updated after Prepare")
	}

	patched, err := os.ReadFile(asar.Asar)
	if err != nil {
		t.Fatal(err)
	}
	headerHash, err := headerJSONSHA256(patched)
	if err != nil {
		t.Fatal(err)
	}
	if headerHash != newHash {
		t.Errorf("exe hash %s != patched header hash %s", newHash, headerHash)
	} else {
		t.Logf("OK: exe hash matches patched header digest (%s)", newHash)
	}

	if err := asar.Revert(); err != nil {
		t.Fatalf("Revert: %v", err)
	}
	restored, err := readExeAsarHash(exe)
	if err != nil {
		t.Fatal(err)
	}
	if restored != oldHash {
		t.Errorf("revert did not restore exe hash: got %s want %s", restored, oldHash)
	} else {
		t.Logf("OK: exe hash restored to %s", restored)
	}
}

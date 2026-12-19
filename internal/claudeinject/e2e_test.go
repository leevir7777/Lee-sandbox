package claudeinject

import (
	"crypto/sha256"
	"os"
	"path/filepath"
	"testing"
)

func TestEndToEndPrepareRevertReal(t *testing.T) {
	src := `C:\Users\ASUS\AppData\Local\AnthropicClaude\app-4.23118.1\resources\app.asar`
	orig, err := os.ReadFile(src)
	if err != nil {
		t.Skipf("real app.asar not found: %v", err)
	}

	dir := t.TempDir()
	asarPath := filepath.Join(dir, "app.asar")
	if err := os.WriteFile(asarPath, orig, 0o644); err != nil {
		t.Fatal(err)
	}

	a := DefaultASAR(dir)
	if err := a.Prepare(); err != nil {
		t.Fatalf("Prepare: %v", err)
	}
	if !a.Patched() {
		t.Fatal("should be patched")
	}

	// upstream must equal the original byte-for-byte.
	up, err := os.ReadFile(a.Upstream)
	if err != nil {
		t.Fatal(err)
	}
	if sha256.Sum256(up) != sha256.Sum256(orig) {
		t.Fatal("upstream differs from original")
	}

	// cs.cjs deploy beside app.asar.
	cs, err := DeployEntryStub(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(cs); err != nil {
		t.Fatalf("cs.cjs not deployed: %v", err)
	}

	// Revert restores the original.
	if err := a.Revert(); err != nil {
		t.Fatal(err)
	}
	restored, err := os.ReadFile(asarPath)
	if err != nil {
		t.Fatal(err)
	}
	if sha256.Sum256(restored) != sha256.Sum256(orig) {
		t.Fatal("revert did not restore original")
	}
	if a.Patched() {
		t.Fatal("should not be patched after revert")
	}
	t.Logf("end-to-end Prepare -> DeployEntryStub -> Revert passed")
}

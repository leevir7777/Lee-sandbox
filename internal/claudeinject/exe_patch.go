package claudeinject

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
)

// Electron's "embedded ASAR integrity validation" bakes a SHA-256 digest of
// app.asar's header JSON into the host executable (claude.exe on Windows, the
// Claude binary on macOS) as an "ElectronAsar" resource. The resource is a
// little-endian uint32 length prefix followed by a JSON array of one object per
// validated archive:
//
//	uint32 length
//	[{"file":"resources\\app.asar","alg":"SHA256","value":"<64-hex>"},
//	 {"file":"resources\\ion-dist.asar","alg":"SHA256","value":"<64-hex>"}]
//
// The digest is the SHA-256 of the archive's header JSON (the bytes between
// offset 16 and 16+jsonLen), not of the whole archive. Patching app.asar
// changes its header JSON, so the executable's recorded digest must be updated
// in place (same 64-byte length) for Electron to load the patched archive.
// This does invalidate the executable's Authenticode signature, which is the
// unavoidable cost of in-place injection into an officially signed binary.

const asarIntegrityFileKey = `resources\app.asar`

// exeAsarIntegrity is one entry of the executable's ASAR integrity manifest.
type exeAsarIntegrity struct {
	File  string `json:"file"`
	Alg   string `json:"alg"`
	Value string `json:"value"`
}

// findAsarIntegrityManifest locates the ASAR integrity manifest inside an
// executable and returns the byte offset of the manifest JSON (after its
// length prefix). It scans for the leading '[{"file":"resources\\app.asar"'
// marker, which is unambiguous and stable across builds.
func findAsarIntegrityManifest(exe []byte) (int, error) {
	// The raw JSON text on disk is `[{"file":"resources\\app.asar",...` (two
	// literal backslashes, since the JSON string value escapes the separator).
	marker := []byte(`[{"file":"resources\\app.asar"`)
	idx := bytes.Index(exe, marker)
	if idx < 0 {
		// Fall back to the forward-slash variant (unlikely, but cheap).
		idx = bytes.Index(exe, []byte(`[{"file":"resources/app.asar"`))
		if idx < 0 {
			return 0, fmt.Errorf("ASAR integrity manifest not found in executable")
		}
	}
	return idx, nil
}

// readExeAsarHash reads the recorded SHA-256 digest for app.asar from the
// executable's ASAR integrity manifest.
func readExeAsarHash(exePath string) (string, error) {
	b, err := os.ReadFile(exePath)
	if err != nil {
		return "", err
	}
	idx, err := findAsarIntegrityManifest(b)
	if err != nil {
		return "", err
	}
	// The manifest is a JSON array; find its closing ']'.
	end := idx
	depth := 0
	for i := idx; i < len(b); i++ {
		switch b[i] {
		case '[':
			depth++
		case ']':
			depth--
			if depth == 0 {
				end = i + 1
				goto done
			}
		}
	}
done:
	var entries []exeAsarIntegrity
	if err := json.Unmarshal(b[idx:end], &entries); err != nil {
		return "", fmt.Errorf("parse ASAR integrity manifest: %w", err)
	}
	for _, e := range entries {
		if e.File == asarIntegrityFileKey {
			return e.Value, nil
		}
	}
	return "", fmt.Errorf("app.asar entry not found in ASAR integrity manifest")
}

// patchExeAsarHash rewrites the recorded SHA-256 digest for app.asar in the
// executable's ASAR integrity manifest, in place. The new digest must be a
// 64-char lowercase hex string (same length as the original) so the manifest
// and executable byte layout are unchanged.
func patchExeAsarHash(exePath, newHash string) error {
	if len(newHash) != 64 {
		return fmt.Errorf("asar header hash must be 64 hex chars, got %d", len(newHash))
	}
	b, err := os.ReadFile(exePath)
	if err != nil {
		return err
	}
	old, err := readExeAsarHash(exePath)
	if err != nil {
		return err
	}
	if old == newHash {
		return nil // already patched
	}
	oldBytes := []byte(old)
	idx := bytes.Index(b, oldBytes)
	if idx < 0 {
		return fmt.Errorf("recorded asar hash %q not found in executable", old)
	}
	// In-place equal-length replacement; the manifest length prefix and the
	// executable's byte layout are unchanged because the hash is 64 hex chars.
	copy(b[idx:idx+len(oldBytes)], []byte(newHash))
	return os.WriteFile(exePath, b, 0o755)
}

// exeHasAsarIntegrity reports whether the executable embeds an ASAR integrity
// manifest at all (some builds do not enable the fuse). When absent, no exe
// patch is needed and injection passes through Electron's check unvalidated.
func exeHasAsarIntegrity(exePath string) bool {
	b, err := os.ReadFile(exePath)
	if err != nil {
		return false
	}
	_, err = findAsarIntegrityManifest(b)
	return err == nil
}

// Package cage: fingerprint browser bookmarks and default profile seeding.
//
// Aligns with Code Sandbox's fingerprint-browser profile initialization: a
// fresh profile is seeded with a fixed bookmark bar (ip.me, Claude, ChatGPT,
// Google, Mail.com) and the two Lee Sandbox extensions are pinned. The default
// bookmark set and structure mirror Code Sandbox's Bookmarks file 1:1.
package cage

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"time"
)

// readCryptoRand fills b with cryptographically random bytes.
func readCryptoRand(b []byte) (int, error) {
	return rand.Read(b)
}

// defaultBookmarks returns the Code Sandbox-aligned default bookmark bar. The
// URLs are the same entry set Code Sandbox ships; only the ownership is
// Lee Sandbox's.
func defaultBookmarks() bookmarkRoot {
	now := time.Now().UnixMicro() * 10 // Chromium WebKit timestamp (µs since 1601)
	children := []bookmarkNode{
		{Name: "ip.me", Type: "url", URL: "https://ip.me/"},
		{Name: "Claude", Type: "url", URL: "https://claude.ai/"},
		{Name: "ChatGPT", Type: "url", URL: "https://chatgpt.com/"},
		{Name: "Google", Type: "url", URL: "https://www.google.com/"},
		{Name: "Mail.com", Type: "url", URL: "https://www.mail.com/"},
	}
	for i := range children {
		children[i].DateAdded = strconv.FormatInt(now+int64(i), 10)
		children[i].GUID = newGUID()
		children[i].ID = strconv.Itoa(i + 1)
	}
	return bookmarkRoot{
		Roots: map[string]bookmarkFolder{
			"bookmark_bar": {
				Children:     children,
				DateAdded:    strconv.FormatInt(now+int64(len(children)), 10),
				DateModified: strconv.FormatInt(now, 10),
				GUID:         newGUID(),
				ID:           strconv.Itoa(len(children) + 1),
				Name:         "Bookmarks bar",
				Type:         "folder",
			},
			"other": {
				Children:     []bookmarkNode{},
				DateAdded:    strconv.FormatInt(now+int64(len(children))+1, 10),
				DateModified: strconv.FormatInt(now+int64(len(children)), 10),
				GUID:         newGUID(),
				ID:           strconv.Itoa(len(children) + 2),
				Name:         "Other bookmarks",
				Type:         "folder",
			},
			"synced": {
				Children:     []bookmarkNode{},
				DateAdded:    strconv.FormatInt(now+int64(len(children))+2, 10),
				DateModified: strconv.FormatInt(now+int64(len(children))+1, 10),
				GUID:         newGUID(),
				ID:           strconv.Itoa(len(children) + 3),
				Name:         "Mobile bookmarks",
				Type:         "folder",
			},
		},
		Version: 1,
	}
}

// bookmarkNode / bookmarkFolder / bookmarkRoot mirror Chromium's Bookmarks
// JSON shape (the fields Chromium reads/writes on the bookmark bar).
type bookmarkNode struct {
	DateAdded    string         `json:"date_added,omitempty"`
	DateLastUsed string         `json:"date_last_used,omitempty"`
	GUID         string         `json:"guid,omitempty"`
	ID           string         `json:"id,omitempty"`
	Name         string         `json:"name"`
	Type         string         `json:"type"`
	URL          string         `json:"url,omitempty"`
	Children     []bookmarkNode `json:"children,omitempty"`
	DateModified string         `json:"date_modified,omitempty"`
}

type bookmarkFolder struct {
	Children     []bookmarkNode `json:"children"`
	DateAdded    string         `json:"date_added"`
	DateLastUsed string         `json:"date_last_used,omitempty"`
	DateModified string         `json:"date_modified"`
	GUID         string         `json:"guid"`
	ID           string         `json:"id"`
	Name         string         `json:"name"`
	Type         string         `json:"type"`
}

type bookmarkRoot struct {
	Checksum string                    `json:"checksum,omitempty"`
	Roots    map[string]bookmarkFolder `json:"roots"`
	Version  int                       `json:"version"`
}

// SeedDefaultBookmarks writes the default bookmark set into the profile's
// Default directory. It is a no-op when the profile already has a Bookmarks
// file, so user edits are never clobbered.
func SeedDefaultBookmarks(profileDir string) error {
	bookmarksPath := filepath.Join(profileDir, "Default", "Bookmarks")
	if _, err := os.Stat(bookmarksPath); err == nil {
		return nil // already seeded; preserve user state
	}
	if err := os.MkdirAll(filepath.Dir(bookmarksPath), 0o700); err != nil {
		return fmt.Errorf("create profile dir: %w", err)
	}
	data, err := json.MarshalIndent(defaultBookmarks(), "", "   ")
	if err != nil {
		return fmt.Errorf("marshal bookmarks: %w", err)
	}
	if err := os.WriteFile(bookmarksPath, data, 0o600); err != nil {
		return fmt.Errorf("write bookmarks: %w", err)
	}
	return nil
}

// newGUID returns a random v4-style UUID string for bookmark GUIDs.
func newGUID() string {
	var b [16]byte
	// Use crypto/rand for real uniqueness (avoid math/rand seeding issues).
	if _, err := readCryptoRand(b[:]); err != nil {
		// Extremely unlikely; fall back to a time-derived value.
		now := time.Now().UnixNano()
		for i := range b {
			b[i] = byte(now >> (i % 8 * 8))
		}
	}
	b[6] = (b[6] & 0x0f) | 0x40 // version 4
	b[8] = (b[8] & 0x3f) | 0x80 // variant
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

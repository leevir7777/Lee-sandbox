package worker

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"strings"
	"testing"
)

func TestParseGrant(t *testing.T) {
	key := make([]byte, 32)
	for i := range key {
		key[i] = byte(i)
	}
	raw := []byte(`{"launch_id":"` + strings.Repeat("a", 32) + `","key":"` + base64.RawURLEncoding.EncodeToString(key) + `"}`)
	g, err := ParseGrant(raw)
	if err != nil {
		t.Fatalf("ParseGrant: %v", err)
	}
	if g.LaunchID != strings.Repeat("a", 32) {
		t.Errorf("launch_id = %q", g.LaunchID)
	}
}

func TestParseGrantRejectsShortKey(t *testing.T) {
	raw := []byte(`{"launch_id":"` + strings.Repeat("a", 32) + `","key":"c2hvcnQ"}`)
	if _, err := ParseGrant(raw); err == nil {
		t.Fatal("expected error for short key")
	}
}

func TestVerifyToken(t *testing.T) {
	key := make([]byte, 32)
	for i := range key {
		key[i] = byte(i + 1)
	}
	launchID := strings.Repeat("b", 32)
	g := &Grant{LaunchID: launchID, Key: base64.RawURLEncoding.EncodeToString(key)}

	// Recompute the token the same way split-sdk.cjs workerToken() does:
	// nonce = 16 random hex bytes; mac = HMAC-SHA256(key, label \x00 launchId \x00 nonce).
	nonce := strings.Repeat("c", 32) // 32 hex chars = 16 bytes
	token := workerTokenForTest(key, launchID, nonce)

	if !g.VerifyToken(token) {
		t.Fatal("VerifyToken rejected a valid token")
	}
	if g.VerifyToken(token + "tampered") {
		t.Fatal("VerifyToken accepted a tampered token")
	}
}

// workerTokenForTest mirrors split-sdk.cjs workerToken(): nonce + "." + hmac hex.
func workerTokenForTest(key []byte, launchID, nonce string) string {
	return nonce + "." + hmacHexForTest(key, bridgeLabel+"\x00"+launchID+"\x00"+nonce)
}

func hmacHexForTest(key []byte, msg string) string {
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(msg))
	return hex.EncodeToString(mac.Sum(nil))
}

func TestReadyHandshake(t *testing.T) {
	var out bytes.Buffer
	w := NewWriter(&out)
	if err := w.SendReady(defaultCapacity); err != nil {
		t.Fatalf("SendReady: %v", err)
	}
	line := out.String()
	if !strings.Contains(line, `"type":"ready"`) {
		t.Errorf("ready frame missing type: %q", line)
	}
	if !strings.Contains(line, `"protocol":"`+Protocol+`"`) {
		t.Errorf("ready frame missing protocol: %q", line)
	}
	if !strings.Contains(line, `"capacity":16`) {
		t.Errorf("ready frame missing capacity: %q", line)
	}
}

func TestWorkerFrameEscapesU2028(t *testing.T) {
	var out bytes.Buffer
	w := NewWriter(&out)
	// A frame carrying a U+2028 / U+2029 in a string field must be escaped the
	// way split-sdk.cjs workerFrame() does, so the line stays a single JSON line.
	err := w.Write(Frame{"type": "chunk", "data": "a\u2028b\u2029c"})
	if err != nil {
		t.Fatalf("Write: %v", err)
	}
	line := out.String()
	if strings.Contains(line, "\u2028") || strings.Contains(line, "\u2029") {
		t.Errorf("frame contains raw line separators: %q", line)
	}
	if !strings.Contains(line, `\u2028`) || !strings.Contains(line, `\u2029`) {
		t.Errorf("frame missing escaped separators: %q", line)
	}
}

func TestHandleAuthBind(t *testing.T) {
	var out bytes.Buffer
	w := NewWriter(&out)
	g := &Grant{LaunchID: strings.Repeat("d", 32), Key: base64.RawURLEncoding.EncodeToString(make([]byte, 32))}

	s := newSession(nil)
	if err := s.handle(Frame{"type": "auth.bind", "id": "req-1"}, w, g); err != nil {
		t.Fatalf("handle: %v", err)
	}
	if !strings.Contains(out.String(), `"type":"auth_ack"`) {
		t.Errorf("expected auth_ack, got %q", out.String())
	}
	if !strings.Contains(out.String(), `"id":"req-1"`) {
		t.Errorf("expected id req-1, got %q", out.String())
	}
}

// echoRunner streams a canned response to exercise the full open -> accepted ->
// headers -> chunk -> end flow.
type echoRunner struct{}

func (echoRunner) Run(op string, http Frame, body []byte, emit func(Frame), write func([]byte)) error {
	emit(Frame{"status": 200, "headers": Frame{"content-type": "text/plain"}})
	write([]byte("hello world"))
	return nil
}

func TestRequestStream(t *testing.T) {
	var out bytes.Buffer
	w := NewWriter(&out)
	g := &Grant{LaunchID: strings.Repeat("e", 32), Key: base64.RawURLEncoding.EncodeToString(make([]byte, 32))}

	s := newSession(echoRunner{})
	// Seed enough credit that the single chunk flushes immediately.
	if err := s.handle(Frame{"type": "open", "id": "r-1", "credit": float64(16 * 1024), "operation": "messages", "body": []byte("{}")}, w, g); err != nil {
		t.Fatalf("open: %v", err)
	}

	got := out.String()
	for _, want := range []string{
		`"type":"accepted"`,
		`"type":"headers"`,
		`"type":"chunk"`,
		`"seq":1`,
		`"type":"end"`,
		`"outcome":"completed"`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("stream missing %s; got %q", want, got)
		}
	}
	// The chunk payload must be base64 of "hello world".
	want := base64.StdEncoding.EncodeToString([]byte("hello world"))
	if !strings.Contains(got, `"data":"`+want+`"`) {
		t.Errorf("chunk data mismatch; expected base64 %q in %q", want, got)
	}
}

func TestRequestCancel(t *testing.T) {
	var out bytes.Buffer
	w := NewWriter(&out)
	g := &Grant{LaunchID: strings.Repeat("f", 32), Key: base64.RawURLEncoding.EncodeToString(make([]byte, 32))}

	s := newSession(nil)
	if err := s.handle(Frame{"type": "cancel", "id": "r-9"}, w, g); err != nil {
		t.Fatalf("cancel: %v", err)
	}
	if !strings.Contains(out.String(), `"type":"cancel_ack"`) {
		t.Errorf("expected cancel_ack, got %q", out.String())
	}
}

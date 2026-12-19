// Package worker implements the split-sdk-candidate/2 worker protocol that the
// split SDK (split-sdk.cjs) expects from its execution peer. It is the
// Lee-sandbox equivalent of Code Sandbox's code-sandbox-guestd: a process the
// split SDK spawns, grants, and streams Code/Cowork tool requests through.
//
// The wire contract (framing, grant token, message types, flow control) is
// mirrored exactly from split-sdk.cjs so the injected Desktop can hand requests
// to this worker without modification. See the split-sdk.cjs worker-peer.mjs /
// worker-grant.mjs / relay-*.mjs modules for the authoritative definitions.
package worker

import (
	"bufio"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
)

const (
	// Protocol is the worker protocol version the split SDK requires in its
	// ready frame.
	Protocol = "split-sdk-candidate/2"

	// bridgeLabel is the HMAC label the grant token is keyed on.
	bridgeLabel = "code-sandbox-worker-bridge/1"

	// grantKeyBytes is the required grant key length.
	grantKeyBytes = 32

	// grantLaunchHex is the required launch_id length in hex chars (32 bytes).
	grantLaunchHex = 32

	// defaultCapacity is the concurrent request capacity the worker advertises
	// in its ready frame. split-sdk caps it at WORKER_CAPACITY = 16.
	defaultCapacity = 16

	// frameBytes is the per-chunk byte credit granted on open and replenished
	// by credit frames (split-sdk FRAME_BYTES = 16 KiB).
	frameBytes = 16 * 1024

	// windowBytes is the maximum outstanding (unread) bytes a request may carry
	// (split-sdk WINDOW_BYTES = 64 KiB).
	windowBytes = 64 * 1024

	// maxFrameBytes is the maximum accepted inbound frame size.
	maxFrameBytes = 96 * 1024
)

// Grant is the worker grant the split SDK delivers. It is the parsed form of the
// { launch_id, key } JSON; key is base64url-encoded 32 bytes.
type Grant struct {
	LaunchID string `json:"launch_id"`
	Key      string `json:"key"`
}

// ParseGrant decodes a raw worker grant JSON.
func ParseGrant(raw []byte) (*Grant, error) {
	var g Grant
	if err := json.Unmarshal(raw, &g); err != nil {
		return nil, err
	}
	key, err := base64.RawURLEncoding.DecodeString(g.Key)
	if err != nil || len(key) != grantKeyBytes {
		return nil, fmt.Errorf("grant key must be %d bytes", grantKeyBytes)
	}
	if len(g.LaunchID) != grantLaunchHex {
		return nil, fmt.Errorf("grant launch_id must be %d hex", grantLaunchHex)
	}
	return &g, nil
}

// VerifyToken checks a bridge token (nonce.hmac) against the grant. The split
// SDK computes HMAC-SHA256(key, label \x00 launchId \x00 nonce) and prefixes the
// nonce; the worker recomputes it to prove the caller holds the grant key.
func (g *Grant) VerifyToken(token string) bool {
	dot := strings.LastIndexByte(token, '.')
	if dot <= 0 || dot == len(token)-1 {
		return false
	}
	nonce := token[:dot]
	macHex := token[dot+1:]
	key, err := base64.RawURLEncoding.DecodeString(g.Key)
	if err != nil {
		return false
	}
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(bridgeLabel + "\x00" + g.LaunchID + "\x00" + nonce))
	got := hex.EncodeToString(mac.Sum(nil))
	return subtleEqual(got, macHex)
}

func subtleEqual(a, b string) bool {
	if len(a) != len(b) {
		return false
	}
	var v byte
	for i := 0; i < len(a); i++ {
		v |= a[i] ^ b[i]
	}
	return v == 0
}

// Frame is one worker-protocol message (JSON object) in either direction.
type Frame map[string]any

// frameEncode serializes a frame with the split SDK's workerFrame() escaping:
// JSON with \u2028 and \u2029 escaped, terminated by \n.
func frameEncode(f Frame) ([]byte, error) {
	b, err := json.Marshal(f)
	if err != nil {
		return nil, err
	}
	s := strings.ReplaceAll(string(b), "\u2028", "\\u2028")
	s = strings.ReplaceAll(s, "\u2029", "\\u2029")
	return append([]byte(s), '\n'), nil
}

// Reader reads newline-delimited JSON frames (workerFrame encoding) from stdin.
type Reader struct {
	r *bufio.Reader
}

// NewReader wraps an io.Reader as a frame reader.
func NewReader(r io.Reader) *Reader {
	return &Reader{r: bufio.NewReader(r)}
}

// Next reads one frame. It returns io.EOF when the stream closes cleanly.
func (r *Reader) Next() (Frame, error) {
	line, err := r.r.ReadBytes('\n')
	if len(line) > 0 {
		line = line[:len(line)-1] // strip \n
	}
	if err != nil && len(line) == 0 {
		return nil, err
	}
	if len(line) > maxFrameBytes {
		return nil, errors.New("frame exceeds limit")
	}
	var f Frame
	if err := json.Unmarshal(line, &f); err != nil {
		return nil, err
	}
	return f, nil
}

// Writer writes frames as newline-delimited JSON (workerFrame encoding).
type Writer struct {
	w *bufio.Writer
}

// NewWriter wraps an io.Writer as a frame writer.
func NewWriter(w io.Writer) *Writer {
	return &Writer{w: bufio.NewWriter(w)}
}

// Write writes one frame followed by a newline.
func (w *Writer) Write(f Frame) error {
	b, err := frameEncode(f)
	if err != nil {
		return err
	}
	if _, err := w.w.Write(b); err != nil {
		return err
	}
	return w.w.Flush()
}

// SendReady writes the protocol ready frame.
func (w *Writer) SendReady(capacity int) error {
	return w.Write(Frame{"type": "ready", "protocol": Protocol, "capacity": capacity})
}

// SendAuthAck writes an auth ack for a control request id.
func (w *Writer) SendAuthAck(id string, ok bool) error {
	f := Frame{"type": "auth_ack", "id": id}
	if !ok {
		f["ok"] = false
	}
	return w.Write(f)
}

// SendProbe writes a probe report for a control request id.
func (w *Writer) SendProbe(id string, report Frame) error {
	report["type"] = "probe"
	report["id"] = id
	return w.Write(report)
}

// Run is the worker main loop. The launcher has already placed the grant JSON
// in the environment (see LoadGrant); the split SDK writes the bridge token
// (nonce.hmac) onto fd 3. Run verifies the token against the grant, announces
// ready, and serves frames until the peer closes stdin.
func Run(grantFD uintptr, in io.Reader, out io.Writer) error {
	return RunWithRunner(grantFD, in, out, nil)
}

// RunWithRunner is Run with an explicit tool Runner. A nil runner yields a
// "sandbox not provisioned" error for open requests.
func RunWithRunner(grantFD uintptr, in io.Reader, out io.Writer, runner Runner) error {
	gr, err := LoadGrant("CS_WORKER_GRANT")
	if err != nil {
		return err
	}

	token, err := readToken(grantFD)
	if err != nil {
		return err
	}
	if !gr.VerifyToken(token) {
		return errors.New("worker grant token verification failed")
	}

	w := NewWriter(out)
	r := NewReader(in)

	if err := w.SendReady(defaultCapacity); err != nil {
		return err
	}

	s := newSession(runner)
	for {
		f, err := r.Next()
		if err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
		}
		if err := s.handle(f, w, gr); err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
		}
	}
}

// readToken reads the bridge token (a single "nonce.hmac" line) from fd. The
// split SDK delivers it via spawnWorkerBridge's pipe.end(workerToken(grant)) on
// the worker bridge fd (stdio[3]).
func readToken(fd uintptr) (string, error) {
	if fd == 0 {
		return "", errors.New("worker grant fd is required")
	}
	f := os.NewFile(fd, "worker-grant")
	if f == nil {
		return "", errors.New("worker grant fd unavailable")
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, 1024))
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(b)), nil
}

// LoadGrant reads the worker grant JSON from an environment variable set by the
// launcher, and returns it.
func LoadGrant(envName string) (*Grant, error) {
	raw := os.Getenv(envName)
	if raw == "" {
		return nil, fmt.Errorf("%s is not set", envName)
	}
	return ParseGrant([]byte(raw))
}

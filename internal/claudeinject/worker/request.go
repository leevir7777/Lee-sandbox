package worker

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"sync"
)

// request.go implements the split-sdk-candidate/2 request stream: the worker
// receives an "open" frame for a tool request, executes it, and streams the
// response back as accepted -> headers -> chunk* -> end (or error/cancel_ack).
//
// The flow-control contract is mirrored from split-sdk.cjs relay-core.mjs:
//
//   - The peer seeds every open with `credit` bytes (FRAME_BYTES = 16 KiB) and
//     replenishes credit via "credit" frames as it drains the response stream,
//     up to WINDOW_BYTES (64 KiB) outstanding.
//   - Each "chunk" frame carries `seq` (strictly increasing from 1) and `data`
//     (base64). The peer rejects any chunk whose decoded length exceeds the
//     remaining credit or whose seq is not the next expected value.
//   - The worker must NOT send more than its available credit; it queues chunks
//     locally until the peer returns credit.
//
// The actual tool execution is delegated to a Runner. The default runner reports
// the sandbox as not provisioned, which is the correct behaviour until the
// rootfs/WSL execution environment is wired up (see internal/claudeinject).
type requestState struct {
	id     string
	queued [][]byte // response chunks waiting for credit
	credit int      // outstanding bytes the peer has granted
	seq    int      // last emitted sequence number
	closed bool
}

// session is the per-worker request stream state shared across handle calls.
type session struct {
	mu   sync.Mutex
	reqs map[string]*requestState
	// Runner executes tool requests; nil means "sandbox not provisioned".
	runner Runner
}

func newSession(runner Runner) *session {
	return &session{reqs: make(map[string]*requestState), runner: runner}
}

// Runner executes a tool request and streams its response. The worker calls
// emit(headers) exactly once before any body chunk, then write(chunk) zero or
// more times, and finally the returned error (nil = success) terminates the
// stream. An error before emit produces an "error" frame; after emit it aborts
// the in-flight stream.
type Runner interface {
	Run(op string, http Frame, body []byte, emit func(headers Frame), write func(chunk []byte)) error
}

// handle processes one inbound frame with full request-stream state.
func (s *session) handle(f Frame, w *Writer, g *Grant) error {
	typ, _ := f["type"].(string)
	id, _ := f["id"].(string)

	switch typ {
	case "auth.bind", "auth.install":
		return w.SendAuthAck(id, true)
	case "probe":
		return w.SendProbe(id, Frame{
			"observations": []any{},
			"workerId":     g.LaunchID,
		})
	case "auth.revoke":
		return w.SendAuthAck(id, true)
	case "close":
		return io.EOF
	case "open":
		return s.open(f, w)
	case "cancel":
		return s.cancel(id, w)
	case "credit":
		return s.credit(f, w)
	default:
		if id != "" {
			return w.SendAuthAck(id, true)
		}
		return nil
	}
}

// open handles an inbound request. It admits the request, emits an "accepted"
// frame, dispatches to the runner, and streams the response subject to credit
// flow control. The whole stream runs on the main loop goroutine so frame
// ordering is deterministic; the runner is expected to be non-blocking for
// small responses (the sandbox executor streams as it produces).
func (s *session) open(f Frame, w *Writer) error {
	id, _ := f["id"].(string)
	if id == "" {
		return errors.New("open missing id")
	}

	// Initial credit seeded by the peer (default FRAME_BYTES if absent).
	credit := frameBytes
	if c, ok := f["credit"].(float64); ok && c > 0 {
		credit = int(c)
	}
	if credit > windowBytes {
		credit = windowBytes
	}

	s.mu.Lock()
	if _, exists := s.reqs[id]; exists {
		s.mu.Unlock()
		return w.Write(Frame{"type": "error", "id": id, "code": "duplicate_request"})
	}
	rs := &requestState{id: id, credit: credit}
	s.reqs[id] = rs
	s.mu.Unlock()

	// Admit the request.
	if err := w.Write(Frame{"type": "accepted", "id": id}); err != nil {
		return err
	}

	op, _ := f["operation"].(string)
	http, _ := f["http"].(Frame)
	body, _ := f["body"].([]byte)
	if body == nil {
		// body may arrive as a JSON string for some operations.
		if bs, ok := f["body"].(string); ok {
			body = []byte(bs)
		}
	}

	runner := s.runner
	if runner == nil {
		runner = notProvisionedRunner{}
	}

	headersSent := false
	err := runner.Run(op, http, body,
		func(h Frame) {
			if !headersSent {
				headersSent = true
				s.emitHeaders(w, rs, h)
			}
		},
		func(chunk []byte) {
			s.emitChunk(w, rs, chunk)
		},
	)

	if err != nil {
		// If headers were never sent, report a terminal error; otherwise end the
		// already-open stream with an error frame.
		if !headersSent {
			s.finish(w, rs, false)
			return w.Write(Frame{"type": "error", "id": id, "code": sanitizeCode(err.Error())})
		}
		s.finish(w, rs, false)
		return w.Write(Frame{"type": "error", "id": id, "code": sanitizeCode(err.Error())})
	}

	s.finish(w, rs, true)
	return nil
}

// finish removes a request from the live set.
func (s *session) finish(w *Writer, rs *requestState, ok bool) {
	s.mu.Lock()
	if rs.closed {
		s.mu.Unlock()
		return
	}
	rs.closed = true
	delete(s.reqs, rs.id)
	s.mu.Unlock()
	_ = w.Write(Frame{"type": "end", "id": rs.id, "outcome": map[bool]string{true: "completed", false: "failed"}[ok]})
}

// emitHeaders sends the response headers frame.
func (s *session) emitHeaders(w *Writer, rs *requestState, h Frame) {
	out := Frame{"type": "headers", "id": rs.id}
	if h != nil {
		if status, ok := h["status"]; ok {
			out["status"] = status
		}
		if headers, ok := h["headers"]; ok {
			out["headers"] = headers
		}
	}
	if _, ok := out["status"]; !ok {
		out["status"] = 200
	}
	_ = w.Write(out)
}

// emitChunk buffers a response chunk and flushes as credit allows. It is called
// by the runner's write callback; the response stream is bounded by the peer's
// credit, so excess chunks queue here until a "credit" frame arrives.
func (s *session) emitChunk(w *Writer, rs *requestState, chunk []byte) {
	if len(chunk) == 0 {
		return
	}
	s.mu.Lock()
	if rs.closed {
		s.mu.Unlock()
		return
	}
	rs.queued = append(rs.queued, chunk)
	s.mu.Unlock()
	s.flush(w, rs)
}

// flush drains queued chunks while credit remains.
func (s *session) flush(w *Writer, rs *requestState) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for !rs.closed && len(rs.queued) > 0 {
		next := rs.queued[0]
		if len(next) > rs.credit {
			break
		}
		rs.queued = rs.queued[1:]
		rs.credit -= len(next)
		rs.seq++
		_ = w.Write(Frame{
			"type": "chunk",
			"id":   rs.id,
			"seq":  rs.seq,
			"data": base64.StdEncoding.EncodeToString(next),
		})
	}
}

// credit handles an inbound credit frame replenishing the outstanding window.
func (s *session) credit(f Frame, w *Writer) error {
	id, _ := f["id"].(string)
	bytes := 0
	if b, ok := f["bytes"].(float64); ok && b > 0 {
		bytes = int(b)
	}
	s.mu.Lock()
	rs := s.reqs[id]
	if rs == nil {
		s.mu.Unlock()
		return nil
	}
	rs.credit += bytes
	if rs.credit > windowBytes {
		rs.credit = windowBytes
	}
	s.mu.Unlock()
	s.flush(w, rs)
	return nil
}

// cancel handles an inbound cancel frame and acknowledges it.
func (s *session) cancel(id string, w *Writer) error {
	s.mu.Lock()
	rs := s.reqs[id]
	if rs != nil {
		rs.closed = true
		delete(s.reqs, id)
	}
	s.mu.Unlock()
	if id != "" {
		return w.Write(Frame{"type": "cancel_ack", "id": id})
	}
	return nil
}

// sanitizeCode maps an arbitrary runner error string onto the peer's
// terminalCode() whitelist (/^[a-z0-9_]{1,64}$/).
func sanitizeCode(s string) string {
	out := make([]byte, 0, len(s))
	for i := 0; i < len(s) && len(out) < 64; i++ {
		c := s[i]
		switch {
		case c >= 'a' && c <= 'z':
			out = append(out, c)
		case c >= '0' && c <= '9':
			out = append(out, c)
		case c == ' ' || c == '-' || c == '_':
			out = append(out, '_')
		}
	}
	if len(out) == 0 {
		return "upstream_failed"
	}
	return string(out)
}

// notProvisionedRunner reports the sandbox as not yet provisioned, the correct
// behaviour until the rootfs/WSL execution environment is wired up.
type notProvisionedRunner struct{}

func (notProvisionedRunner) Run(op string, http Frame, body []byte, emit func(Frame), write func([]byte)) error {
	// Emit an SSE/JSON error body so the peer gets a well-formed response rather
	// than a bare protocol error.
	emit(Frame{
		"status":  503,
		"headers": Frame{"content-type": "application/json"},
	})
	payload, _ := json.Marshal(Frame{
		"type": "error",
		"error": Frame{
			"type":    "api_error",
			"code":    "sandbox_not_provisioned",
			"message": "sandbox execution environment is not provisioned",
		},
	})
	write(payload)
	return nil
}

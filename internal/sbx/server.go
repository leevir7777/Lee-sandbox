package sbx

// server.go is the loopback HTTP front of the service: it serves the embedded
// workbench page and a JSON API over a Backend. It listens on 127.0.0.1 only
// and refuses requests whose Host header is not its own loopback address, so a
// page on another site cannot reach it through DNS rebinding.

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"strconv"
	"strings"
)

//go:embed all:web
var webFS embed.FS

// Backend is what the HTTP server needs from the host side. *Service
// satisfies it; the tests run the server against a fake.
type Backend interface {
	List() ([]*Sandbox, error)
	ListEgresses() ([]*Egress, error)
	AddEgress(name, nodeLink string) (*Egress, error)
	Create(ctx context.Context, name, egressID string, log func(string)) (*Sandbox, error)
	Start(ctx context.Context, id string, log func(string)) error
	Stop(ctx context.Context, id string, log func(string)) error
	Delete(ctx context.Context, id string, log func(string)) error
	OpenBrowser(ctx context.Context, id string, log func(string)) (Ports, error)
	SSHAccess(id string) (SSHAccessConfig, error)
}

var _ Backend = (*Service)(nil)

// Errors a Backend may wrap to choose the status its failure is reported
// with. A missing row is the store's ErrNotFound. Any other error of an
// operation is reported as 400 with its text.
var (
	// ErrInvalid marks input the service rejects, such as an empty name.
	ErrInvalid = errors.New("sbx: invalid input")
	// ErrInvalidLink marks a share link that cannot be parsed.
	ErrInvalidLink = errors.New("sbx: invalid share link")
)

const maxBody = 64 << 10

// SandboxView is a sandbox as the API shows it: no passwords, no JSON blobs.
type SandboxView struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Status    Status `json:"status"`
	Egress    string `json:"egress"`
	EgressID  string `json:"egress_id"`
	Timezone  string `json:"timezone"`
	Locale    string `json:"locale"`
	LastError string `json:"last_error"`
	CreatedAt string `json:"created_at"`
	UpdatedAt string `json:"updated_at"`
}

func sandboxView(sb *Sandbox) SandboxView {
	return SandboxView{
		ID: sb.ID, Name: sb.Name, Status: sb.Status, Egress: sb.EgressLabel, EgressID: sb.CustomEgressID,
		Timezone: sb.Timezone, Locale: sb.Locale, LastError: sb.LastError,
		CreatedAt: sb.CreatedAt, UpdatedAt: sb.UpdatedAt,
	}
}

// EgressView is an egress as the API shows it: the share link stays on the
// host, it carries the node's credentials.
type EgressView struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	CreatedAt string `json:"created_at"`
}

func egressView(e *Egress) EgressView {
	return EgressView{ID: e.ID, Name: e.Name, CreatedAt: e.CreatedAt}
}

// SSHView is how to enter a sandbox over SSH.
type SSHView struct {
	Command string `json:"command"`
	Alias   string `json:"alias"`
	User    string `json:"user"`
	Port    int    `json:"port"`
	Config  string `json:"config"`
}

// Server serves the workbench and the API of a Backend.
type Server struct {
	backend Backend
	port    int
	handler http.Handler
}

// NewServer returns a server over a backend. It serves once Serve or
// ListenAndServe gives it a loopback listener.
func NewServer(backend Backend) *Server { return &Server{backend: backend} }

// Serve accepts connections on ln, which must be bound to 127.0.0.1, until
// the listener is closed. The port of ln is the only one requests may name
// in their Host header.
func (s *Server) Serve(ln net.Listener) error {
	if addr, ok := ln.Addr().(*net.TCPAddr); ok {
		s.port = addr.Port
	}
	s.handler = s.buildHandler()
	srv := &http.Server{Handler: s.handler, ReadHeaderTimeout: 10e9}
	return srv.Serve(ln)
}

// ListenAndServe listens on 127.0.0.1:port (0 picks a free port), calls ready
// with the page's URL, and serves until the listener is closed.
func (s *Server) ListenAndServe(port int, ready func(url string)) error {
	ln, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	if err != nil {
		return err
	}
	if addr, ok := ln.Addr().(*net.TCPAddr); ok {
		s.port = addr.Port
	}
	if ready != nil {
		ready(s.URL())
	}
	return s.Serve(ln)
}

// URL is the address the page is served at; empty before Serve.
func (s *Server) URL() string {
	if s.port == 0 {
		return ""
	}
	return "http://127.0.0.1:" + strconv.Itoa(s.port)
}

func (s *Server) buildHandler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/sandboxes", s.listSandboxes)
	mux.HandleFunc("POST /api/sandboxes", s.createSandbox)
	mux.HandleFunc("GET /api/sandboxes/{id}/ssh", s.sshAccess)
	mux.HandleFunc("POST /api/sandboxes/{id}/{action}", s.sandboxAction)
	mux.HandleFunc("GET /api/egresses", s.listEgresses)
	mux.HandleFunc("POST /api/egresses", s.addEgress)
	web, _ := fs.Sub(webFS, "web")
	files := http.FileServerFS(web)
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") {
			writeError(w, http.StatusNotFound, "接口不存在")
			return
		}
		files.ServeHTTP(w, r)
	})
	return s.guard(mux)
}

// guard wraps every response: security headers, the Host check and the
// content type of POST bodies.
func (s *Server) guard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Cache-Control", "no-store")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self' data:; connect-src 'self'; frame-ancestors 'none'; base-uri 'none'")
		if !s.loopbackHost(r.Host) {
			writeError(w, http.StatusForbidden, "只接受发往本机回环地址的请求")
			return
		}
		if r.Method == http.MethodPost && !strings.HasPrefix(r.URL.Path, "/api/") {
			writeError(w, http.StatusNotFound, "接口不存在")
			return
		}
		if r.Method == http.MethodPost {
			ct := strings.TrimSpace(strings.SplitN(r.Header.Get("Content-Type"), ";", 2)[0])
			if ct != "application/json" {
				writeError(w, http.StatusUnsupportedMediaType, "请求必须以 application/json 发送")
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

// loopbackHost reports whether host names this server's own loopback address
// and port, in the form the browser sends it.
func (s *Server) loopbackHost(host string) bool {
	name, port, err := net.SplitHostPort(host)
	if err != nil || port != strconv.Itoa(s.port) {
		return false
	}
	return name == "127.0.0.1" || strings.EqualFold(name, "localhost")
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

// classify maps a backend failure to a status and a Chinese message. The
// detail is kept for the user; a stack trace never leaves the process.
func classify(err error) (int, string) {
	msg := err.Error()
	switch {
	case errors.Is(err, ErrNotFound):
		return http.StatusNotFound, "沙箱或出口不存在：" + msg
	case errors.Is(err, ErrInvalidLink):
		return http.StatusBadRequest, "分享链接无效（" + msg + "），请粘贴 vless:// 分享链接"
	case errors.Is(err, ErrInvalid):
		return http.StatusBadRequest, "请求无效：" + msg
	}
	return http.StatusBadRequest, "操作失败：" + msg
}

func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		writeError(w, http.StatusBadRequest, "请求内容无效：需要一个小型的 JSON 对象")
		return false
	}
	return true
}

// find returns the sandbox an id denotes, or ErrNotFound.
func (s *Server) find(id string) (*Sandbox, error) {
	items, err := s.backend.List()
	if err != nil {
		return nil, err
	}
	for _, sb := range items {
		if sb.ID == id {
			return sb, nil
		}
	}
	return nil, ErrNotFound
}

func (s *Server) listSandboxes(w http.ResponseWriter, r *http.Request) {
	items, err := s.backend.List()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "读取沙箱列表失败："+err.Error())
		return
	}
	out := make([]SandboxView, 0, len(items))
	for _, sb := range items {
		out = append(out, sandboxView(sb))
	}
	writeJSON(w, http.StatusOK, map[string]any{"sandboxes": out})
}

type createRequest struct {
	Name       string `json:"name"`
	EgressID   string `json:"egress_id"`
	NodeLink   string `json:"node_link"`
	EgressName string `json:"egress_name"`
}

func (s *Server) createSandbox(w http.ResponseWriter, r *http.Request) {
	var req createRequest
	if !decode(w, r, &req) {
		return
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		writeError(w, http.StatusBadRequest, "名称不能为空")
		return
	}
	if len([]rune(name)) > 64 {
		writeError(w, http.StatusBadRequest, "名称过长：最多 64 个字符")
		return
	}
	req.EgressID, req.NodeLink = strings.TrimSpace(req.EgressID), strings.TrimSpace(req.NodeLink)
	switch {
	case req.EgressID != "" && req.NodeLink != "":
		writeError(w, http.StatusBadRequest, "出口只能选择一种：已有的出口或分享链接")
		return
	case req.EgressID != "":
		if err := s.egressExists(req.EgressID); err != nil {
			status, msg := http.StatusInternalServerError, "读取出口列表失败："+err.Error()
			if errors.Is(err, ErrNotFound) {
				status, msg = http.StatusNotFound, "出口不存在："+req.EgressID
			}
			writeError(w, status, msg)
			return
		}
	case req.NodeLink != "":
		egress, err := s.backend.AddEgress(strings.TrimSpace(req.EgressName), req.NodeLink)
		if err != nil {
			if !errors.Is(err, ErrInvalidLink) && !errors.Is(err, ErrInvalid) && !errors.Is(err, ErrNotFound) {
				err = fmt.Errorf("%w: %s", ErrInvalidLink, err)
			}
			status, msg := classify(err)
			writeError(w, status, msg)
			return
		}
		req.EgressID = egress.ID
	default:
		writeError(w, http.StatusBadRequest, "请选择一个出口，或粘贴 vless:// 分享链接")
		return
	}
	s.stream(w, r, func(ctx context.Context, log func(string)) (map[string]any, error) {
		sb, err := s.backend.Create(ctx, name, req.EgressID, log)
		if err != nil {
			return nil, err
		}
		return map[string]any{"sandbox": sandboxView(sb)}, nil
	})
}

func (s *Server) egressExists(id string) error {
	items, err := s.backend.ListEgresses()
	if err != nil {
		return err
	}
	for _, e := range items {
		if e.ID == id {
			return nil
		}
	}
	return fmt.Errorf("%w: egress %q", ErrNotFound, id)
}

func (s *Server) sandboxAction(w http.ResponseWriter, r *http.Request) {
	id, action := r.PathValue("id"), r.PathValue("action")
	if _, err := s.find(id); err != nil {
		if errors.Is(err, ErrNotFound) {
			writeError(w, http.StatusNotFound, "沙箱不存在："+id)
		} else {
			writeError(w, http.StatusInternalServerError, "读取沙箱列表失败："+err.Error())
		}
		return
	}
	var run func(ctx context.Context, log func(string)) (map[string]any, error)
	switch action {
	case "start":
		run = func(ctx context.Context, log func(string)) (map[string]any, error) {
			return nil, s.backend.Start(ctx, id, log)
		}
	case "stop":
		run = func(ctx context.Context, log func(string)) (map[string]any, error) {
			return nil, s.backend.Stop(ctx, id, log)
		}
	case "delete":
		run = func(ctx context.Context, log func(string)) (map[string]any, error) {
			return nil, s.backend.Delete(ctx, id, log)
		}
	case "browser":
		run = func(ctx context.Context, log func(string)) (map[string]any, error) {
			ports, err := s.backend.OpenBrowser(ctx, id, log)
			if err != nil {
				return nil, err
			}
			return map[string]any{"debug_port": ports.Debug, "socks_port": ports.BrowserSocks}, nil
		}
	default:
		writeError(w, http.StatusNotFound, "未知操作："+action)
		return
	}
	s.stream(w, r, run)
}

func (s *Server) sshAccess(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if _, err := s.find(id); err != nil {
		if errors.Is(err, ErrNotFound) {
			writeError(w, http.StatusNotFound, "沙箱不存在："+id)
		} else {
			writeError(w, http.StatusInternalServerError, "读取沙箱列表失败："+err.Error())
		}
		return
	}
	access, err := s.backend.SSHAccess(id)
	if err != nil {
		status, msg := classify(err)
		writeError(w, status, msg)
		return
	}
	writeJSON(w, http.StatusOK, SSHView{Command: access.Command, Alias: access.Alias, User: access.User, Port: access.Port, Config: access.Config})
}

func (s *Server) listEgresses(w http.ResponseWriter, r *http.Request) {
	items, err := s.backend.ListEgresses()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "读取出口列表失败："+err.Error())
		return
	}
	out := make([]EgressView, 0, len(items))
	for _, e := range items {
		out = append(out, egressView(e))
	}
	writeJSON(w, http.StatusOK, map[string]any{"egresses": out})
}

type egressRequest struct {
	Name     string `json:"name"`
	NodeLink string `json:"node_link"`
}

func (s *Server) addEgress(w http.ResponseWriter, r *http.Request) {
	var req egressRequest
	if !decode(w, r, &req) {
		return
	}
	if strings.TrimSpace(req.NodeLink) == "" {
		writeError(w, http.StatusBadRequest, "分享链接不能为空")
		return
	}
	e, err := s.backend.AddEgress(strings.TrimSpace(req.Name), strings.TrimSpace(req.NodeLink))
	if err != nil {
		if !errors.Is(err, ErrInvalidLink) && !errors.Is(err, ErrInvalid) {
			err = fmt.Errorf("%w: %s", ErrInvalidLink, err)
		}
		status, msg := classify(err)
		writeError(w, status, msg)
		return
	}
	writeJSON(w, http.StatusCreated, egressView(e))
}

// stream runs a long operation and answers with one JSON object per line:
// {"log":"..."} for every progress line as it is written, then {"ok":true,...}
// with the result, or {"ok":false,"error":"..."}. A failure raised before any
// line was written is answered as a plain JSON error with its own status, so
// that unknown ids and invalid input keep their 404 and 400.
func (s *Server) stream(w http.ResponseWriter, r *http.Request, run func(ctx context.Context, log func(string)) (map[string]any, error)) {
	started := false
	line := func(v any) {
		if !started {
			started = true
			w.Header().Set("Content-Type", "application/x-ndjson; charset=utf-8")
			w.WriteHeader(http.StatusOK)
		}
		_ = json.NewEncoder(w).Encode(v)
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
	}
	result, err := run(r.Context(), func(text string) { line(map[string]string{"log": text}) })
	if err != nil {
		status, msg := classify(err)
		if !started {
			writeError(w, status, msg)
			return
		}
		line(map[string]any{"ok": false, "error": msg})
		return
	}
	final := map[string]any{"ok": true}
	for k, v := range result {
		final[k] = v
	}
	line(final)
}

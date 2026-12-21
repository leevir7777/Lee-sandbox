package sbx

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeBackend is a Backend that keeps everything in memory: the server is
// tested without a WSL2 runtime.
type fakeBackend struct {
	mu        sync.Mutex
	sandboxes []*Sandbox
	egresses  []*Egress
	failWith  error // returned by every operation when set
	logs      []string
}

func (f *fakeBackend) List() ([]*Sandbox, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]*Sandbox(nil), f.sandboxes...), nil
}

func (f *fakeBackend) ListEgresses() ([]*Egress, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]*Egress(nil), f.egresses...), nil
}

func (f *fakeBackend) AddEgress(name, nodeLink string) (*Egress, error) {
	e, err := NewEgress(name, nodeLink)
	if err != nil {
		return nil, fmt.Errorf("%w: %s", ErrInvalidLink, err)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.egresses = append(f.egresses, e)
	return e, nil
}

func (f *fakeBackend) get(id string) (*Sandbox, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, sb := range f.sandboxes {
		if sb.ID == id {
			return sb, nil
		}
	}
	return nil, fmt.Errorf("%w: sandbox %q", ErrNotFound, id)
}

func (f *fakeBackend) check() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.failWith
}

func (f *fakeBackend) Create(ctx context.Context, name, egressID string, log func(string)) (*Sandbox, error) {
	if err := f.check(); err != nil {
		return nil, err
	}
	egresses, _ := f.ListEgresses()
	var egress *Egress
	for _, e := range egresses {
		if e.ID == egressID {
			egress = e
		}
	}
	if egress == nil {
		return nil, fmt.Errorf("%w: egress %q", ErrNotFound, egressID)
	}
	if name == "" {
		return nil, fmt.Errorf("%w: empty name", ErrInvalid)
	}
	sb := NewSandbox(name)
	sb.CustomEgressID, sb.EgressLabel = egress.ID, egress.Name
	log("importing rootfs")
	log("provisioned")
	f.mu.Lock()
	f.sandboxes = append(f.sandboxes, sb)
	f.mu.Unlock()
	return sb, nil
}

func (f *fakeBackend) Start(ctx context.Context, id string, log func(string)) error {
	sb, err := f.get(id)
	if err != nil {
		return err
	}
	log("starting distribution")
	if err := f.check(); err != nil {
		return err
	}
	log("ssh: 127.0.0.1:2222 (user workspace)")
	sb.Status = StatusRunning
	return nil
}

func (f *fakeBackend) Stop(ctx context.Context, id string, log func(string)) error {
	sb, err := f.get(id)
	if err != nil {
		return err
	}
	if err := f.check(); err != nil {
		return err
	}
	log("stopped")
	sb.Status = StatusStopped
	return nil
}

func (f *fakeBackend) Delete(ctx context.Context, id string, log func(string)) error {
	sb, err := f.get(id)
	if err != nil {
		return err
	}
	if err := f.check(); err != nil {
		return err
	}
	log("deleted")
	f.mu.Lock()
	defer f.mu.Unlock()
	var kept []*Sandbox
	for _, s := range f.sandboxes {
		if s != sb {
			kept = append(kept, s)
		}
	}
	f.sandboxes = kept
	return nil
}

func (f *fakeBackend) OpenBrowser(ctx context.Context, id string, log func(string)) (Ports, error) {
	sb, err := f.get(id)
	if err != nil {
		return Ports{}, err
	}
	if err := f.check(); err != nil {
		return Ports{}, err
	}
	if sb.Status != StatusRunning {
		return Ports{}, errors.New("sbx: sandbox is not running; start it first")
	}
	log("browser opened (debug port 9222)")
	return Ports{Debug: 9222, BrowserSocks: 1080, SSH: 2222}, nil
}

func (f *fakeBackend) SSHAccess(id string) (SSHAccessConfig, error) {
	if _, err := f.get(id); err != nil {
		return SSHAccessConfig{}, err
	}
	return SSHAccessConfig{Alias: "lee-sandbox-" + id, Command: `ssh -F "C:\ssh\config" lee-sandbox-` + id, Port: 2222, User: "workspace"}, nil
}

const testLink = "vless://11111111-2222-3333-4444-555555555555@example.com:61012?security=reality&sni=dl.google.com&fp=chrome&pbk=PUBKEY&sid=0123456789abcdef&type=tcp#US-OVH"

// startTestServer serves the fake backend on a loopback listener and returns
// the client's base URL.
func startTestServer(t *testing.T, backend Backend) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := NewServer(backend)
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() { ln.Close() })
	return "http://" + ln.Addr().String()
}

func jsonRequest(t *testing.T, method, url string, body string) (*http.Response, map[string]any) {
	t.Helper()
	var rd io.Reader
	if body != "" {
		rd = strings.NewReader(body)
	}
	req, err := http.NewRequest(method, url, rd)
	if err != nil {
		t.Fatal(err)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { res.Body.Close() })
	out := map[string]any{}
	if strings.HasPrefix(res.Header.Get("Content-Type"), "application/json") {
		if err := json.NewDecoder(res.Body).Decode(&out); err != nil {
			t.Fatalf("%s %s: decode body: %v", method, url, err)
		}
	}
	return res, out
}

// readStream returns the log lines and the final object of an action response.
func readStream(t *testing.T, res *http.Response) ([]string, map[string]any) {
	t.Helper()
	defer res.Body.Close()
	if ct := res.Header.Get("Content-Type"); !strings.HasPrefix(ct, "application/x-ndjson") {
		t.Fatalf("content type = %q, want an ndjson stream", ct)
	}
	var logs []string
	var final map[string]any
	sc := bufio.NewScanner(res.Body)
	lines := 0
	for sc.Scan() {
		lines++
		var obj map[string]any
		if err := json.Unmarshal(sc.Bytes(), &obj); err != nil {
			t.Fatalf("line %d is not JSON: %v", lines, err)
		}
		if text, ok := obj["log"].(string); ok {
			logs = append(logs, text)
			continue
		}
		final = obj
	}
	if err := sc.Err(); err != nil {
		t.Fatalf("read stream: %v", err)
	}
	if final == nil {
		t.Fatal("stream has no final object")
	}
	return logs, final
}

func wantStatus(t *testing.T, res *http.Response, status int) {
	t.Helper()
	if res.StatusCode != status {
		t.Fatalf("status = %d %s, want %d", res.StatusCode, res.Status, status)
	}
	if cc := res.Header.Get("Cache-Control"); cc != "no-store" {
		t.Errorf("Cache-Control = %q, want no-store", cc)
	}
}

func wantError(t *testing.T, body map[string]any, contains string) {
	t.Helper()
	msg, _ := body["error"].(string)
	if !strings.Contains(msg, contains) {
		t.Errorf("error = %q, want it to contain %q", msg, contains)
	}
}

func TestServerServesPageAndAssets(t *testing.T) {
	base := startTestServer(t, &fakeBackend{})
	for path, want := range map[string]string{"/": "Lee Sandbox 工作台", "/app.js": "postStream", "/style.css": "prefers-color-scheme"} {
		res, err := http.Get(base + path)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(res.Body)
		res.Body.Close()
		if res.StatusCode != http.StatusOK {
			t.Fatalf("GET %s: status %d", path, res.StatusCode)
		}
		if !strings.Contains(string(b), want) {
			t.Errorf("GET %s: body lacks %q", path, want)
		}
		if res.Header.Get("Cache-Control") != "no-store" {
			t.Errorf("GET %s: Cache-Control = %q", path, res.Header.Get("Cache-Control"))
		}
	}
	res, body := jsonRequest(t, "GET", base+"/api/nothing", "")
	wantStatus(t, res, http.StatusNotFound)
	wantError(t, body, "接口不存在")
	res, _ = jsonRequest(t, "GET", base+"/../internal/sbx/server.go", "")
	if res.StatusCode != http.StatusOK && res.StatusCode != http.StatusNotFound {
		t.Errorf("status = %d", res.StatusCode)
	}
}

func TestServerSandboxLifecycle(t *testing.T) {
	f := &fakeBackend{}
	egress, err := f.AddEgress("US", testLink)
	if err != nil {
		t.Fatal(err)
	}
	base := startTestServer(t, f)

	res, body := jsonRequest(t, "GET", base+"/api/sandboxes", "")
	wantStatus(t, res, http.StatusOK)
	if n := len(body["sandboxes"].([]any)); n != 0 {
		t.Errorf("sandboxes = %d, want 0", n)
	}

	res, _ = jsonRequest(t, "POST", base+"/api/sandboxes", fmt.Sprintf(`{"name":"work-a","egress_id":%q}`, egress.ID))
	wantStatus(t, res, http.StatusOK)
	logs, final := readStream(t, res)
	if final["ok"] != true || len(logs) != 2 || logs[0] != "importing rootfs" {
		t.Fatalf("create: logs = %v, final = %v", logs, final)
	}
	sb := final["sandbox"].(map[string]any)
	id := sb["id"].(string)
	if sb["name"] != "work-a" || sb["egress"] != "US" || sb["status"] != "stopped" || sb["timezone"] != DefaultTimezone || sb["locale"] != DefaultLocale {
		t.Errorf("sandbox view = %v", sb)
	}
	if _, leak := sb["root_password"]; leak {
		t.Error("the view must not carry passwords")
	}

	res, body = jsonRequest(t, "GET", base+"/api/sandboxes", "")
	list := body["sandboxes"].([]any)
	if len(list) != 1 || list[0].(map[string]any)["id"] != id {
		t.Fatalf("list = %v", list)
	}

	res, _ = jsonRequest(t, "POST", base+"/api/sandboxes/"+id+"/start", "{}")
	wantStatus(t, res, http.StatusOK)
	if logs, final = readStream(t, res); final["ok"] != true || len(logs) != 2 {
		t.Fatalf("start: logs = %v, final = %v", logs, final)
	}

	res, body = jsonRequest(t, "GET", base+"/api/sandboxes/"+id+"/ssh", "")
	wantStatus(t, res, http.StatusOK)
	if body["command"] == "" || body["port"] != float64(2222) || body["user"] != "workspace" {
		t.Errorf("ssh = %v", body)
	}

	res, _ = jsonRequest(t, "POST", base+"/api/sandboxes/"+id+"/browser", "{}")
	wantStatus(t, res, http.StatusOK)
	if _, final = readStream(t, res); final["ok"] != true || final["debug_port"] != float64(9222) {
		t.Fatalf("browser: final = %v", final)
	}

	res, body = jsonRequest(t, "GET", base+"/api/sandboxes", "")
	if status := body["sandboxes"].([]any)[0].(map[string]any)["status"]; status != "running" {
		t.Errorf("status after start = %v", status)
	}

	res, _ = jsonRequest(t, "POST", base+"/api/sandboxes/"+id+"/stop", "{}")
	wantStatus(t, res, http.StatusOK)
	if _, final = readStream(t, res); final["ok"] != true {
		t.Fatalf("stop: final = %v", final)
	}

	res, _ = jsonRequest(t, "POST", base+"/api/sandboxes/"+id+"/delete", "{}")
	wantStatus(t, res, http.StatusOK)
	if _, final = readStream(t, res); final["ok"] != true {
		t.Fatalf("delete: final = %v", final)
	}
	res, body = jsonRequest(t, "GET", base+"/api/sandboxes", "")
	if n := len(body["sandboxes"].([]any)); n != 0 {
		t.Errorf("sandboxes after delete = %d", n)
	}
	res, _ = jsonRequest(t, "GET", base+"/api/sandboxes/"+id+"/ssh", "")
	wantStatus(t, res, http.StatusNotFound)
}

func TestServerEgresses(t *testing.T) {
	f := &fakeBackend{}
	base := startTestServer(t, f)

	res, body := jsonRequest(t, "POST", base+"/api/egresses", `{"name":"JP","node_link":"`+testLink+`"}`)
	wantStatus(t, res, http.StatusCreated)
	e := body
	if e["id"] == "" || e["name"] != "JP" || e["created_at"] == "" {
		t.Errorf("egress = %v", e)
	}
	if _, leak := e["node_link"]; leak {
		t.Error("the view must not carry the share link")
	}

	// No name: the link's own label is used.
	res, body = jsonRequest(t, "POST", base+"/api/egresses", `{"node_link":"`+testLink+`"}`)
	wantStatus(t, res, http.StatusCreated)
	if body["name"] != "US-OVH" {
		t.Errorf("name = %v, want the link's label", body["name"])
	}

	res, body = jsonRequest(t, "GET", base+"/api/egresses", "")
	wantStatus(t, res, http.StatusOK)
	if n := len(body["egresses"].([]any)); n != 2 {
		t.Errorf("egresses = %d, want 2", n)
	}

	// A create with a link adds the egress and uses it.
	res, _ = jsonRequest(t, "POST", base+"/api/sandboxes", `{"name":"work-b","node_link":"`+testLink+`","egress_name":"HK"}`)
	wantStatus(t, res, http.StatusOK)
	_, final := readStream(t, res)
	if sb := final["sandbox"].(map[string]any); sb["egress"] != "HK" {
		t.Errorf("sandbox egress = %v", sb["egress"])
	}
	res, body = jsonRequest(t, "GET", base+"/api/egresses", "")
	if n := len(body["egresses"].([]any)); n != 3 {
		t.Errorf("egresses after create = %d, want 3", n)
	}
}

func TestServerRejectsBadInput(t *testing.T) {
	f := &fakeBackend{}
	egress, _ := f.AddEgress("US", testLink)
	sb, err := f.Create(context.Background(), "work-a", egress.ID, func(string) {})
	if err != nil {
		t.Fatal(err)
	}
	base := startTestServer(t, f)

	cases := []struct {
		name, method, path, body string
		status                   int
		want                     string
	}{
		{"empty name", "POST", "/api/sandboxes", `{"name":"  ","egress_id":"` + egress.ID + `"}`, 400, "名称不能为空"},
		{"no egress", "POST", "/api/sandboxes", `{"name":"a"}`, 400, "请选择一个出口"},
		{"unknown egress", "POST", "/api/sandboxes", `{"name":"a","egress_id":"cegr_missing"}`, 404, "出口不存在"},
		{"both egress kinds", "POST", "/api/sandboxes", `{"name":"a","egress_id":"x","node_link":"vless://"}`, 400, "只能选择一种"},
		{"invalid link on create", "POST", "/api/sandboxes", `{"name":"a","node_link":"ss://abc"}`, 400, "分享链接无效"},
		{"malformed json", "POST", "/api/sandboxes", `{"name":`, 400, "请求内容无效"},
		{"unknown field", "POST", "/api/sandboxes", `{"name":"a","bogus":1}`, 400, "请求内容无效"},
		{"empty link", "POST", "/api/egresses", `{"name":"x","node_link":""}`, 400, "分享链接不能为空"},
		{"invalid link", "POST", "/api/egresses", `{"node_link":"vless://u@host"}`, 400, "分享链接无效"},
		{"unknown sandbox start", "POST", "/api/sandboxes/sbx_missing/start", "{}", 404, "沙箱不存在"},
		{"unknown sandbox delete", "POST", "/api/sandboxes/sbx_missing/delete", "{}", 404, "沙箱不存在"},
		{"unknown sandbox ssh", "GET", "/api/sandboxes/sbx_missing/ssh", "", 404, "沙箱不存在"},
		{"unknown action", "POST", "/api/sandboxes/" + sb.ID + "/reboot", "{}", 404, "未知操作"},
		{"wrong content type", "POST", "/api/sandboxes/" + sb.ID + "/stop", `name=x`, 415, "application/json"},
		{"get on action", "GET", "/api/sandboxes/" + sb.ID + "/stop", "", 404, ""},
	}
	for _, c := range cases {
		req, err := http.NewRequest(c.method, base+c.path, strings.NewReader(c.body))
		if err != nil {
			t.Fatal(err)
		}
		if c.body != "" && c.name != "wrong content type" {
			req.Header.Set("Content-Type", "application/json")
		} else if c.name == "wrong content type" {
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		var body map[string]any
		_ = json.NewDecoder(res.Body).Decode(&body)
		res.Body.Close()
		if res.StatusCode != c.status {
			t.Errorf("%s: status = %d, want %d (%v)", c.name, res.StatusCode, c.status, body)
			continue
		}
		if c.want != "" {
			wantError(t, body, c.want)
		}
	}
	if _, err := http.Get(base + "/api/sandboxes/" + sb.ID + "/ssh"); err != nil {
		t.Fatal(err)
	}
	res, body := jsonRequest(t, "GET", base+"/api/sandboxes/"+sb.ID+"/ssh", "")
	wantStatus(t, res, http.StatusOK)
	if body["port"] != float64(2222) {
		t.Errorf("ssh = %v", body)
	}
}

func TestServerRejectsForeignHost(t *testing.T) {
	base := startTestServer(t, &fakeBackend{})
	_, port, _ := net.SplitHostPort(strings.TrimPrefix(base, "http://"))
	for host, want := range map[string]int{
		"evil.example:" + port:           http.StatusForbidden,
		"127.0.0.1:1":                    http.StatusForbidden,
		"127.0.0.1.evil.example:" + port: http.StatusForbidden,
		"[::1]:" + port:                  http.StatusForbidden,
		"127.0.0.1:" + port:              http.StatusOK,
		"LOCALHOST:" + port:              http.StatusOK,
	} {
		for _, path := range []string{"/", "/api/sandboxes"} {
			req, _ := http.NewRequest("GET", base+path, nil)
			req.Host = host
			res, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			b, _ := io.ReadAll(res.Body)
			res.Body.Close()
			if res.StatusCode != want {
				t.Errorf("Host %q GET %s: status = %d, want %d: %s", host, path, res.StatusCode, want, b)
			}
			if want == http.StatusForbidden && !strings.Contains(string(b), "回环") {
				t.Errorf("Host %q: body = %s", host, b)
			}
		}
	}
	// A cross-site form post is refused before it reaches the API.
	res, err := http.PostForm(base+"/api/egresses", url.Values{"node_link": {testLink}})
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusUnsupportedMediaType {
		t.Errorf("form post: status = %d, want 415", res.StatusCode)
	}
}

func TestServerReportsOperationFailures(t *testing.T) {
	// A failure before any output keeps the error's status.
	f := &fakeBackend{failWith: errors.New("wsl.exe: import failed")}
	egress, _ := f.AddEgress("US", testLink)
	f.failWith = nil
	sb, _ := f.Create(context.Background(), "work-a", egress.ID, func(string) {})
	f.failWith = errors.New("wsl.exe: import failed")
	base := startTestServer(t, f)
	res, body := jsonRequest(t, "POST", base+"/api/sandboxes/"+sb.ID+"/stop", "{}")
	wantStatus(t, res, http.StatusBadRequest)
	wantError(t, body, "操作失败")
	wantError(t, body, "wsl.exe: import failed")
	if strings.Contains(body["error"].(string), "goroutine") {
		t.Error("a stack trace leaked")
	}

	// A failure after progress was written ends the stream with ok:false.
	res, _ = jsonRequest(t, "POST", base+"/api/sandboxes/"+sb.ID+"/start", "{}")
	wantStatus(t, res, http.StatusOK)
	logs, final := readStream(t, res)
	if final["ok"] != false || len(logs) != 1 || !strings.Contains(final["error"].(string), "wsl.exe: import failed") {
		t.Fatalf("failed start: logs = %v, final = %v", logs, final)
	}

	// A failure the backend raises before any output keeps its own status.
	f.mu.Lock()
	f.failWith = nil
	f.mu.Unlock()
	res, body = jsonRequest(t, "POST", base+"/api/sandboxes/"+sb.ID+"/browser", "{}")
	wantStatus(t, res, http.StatusBadRequest)
	wantError(t, body, "not running")

	// The sandbox disappears between the check and the operation.
	f.mu.Lock()
	f.sandboxes = nil
	f.mu.Unlock()
	req, _ := http.NewRequest("POST", base+"/api/sandboxes/"+sb.ID+"/stop", strings.NewReader("{}"))
	req.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	wantStatus(t, res, http.StatusNotFound)
	res.Body.Close()
}

func TestServerCreateLinkFailureLeavesNoSandbox(t *testing.T) {
	f := &fakeBackend{}
	base := startTestServer(t, f)
	before, _ := f.List()
	res, body := jsonRequest(t, "POST", base+"/api/sandboxes", `{"name":"a","node_link":"not a link"}`)
	wantStatus(t, res, http.StatusBadRequest)
	wantError(t, body, "分享链接无效")
	after, _ := f.List()
	if len(after) != len(before) || len(f.egresses) != 0 {
		t.Errorf("a failed create left a sandbox or egress behind: %d %d", len(after), len(f.egresses))
	}
}

func TestServerListenAndServeChoosesFreePort(t *testing.T) {
	srv := NewServer(&fakeBackend{})
	urls := make(chan string, 1)
	errc := make(chan error, 1)
	go func() { errc <- srv.ListenAndServe(0, func(url string) { urls <- url }) }()
	var url string
	select {
	case url = <-urls:
	case <-time.After(5 * time.Second):
		t.Fatal("ListenAndServe did not report its URL")
	}
	if !strings.HasPrefix(url, "http://127.0.0.1:") {
		t.Fatalf("url = %q", url)
	}
	res, err := http.Get(url + "/api/egresses")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Errorf("status = %d", res.StatusCode)
	}
	// The same port cannot be taken twice.
	if _, err := net.Listen("tcp", strings.TrimPrefix(url, "http://")); err == nil {
		t.Error("the listener is not bound to the reported port")
	}
	select {
	case err := <-errc:
		t.Fatalf("ListenAndServe returned early: %v", err)
	case <-time.After(50 * time.Millisecond):
	}
}

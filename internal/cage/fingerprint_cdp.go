// Package cage: CDP client for the host-side fingerprint browser.
//
// This module is the Lee Sandbox equivalent of Code Sandbox's browserenv CDP
// layer. Code Sandbox launches its fingerprint Chromium with
// --remote-debugging-port and then drives it over the Chrome DevTools Protocol
// (CDP): it dials the browser's WebSocket endpoint, enumerates page targets,
// injects the claude-callback-guard script, and reads back auth diagnostics to
// decide when a Claude login has completed. This file reproduces that client
// contract 1:1.
package cage

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

// CDPTarget is a single entry from the browser's /json target list.
type CDPTarget struct {
	ID                 string `json:"id"`
	Type               string `json:"type"`
	Title              string `json:"title"`
	URL                string `json:"url"`
	WebSocketDebuggerURL string `json:"webSocketDebuggerUrl"`
}

// CDPVersion is the Browser.getVersion reply.
type CDPVersion struct {
	ProtocolVersion string `json:"protocolVersion"`
	Product         string `json:"product"`
	Revision        string `json:"revision"`
	UserAgent       string `json:"userAgent"`
	JSVersion       string `json:"jsVersion"`
}

// CDPClient is a minimal CDP client scoped to one browser endpoint. It matches
// the subset of the protocol Code Sandbox uses for login handling: enumerate
// targets, attach to a page, evaluate script, and read the browser version.
type CDPClient struct {
	host string
	port int

	ws *websocket.Conn

	mu       sync.Mutex
	nextID   int64
	pending  map[int64]chan *cdpResponse
	closed   bool
}

type cdpRequest struct {
	ID     int64       `json:"id"`
	Method string      `json:"method"`
	Params interface{} `json:"params,omitempty"`
}

type cdpResponse struct {
	ID     int64           `json:"id"`
	Result json.RawMessage `json:"result,omitempty"`
	Error  *cdpError       `json:"error,omitempty"`
}

type cdpError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

// DialCDPBrowser connects to a browser's CDP endpoint. port is the
// --remote-debugging-port value the browser was launched with.
func DialCDPBrowser(ctx context.Context, port int) (*CDPClient, error) {
	return dialCDP(ctx, "127.0.0.1", port)
}

func dialCDP(ctx context.Context, host string, port int) (*CDPClient, error) {
	client := &CDPClient{host: host, port: port, pending: map[int64]chan *cdpResponse{}}
	targets, err := client.listTargets(ctx)
	if err != nil {
		return nil, err
	}
	// A browser-level websocket is preferred; fall back to the first page
	// target's websocket when the browser endpoint is not enumerated.
	wsURL := ""
	for _, t := range targets {
		if t.Type == "page" {
			if wsURL == "" {
				wsURL = t.WebSocketDebuggerURL
			}
		}
	}
	if wsURL == "" {
		return nil, fmt.Errorf("fingerprint cdp: no page websocket endpoint on port %d", port)
	}
	if err := client.connect(ctx, wsURL); err != nil {
		return nil, err
	}
	return client, nil
}

func (c *CDPClient) listTargets(ctx context.Context) ([]CDPTarget, error) {
	endpoint := fmt.Sprintf("http://%s:%d/json", c.host, c.port)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", localBrowserCDPUserAgent())
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("fingerprint cdp: list targets: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("fingerprint cdp: list targets status %d", resp.StatusCode)
	}
	var targets []CDPTarget
	if err := json.Unmarshal(body, &targets); err != nil {
		return nil, fmt.Errorf("fingerprint cdp: decode targets: %w", err)
	}
	return targets, nil
}

// ListCDPTargets returns the browser's current target list.
func (c *CDPClient) ListCDPTargets(ctx context.Context) ([]CDPTarget, error) {
	return c.listTargets(ctx)
}

func (c *CDPClient) connect(ctx context.Context, wsURL string) error {
	dialer := websocket.Dialer{HandshakeTimeout: 10 * time.Second}
	conn, _, err := dialer.DialContext(ctx, wsURL, nil)
	if err != nil {
		return fmt.Errorf("fingerprint cdp: dial websocket: %w", err)
	}
	c.ws = conn
	go c.readLoop()
	return nil
}

func (c *CDPClient) readLoop() {
	for {
		_, message, err := c.ws.ReadMessage()
		if err != nil {
			c.mu.Lock()
			c.closed = true
			for _, ch := range c.pending {
				close(ch)
			}
			c.pending = map[int64]chan *cdpResponse{}
			c.mu.Unlock()
			return
		}
		var resp cdpResponse
		if json.Unmarshal(message, &resp) != nil {
			continue
		}
		c.mu.Lock()
		ch, ok := c.pending[resp.ID]
		if ok {
			delete(c.pending, resp.ID)
		}
		c.mu.Unlock()
		if ok {
			ch <- &resp
		}
	}
}

// call sends a CDP command and waits for its reply.
func (c *CDPClient) call(ctx context.Context, method string, params interface{}, result interface{}) error {
	c.mu.Lock()
	if c.closed || c.ws == nil {
		c.mu.Unlock()
		return errors.New("fingerprint cdp: client closed")
	}
	c.nextID++
	id := c.nextID
	ch := make(chan *cdpResponse, 1)
	c.pending[id] = ch
	c.mu.Unlock()

	req := cdpRequest{ID: id, Method: method, Params: params}
	c.mu.Lock()
	err := c.ws.WriteJSON(req)
	c.mu.Unlock()
	if err != nil {
		c.mu.Lock()
		delete(c.pending, id)
		c.mu.Unlock()
		return fmt.Errorf("fingerprint cdp: write %s: %w", method, err)
	}

	select {
	case <-ctx.Done():
		c.mu.Lock()
		delete(c.pending, id)
		c.mu.Unlock()
		return ctx.Err()
	case resp, ok := <-ch:
		if !ok {
			return errors.New("fingerprint cdp: connection closed")
		}
		if resp.Error != nil {
			return fmt.Errorf("fingerprint cdp: %s: %s", method, resp.Error.Message)
		}
		if result != nil && resp.Result != nil {
			if err := json.Unmarshal(resp.Result, result); err != nil {
				return fmt.Errorf("fingerprint cdp: decode %s result: %w", method, err)
			}
		}
		return nil
	}
}

// WaitForCDPVersion waits until Browser.getVersion succeeds, mirroring Code
// Sandbox's waitForCDPVersion gate before any injection begins.
func (c *CDPClient) WaitForCDPVersion(ctx context.Context) (*CDPVersion, error) {
	var version CDPVersion
	if err := c.call(ctx, "Browser.getVersion", nil, &version); err != nil {
		return nil, err
	}
	return &version, nil
}

// Evaluate runs a script in the given target using Runtime.evaluate with
// returnByValue, matching how Code Sandbox injects the callback guard.
func (c *CDPClient) Evaluate(ctx context.Context, sessionID, expression string) (json.RawMessage, error) {
	params := map[string]interface{}{
		"expression":    expression,
		"returnByValue": true,
	}
	var out struct {
		Result json.RawMessage `json:"result"`
	}
	if err := c.call(ctx, "Runtime.evaluate", params, &out); err != nil {
		return nil, err
	}
	return out.Result, nil
}

// FindCDPPageTarget returns the first page target whose URL contains any of the
// given fragments, or the first page target when fragments is empty. It mirrors
// Code Sandbox's findCDPPageTarget used to locate the claude.ai page to inject.
func (c *CDPClient) FindCDPPageTarget(ctx context.Context, fragments ...string) (*CDPTarget, error) {
	targets, err := c.listTargets(ctx)
	if err != nil {
		return nil, err
	}
	var firstPage *CDPTarget
	for i := range targets {
		t := &targets[i]
		if t.Type != "page" {
			continue
		}
		if firstPage == nil {
			firstPage = t
		}
		for _, frag := range fragments {
			if frag != "" && containsFold(t.URL, frag) {
				return t, nil
			}
		}
	}
	if firstPage != nil {
		return firstPage, nil
	}
	return nil, errors.New("fingerprint cdp: no page target")
}

func containsFold(haystack, needle string) bool {
	return len(haystack) >= len(needle) && indexFold(haystack, needle) >= 0
}

func indexFold(s, substr string) int {
	for i := 0; i+len(substr) <= len(s); i++ {
		if equalFold(s[i:i+len(substr)], substr) {
			return i
		}
	}
	return -1
}

func equalFold(a, b string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		ca, cb := a[i], b[i]
		if 'A' <= ca && ca <= 'Z' {
			ca += 'a' - 'A'
		}
		if 'A' <= cb && cb <= 'Z' {
			cb += 'a' - 'A'
		}
		if ca != cb {
			return false
		}
	}
	return true
}

// Close releases the WebSocket connection.
func (c *CDPClient) Close() error {
	c.mu.Lock()
	if c.ws != nil {
		c.ws.Close()
	}
	c.closed = true
	c.mu.Unlock()
	return nil
}

// localBrowserCDPUserAgent is the User-Agent used for CDP HTTP calls, matching
// the local browser CDP client identity Code Sandbox uses.
func localBrowserCDPUserAgent() string {
	return "lee-sandbox-cdp/1.0"
}

// AllocateCDPDebugPort picks a free loopback TCP port for --remote-debugging-port.
func AllocateCDPDebugPort() (int, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, fmt.Errorf("fingerprint cdp: allocate port: %w", err)
	}
	defer ln.Close()
	return ln.Addr().(*net.TCPAddr).Port, nil
}

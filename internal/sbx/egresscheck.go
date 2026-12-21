package sbx

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"golang.org/x/net/proxy"
)

// EgressResult is what an egress check found, stored as last_egress_json on
// the sandbox and shown next to the egress.
type EgressResult struct {
	OK           bool   `json:"ok"`
	IP           string `json:"ip,omitempty"`
	Country      string `json:"country,omitempty"`
	CountryCode  string `json:"country_code,omitempty"`
	Region       string `json:"region,omitempty"`
	City         string `json:"city,omitempty"`
	Timezone     string `json:"timezone,omitempty"`
	ASN          string `json:"asn,omitempty"`
	Organization string `json:"organization,omitempty"`
	CheckedAt    string `json:"checked_at"`
	Error        string `json:"error,omitempty"`
}

// checkConfig is a minimal sing-box configuration used only to probe one
// outbound: a loopback SOCKS inbound, DNS through the proxy, the outbound
// under test, and direct.
func renderCheckConfig(socksPort int, outbound map[string]any) []byte {
	var c singboxConfig
	c.DNS.Final = "dns-proxy"
	c.DNS.Servers = []map[string]any{
		{"tag": "dns-local", "type": "local"},
		{"tag": "dns-proxy", "type": "https", "server": "1.1.1.1", "detour": "proxy-out", "domain_resolver": "dns-local"},
	}
	c.DNS.Strategy = "ipv4_only"
	c.Inbounds = []singboxInbound{{Type: "socks", Tag: "check-socks-in", Listen: "127.0.0.1", ListenPort: socksPort}}
	c.Log.Level = "warn"
	// Resolving the proxy server's own name, if it has one, goes direct.
	c.Route.DefaultDomainResolver = map[string]string{"server": "dns-local"}
	node := make(map[string]any, len(outbound)+1)
	for k, v := range outbound {
		node[k] = v
	}
	node["tag"] = "proxy-out"
	c.Outbounds = []map[string]any{node, {"type": "direct", "tag": "direct"}}
	c.Route.Final = "proxy-out"
	data, _ := json.Marshal(c)
	return data
}

// CheckEgress starts a throwaway sing-box on the egress's outbound and asks
// two public services through it: ip.me for the exit address and
// ipinfo.io for where that address is. The result is returned and recorded
// on the egress.
func (s *Service) CheckEgress(ctx context.Context, egressID string) (EgressResult, error) {
	egress, err := s.Store.GetEgress(egressID)
	if err != nil {
		return EgressResult{}, err
	}
	core, err := ProxyCore(s.Paths)
	if err != nil {
		return EgressResult{}, err
	}
	var outbound map[string]any
	if err := json.Unmarshal([]byte(egress.ProxyConfigJSON), &outbound); err != nil || len(outbound) == 0 {
		return EgressResult{}, errors.New("sbx: the egress has no proxy outbound")
	}
	return probeEgress(ctx, core, outbound)
}

// probeEgress runs the check for one outbound.
func probeEgress(ctx context.Context, core string, outbound map[string]any) (EgressResult, error) {
	result := EgressResult{CheckedAt: now()}
	port, err := FreePort()
	if err != nil {
		return result, err
	}
	dir, err := os.MkdirTemp("", "sbx-egress-*")
	if err != nil {
		return result, err
	}
	defer os.RemoveAll(dir)
	configPath := filepath.Join(dir, "check.json")
	if err := os.WriteFile(configPath, renderCheckConfig(port, outbound), 0o600); err != nil {
		return result, err
	}
	cmd := exec.Command(core, "run", "-c", configPath)
	cmd.Dir = dir
	cmd.SysProcAttr = hideWindow()
	var log strings.Builder
	cmd.Stdout, cmd.Stderr = &log, &log
	if err := cmd.Start(); err != nil {
		return result, fmt.Errorf("sbx: start sing-box: %w", err)
	}
	defer func() {
		cmd.Process.Kill()
		cmd.Wait()
	}()
	if err := waitForPorts(ctx, port); err != nil {
		result.Error = "sing-box did not start: " + tailLines(log.String(), 3)
		return result, nil
	}
	dialer, err := proxy.SOCKS5("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)), nil, proxy.Direct)
	if err != nil {
		return result, err
	}
	client := &http.Client{
		Transport: &http.Transport{DialContext: dialer.(proxy.ContextDialer).DialContext, TLSHandshakeTimeout: 15 * time.Second},
		Timeout:   30 * time.Second,
	}
	body, err := fetch(ctx, client, "https://ip.me/")
	if err != nil {
		result.Error = "the egress did not answer: " + shortErr(err) + "\n" + tailLines(log.String(), 4)
		return result, nil
	}
	result.IP = strings.TrimSpace(string(body))
	info, err := fetch(ctx, client, "https://ipinfo.io/"+url.PathEscape(result.IP)+"/json")
	if err == nil {
		var geo struct {
			Country, Region, City, Timezone, Org, ASN string
		}
		if json.Unmarshal(info, &geo) == nil {
			result.Country, result.Region, result.City, result.Timezone = geo.Country, geo.Region, geo.City, geo.Timezone
			result.Organization, result.ASN = geo.Org, geo.ASN
		}
	}
	result.OK = net.ParseIP(result.IP) != nil
	if !result.OK {
		result.Error = "unexpected answer from ip.me"
	}
	return result, nil
}

func fetch(ctx context.Context, client *http.Client, rawURL string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "curl/8.5.0")
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 64<<10))
}

// tailLines returns the last n lines of a log.
func tailLines(log string, n int) string {
	lines := strings.Split(strings.TrimSpace(log), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}

func shortErr(err error) string {
	var timeout interface{ Timeout() bool }
	if errors.As(err, &timeout) && timeout.Timeout() {
		return "timed out"
	}
	return err.Error()
}

// Package cage: CDP injection for the fingerprint browser's Claude login.
//
// This module reproduces Code Sandbox's runCDPInjectionLoop / cdpInjectOnSession
// / cdpInjectDiscoveredPages: once the fingerprint browser is up, the host dials
// its CDP endpoint, finds the claude.ai page, and injects the callback guard
// script so claude:/claude-nest:/... OAuth callbacks never leave the page. It
// also exposes the sessionKey write path that feeds the claude-session-login
// extension's cookie.
package cage

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// InjectCallbackGuard connects to the browser on debugPort, waits for the CDP
// version, locates the claude.ai page target, and injects the callback guard
// script into it. It returns the page target URL it injected into, or an error.
//
// This is the Lee Sandbox equivalent of Code Sandbox's startLocalBrowserCDPInjection
// + cdpInjectOnSession for the initial claude.ai page.
func InjectCallbackGuard(ctx context.Context, debugPort int) (string, error) {
	client, err := DialCDPBrowser(ctx, debugPort)
	if err != nil {
		return "", err
	}
	defer client.Close()

	if _, err := client.WaitForCDPVersion(ctx); err != nil {
		return "", fmt.Errorf("fingerprint inject: wait cdp version: %w", err)
	}

	target, err := client.FindCDPPageTarget(ctx, "claude.ai", "claude.com")
	if err != nil {
		return "", fmt.Errorf("fingerprint inject: find page: %w", err)
	}

	if err := injectGuardIntoPage(ctx, client, target); err != nil {
		return "", err
	}
	return target.URL, nil
}

// injectGuardIntoPage evaluates the guard script in a single page target.
func injectGuardIntoPage(ctx context.Context, client *CDPClient, target *CDPTarget) error {
	if _, err := client.Evaluate(ctx, claudeCallbackGuardSessionID, claudeCallbackGuardScript); err != nil {
		return fmt.Errorf("fingerprint inject: evaluate guard: %w", err)
	}
	return nil
}

// RunCDPInjectionLoop keeps injecting the guard into newly discovered claude.ai
// page targets until ctx is canceled. It mirrors Code Sandbox's
// runCDPInjectionLoop, which re-injects as new pages/tabs open during login.
func RunCDPInjectionLoop(ctx context.Context, debugPort int, interval time.Duration) error {
	if interval <= 0 {
		interval = time.Second
	}
	client, err := DialCDPBrowser(ctx, debugPort)
	if err != nil {
		return err
	}
	defer client.Close()

	if _, err := client.WaitForCDPVersion(ctx); err != nil {
		return err
	}

	injected := map[string]bool{}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	injectAll := func() {
		targets, err := client.ListCDPTargets(ctx)
		if err != nil {
			return
		}
		for i := range targets {
			t := &targets[i]
			if t.Type != "page" || injected[t.ID] {
				continue
			}
			if !isClaudePage(t.URL) {
				continue
			}
			if err := injectGuardIntoPage(ctx, client, t); err == nil {
				injected[t.ID] = true
			}
		}
	}

	injectAll()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
			injectAll()
		}
	}
}

func isClaudePage(raw string) bool {
	if raw == "" || raw == "about:blank" {
		return false
	}
	lower := strings.ToLower(raw)
	return strings.Contains(lower, "claude.ai") || strings.Contains(lower, "claude.com")
}

// SessionKeyCookie is the sessionKey cookie Code Sandbox's
// claude-session-login-extension writes to claude.ai for sign-in.
type SessionKeyCookie struct {
	// Value is the sessionKey token value.
	Value string
	// Domain is the cookie domain (default ".claude.ai").
	Domain string
}

// SetSessionKey writes the sessionKey cookie into the browser via CDP
// Storage.setCookies. It is the host-side equivalent of the
// claude-session-login-extension's chrome.cookies.set: same name, domain, path,
// secure and httpOnly attributes. Using CDP keeps the write out of any
// extension message routing while producing an identical cookie.
func SetSessionKey(ctx context.Context, debugPort int, value string) error {
	if value == "" {
		return fmt.Errorf("fingerprint inject: empty session key")
	}
	client, err := DialCDPBrowser(ctx, debugPort)
	if err != nil {
		return err
	}
	defer client.Close()

	cookie := map[string]interface{}{
		"name":     "sessionKey",
		"value":    value,
		"url":      "https://www.claude.ai",
		"domain":   ".claude.ai",
		"path":     "/",
		"secure":   true,
		"httpOnly": false,
	}
	params := map[string]interface{}{"cookies": []interface{}{cookie}}
	var out json.RawMessage
	if err := client.call(ctx, "Storage.setCookies", params, &out); err != nil {
		return fmt.Errorf("fingerprint inject: set session key: %w", err)
	}
	return nil
}

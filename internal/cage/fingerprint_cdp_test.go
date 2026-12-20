package cage

import (
	"testing"
)

func TestAllocateCDPDebugPort(t *testing.T) {
	a, err := AllocateCDPDebugPort()
	if err != nil {
		t.Fatalf("allocate: %v", err)
	}
	b, err := AllocateCDPDebugPort()
	if err != nil {
		t.Fatalf("allocate second: %v", err)
	}
	if a <= 0 || b <= 0 {
		t.Fatalf("ports must be positive, got %d %d", a, b)
	}
	if a == b {
		t.Errorf("two allocations returned the same port %d", a)
	}
}

func TestContainsFold(t *testing.T) {
	cases := []struct {
		haystack, needle string
		want             bool
	}{
		{"https://claude.ai/login", "claude.ai", true},
		{"https://CLAUDE.AI/login", "claude.ai", true},
		{"https://example.com", "claude.ai", false},
		{"claude.ai", "claude.ai", true},
		{"short", "longer-needle", false},
	}
	for _, c := range cases {
		if got := containsFold(c.haystack, c.needle); got != c.want {
			t.Errorf("containsFold(%q, %q) = %v, want %v", c.haystack, c.needle, got, c.want)
		}
	}
}

func TestLocalBrowserCDPUserAgent(t *testing.T) {
	if ua := localBrowserCDPUserAgent(); ua == "" {
		t.Error("CDP user agent must not be empty")
	}
}

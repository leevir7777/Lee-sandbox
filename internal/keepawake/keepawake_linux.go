package keepawake

import (
	"context"

	"github.com/leevir7777/Lee-sandbox/internal/host"
)

func hold(ctx context.Context, ready func()) error {
	return holdProcess(ctx, ready, host.SystemTool("/usr/bin/systemd-inhibit"), "--what=sleep", "--mode=block", "--who=Lee Sandbox", "--why=Lee Sandbox remote access", "--no-ask-password", host.SystemTool("/bin/sh"), "-c", waitForHost)
}

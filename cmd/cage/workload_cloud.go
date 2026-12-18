//go:build cage_cloud

package main

import (
	"github.com/leevir7777/Lee-sandbox/internal/cage"
)

func verifyDriverAssets() error { return cage.ErrContainerOnly }

func runVMCommand(string, string, []string, []string, cage.Config, bool, bool) int {
	return fail(cage.ErrContainerOnly)
}

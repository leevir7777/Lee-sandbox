//go:build !cage_cloud

package guestos

import (
	"context"
	"runtime"

	"github.com/leevir7777/Lee-sandbox/internal/host"
	"github.com/leevir7777/Lee-sandbox/internal/vm"
)

func Inspect(_ context.Context) Inspection {
	return linuxInspection(runtime.GOARCH, host.LinuxPrereqs, vm.UEFIFirmware)
}

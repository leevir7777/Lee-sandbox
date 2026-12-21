//go:build windows

package sbx

import (
	"encoding/json"
	"os/exec"
	"strconv"
	"syscall"
)

// createNoWindow is the process creation flag that starts a console program
// without a console window.
const createNoWindow = 0x08000000

// hideWindow keeps a started process from flashing a console window.
func hideWindow() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{CreationFlags: createNoWindow, HideWindow: true}
}

// jsonUnmarshal decodes JSON, ignoring malformed input: columns that were
// never written decode to their zero value.
func jsonUnmarshal(text string, v any) {
	json.Unmarshal([]byte(text), v)
}

// killPID ends a process the program recorded the id of, together with its
// children. A process that already exited is not an error.
func killPID(pid int) error {
	cmd := exec.Command("taskkill", "/F", "/T", "/PID", strconv.Itoa(pid))
	cmd.SysProcAttr = hideWindow()
	return cmd.Run()
}

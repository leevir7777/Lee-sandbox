//go:build !windows

package sbx

import (
	"encoding/json"
	"os/exec"
	"strconv"
	"syscall"
)

// hideWindow is the non-Windows counterpart: there is no console window to
// hide on these systems.
func hideWindow() *syscall.SysProcAttr {
	return nil
}

// jsonUnmarshal decodes JSON, ignoring malformed input: columns that were
// never written decode to their zero value.
func jsonUnmarshal(text string, v any) {
	json.Unmarshal([]byte(text), v)
}

// killPID ends a process the program recorded the id of.
func killPID(pid int) error {
	return exec.Command("kill", "-9", strconv.Itoa(pid)).Run()
}

//go:build windows

package cage

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const processCommandLineInformation int32 = 60

// windowsCommandLine reads a process command line using the lightweight
// PROCESS_QUERY_LIMITED_INFORMATION path (NtQueryInformationProcess), falling
// back to a CIM query when that is unavailable. Mirrors internal/vm's helper
// so the guardian does not depend on the vm package.
func windowsCommandLine(pid int) (string, bool) {
	if cmd, ok := windowsCommandLineNative(pid); ok {
		return cmd, true
	}
	return windowsCommandLineCIM(pid)
}

func windowsCommandLineNative(pid int) (string, bool) {
	handle, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		return "", false
	}
	defer windows.CloseHandle(handle)

	size := uint32(4096)
	for range 6 {
		buf := make([]byte, size)
		var retLen uint32
		err := windows.NtQueryInformationProcess(handle, processCommandLineInformation, unsafe.Pointer(&buf[0]), size, &retLen)
		if err == windows.STATUS_INFO_LENGTH_MISMATCH || err == windows.STATUS_BUFFER_TOO_SMALL || err == windows.STATUS_BUFFER_OVERFLOW {
			if retLen > size {
				size = retLen
			} else {
				size *= 2
			}
			if size > 1<<20 {
				return "", false
			}
			continue
		}
		if err != nil {
			return "", false
		}
		if uint32(len(buf)) < uint32(unsafe.Sizeof(windows.NTUnicodeString{})) {
			return "", false
		}
		u := (*windows.NTUnicodeString)(unsafe.Pointer(&buf[0]))
		if u.Length == 0 || u.Buffer == nil {
			return "", false
		}
		cmd := u.String()
		return cmd, cmd != ""
	}
	return "", false
}

func windowsCommandLineCIM(pid int) (string, bool) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	root := os.Getenv("SystemRoot")
	if root == "" {
		root = `C:\Windows`
	}
	cmd := exec.CommandContext(ctx, filepath.Join(root, "System32", "WindowsPowerShell", "v1.0", "powershell.exe"),
		"-NoProfile", "-NonInteractive", "-Command",
		`[Console]::OutputEncoding=[Text.UTF8Encoding]::new($false); (Get-CimInstance Win32_Process -Filter 'ProcessId=`+strconv.Itoa(pid)+`').CommandLine`)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	out, err := cmd.Output()
	if err != nil {
		return "", false
	}
	command := strings.TrimSpace(string(out))
	return command, command != ""
}

// EnumerateFingerprintBrowserProcesses returns the PIDs and command lines of
// all running fingerprint-chromium (chrome.exe) processes. The guardian uses
// this to reject any browser that was not launched through Lee Sandbox.
func EnumerateFingerprintBrowserProcesses() (map[int]string, error) {
	snapshot, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil, err
	}
	defer windows.CloseHandle(snapshot)

	entry := windows.ProcessEntry32{Size: uint32(unsafe.Sizeof(windows.ProcessEntry32{}))}
	results := map[int]string{}
	if err := windows.Process32First(snapshot, &entry); err != nil {
		return results, nil
	}
	for {
		name := windows.UTF16ToString(entry.ExeFile[:])
		if strings.EqualFold(name, "chrome.exe") {
			if cmd, ok := windowsCommandLine(int(entry.ProcessID)); ok {
				results[int(entry.ProcessID)] = cmd
			}
		}
		if err := windows.Process32Next(snapshot, &entry); err != nil {
			break
		}
	}
	return results, nil
}

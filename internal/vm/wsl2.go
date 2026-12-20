// WSL2 is the Windows backend: each sandbox is a WSL2 distribution Lee
// Sandbox registered itself, run through wsl.exe. Code Sandbox runs its
// guests the same way. Lima stays the backend wherever wsl.exe is not, and
// on Windows where it has no WSL2 kernel.
package vm

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/leevir7777/Lee-sandbox/internal/wsl2"
)

// WSL2 keeps its distributions' disks under home, one folder each, and
// reads the rootfs image new ones are made from there or from the
// LEE_SANDBOX_ROOTFS variable. stateDir is kept for the caller's tooling.
type WSL2 struct {
	home     string
	stateDir string
}

// ErrWSL2Only is returned where a WSL2 distribution is asked for on a
// system without wsl.exe.
var ErrWSL2Only = wsl2.ErrUnavailable

// ErrWSL2Settings is returned by Create and Edit for a resource WSL2 takes
// from the whole machine rather than from one distribution.
var ErrWSL2Settings = errors.New("WSL2 takes a distribution's CPUs, memory and disk from the whole machine's .wslconfig, not per distribution")

// ErrWSL2Shares is returned for a share: WSL2 reaches the host's drives
// through /mnt and takes none.
var ErrWSL2Shares = errors.New("WSL2 reaches the host's drives through /mnt; it takes no shares")

// ErrRootfsMissing is returned by Create with no rootfs image to import.
var ErrRootfsMissing = errors.New("no rootfs image: set LEE_SANDBOX_ROOTFS to a Linux rootfs tar (with systemd), or put rootfs.tar beside the distributions")

// ErrSystemd is returned by Start for a distribution whose image does not
// run systemd.
var ErrSystemd = errors.New("the distribution does not run systemd: import a rootfs that has systemd (an Ubuntu or Debian base with systemd installed)")

// rootfsNames are the images ResolveRootfs looks for under home, in order.
var rootfsNames = []string{"rootfs.tar", "rootfs.tar.gz", "ext4.vhdx"}

// NewWSL2 makes the backend over home. It fails where there is no wsl.exe to
// run distributions with or no compute service to start them on: the caller
// hears why and keeps Lima.
func NewWSL2(home, stateDir string) (*WSL2, error) {
	if !wsl2.IsWSLCommand() {
		return nil, ErrWSL2Only
	}
	if !wsl2.Available() {
		return nil, wsl2.ErrUnavailable
	}
	return &WSL2{home: home, stateDir: stateDir}, nil
}

// distroOf is the distribution name a VM name names: one that carries the
// product prefix as it is, any other with the prefix in front.
func distroOf(name string) string {
	if wsl2.Owned(name) {
		return name
	}
	return wsl2.DistroNameFor(name)
}

// ValidateName reports whether WSL2 can register a distribution with this
// name, or with the name made from it. The name is letters, digits, '-',
// '_' and '.', starting with a letter.
func (w *WSL2) ValidateName(name string) error {
	if name == "" {
		return errors.New("a WSL distribution needs a name")
	}
	if len(distroOf(name)) > 64 {
		return fmt.Errorf("%w: %d characters at most", ErrNameTooLong, 64)
	}
	for i, r := range name {
		letter := r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z'
		switch {
		case letter:
		case i > 0 && (r >= '0' && r <= '9' || r == '-' || r == '_' || r == '.'):
		default:
			return fmt.Errorf("a WSL distribution name is letters, digits, '-', '_' and '.', starting with a letter: %q", name)
		}
	}
	return nil
}

// ResolveRootfs is the image a new distribution is imported from: path
// when it is an existing file; otherwise LEE_SANDBOX_ROOTFS, then an image
// by a known name under home.
func (w *WSL2) ResolveRootfs(path string) (string, error) {
	if path != "" && path != "default" {
		if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() {
			return path, nil
		}
		return "", fmt.Errorf("%w: %s is not a file", ErrRootfsMissing, path)
	}
	if env := os.Getenv("LEE_SANDBOX_ROOTFS"); env != "" {
		if info, err := os.Stat(env); err == nil && info.Mode().IsRegular() {
			return env, nil
		}
		return "", fmt.Errorf("%w: LEE_SANDBOX_ROOTFS=%s is not a file", ErrRootfsMissing, env)
	}
	for _, name := range rootfsNames {
		p := filepath.Join(w.home, name)
		if info, err := os.Stat(p); err == nil && info.Mode().IsRegular() {
			return p, nil
		}
	}
	return "", ErrRootfsMissing
}

// unsupported reports the settings WSL2 cannot apply to one distribution.
func (w *WSL2) unsupported(s Settings) error {
	if s.CPUs != 0 || s.MemoryGiB != 0 || s.DiskGiB != 0 || s.SSHLocalPort != nil {
		return ErrWSL2Settings
	}
	if s.Mounts != nil && len(*s.Mounts) != 0 {
		return ErrWSL2Shares
	}
	return nil
}

func newMachineID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}

// underDir reports whether path is a folder inside parent, neither being
// the other.
func underDir(parent, path string) bool {
	rel, err := filepath.Rel(filepath.Clean(parent), filepath.Clean(path))
	return err == nil && rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

// metadata is what Create records beside a distribution's disk.
type wsl2Metadata struct {
	Name    string    `json:"name"`
	Rootfs  string    `json:"rootfs"`
	Created time.Time `json:"created"`
}

// startTimeout is how long Start waits for systemd.
const startTimeout = 90 * time.Second

// wsl2Instance is the Instance for a registered distribution, given the
// distributions that are running.
func wsl2Instance(d wsl2.Distro, running []string) *Instance {
	inst := &Instance{
		Name:       d.Name,
		Dir:        d.BasePath,
		Status:     Stopped,
		VMType:     "wsl2",
		Arch:       runtime.GOARCH,
		DiskFormat: "ext4.vhdx",
	}
	if d.Version != 0 && d.Version != 2 {
		inst.ConfigErr = fmt.Errorf("distribution is WSL version %d, not 2", d.Version)
		inst.Status = Broken
	}
	for _, name := range running {
		if wsl2.SameWSLDistroName(name, d.Name) {
			inst.Status = Running
		}
	}
	return inst
}

//go:build windows

package wslenv

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"path/filepath"

	"github.com/leevir7777/Lee-sandbox/internal/vm"
	"github.com/leevir7777/Lee-sandbox/internal/wsl2"
)

// backend is the WSL2 VM backend over the profile's own directories.
func (r *Runtime) backend() (*vm.WSL2, error) {
	return vm.NewWSL2(filepath.Join(r.profile, "state", "wsl2"), filepath.Join(r.profile, "state"))
}

// State reads the distribution's state. A missing one is no error: the
// profile has no environment yet.
func (r *Runtime) State(ctx context.Context) (State, error) {
	b, err := r.backend()
	if err != nil {
		return State{}, err
	}
	inst, err := b.Get(ctx, r.config.Distro)
	if errors.Is(err, vm.ErrNotFound) {
		return State{}, nil
	}
	if err != nil {
		return State{}, err
	}
	return State{Exists: true, Running: inst.Status == vm.Running}, nil
}

// Create imports the profile's distribution from its recorded image and
// leaves it stopped, provisioned as Code Sandbox's image is.
func (r *Runtime) Create(ctx context.Context, log io.Writer) error {
	b, err := r.backend()
	if err != nil {
		return err
	}
	return b.Create(ctx, r.config.Distro, r.config.Rootfs, vm.Settings{}, log)
}

// Start boots the stopped distribution and returns once systemd runs.
func (r *Runtime) Start(ctx context.Context, log io.Writer) error {
	b, err := r.backend()
	if err != nil {
		return err
	}
	return b.Start(ctx, r.config.Distro, log)
}

// Stop shuts down the running distribution.
func (r *Runtime) Stop(ctx context.Context) error {
	b, err := r.backend()
	if err != nil {
		return err
	}
	return b.Stop(ctx, r.config.Distro)
}

// Delete unregisters the distribution, running or not. The profile's record
// and SSH files stay; the caller removes them when the environment is.
func (r *Runtime) Delete(ctx context.Context) error {
	b, err := r.backend()
	if err != nil {
		return err
	}
	return b.Delete(ctx, r.config.Distro)
}

// RootCommand prepares a process that runs as root in the running
// distribution, with its input and output the caller's.
func (r *Runtime) RootCommand(ctx context.Context, args ...string) *exec.Cmd {
	cmd, _ := wsl2.StdioCommand(append([]string{"-d", r.config.Distro, "-u", "root", "--"}, args...)...)
	return cmd
}

// IsRunning reports whether a distribution named name is running.
func IsRunning(name string) bool {
	running, err := wsl2.Running()
	if err != nil {
		return false
	}
	for _, d := range running {
		if wsl2.SameWSLDistroName(d, name) {
			return true
		}
	}
	return false
}

// Hold keeps the distribution running while the returned release is not
// called: a WSL distribution stops by itself once no wsl.exe session is open
// in it, whatever its services are doing. The workbench holds one for as
// long as it uses the environment.
func (r *Runtime) Hold(ctx context.Context) (release func(), err error) {
	cmd, err := wsl2.StdioCommand("-d", r.config.Distro, "-u", "root", "--", "sleep", "infinity")
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("WSL 环境保持运行失败: %w", err)
	}
	done := make(chan struct{})
	go func() { _ = cmd.Wait(); close(done) }()
	return func() {
		_ = cmd.Process.Kill()
		<-done
	}, nil
}

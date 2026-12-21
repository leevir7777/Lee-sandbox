//go:build !windows

package wslenv

import (
	"context"
	"errors"
	"io"
	"os/exec"
)

// errOther is what every operation answers outside Windows: WSL2 runs on
// Windows, and the other systems keep Lima.
var errOther = errors.New("WSL 环境只在 Windows 上运行")

// State never finds a distribution outside Windows.
func (r *Runtime) State(ctx context.Context) (State, error) { return State{}, errOther }

func (r *Runtime) Create(ctx context.Context, log io.Writer) error { return errOther }

func (r *Runtime) Start(ctx context.Context, log io.Writer) error { return errOther }

func (r *Runtime) Stop(ctx context.Context) error { return errOther }

func (r *Runtime) Delete(ctx context.Context) error { return errOther }

func (r *Runtime) RootCommand(ctx context.Context, args ...string) *exec.Cmd {
	cmd := exec.Command("wsl.exe", args...)
	cmd.Err = errOther
	return cmd
}

// IsRunning never finds one outside Windows.
func IsRunning(name string) bool { return false }

// Hold keeps no distribution outside Windows.
func (r *Runtime) Hold(ctx context.Context) (release func(), err error) { return nil, errOther }

//go:build !windows

package vm

import (
	"context"
	"io"
)

// Outside Windows there is no wsl.exe: Lima is the backend, as Code Sandbox
// has it on macOS and Linux. WSL2 is only the same type here, and every
// distribution asked of it is an error that says so.
var _ Backend = (*WSL2)(nil)

func (w *WSL2) List(ctx context.Context) ([]*Instance, error) { return nil, ErrWSL2Only }
func (w *WSL2) Get(ctx context.Context, name string) (*Instance, error) {
	return nil, ErrWSL2Only
}
func (w *WSL2) Create(ctx context.Context, name, template string, s Settings, log io.Writer) error {
	return ErrWSL2Only
}
func (w *WSL2) Clone(ctx context.Context, from, to string) error { return ErrWSL2Only }
func (w *WSL2) Edit(ctx context.Context, name string, s Settings) error {
	return ErrWSL2Only
}
func (w *WSL2) Start(ctx context.Context, name string, log io.Writer) error {
	return ErrWSL2Only
}
func (w *WSL2) Stop(ctx context.Context, name string) error   { return ErrWSL2Only }
func (w *WSL2) Delete(ctx context.Context, name string) error { return ErrWSL2Only }
func (w *WSL2) Shell(ctx context.Context, name string, o ShellOpts) (int, error) {
	return 1, ErrWSL2Only
}

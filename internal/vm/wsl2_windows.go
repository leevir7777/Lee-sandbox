//go:build windows

package vm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/leevir7777/Lee-sandbox/internal/wsl2"
)

var _ Backend = (*WSL2)(nil)

// List is every distribution Lee Sandbox registered, in name order. A
// user's own distributions are not listed: the backend never runs, stops or
// removes them.
func (w *WSL2) List(ctx context.Context) ([]*Instance, error) {
	distros, err := wsl2.DistroRegistrations()
	if err != nil {
		return nil, fmt.Errorf("WSL2: list distributions: %w", err)
	}
	running, err := wsl2.Running()
	if err != nil {
		return nil, err
	}
	var list []*Instance
	for _, d := range distros {
		if !wsl2.Owned(d.Name) {
			continue
		}
		list = append(list, wsl2Instance(d, running))
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Name < list[j].Name })
	return list, nil
}

// Get is one distribution, by its own name or by the VM name it was made
// from, or ErrNotFound.
func (w *WSL2) Get(ctx context.Context, name string) (*Instance, error) {
	d, ok, err := wsl2.ReadDistroRegistration(distroOf(name))
	if err != nil {
		return nil, fmt.Errorf("WSL2: read distribution %s: %w", name, err)
	}
	if !ok || !wsl2.Owned(d.Name) {
		return nil, ErrNotFound
	}
	running, err := wsl2.Running()
	if err != nil {
		return nil, err
	}
	return wsl2Instance(d, running), nil
}

// Create imports a distribution from a rootfs image and provisions it, and
// does not start it: systemd on, a hostname and machine-id of its own, and
// the workspace account with passwordless sudo, as in Code Sandbox's image.
// s changes nothing: WSL2 sizes a distribution from the machine's
// .wslconfig.
func (w *WSL2) Create(ctx context.Context, name, template string, s Settings, log io.Writer) error {
	if err := w.unsupported(s); err != nil {
		return err
	}
	if err := w.ValidateName(name); err != nil {
		return err
	}
	distro := distroOf(name)
	if ok, err := wsl2.InstalledDistro(distro); err != nil {
		return err
	} else if ok {
		return fmt.Errorf("a WSL distribution named %s is registered already", distro)
	}
	image, err := w.ResolveRootfs(template)
	if err != nil {
		return err
	}
	dir := filepath.Join(w.home, distro)
	fmt.Fprintf(log, "Importing %s from %s...\n", distro, image)
	if out, err := wsl2.Import(distro, dir, image); err != nil {
		return fmt.Errorf("WSL2: import %s: %v: %s", distro, err, strings.TrimSpace(out))
	}
	machineID, err := newMachineID()
	if err != nil {
		return err
	}
	fmt.Fprintf(log, "Provisioning %s...\n", distro)
	bootstrap := wsl2.RenderBootstrap(wsl2.BootstrapParams{
		Hostname:      distro,
		MachineID:     machineID,
		WorkspaceUser: wsl2.DefaultWorkspaceUser,
	}) + "\n" + wsl2.RenderWorkspaceUser(wsl2.WorkspaceUserParams{WorkspaceUser: wsl2.DefaultWorkspaceUser})
	if out, err := wsl2.RunAsRoot(distro, bootstrap); err != nil {
		_, _ = wsl2.Unregister(distro)
		_ = os.RemoveAll(dir)
		return fmt.Errorf("WSL2: provision %s: %v: %s\nThe rootfs image needs bash and the shadow user tools (useradd, usermod).", distro, err, strings.TrimSpace(out))
	}
	// wsl.conf is read when a distribution starts; this one started before
	// it was written.
	if _, err := wsl2.Terminate(distro); err != nil {
		return fmt.Errorf("WSL2: stop %s after provisioning: %w", distro, err)
	}
	meta, _ := json.Marshal(wsl2Metadata{Name: distro, Rootfs: image, Created: time.Now().UTC()})
	if err := os.WriteFile(filepath.Join(dir, "lee-sandbox.json"), append(meta, '\n'), 0o600); err != nil {
		return err
	}
	return nil
}

// Clone copies the stopped distribution from as to, stopped, through an
// export of the first and an import of the copy.
func (w *WSL2) Clone(ctx context.Context, from, to string) error {
	if err := w.ValidateName(to); err != nil {
		return err
	}
	source, target := distroOf(from), distroOf(to)
	if ok, err := wsl2.InstalledDistro(source); err != nil {
		return err
	} else if !ok || !wsl2.Owned(source) {
		return ErrNotFound
	}
	if ok, _ := wsl2.InstalledDistro(target); ok {
		return fmt.Errorf("a WSL distribution named %s is registered already", target)
	}
	archive := filepath.Join(w.home, target+".tar")
	defer os.Remove(archive)
	if _, err := wsl2.Terminate(source); err != nil {
		return err
	}
	if out, err := wsl2.RunCommand("--export", source, archive); err != nil {
		return fmt.Errorf("WSL2: export %s: %v: %s", source, err, strings.TrimSpace(out))
	}
	if out, err := wsl2.Import(target, filepath.Join(w.home, target), archive); err != nil {
		return fmt.Errorf("WSL2: import %s: %v: %s", target, err, strings.TrimSpace(out))
	}
	return nil
}

// Edit changes nothing: WSL2 has no per-distribution resources.
func (w *WSL2) Edit(ctx context.Context, name string, s Settings) error {
	if err := w.unsupported(s); err != nil {
		return err
	}
	_, err := w.Get(ctx, name)
	return err
}

// Start boots the stopped distribution name: any command starts it, and it
// is ready once systemd is up. A distribution whose image has no systemd
// never is.
func (w *WSL2) Start(ctx context.Context, name string, log io.Writer) error {
	inst, err := w.Get(ctx, name)
	if err != nil {
		return err
	}
	if inst.Status == Running {
		return nil
	}
	distro := inst.Name
	fmt.Fprintf(log, "Starting %s...\n", distro)
	deadline := time.Now().Add(startTimeout)
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		// A failed probe starts the distribution all the same: ask again.
		if _, err := wsl2.DistroCommand(distro, "sh", "-c", wsl2.SystemdReadyProbe); err == nil {
			return nil
		}
		if time.Now().After(deadline) {
			_, _ = wsl2.Terminate(distro)
			return fmt.Errorf("%w: %s", ErrSystemd, distro)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Second):
		}
	}
}

// Stop shuts down the running distribution name. Any other is left as it
// is.
func (w *WSL2) Stop(ctx context.Context, name string) error {
	inst, err := w.Get(ctx, name)
	if err != nil {
		return err
	}
	if inst.Status != Running {
		return nil
	}
	if _, err := wsl2.Terminate(inst.Name); err != nil {
		return fmt.Errorf("WSL2: stop %s: %w", inst.Name, err)
	}
	return nil
}

// Delete unregisters the distribution name, running or not, and removes its
// disk where it is one this backend made. A disk registered in place stays.
func (w *WSL2) Delete(ctx context.Context, name string) error {
	inst, err := w.Get(ctx, name)
	if err != nil {
		return err
	}
	if _, err := wsl2.Terminate(inst.Name); err != nil {
		return fmt.Errorf("WSL2: stop %s: %w", inst.Name, err)
	}
	if out, err := wsl2.Unregister(inst.Name); err != nil {
		return fmt.Errorf("WSL2: unregister %s: %v: %s", inst.Name, err, strings.TrimSpace(out))
	}
	if underDir(w.home, inst.Dir) {
		return os.RemoveAll(inst.Dir)
	}
	return nil
}

// Shell runs a command in the running distribution name, and returns its
// exit status. An empty command is the default user's shell.
func (w *WSL2) Shell(ctx context.Context, name string, o ShellOpts) (int, error) {
	distro := distroOf(name)
	args := []string{"-d", distro}
	if o.Workdir != "" {
		args = append(args, "--cd", o.Workdir)
	}
	if len(o.Args) != 0 {
		quoted := make([]string, len(o.Args))
		for i, a := range o.Args {
			quoted[i] = wsl2.ShellQuote(a)
		}
		args = append(args, "--", "bash", "-c", strings.Join(quoted, " "))
	}
	cmd, err := wsl2.StdioCommand(args...)
	if err != nil {
		return 1, err
	}
	cmd.Stdin, cmd.Stdout, cmd.Stderr = o.Stdin, o.Stdout, o.Stderr
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return 1, ctx.Err()
		}
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			return exit.ExitCode(), nil
		}
		return 1, err
	}
	return 0, nil
}

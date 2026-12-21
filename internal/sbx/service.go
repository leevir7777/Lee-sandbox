package sbx

import (
	"context"
	"fmt"
	"strings"
)

// Service ties the pieces together: the state database, the WSL2 runtime, the
// host proxy and the sandbox browser. Every operation on a sandbox goes
// through it, and each leaves the sandbox's status and last error in the
// database.
type Service struct {
	Paths   Paths
	Store   *Store
	runtime *Runtime
}

// Open opens the service on the default paths.
func Open() (*Service, error) {
	p, err := DefaultPaths()
	if err != nil {
		return nil, err
	}
	return OpenAt(p)
}

// OpenAt opens the service on given paths. The state database is created
// when missing; the runtime must be able to run a distribution.
func OpenAt(p Paths) (*Service, error) {
	store, err := OpenStore(p.StateDB())
	if err != nil {
		return nil, err
	}
	rt, err := NewRuntime(p)
	if err != nil {
		store.Close()
		return nil, err
	}
	return &Service{Paths: p, Store: store, runtime: rt}, nil
}

// Close releases the state database. Running sandboxes, their proxies and
// browsers keep running.
func (s *Service) Close() error { return s.Store.Close() }

// Runtime exposes the WSL2 runtime of the service.
func (s *Service) Runtime() *Runtime { return s.runtime }

func (s *Service) fail(sb *Sandbox, format string, args ...any) {
	sb.Status = StatusError
	sb.LastError = fmt.Sprintf(format, args...)
	s.Store.SaveSandbox(sb)
}

func (s *Service) get(id string) (*Sandbox, error) {
	if sb, err := s.Store.GetSandbox(id); err == nil {
		return sb, nil
	}
	// A name identifies a sandbox as well as its id, when it is unique.
	all, err := s.Store.ListSandboxes()
	if err != nil {
		return nil, err
	}
	var hits []*Sandbox
	for _, sb := range all {
		if strings.EqualFold(sb.Name, id) {
			hits = append(hits, sb)
		}
	}
	if len(hits) == 1 {
		return hits[0], nil
	}
	if len(hits) > 1 {
		return nil, fmt.Errorf("sbx: several sandboxes are named %q; use the id", id)
	}
	return nil, fmt.Errorf("sbx: no sandbox %q", id)
}

// AddEgress records a share link as an egress sandboxes can be created with.
func (s *Service) AddEgress(name, nodeLink string) (*Egress, error) {
	e, err := NewEgress(name, nodeLink)
	if err != nil {
		return nil, err
	}
	return e, s.Store.CreateEgress(e)
}

// Create makes a sandbox: a row in the state database, its ports, and its
// distribution imported from the rootfs and provisioned. The sandbox exists
// afterwards whether or not the import succeeded, so that the failure can be
// seen and it can be deleted.
func (s *Service) Create(ctx context.Context, name, egressID string, log func(string)) (*Sandbox, error) {
	if log == nil {
		log = func(string) {}
	}
	egress, err := s.Store.GetEgress(egressID)
	if err != nil {
		return nil, fmt.Errorf("sbx: unknown egress %q; add it first", egressID)
	}
	sb := NewSandbox(name)
	sb.CustomEgressID, sb.EgressLabel = egress.ID, egress.EgressLabel
	sb.ProxyConfigJSON = egress.ProxyConfigJSON
	ports, err := s.Paths.AllocatePorts()
	if err != nil {
		return nil, err
	}
	if err := s.Paths.savePorts(sb.ID, ports); err != nil {
		s.Paths.ReleasePorts(ports)
		return nil, err
	}
	sb.Status = StatusCreating
	if err := s.Store.CreateSandbox(sb); err != nil {
		s.Paths.ReleasePorts(ports)
		return nil, err
	}
	if err := s.runtime.Create(ctx, sb, ports, writer(log)); err != nil {
		s.fail(sb, "%s", err.Error())
		return sb, err
	}
	sb.Status = StatusStopped
	sb.LastError = ""
	if err := s.Store.SaveSandbox(sb); err != nil {
		return sb, err
	}
	log(fmt.Sprintf("created sandbox %s (%s)", sb.Name, sb.ID))
	return sb, nil
}

// Start brings a sandbox up: the distribution, its SSH access record, and the
// host proxy carrying its traffic.
func (s *Service) Start(ctx context.Context, id string, log func(string)) error {
	if log == nil {
		log = func(string) {}
	}
	sb, err := s.get(id)
	if err != nil {
		return err
	}
	if err := s.start(ctx, sb, log); err != nil {
		s.fail(sb, "%s", err.Error())
		return err
	}
	sb.Status = StatusRunning
	sb.LastError = ""
	return s.Store.SaveSandbox(sb)
}

func (s *Service) start(ctx context.Context, sb *Sandbox, log func(string)) error {
	if err := s.runtime.Start(ctx, sb, writer(log)); err != nil {
		return err
	}
	ports, err := s.Paths.LoadPorts(sb.ID)
	if err != nil {
		return err
	}
	hostKey, err := s.runtime.HostKey(sb)
	if err != nil {
		return err
	}
	if _, err := s.Paths.WriteSSHAccess(sb, ports.SSH, hostKey); err != nil {
		return err
	}
	log(fmt.Sprintf("ssh: 127.0.0.1:%d (user workspace)", ports.SSH))
	if !ProxyRunning(ports) {
		egress, _ := s.Store.GetEgress(sb.CustomEgressID)
		_, config, err := WriteProxyConfig(s.Paths, sb, egress)
		if err != nil {
			return err
		}
		core, err := ProxyCore(s.Paths)
		if err != nil {
			return err
		}
		if _, err := StartProxy(ctx, core, config, ports); err != nil {
			return err
		}
		log(fmt.Sprintf("sing-box: browser socks 127.0.0.1:%d, guest socks port %d", ports.BrowserSocks, ports.VMSocks))
	} else {
		log("sing-box already running")
	}
	// The guest agent locks the guest's traffic down to the proxy, and
	// Claude Code gets the sandbox's settings.
	if err := s.runtime.EnsureGuestAgent(sb); err != nil {
		return err
	}
	log("guest agent running: guest traffic can only leave through the sandbox proxy")
	if sb.ClaudeConfigJSON == "" {
		sb.SetClaudeConfig(NewClaudeConfig())
		if err := s.Store.SaveSandbox(sb); err != nil {
			return err
		}
	}
	if err := s.runtime.InstallClaudeSettings(sb); err != nil {
		return err
	}
	return nil
}

// Stop ends the sandbox's proxy and terminates its distribution. Its files
// and the state row stay: it can be started again.
func (s *Service) Stop(ctx context.Context, id string, log func(string)) error {
	if log == nil {
		log = func(string) {}
	}
	sb, err := s.get(id)
	if err != nil {
		return err
	}
	if err := StopProxyAt(s.Paths.BrowserDir(sb.ID)); err != nil {
		s.fail(sb, "%s", err.Error())
		return err
	}
	if err := s.runtime.Stop(sb); err != nil {
		s.fail(sb, "%s", err.Error())
		return err
	}
	sb.Status = StatusStopped
	sb.LastError = ""
	if err := s.Store.SaveSandbox(sb); err != nil {
		return err
	}
	log(fmt.Sprintf("stopped sandbox %s", sb.Name))
	return nil
}

// Delete removes a sandbox completely: its distribution, proxy, browser
// profile, persistent data, ports and state row.
func (s *Service) Delete(ctx context.Context, id string, log func(string)) error {
	if log == nil {
		log = func(string) {}
	}
	sb, err := s.get(id)
	if err != nil {
		return err
	}
	// The ports are read before the directories that record them are removed.
	ports, _ := s.Paths.LoadPorts(sb.ID)
	StopProxyAt(s.Paths.BrowserDir(sb.ID))
	if err := s.runtime.Delete(sb); err != nil {
		s.fail(sb, "%s", err.Error())
		return err
	}
	s.Paths.ReleasePorts(ports)
	s.Paths.refreshAliasesConfig()
	if err := s.Store.DeleteSandbox(sb.ID); err != nil {
		return err
	}
	log(fmt.Sprintf("deleted sandbox %s", sb.Name))
	return nil
}

// OpenBrowser starts the sandbox's fingerprint browser through the sandbox's
// proxy. A browser already open on the sandbox is left alone.
func (s *Service) OpenBrowser(ctx context.Context, id string, log func(string)) (Ports, error) {
	sb, err := s.get(id)
	if err != nil {
		return Ports{}, err
	}
	if !s.runtime.Running(sb) {
		return Ports{}, fmt.Errorf("sbx: sandbox %s is not running; start it first", sb.Name)
	}
	ports, err := s.Paths.LoadPorts(sb.ID)
	if err != nil {
		return ports, err
	}
	if !ProxyRunning(ports) {
		return ports, fmt.Errorf("sbx: the proxy of sandbox %s is not running; start the sandbox again", sb.Name)
	}
	if browserAlreadyOpen(ports) {
		log(fmt.Sprintf("browser already open (debug port %d)", ports.Debug))
		return ports, nil
	}
	engine, err := FindEngine(s.Paths)
	if err != nil {
		return ports, err
	}
	egress, _ := s.Store.GetEgress(sb.CustomEgressID)
	args, err := WriteFingerprint(s.Paths, sb, ports, engine, egress)
	if err != nil {
		return ports, err
	}
	if err := s.Store.SaveSandbox(sb); err != nil {
		return ports, err
	}
	if _, err := LaunchBrowser(ctx, engine, args, ports, s.Paths.BrowserDir(sb.ID)); err != nil {
		return ports, err
	}
	log(fmt.Sprintf("browser opened (debug port %d, profile %s)", ports.Debug, s.Paths.BrowserDir(sb.ID)))
	return ports, nil
}

// SSHAccess returns how to enter a running sandbox over SSH.
func (s *Service) SSHAccess(id string) (SSHAccessConfig, error) {
	sb, err := s.get(id)
	if err != nil {
		return SSHAccessConfig{}, err
	}
	return s.Paths.SSHAccess(sb)
}

// List returns every sandbox.
func (s *Service) List() ([]*Sandbox, error) { return s.Store.ListSandboxes() }

// Sandbox returns the sandbox an id or a unique name denotes.
func (s *Service) Sandbox(id string) (*Sandbox, error) { return s.get(id) }

// ListEgresses returns every egress.
func (s *Service) ListEgresses() ([]*Egress, error) { return s.Store.ListEgresses() }

// writer adapts a line logger to an io.Writer.
func writer(log func(string)) *logWriter { return &logWriter{log: log} }

type logWriter struct{ log func(string) }

func (w *logWriter) Write(p []byte) (int, error) {
	for _, line := range strings.Split(strings.TrimRight(string(p), "\n"), "\n") {
		if strings.TrimSpace(line) != "" {
			w.log(line)
		}
	}
	return len(p), nil
}

// Command sbx-guestd is the guest agent of a Lee Sandbox sandbox: the Lee
// Sandbox counterpart of Code Sandbox's code-sandbox-guestd. It runs in the
// WSL2 distribution as lee-sandbox-guestd.service and has the three subcommands
// Code Sandbox's unit calls:
//
//	sbx-guestd daemon --config <config.json>
//	sbx-guestd firewall-sync --config <config.json>
//	sbx-guestd firewall-clear [--config <config.json>]
//
// firewall-sync renders the nftables ruleset from the configuration, writes it
// to the rules file and applies it with nft -f; firewall-clear removes the table
// the same way. daemon keeps the policy in force: it applies the ruleset, points
// the guest's resolver at a local forwarder that carries every query through
// the host proxy, and re-checks the ruleset on every heartbeat, recording what
// it sees in the state file.
//
// The configuration lives at /run/lee-sandbox/guest-runtime/config.json and is
// written by the host; its schema is in package sbxguest.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/leevir7777/Lee-sandbox/internal/sbxguest"
)

const usage = `usage: sbx-guestd <command> [flags]

commands:
  daemon --config <path>          run the guest runtime agent
  firewall-sync --config <path>  apply the sandbox nftables ruleset
  firewall-clear [--config <path>] remove the sandbox nftables ruleset
`

func main() {
	if len(os.Args) < 2 {
		fail(2, errors.New("missing command"))
	}
	cmd := os.Args[1]
	fs := flag.NewFlagSet(cmd, flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	configPath := fs.String("config", "", "guest runtime config (default "+defaultConfigPath+")")
	if err := fs.Parse(os.Args[2:]); err != nil {
		fail(2, err)
	}
	if fs.NArg() != 0 {
		fail(2, fmt.Errorf("unexpected argument %q", fs.Arg(0)))
	}
	if *configPath == "" {
		*configPath = defaultConfigPath
	}
	var err error
	switch cmd {
	case "firewall-sync":
		err = firewallSync(*configPath)
	case "firewall-clear":
		err = firewallClear(*configPath)
	case "daemon":
		err = runDaemon(*configPath)
	default:
		fail(2, fmt.Errorf("unknown command %q", cmd))
	}
	if err != nil {
		fail(1, err)
	}
}

const defaultConfigPath = "/run/lee-sandbox/guest-runtime/config.json"

func fail(code int, err error) {
	fmt.Fprintln(os.Stderr, "sbx-guestd:", err)
	if code == 2 {
		fmt.Fprint(os.Stderr, usage)
	}
	os.Exit(code)
}

// nft is the nftables binary: /usr/sbin/nft on the guest image, wherever PATH
// has it otherwise.
func nft() string {
	if _, err := os.Stat("/usr/sbin/nft"); err == nil {
		return "/usr/sbin/nft"
	}
	return "nft"
}

func runNft(args ...string) (string, error) {
	out, err := exec.Command(nft(), args...).CombinedOutput()
	return string(out), err
}

// firewallSync renders the ruleset, writes it to the rules file and applies it.
// It then lists the chain and fails unless the drop policy and every rule are in
// place: a ruleset that applied only in part is reported, not assumed.
func firewallSync(configPath string) error {
	cfg, err := sbxguest.LoadConfig(configPath)
	if err != nil {
		return err
	}
	return syncFirewall(cfg)
}

func syncFirewall(cfg sbxguest.Config) error {
	rulesPath := cfg.WithDefaults().RulesPath
	if err := os.MkdirAll(filepath.Dir(rulesPath), 0o755); err != nil {
		return err
	}
	if err := writeFile(rulesPath, []byte(sbxguest.RenderRuleset(cfg)), 0o600); err != nil {
		return err
	}
	if out, err := runNft("-f", rulesPath); err != nil {
		return fmt.Errorf("nft -f %s: %v: %s", rulesPath, err, trim(out))
	}
	listing, err := runNft("list", "chain", "inet", "lee_sandbox", "output")
	if err != nil {
		return fmt.Errorf("list chain inet lee_sandbox output: %v: %s", err, trim(listing))
	}
	if !sbxguest.RulesetEnforced(listing, cfg) {
		return fmt.Errorf("%w:\n%s", sbxguest.ErrNotEnforced, trim(listing))
	}
	return nil
}

// firewallClear removes the table through an nft file as well, then the rules
// file and the resolver the daemon installed.
func firewallClear(configPath string) error {
	cfg := sbxguest.DefaultConfig()
	if _, err := os.Stat(configPath); err == nil {
		if c, err := sbxguest.LoadConfig(configPath); err == nil {
			cfg = c
		}
	}
	return clearFirewall(cfg)
}

func clearFirewall(cfg sbxguest.Config) error {
	cfg = cfg.WithDefaults()
	clear := filepath.Join(cfg.StateDirectory, "nftables-clear.conf")
	if err := os.MkdirAll(filepath.Dir(clear), 0o700); err != nil {
		return err
	}
	if err := writeFile(clear, []byte(sbxguest.RenderClear()), 0o600); err != nil {
		return err
	}
	if out, err := runNft("-f", clear); err != nil {
		os.Remove(clear)
		return fmt.Errorf("nft -f %s: %v: %s", clear, err, trim(out))
	}
	os.Remove(clear)
	os.Remove(cfg.RulesPath)
	restoreResolvConf(cfg)
	if s, err := sbxguest.ReadState(cfg); err == nil {
		s.Firewall, s.UpdatedAt = sbxguest.FirewallCleared, now()
		sbxguest.WriteState(cfg, s)
	}
	return nil
}

// runDaemon is the daemon subcommand.
func runDaemon(configPath string) error {
	cfg, err := sbxguest.LoadConfig(configPath)
	if err != nil {
		return err
	}
	bootID := readTrim("/proc/sys/kernel/random/boot_id")
	state := sbxguest.NewState(cfg, bootID, os.Getpid())
	record := func() { sbxguest.WriteState(cfg, state) }

	if err := syncFirewall(cfg); err != nil {
		state.State, state.Firewall, state.Error, state.UpdatedAt = sbxguest.StateFailed, sbxguest.FirewallUnsynced, err.Error(), now()
		record()
		return err
	}
	state.Syncs = 1
	if err := installResolvConf(cfg); err != nil {
		state.State, state.Error, state.UpdatedAt = sbxguest.StateFailed, err.Error(), now()
		record()
		return err
	}
	fwder, err := newDNSForwarder(cfg)
	if err != nil {
		state.State, state.Error, state.UpdatedAt = sbxguest.StateFailed, err.Error(), now()
		record()
		return err
	}
	record()

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()
	done := make(chan struct{})
	go func() { fwder.Serve(ctx); close(done) }()

	ticker := time.NewTicker(time.Duration(cfg.HeartbeatMS) * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			fwder.Close()
			<-done
			state.State, state.UpdatedAt = sbxguest.StateStopped, now()
			record()
			return nil
		case <-ticker.C:
			listing, err := runNft("list", "chain", "inet", "lee_sandbox", "output")
			if err == nil && sbxguest.RulesetEnforced(listing, cfg) {
				state.Firewall, state.Error = sbxguest.FirewallSynced, ""
			} else if err := syncFirewall(cfg); err != nil {
				state.Firewall, state.Error = sbxguest.FirewallUnsynced, err.Error()
			} else {
				state.Syncs++
				state.Firewall, state.Error = sbxguest.FirewallSynced, ""
			}
			state.UpdatedAt = now()
			record()
		}
	}
}

// installResolvConf points the guest's resolver at the local forwarder. The
// file WSL generated is kept beside it so that firewall-clear can put it back.
func installResolvConf(cfg sbxguest.Config) error {
	cfg = cfg.WithDefaults()
	backup := cfg.ResolvConf + ".lee-sandbox"
	if _, err := os.Stat(backup); errors.Is(err, os.ErrNotExist) {
		if data, err := os.ReadFile(cfg.ResolvConf); err == nil {
			if err := writeFile(backup, data, 0o644); err != nil {
				return err
			}
		}
	}
	return replaceFile(cfg.ResolvConf, []byte(sbxguest.ResolvConf(cfg)), 0o644)
}

func restoreResolvConf(cfg sbxguest.Config) {
	cfg = cfg.WithDefaults()
	backup := cfg.ResolvConf + ".lee-sandbox"
	if data, err := os.ReadFile(backup); err == nil {
		replaceFile(cfg.ResolvConf, data, 0o644)
		os.Remove(backup)
	}
}

// replaceFile writes a file in place of a symlink rather than through it.
func replaceFile(path string, data []byte, mode os.FileMode) error {
	os.Remove(path)
	return writeFile(path, data, mode)
}

func writeFile(path string, data []byte, mode os.FileMode) error {
	return os.WriteFile(path, data, mode)
}

func readTrim(path string) string {
	data, _ := os.ReadFile(path)
	return trim(string(data))
}

func trim(s string) string {
	for len(s) > 0 && (s[len(s)-1] == '\n' || s[len(s)-1] == '\r') {
		s = s[:len(s)-1]
	}
	return s
}

func now() string { return time.Now().UTC().Format(time.RFC3339) }

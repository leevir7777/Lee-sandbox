// Package wslenv is the WSL2 environment of a profile: the Linux environment
// the workbench reaches over SSH, in a WSL distribution Code Sandbox's way.
//
// The workbench, the command line and the desktop clients all enter an
// environment through one ssh.config. A WSL distribution is reached the same
// way: sshd listens in the distribution, on a port of this profile's own,
// and the host connects to it over the loopback address WSL forwards.
package wslenv

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/leevir7777/Lee-sandbox/internal/host"
	"github.com/leevir7777/Lee-sandbox/internal/wsl2"
)

// Config is the record of a profile's WSL distribution. It names the
// distribution and the image it was made from, and the port sshd listens on
// inside it.
type Config struct {
	Distro  string `json:"distro"`
	Rootfs  string `json:"rootfs"`
	SSHPort int    `json:"ssh_port"`
}

// Username is the account the distribution starts with and the workbench
// enters as: the one Code Sandbox's image ships.
const Username = wsl2.DefaultWorkspaceUser

// SSHTarget is the alias of the environment in its ssh.config.
const SSHTarget = "lee-sandbox-wsl"

// sshPortRange is where a profile's SSH port is chosen: above the privileged
// range and Code Sandbox's own assigned ports, below the ephemeral range.
const (
	sshPortRange = 20000
	sshPortSpan  = 20000
)

var distroPattern = regexp.MustCompile(`^lee-sandbox-[a-f0-9]{12}$`)

// Validate reports whether the record names a distribution of this product
// and a port sshd can listen on.
func (c Config) Validate() error {
	if !distroPattern.MatchString(c.Distro) {
		return errors.New("WSL 环境名称无效")
	}
	if c.SSHPort < sshPortRange || c.SSHPort >= sshPortRange+sshPortSpan {
		return errors.New("WSL 环境的 SSH 端口无效")
	}
	if c.Rootfs != "" && (!filepath.IsAbs(c.Rootfs) || strings.ContainsAny(c.Rootfs, "\x00\r\n")) {
		return errors.New("WSL 镜像路径无效")
	}
	return nil
}

// nameFor is the distribution name of a profile: the product prefix and a
// part of the profile directory's digest, so two profiles never share one.
func nameFor(profile string) string {
	sum := sha256.Sum256([]byte(profile))
	return "lee-sandbox-" + hex.EncodeToString(sum[:6])
}

// portFor is the SSH port of a profile, even between runs.
func portFor(profile string) int {
	sum := sha256.Sum256([]byte("ssh-port:" + profile))
	value := uint32(sum[0])<<24 | uint32(sum[1])<<16 | uint32(sum[2])<<8 | uint32(sum[3])
	return sshPortRange + int(value%sshPortSpan)
}

// Runtime is one profile's WSL environment.
type Runtime struct {
	profile string
	config  Config
}

// Configured reports whether the profile has a WSL environment record.
func Configured(profile string) bool {
	_, err := os.Lstat(recordPath(profile))
	return !os.IsNotExist(err)
}

func recordPath(profile string) string { return filepath.Join(profile, "wsl.json") }

// Load reads a profile's WSL environment.
func Load(profile string) (*Runtime, error) {
	profile, err := filepath.Abs(profile)
	if err != nil {
		return nil, err
	}
	path := recordPath(profile)
	if err := host.CheckPrivateFile(path); err != nil {
		return nil, err
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	var config Config
	decoder := json.NewDecoder(io.LimitReader(file, 64<<10))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&config); err != nil {
		return nil, errors.New("WSL 环境记录格式无效")
	}
	var extra any
	if decoder.Decode(&extra) != io.EOF {
		return nil, errors.New("WSL 环境记录必须只有一个 JSON 对象")
	}
	if err := config.Validate(); err != nil {
		return nil, err
	}
	if config.Distro != nameFor(profile) {
		return nil, errors.New("WSL 环境记录不属于此配置目录")
	}
	return &Runtime{profile: profile, config: config}, nil
}

// NewConfig is the record of a new WSL environment for the profile, made
// from the image at rootfs.
func NewConfig(profile, rootfs string) (Config, error) {
	if !filepath.IsAbs(rootfs) || strings.ContainsAny(rootfs, "\x00\r\n") {
		return Config{}, errors.New("WSL 镜像路径无效")
	}
	profile, err := filepath.Abs(profile)
	if err != nil {
		return Config{}, err
	}
	return Config{Distro: nameFor(profile), Rootfs: rootfs, SSHPort: portFor(profile)}, nil
}

// Configure records the profile's WSL environment. A record is written once:
// an existing one is returned, or refused where it names another
// environment.
func Configure(profile string, config Config) (*Runtime, error) {
	if err := config.Validate(); err != nil {
		return nil, err
	}
	profile, err := filepath.Abs(profile)
	if err != nil {
		return nil, err
	}
	if config.Distro != nameFor(profile) {
		return nil, errors.New("WSL 环境记录不属于此配置目录")
	}
	if err := host.EnsurePrivateDir(profile); err != nil {
		return nil, err
	}
	if Configured(profile) {
		existing, err := Load(profile)
		if err != nil {
			return nil, err
		}
		if existing.config.Rootfs != config.Rootfs {
			return nil, errors.New("已有 WSL 环境记录不能直接替换；请保留现有环境并执行迁移")
		}
		return existing, nil
	}
	path := recordPath(profile)
	data, err := json.Marshal(config)
	if err != nil {
		return nil, err
	}
	temporary := path + ".new"
	if err := os.WriteFile(temporary, append(data, '\n'), 0o600); err != nil {
		return nil, err
	}
	if err := host.ProtectFile(temporary); err != nil {
		_ = os.Remove(temporary)
		return nil, err
	}
	if err := os.Rename(temporary, path); err != nil {
		_ = os.Remove(temporary)
		return nil, err
	}
	return &Runtime{profile: profile, config: config}, nil
}

func (r *Runtime) Config() Config { return r.config }

// Distro is the name of the profile's WSL distribution.
func (r *Runtime) Distro() string { return r.config.Distro }

// InstanceDir is where the environment's SSH key, trust record and config
// live.
func (r *Runtime) InstanceDir() string {
	return filepath.Join(r.profile, "state", "wsl2", "environment")
}

func (r *Runtime) SSHConfig() string { return filepath.Join(r.InstanceDir(), "ssh.config") }

// SSHTargetAlias is the environment's alias in its ssh.config.
func (r *Runtime) SSHTargetAlias() string { return SSHTarget }

// State is what the host sees of the profile's distribution.
type State struct {
	Exists  bool
	Running bool
}

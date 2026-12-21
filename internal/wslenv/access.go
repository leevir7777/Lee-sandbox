package wslenv

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/leevir7777/Lee-sandbox/internal/host"
	"github.com/leevir7777/Lee-sandbox/internal/wsl2"
	"golang.org/x/crypto/ssh"
)

// sshServiceDropIn is what sshd is configured with in the distribution: the
// profile's port on every interface of the distribution's own network (the
// host reaches it through WSL's loopback forwarding, which only relays a
// listener bound to them), the workbench account only, and keys only.
const sshServiceDropIn = `Port {{.Port}}
ListenAddress 0.0.0.0
AllowUsers {{.User}}
PubkeyAuthentication yes
PasswordAuthentication no
KbdInteractiveAuthentication no
PermitRootLogin no
AuthorizedKeysFile .ssh/authorized_keys
`

// renderSSHService is the drop-in with the profile's values in it. The
// values are a port and an account name; either is refused where it is not
// the plain kind, since the file is a configuration one.
func renderSSHService(port int, user string) (string, error) {
	if port < sshPortRange || port >= sshPortRange+sshPortSpan {
		return "", errors.New("WSL 环境的 SSH 端口无效")
	}
	if user == "" || strings.ContainsAny(user, " \t\r\n\"'\\/#") {
		return "", errors.New("WSL 环境账户无效")
	}
	out := strings.NewReplacer("{{.Port}}", fmt.Sprint(port), "{{.User}}", user).Replace(sshServiceDropIn)
	if strings.Contains(out, "{{") {
		return "", errors.New("WSL 环境 SSH 配置模板未填完整")
	}
	return out, nil
}

// installScript is run as root in the distribution: the drop-in, the
// workbench account's one authorized key, the host keys, and the service on
// this profile's port. {{.Service}} and {{.Key}} are the rendered drop-in
// and the authorized key line. It ends by writing the host's public key.
const installScript = `set -eu
install -d -m 0755 /etc/ssh/sshd_config.d
cat >/etc/ssh/sshd_config.d/10-lee-sandbox.conf <<'LEE_SANDBOX_EOF'
{{.Service}}
LEE_SANDBOX_EOF
user={{.User}}
home="$(getent passwd "$user" | cut -d: -f6)"
test -n "$home"
install -d -m 0700 -o "$user" -g "$(id -gn "$user")" "$home/.ssh"
printf '%s\n' '{{.Key}}' >"$home/.ssh/authorized_keys"
chown "$user:$(id -gn "$user")" "$home/.ssh/authorized_keys"
chmod 0600 "$home/.ssh/authorized_keys"
ssh-keygen -A >/dev/null
# The service makes this directory when it starts; the check below runs first.
install -d -m 0755 /run/sshd
sshd -t
# Ubuntu starts sshd from a socket on port 22; this profile's port is the
# service's own.
systemctl disable --now ssh.socket >/dev/null 2>&1 || true
systemctl enable ssh.service >/dev/null 2>&1 || true
systemctl restart ssh.service
i=0
until ss -ltn 2>/dev/null | grep -q ":{{.Port}} "; do
  i=$((i + 1))
  if [ "$i" -gt 30 ]; then systemctl status ssh.service --no-pager || true; exit 75; fi
  sleep 1
done
cat /etc/ssh/ssh_host_ed25519_key.pub
`

func renderInstall(port int, user, key string) (string, error) {
	service, err := renderSSHService(port, user)
	if err != nil {
		return "", err
	}
	if key == "" || strings.ContainsAny(key, "'\r\n\x00") {
		return "", errors.New("WSL 环境 SSH 公钥无效")
	}
	out := strings.NewReplacer("{{.Service}}", service, "{{.User}}", user, "{{.Key}}", key, "{{.Port}}", fmt.Sprint(port)).Replace(installScript)
	if strings.Contains(out, "{{") {
		return "", errors.New("WSL 环境 SSH 配置模板未填完整")
	}
	return out, nil
}

func (r *Runtime) ensureSSHKey() ([]byte, error) {
	if err := host.EnsurePrivateDir(r.InstanceDir()); err != nil {
		return nil, err
	}
	path := filepath.Join(r.InstanceDir(), "id_ed25519")
	if data, err := os.ReadFile(path); err == nil {
		if err := host.CheckPrivateFile(path); err != nil {
			return nil, err
		}
		key, err := ssh.ParsePrivateKey(data)
		if err != nil {
			return nil, errors.New("WSL 环境 SSH 密钥无效；未覆盖现有密钥")
		}
		return ssh.MarshalAuthorizedKey(key.PublicKey()), nil
	} else if !os.IsNotExist(err) {
		return nil, err
	}
	_, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	block, err := ssh.MarshalPrivateKey(private, "Lee Sandbox WSL")
	if err != nil {
		return nil, err
	}
	if err := host.CreatePrivateFile(path, pem.EncodeToMemory(block)); err != nil {
		return nil, err
	}
	key, err := ssh.NewPublicKey(private.Public())
	if err != nil {
		return nil, err
	}
	return ssh.MarshalAuthorizedKey(key), nil
}

// InstallAccess configures sshd in the running distribution for this
// profile: the profile's port, its own key only, and the workbench account.
// It then records the distribution's host key and writes the ssh.config the
// host enters the environment through.
func (r *Runtime) InstallAccess(ctx context.Context) error {
	state, err := r.State(ctx)
	if err != nil {
		return err
	}
	if !state.Running {
		return errors.New("请先启动 WSL 环境")
	}
	public, err := r.ensureSSHKey()
	if err != nil {
		return err
	}
	script, err := renderInstall(r.config.SSHPort, Username, strings.TrimSpace(string(public)))
	if err != nil {
		return err
	}
	out, err := wsl2.RunAsRoot(r.config.Distro, script)
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) && exit.ExitCode() == 75 {
			return errors.New("WSL 环境 SSH 服务 30 秒内未就绪，请稍后重试启动；原环境文件已保留")
		}
		return fmt.Errorf("无法配置 WSL 环境 SSH 访问: %v: %s", err, lastLines(out))
	}
	key, _, _, rest, err := ssh.ParseAuthorizedKey([]byte(strings.TrimSpace(out)))
	if err != nil || len(bytes.TrimSpace(rest)) != 0 || key.Type() != ssh.KeyAlgoED25519 {
		return errors.New("WSL 环境 SSH 主机密钥无效")
	}
	line := "lee-sandbox-wsl-" + r.config.Distro + " " + strings.TrimSpace(string(ssh.MarshalAuthorizedKey(key))) + "\n"
	known := filepath.Join(r.InstanceDir(), "known_hosts")
	if old, err := os.ReadFile(known); err == nil {
		if err := host.CheckPrivateFile(known); err != nil {
			return err
		}
		if !bytes.Equal(old, []byte(line)) {
			return errors.New("WSL 环境 SSH 主机密钥已变化；拒绝覆盖信任记录")
		}
	} else if os.IsNotExist(err) {
		if err := host.CreatePrivateFile(known, []byte(line)); err != nil {
			return err
		}
	} else {
		return err
	}
	return r.writeSSHConfig()
}

func lastLines(out string) string {
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if len(lines) > 4 {
		lines = lines[len(lines)-4:]
	}
	return strings.Join(lines, " | ")
}

func sshConfigValue(value string) (string, error) {
	if strings.ContainsAny(value, "\x00\r\n") {
		return "", errors.New("SSH 配置路径无效")
	}
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(value) + `"`, nil
}

func (r *Runtime) writeSSHConfig() error {
	identity, err := sshConfigValue(filepath.Join(r.InstanceDir(), "id_ed25519"))
	if err != nil {
		return err
	}
	known, err := sshConfigValue(filepath.Join(r.InstanceDir(), "known_hosts"))
	if err != nil {
		return err
	}
	data := fmt.Sprintf("Host %s\n HostName 127.0.0.1\n Port %d\n User %s\n IdentityFile %s\n IdentitiesOnly yes\n HostKeyAlias lee-sandbox-wsl-%s\n HostKeyAlgorithms ssh-ed25519\n UserKnownHostsFile %s\n StrictHostKeyChecking yes\n PasswordAuthentication no\n KbdInteractiveAuthentication no\n ForwardAgent no\n ForwardX11 no\n PermitLocalCommand no\n",
		SSHTarget, r.config.SSHPort, Username, identity, r.config.Distro, known)
	return os.WriteFile(r.SSHConfig(), []byte(data), 0o600)
}

# 阶段 3 蓝图：多 WSL 环境对齐 Code Sandbox

> 唯一事实源 = Code Sandbox 的 `claude-sandbox.exe`（0.4.14-5267af6564e1cdce，26.5MB Go 二进制）逆向结果。
> 用户铁律：**对齐 Code Sandbox，不擅自"改进/适配/降级"**。Code Sandbox 双后端（Windows=原生 WSL2，macOS/Linux=lima），Lee-sandbox 照搬。

## 一、Code Sandbox 多 WSL 环境的完整机制（逆向结论）

### 1. 系统镜像
- 下载 `code-sandbox-noble-<版本>.img.gz`（Ubuntu 24.04 Noble cloud img，压缩）
- 解压得 `noble-server-cloudimg-<版本>.img`（原始 ext4 根文件系统镜像）
- 版本锚定：与 Code Sandbox 锁定版本一致，不追最新

### 2. distro 导入（核心命令）
```
wsl.exe --import-in-place <distro名> <ext4.vhdx路径>
```
- `--import-in-place`：VHDX 原地导入，不复制
- 每沙箱一个独立 distro，distro 名唯一（`SameWSLDistroName` 比对）
- distro 注册表枚举：`wslDistroRegistrations` / `readWSLDistroRegistration` / `forgetWSLDistroArtifact`
- 开始菜单快捷方式：`ClearWSLDistroShortcuts` / `isWSLDistroShortcut`

### 3. 引导脚本（`wsl.exe -d <distro> -- bash -c "..."`）
```bash
set -euo pipefail
cat >/etc/wsl.conf <<'EOF'
[general]
guiApplications=false
EOF
echo <hostname> >/etc/hostname
printf '%s\n' <machine-id> >/etc/machine-id
install -d -m 0755 /var/lib/dbus
printf '%s\n' <machine-id> >/var/lib/dbus/machine-id
mkdir -p /workspace /opt/code-sandbox
usermod -p '*' root
```

### 4. 持久化（镜像不可变 + workspace 持久）
- 宿主侧持久目录 `persistent_source` 通过 `mount --bind` 绑定到 `/workspace`
- 绑定在 PID1 的 mount 命名空间里做（`nsenter -t 1 -m`），systemd 服务和后续命令都继承
- 引导脚本：
```bash
mkdir -p "$persistent_source" /workspace
if mountpoint -q /workspace; then
  current_identity="$(stat -Lc '%d:%i' /workspace 2>/dev/null || true)"
  persistent_identity="$(stat -Lc '%d:%i' "$persistent_source" 2>/dev/null || true)"
  if [ -z "$current_identity" ] || [ "$current_identity" != "$persistent_identity" ]; then umount /workspace; fi
fi
if ! mountpoint -q /workspace; then mount --bind "$persistent_source" /workspace; fi
```

### 5. 用户模型
- `sandbox` 用户：uid=1002，home=/home/sandbox，shell=/bin/bash（沙箱主用户，低权限）
- `workspace` 用户：uid=1000，home=/workspace，shell=/bin/bash（对应 Lee-sandbox 的 cage 用户）
- 引导脚本创建 workspace 用户（`id -u workspace` 检查，不存在则 useradd）

### 6. 网络隔离（每 distro 独立）
- `code-sandbox-network-namespace.service`：systemd 服务创建 netns
- 命令执行：`exec ip netns exec <netns> bash -lc <cmd>`（在独立 netns 里跑）
- 每 distro 独立 `WSLGuestTunInterface`（tun 接口）+ `WSLGuestSocksPort`（socks 端口）
- `/usr/local/libexec/code-sandbox/network-namespace-setup` 脚本
- netns 就绪检测：`test -r /run/netns/<netns>` + 输出 `CS_GUEST_RUNTIME_NAMESPACE_READY`

### 7. 命令执行模型（区别于 lima 的 SSH hostagent）
- 直接用 `wsl.exe -d <distro> -- <cmd>` 执行，无 SSH
- 需要 mount 命名空间时：`nsenter -t 1 -m -- bash -c <cmd>`
- 需要网络命名空间时：`ip netns exec <netns> bash -lc <cmd>`

### 8. 生命周期
- `wsl.exe --status` / `--terminate` / `--unregister` / `--install`
- `wsl-windows-版本 2.2.0` 检测
- 临时文件：`.code-sandbox-wsl-transfer-*` / `.code-sandbox-wsl-script-*.sh`
- 进程检测：Win32_Process 枚举 `wsl.exe --(install|update)` / `msiexec.exe wsl`

### 9. runutil 包符号（反编译关键清单）
```
InstanceStorageName / SafeName / SameWSLDistroName
IsWSLCommand / IsLimaCommand
ClearWSLDistroShortcuts / wslDistroRegistrations / readWSLDistroRegistration / forgetWSLDistroArtifact
PrepareWSLStorageDirectory / createWSLStorageDirectory / wslStorageCreationPath / validateWSLStoragePath / prepareWSLStorageAccess
WSLGuestTunInterface / WSLGuestSocksPort / WSLNetworkNamespaceFor / WSLNetworkNamespaceEnabled
BrowserPortLockDir / BrowserProxyBase / BrowserProxyRange / LimaVNCBase / LimaVNCRange / PortKind
RunCommand / RunCommandOutput / RunCommandOutputWithStdin / RunCommandStdoutWithStdin / DecodeCommandOutput / ShellQuote
```

### 10. datapaths 包符号
```
CodeSandboxCacheBaseDir / CodeSandboxConfigBaseDir / ConfiguredCodeSandboxDataDir
IsDefaultCodeSandboxDataRoot / PersistentWorkspaceDir
ResolveCodeSandboxCacheBaseDir / ResolveCodeSandboxConfigBaseDir
processDataRoot / installedDataRoot / resolveWindowsPerUserDataDir
```

## 二、Lee-sandbox 现状 vs Code Sandbox 目标

| 维度 | Lee-sandbox 现状 | Code Sandbox 目标（对齐） |
|---|---|---|
| 系统镜像 | Debian 13（template:debian-13，qcow2） | Ubuntu 24.04 Noble（.img.gz → .img ext4） |
| Windows 后端 | lima wsl2 driver（lima 框架内） | 原生 wsl.exe --import-in-place |
| macOS/Linux 后端 | lima（qemu/vz） | lima（保留，IsLimaCommand） |
| 环境模型 | 单环境（1 profile = 1 Debian） | per-sbx 多 distro |
| 命令执行 | lima SSH hostagent | wsl.exe -d 直接执行 + nsenter/ip netns |
| 用户模型 | cage / cage-browser | sandbox(1002) + workspace(1000) |

## 三、分阶段实施计划（子代理分派）

### 阶段 3-A：原生 WSL2 后端基础设施（internal/wsl2 新包）
对齐 runutil 的 WSL 管理函数：
1. `IsWSLCommand` / `IsLimaCommand`（后端判定）
2. `wslDistroRegistrations` / `readWSLDistroRegistration`（注册表枚举 distro）
3. `SameWSLDistroName` / `SafeName` / `InstanceStorageName`（distro 命名）
4. `PrepareWSLStorageDirectory` / `createWSLStorageDirectory`（VHDX 存储目录）
5. `RunCommand` / `RunCommandOutput`（wsl.exe -d 直接执行封装）

### 阶段 3-B：distro 导入 + 引导脚本
1. `wsl.exe --import-in-place <distro> <vhdx>` 导入封装
2. 引导脚本（/etc/wsl.conf + hostname + machine-id + mkdir /workspace /opt/code-sandbox + usermod root）
3. workspace/sandbox 用户创建脚本（uid 1000/1002）
4. 持久化 mount --bind /workspace + nsenter -t 1 -m

### 阶段 3-C：网络隔离（netns + tun + socks）
1. `code-sandbox-network-namespace.service` systemd 服务（改 lee-sandbox 命名）
2. `WSLNetworkNamespaceFor` / netns 创建 + `ip netns exec` 执行封装
3. `WSLGuestTunInterface` / `WSLGuestSocksPort` 每 distro 独立分配
4. network-namespace-setup 脚本

### 阶段 3-D：系统镜像切换 + 多环境整合
1. 系统镜像 Debian 13 → Ubuntu Noble（下载 `code-sandbox-noble-*.img.gz`）
2. per-sbx 多 distro 环境模型接入 workbench
3. 生命周期管理（--status/--terminate/--unregister）
4. 整合验证 + 构建测试

## 四、5 层改名铁律（阶段 3 同样适用）
1. 用户可见产品名 = Lee Sandbox（带空格）
2. 二进制名 = LeeSandbox（无空格）
3. guest 账号 cage/cage-browser 保留（但 Code Sandbox 是 sandbox/workspace，需评估是否对齐）
4. 代理协议 X-Cage-*/CAGE_* 保留
5. Go 包路径 internal/cage + CLI 二进制名 cage 保留

**注**：第 3 层（guest 账号）在阶段 3 有冲突——Code Sandbox 用 sandbox(1002)+workspace(1000)，Lee-sandbox 用 cage+cage-browser。需按铁律"与 Code Sandbox 冲突则对齐 Code Sandbox"处理，但要评估 guest 侧脚本（claude-account.py 等）对 cage 账号的依赖。

## 五、关键风险与规避
1. **wsl.exe 需要 WSL2 已启用**：`--import-in-place` 需要 WSL2 kernel，检测 `wsl --status` / 版本 2.2.0
2. **VHDX 格式**：`--import-in-place` 接受 ext4.vhdx，Code Sandbox 下载 .img.gz 后如何转 vhdx 需逆向（可能下载的本身就是 vhdx 的 gz）
3. **guest 脚本账号依赖**：claude-account.py / desktop-auth-browser.py 等 guest 脚本可能硬编码 cage 账号路径，切换 sandbox/workspace 需同步
4. **lima 保留路径**：macOS/Linux 的 lima 后端不能破坏，Windows 新增 WSL2 后端需与 lima 并存（对齐 IsWSLCommand/IsLimaCommand）

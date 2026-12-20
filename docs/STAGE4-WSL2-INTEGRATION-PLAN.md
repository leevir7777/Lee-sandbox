# 阶段 4 蓝图：WSL2 接入主流程方案

> 承接 `STAGE3-WSL2-ENVIRONMENT-BLUEPRINT.md`。阶段 3 产出的是 `internal/wsl2` 基础设施包（死代码）；本阶段回答「如何把 WSL2 接入 Lee-sandbox 的主启动流程」，**只做方案研究，不改 Go 代码**。
>
> 事实源：Lee-sandbox 源码（本仓库）+ 逆向报告 `../Code-Sandbox逆向分析与对齐报告.md` + 本机 `C:/Users/ASUS/AppData/Local/CodeSandbox/` 真实文件。

---

## 零、实测校正与当前状态（2026-12-21）

本节以**本机 Code Sandbox 0.4.14 的真实安装**为准：`C:/Users/ASUS/AppData/Local/CodeSandbox/` 下的 rootfs 镜像（`rootfs/amd64/3c554dd5ea7b-rootfs-linux-amd64.tar`，765 MB）与 `runtimes/sbx-*/base-environment.json`。下文第三节与第五节里取自 VMware 虚拟机旧版（0.4.x 之前）的描述与之不符的，以本节为准。

### 0.1 核实到的事实

| 项目 | Code Sandbox 0.4.14 实际情况 |
|---|---|
| 后端 | `backend: "wsl2"`，每个沙箱一个发行版 `code-sandbox-sbx-<id>`，数据目录 `persistent-data\sbx-<id>\workspace` |
| 镜像 | 预先制作好的 rootfs tar（`etc/code-sandbox-image/prebaked`：`runtime=headless`、`claude=2.1.222`、`sing-box=v1.13.14`、`guestd_version=1.0.0`），用 `wsl.exe --import` 导入，无需 VHDX 转换 |
| `etc/wsl.conf` | `[boot] systemd=true` 与 `[user] default=workspace`；**没有** `guiApplications=false` |
| 账号 | 默认用户 `workspace`（uid 1000，家目录 `/workspace`），`etc/sudoers.d/code-sandbox-workspace` 给予免密 sudo；root 未被锁定 |
| guest 服务 | `code-sandbox-guestd.service`（root 运行的常驻进程，带 `firewall-sync` / `firewall-clear` / `daemon` 三个子命令，读 `/run/code-sandbox/guest-runtime/config.json`）。网络隔离由它完成，**没有**名为 `network-namespace` 的 systemd 单元 |
| guest 里的工具 | Claude **Code 命令行** 2.1.222（`/workspace/.local/bin/claude`） |
| 图形环境 | **没有** Xvfb、TigerVNC、openbox、noVNC、websockify，**也没有 Claude Desktop**。浏览器是宿主侧的指纹 Chromium |
| wsl.exe 输出 | 自身消息（list、status、报错）为不带 BOM 的 UTF-16LE；发行版内命令的输出原样返回 |

由此纠正两处此前的判断：

1. **「Code Sandbox 的 Claude Desktop 是无头运行」不成立。** Code Sandbox 的 guest 里根本没有 Claude Desktop，也没有任何显示服务；它是带 Claude Code 命令行的无头沙箱。
2. **「必须把 rootfs 转成 ext4 VHDX 再 `--import-in-place`」不成立。** 真实分发物就是 rootfs tar，直接 `--import`。

### 0.2 已实现（`internal/wsl2` + `internal/vm/wsl2*.go`）

- `wsl2` 包对齐真实契约：`wsl.conf` 写 `systemd=true` + 默认用户 + `[network] hostname=`；只建 `workspace` 一个账号并给免密 sudo；`Import` 按 `.vhdx` 走 `--import-in-place`，其余走 `--import --version 2`；wsl.exe 输出按 UTF-16LE 解码；`Running()` 用 `--list --running`（不依赖本地化的状态列）；`Available()` 同时要求 wsl.exe 应答与 `vmcompute` 服务已安装。
- `vm.WSL2` 完整实现 `vm.Backend`（List / Get / Create / Clone / Edit / Start / Stop / Delete / Shell），只管理带 `lee-sandbox-` 前缀的发行版，用户自己的发行版不会被列出、停止或删除。
- `internal/cli/app.go` 用 `LEE_SANDBOX_VM_BACKEND=wsl2` 选择该后端；发行版与 rootfs 所在目录可用 `LEE_SANDBOX_WSL_HOME` 指定，rootfs 可用 `LEE_SANDBOX_ROOTFS` 指定。
- 真实验证：`TestWSL2RoundTrip`（设置 `LEE_SANDBOX_WSL2_TEST_ROOTFS` 后才会运行）在 VMware 虚拟机上以真实 rootfs 跑通「导入 → 配置 → 启动 → 执行命令 → 克隆 → 停止 → 删除」，约 30 秒，结束后无残留。

### 0.3 尚未完成（WSL2 后端成为 Windows 默认之前的必要工作）

当前 `LEE_SANDBOX_VM_BACKEND` 的默认值在所有平台仍是 `lima`。原因：工作台的 guest 准备（`setup` / `vm-start`）、网络闸门（limaembed 内的 netguard 与出口闸门）和 guest 连接方式（`internal/workbench/guest_link.go` 的 SSH 转发）都绑定在 Lima 上。若现在切换默认值，VM 命令管理的会是工作台无法启动的 WSL2 发行版。需要完成：

1. 工作台的 guest 连接改为 `wsl.exe -d`（实现 `workbench.Guest` 接口），替代 SSH 及其端口转发。
2. guest 工具的安装与启动改走 WSL2（现有脚本按 Debian 13 编写，需要一份带 systemd 的 Ubuntu 或 Debian rootfs 作为 `rootfs.tar`）。
3. 出口闸门与网络隔离接到 WSL2 的宿主代理上（对应 `code-sandbox-guestd` 的职责）。
4. 以上完成后再把 Windows 的默认值改为 `wsl2`，WSL2 不可用时回退 Lima。

---

## 一、当前 Lima 启动链路梳理

### 1.1 进程入口与后端分发

`cmd/cage/main.go` 的 `run()` 是唯一入口，关键调用链：

```
run()                                  cmd/cage/main.go:120
 ├─ 前置: cageArgs / help / version / agent / guest-os ...
 ├─ 设置 Lima 环境变量                      main.go:616-643
 │    ├─ limaHome = state/lima             main.go:617
 │    ├─ RecoverStorage / AcquireStorageUse main.go:621-628
 │    ├─ CAGE_LIMA_CACHE_DIR                main.go:631
 │    ├─ cage.ProfileLimaHome(profile, custom) main.go:632  (internal/cage/lima_path.go:23)
 │    ├─ AGENT_VM_STATE_DIR / AGENT_VM_LIMA_HOME main.go:641-642
 │    └─ 清空宿主代理凭据                     main.go:645-647
 ├─ containerOperation(path,args,cfg,keepProxy)  main.go:688  (cmd/cage/container.go:50)
 │      —— 仅 Linux 容器/云端模式（containerenv），本机非 Linux 直接跳过
 └─ runVMCommand(path,state,args,...)      main.go:715  (cmd/cage/workload_vm.go:26)
```

### 1.2 runVMCommand（Lima 主链路）

`cmd/cage/workload_vm.go:26`：

```
runVMCommand
 ├─ limaembed.Run(args)                    workload_vm.go:27
 │     —— 拦截 limactl 风格的 `hostagent` 子命令再执行（重入本二进制）
 ├─ management(stop/list/info) → cli.Main(args, cli.Stdio())   workload_vm.go:48-56
 ├─ checkWorkloadNetwork                     workload_vm.go:57
 ├─ setup: 写 setup.sh / 资源限制 / 拼装 lima 参数   workload_vm.go:60-88
 ├─ up: startEnvironment → cli.Main + StartGuestServices    workload_vm.go:89-93
 └─ run/shell/claude → cli.MainInVMDir(args, stdio, runVMDir) workload_vm.go:122
```

### 1.3 cli 包 → vm.Backend 抽象

`internal/cli/app.go`：

```
newApp()                                   app.go:175
 ├─ newBack = vm.NewLima(LimaHome(st), string(st))   app.go:197-204
 ├─ LimaHome(st) = AGENT_VM_LIMA_HOME 或 state/lima   app.go:168-173
 └─ backend() 惰性构建，首次用时迁移 0.2 旧 VM        app.go:41-48
```

`internal/vm/vm.go:162` 定义了 `vm.Backend` 接口（`List/Get/Create/Clone/Edit/Start/Stop/Delete/Shell`），**当前唯一实现是 `Lima`**（`internal/vm/lima.go`）。`vm.NewLima`（lima.go:71）设置 `LIMA_HOME` 并返回 `*Lima`。

### 1.4 limaembed（内嵌 Lima 运行时）

`internal/limaembed/limaembed.go`：

```
Run(args)                                  limaembed.go:40
 ├─ 只处理 `hostagent` 子命令（limactl 再执行本二进制的入口）
 ├─ 加载 netguard 策略 → usernet.Outbound      limaembed.go:74-88
 ├─ cage.NewEgress / NewEgressGate 接住出口      limaembed.go:107-123
 ├─ reversesshfs.Guard（共享目录 SFTP 守卫）       limaembed.go:130-139
 └─ newHostagentCommand() → hostagentAction     limaembed.go:152 / hostagent.go:50
```

`share.go:WriteShare` 从二进制解出 Lima guestagent/templates 到 `share/lima`。

### 1.5 workbench（控制器）用 SSH 进 guest

控制器（`internal/workbench`）**不走 `vm.Backend`**，而是通过 `guestLink`（`internal/workbench/guest_link.go:54`）用 SSH 进环境：

```
sshTarget() = "lima-" + cage.InstanceName(...)   runtime.go:52-57
instanceDir() → 提供 ssh.config                    guest_link.go:90-96
Run/Quick/Command → ssh -F ssh.config ...          guest_link.go:106-148
```

`StartGuestServices`（maintenance.go:369）与 `RunEnvironmentCommand`（runtime_command.go:13）最终都落到 `s.sshCommand(...)`。

> **关键结论**：主流程有**两处**硬编码 Lima——①`internal/cli/app.go` 的 `vm.NewLima`；②`internal/workbench` 的 SSH `guestLink`（`sshTarget`/`instanceDir`）。WSL2 接入必须同时处理这两处，仅替换 `vm.Backend` 不够。

---

## 二、internal/wsl2 包现状盘点

> 全部文件位于 `internal/wsl2/`，**无任何非测试代码引用（已确认死代码）**——`Grep "internal/wsl2"` 仅命中 `docs/STAGE3-...md`。

### 2.1 已实现（低层 runutil 能力，对齐 Code Sandbox runutil）

| 文件 | 已实现能力 |
|---|---|
| `wsl2.go` | `IsWSLCommand`/`IsLimaCommand`（Windows 判定）、`wslExecutable`（System32 wsl.exe 信任校验，拒绝 reparse point）、`RunCommand`/`RunCommandOutput`/`DistroCommand`（`wsl.exe -d <distro> -- cmd`）、`ShellQuote` |
| `wsl2_windows.go` | `hiddenSysProcAttr`（隐藏控制台窗口）、`Distro` 结构体、`DistroRegistrations`/`ReadDistroRegistration`（读 `HKCU\...\Lxss` 注册表枚举 distro） |
| `wsl2_other.go` | 非 Windows 空实现（Lima 后端用） |
| `import.go` | `ImportInPlace`（`--import-in-place`）、`Terminate`/`Unregister`/`Status`/`IsRunning`/`ListVerbose`/`InstalledDistro`/`Exec`/`VersionString` |
| `distro.go` | `SafeName`、`SameWSLDistroName`、`InstanceStorageName`/`DistroNameFor`、`PrepareWSLStorageDirectory`、`ValidateWSLStoragePath` |
| `bootstrap.go` | `BootstrapScript`/`RenderBootstrap`（wsl.conf guiApplications=false、hostname、machine-id、/workspace /opt/lee-sandbox、锁 root） |
| `users.go` | `WorkspaceUserScript`（workspace 1000 / sandbox 1002）、`PersistentMountScript`（`mount --bind` /workspace） |
| `network.go` | `NetworkNamespaceScript`（netns + tun）、`NetnsExec`、`NetnsReadyProbe`、`MountNamespaceExec`（`nsenter -t 1 -m`）、`NetworkNamespaceServiceName` |
| `ports.go` | `PortKind`/`PreferredPort`（按 sandboxID 哈希分配端口）、`BrowserProxyPort`(35235)、`WSLGuestSocksPort`(45235) |

### 2.2 缺失（阻断接入主流程的关键缺口）

1. **无 `vm.Backend` 实现**：没有 `WSL2` 结构体去实现 `internal/vm/vm.go:162` 的接口，因此无法挂进 `cli/app.go:203` 的 `newBack`。
2. **无镜像/VHDX 获取逻辑**：只有 `ImportInPlace(vhdxPath)`，没有「从 rootfs.tar / qcow2 / .img 生成 ext4 VHDX」的路径。
3. **无 SSH/传输层**：guest 命令执行仍是 `wsl.exe -d`（无 SSH）；但 workbench 全链路假设 SSH（`guestLink`），两者未桥接。
4. **无网络运行时接线**：`NetworkNamespaceScript`/`NetnsExec` 只是字符串模板，未在任何地方生成 systemd unit 或触发执行；`netguard` 策略（`internal/netguard`）与 `cage.NewEgress/NewEgressGate` 的挂钩只在 `limaembed.Run` 里，WSL2 路径没有对应接线。
5. **无生命周期整合**：`main.go` / `workload_vm.go` / `workbench` 均无 `wsl2` 分支。
6. **命名前缀与 Code Sandbox 不一致**：`DistroNameFor` 用 `lee-sandbox-<id>`，Code Sandbox 用 `code-sandbox-sbx-<id>`（见下节契约）。
7. **缺 runutil 剩余符号**（STAGE3 清单中的 `RunCommandOutputWithStdin`/`RunCommandStdoutWithStdin`/`DecodeCommandOutput` 等）。

---

## 三、Code Sandbox WSL2 后端契约（逆向事实）

### 3.1 元数据（`runtimes/sbx-*/base-environment.json`）

```json
{
  "sandbox_id": "sbx_65b036fc5e34b189",
  "backend": "wsl2",
  "active_instance": "code-sandbox-sbx-65b036fc5e34b189",
  "persistent_data_dir": "...\\persistent-data\\sbx-<id>",
  "workspace_dir": "...\\persistent-data\\sbx-<id>\\workspace",
  "data_schema": 1, "data_layer_ready": true
}
```

### 3.2 distro 导入与执行

- `wsl.exe --import-in-place <distro> <ext4.vhdx>`（原地导入，不复制）。
- 每沙箱独立 distro，命名 `code-sandbox-sbx-<id>`；`SameWSLDistroName` 大小写不敏感比对。
- **无 SSH**：guest 执行用 `wsl.exe -d <distro> -- cmd`；需 mount 命名空间时 `nsenter -t 1 -m -- bash -c cmd`，需网络命名空间时 `ip netns exec <ns> bash -lc cmd`。

### 3.3 引导与用户模型（首启脚本）

- `/etc/wsl.conf`：`[general] guiApplications=false`；写 hostname、`/etc/machine-id` 与 `/var/lib/dbus/machine-id`；`mkdir -p /workspace /opt/code-sandbox`；`usermod -p '*' root`。
- 用户：`workspace`（uid 1000，home `/workspace`）、`sandbox`（uid 1002）。
- 持久化：`mount --bind <persistent_source> /workspace` 在 PID1 的 mount 命名空间做（`nsenter -t 1 -m`），使 systemd 服务与后续命令继承。

### 3.4 网络隔离

- 每 distro 独立 netns + tun：systemd `code-sandbox-network-namespace.service`；`/run/netns/<ns>` 为就绪探针。
- guest 侧 socks 端口（`WSLGuestSocksPort`）每 distro 独立；宿主 sing-box 入站 `vm-socks-in`（0.0.0.0:34883，per-sbx user/pass）、`browser-socks-in`（127.0.0.1:35235）、`clash_api`（127.0.0.1:35241）。

### 3.5 rootfs 与宿主文件

- rootfs：`rootfs/amd64/3c554dd5ea7b-rootfs-linux-amd64.tar`（765MB，Ubuntu Noble cloud img 谱系）。
- 宿主 sing-box：`browsers/sbx-*/host-singbox.json`（VLESS+REALITY 出口 `137.131.21.74:48321`，server_name `dl.google.com`，utls chrome；reject `statsig.anthropic.com`/`sentry.io`/`growthbook.io`/`datadoghq.com`；hijack-dns）。

### 3.6 本机实证边界

本机 WSL 当前只注册了 `Ubuntu`，`code-sandbox-sbx-*` distro 与 VHDX **均不在磁盘上**（沙箱未运行/已注销）。因此「VHDX 究竟如何从 rootfs.tar 生成」无法从本机直接证实，只能从 STAGE3 结论推断（.img.gz → ext4 .img → VHDX 或直接分发 vhdx 压缩包），需在实现期进一步逆向 `claude-sandbox.exe`。

---

## 四、接入方案

### 4.1 总体策略（两阶段）

- **阶段 4-A（推荐先做，最小侵入）**：实现 `vm.WSL2`（`vm.Backend`）并让 `cli/app.go` 在 Windows 上选 WSL2；**保留 SSH 传输**（WSL2 镜像内装 sshd，写 `ssh.config` 与宿主密钥，复用 workbench 现有 `guestLink`）。
- **阶段 4-B（对齐 Code Sandbox 全量）**：去掉 SSH，新增 WSL2 原生传输层（`wsl.exe -d`）替换 `guestLink`，接 netns/tun/socks 网络模型。

> 4-A 能最快「让 Windows 主流程走 WSL2 且不破坏 macOS/Linux Lima」，代价是仍依赖 sshd（与 Code Sandbox 有差异）；4-B 才是完全对齐，但改动面大。

### 4.2 具体改动清单（4-A）

**新增文件（不影响现有编译的独立文件）**

| 文件 | 内容 |
|---|---|
| `internal/vm/wsl2.go`（`//go:build windows`） | `type WSL2 struct{...}` + `NewWSL2(home, stateDir)`，实现 `vm.Backend`：`List/Get`（读 `wsl2.DistroRegistrations` + `--status`）、`Create`（`PrepareWSLStorageDirectory` + `ImportInPlace` + 首启引导 + 启动 sshd）、`Start/Stop`（`wsl.exe --status/--terminate`）、`Delete`（`--terminate`+`--unregister`）、`Shell`（`wsl2.DistroCommand` + `NetnsExec`） |
| `internal/vm/wsl2_other.go`（`//go:build !windows`） | `NewWSL2` 返回「仅 Windows 可用」错误 |
| `internal/wsl2/image.go`（新增独立文件，可选） | `PrepareRootfsVHDX(baseDir, rootfsTar)`：从 rootfs tar 生成 ext4 VHDX 的宿主侧封装（`qemu-img`/`wsl --import` 转换，具体见风险 5.1） |
| `internal/wsl2/sshd.go`（新增独立文件，可选） | 生成/写入 sshd_config、宿主主机密钥、`ssh.config` 片段，支撑 4-A 的 SSH 保留 |

**修改文件（接入点，仅示意）**

1. `internal/cli/app.go:197-204`（`newBack`）：改为
   ```
   if wsl2.IsWSLCommand() { return vm.NewWSL2(WSLHome(st), string(st)) }
   return vm.NewLima(...)
   ```
   （`WSLHome` 仿 `LimaHome`，指 `state/wsl` 或独立 distro 存储目录。）
2. `cmd/cage/main.go:616-643`（Lima 环境变量块）：加 `if wsl2.IsWSLCommand() { 设置 WSL 存储 env；跳过 Lima env }` 分支，保留 `!containerenv.Configured` 与 `cage.ContainerOnly` 逻辑不变。
3. `internal/workbench/virtual_machine.go:25-39`（`withEnvironmentLima`）：加 `withEnvironmentWSL2` 对应函数（或用同一抽象），让控制器在 Windows 上取 `vm.WSL2`。
4. `internal/workbench/runtime.go:52-57`（`sshTarget`/`instanceDir`）：Windows 下返回 `wsl2-<distro>` 目标与 WSL 存储目录的 `ssh.config`（4-A 保留 SSH，故仅换 target 与 config 来源）。
5. `internal/workbench/guest_link.go`（4-B 才改）：把 `ssh(...)` 背后替换为 `wsl2.DistroCommand` 构造 `exec.Cmd`（`wsl.exe -d <distro> -- bash -lc ...`），保持 `Guest` 接口签名不变。

### 4.3 让主流程在 Windows 走 WSL2、非 Windows 保留 Lima

- 判定函数复用 `wsl2.IsWSLCommand()`（`internal/wsl2/wsl2.go:20`，`runtime.GOOS == "windows"`）与 `IsLimaCommand()`。
- Windows 上再叠一层「WSL2 可用性探测」：`wsl2.RunCommand("--status")` 失败或版本 < 2.2.0 时**回退 Lima**（Lima 的 WSL2 driver 已在 `internal/vm/driver_wsl2_windows.go` 注册），保证「WSL2 不可用时仍能起环境」。
- macOS/Linux：`IsLimaCommand()` 恒真，`vm.NewLima` 路径不动，`limaembed`/netguard/egress 逻辑原样保留。

### 4.4 需新增的关键函数（按职责归组）

1. **后端**：`NewWSL2`、`(*WSL2).Create/Start/Stop/Delete/Shell`、`(*WSL2).List/Get`（映射 `vm.Backend`）。
2. **镜像**：`PrepareRootfsVHDX`（rootfs tar → ext4 VHDX）、`ResolveRootfs`（下载/定位 Ubuntu Noble 或复用现有 base）。
3. **传输（4-B）**：`wsl2.GuestCommand(distro, ns, cmdline)`、`wsl2.ExecWithStdin`。
4. **网络（4-B）**：把 `NetworkNamespaceScript`/`NetnsExec` 组装成 systemd unit 与首启步骤；把 `netguard`/`cage.NewEgress` 策略接入宿主的 sing-box/mihomo（而非 limaembed 的 usernet）。

---

## 五、风险点与依赖

1. **rootfs / VHDX 从哪来（最大不确定项）**：Lee-sandbox 现有 base 是 Debian 13 qcow2（Lima template），而 `--import-in-place` 需要 ext4 VHDX。可选路径：①下载 Code Sandbox 同源 `code-sandbox-noble-*.img.gz` → `qemu-img convert` 成 vhdx；②用 WSL 内 `mkfs.ext4` 从 rootfs.tar 自建 VHDX；③复用 Lee-sandbox 现有 qcow2 → raw → vhdx。每条都需要 `qemu-img`/WSL 工具链，且要验证 Code Sandbox 真实做法（STAGE3 已标注「如何转 vhdx 需逆向」）。
2. **WSL2 环境前置**：需 WSL2 kernel + `wsl.exe` ≥ 2.2.0；`wslExecutable` 拒绝 System32 之外的 reparse point（`wsl2.go:32-46`）。需在 `guest-os`/启动期探测并给出用户可理解的安装指引。
3. **distro 命名与隔离**：`lee-sandbox-*` vs `code-sandbox-sbx-*` 需按「对齐 Code Sandbox」铁律决策；同时必须确保 `--import-in-place` 不与用户已有 WSL distro（本机已有 `Ubuntu`）冲突、`--unregister` 不误删用户数据。
4. **guest 账号映射**：Code Sandbox `sandbox(1002)/workspace(1000)` vs Lee-sandbox `cage/cage-browser`；guest 侧脚本（`claude-account.py` 等）可能硬编码 cage 路径，切换需同步评估（STAGE3 已点名）。
5. **网络模型差异**：Lima 用 hostagent 内嵌 netstack（usernet）+ `netguard` 策略 + `cage.NewEgress/NewEgressGate`；WSL2 用 netns + tun + 每 distro socks 端口回连宿主 sing-box/mihomo。策略执行点不同——Lima 在 hostagent 进程内，WSL2 在宿主代理入站，`netguard` 策略需重新接线，否则隔离会退化为「仅网络可达性」。
6. **端口转发差异**：Lima 靠 SSH `-R/-L` + Lima 端口转发器；WSL2 靠 WSL2 本地 localhostForwarding 或显式映射。per-sandbox 端口分配逻辑（`ports.go`）已有，但转发接线未落地。
7. **磁盘持久化模型差异**：`--import-in-place` 是「不可变镜像 + `/workspace` bind-mount 持久」；Lee-sandbox 现状是「单块可变 qcow2 磁盘」。切换模型会影响 `--reset`/`update-tools`/`device_reset` 等既有语义（`internal/workbench/device_reset.go` 大量假设 `state/lima/<inst>` 目录）。
8. **SSH 依赖（4-A 特有）**：4-A 保留 SSH 则必须在 WSL2 镜像内置 sshd，而 Code Sandbox 不用 sshd；此差异需在文档中明确为「过渡态」，4-B 消除。
9. **VHDX 文件锁**：Windows 上 VHDX 被占用时 `--terminate` 必须先于任何改写；`BasePath` 的 `\\?\` 前缀解析（`wsl2_windows.go:54` 已处理）要覆盖各种存储位置（含移动存储 junction）。

---

## 附：结论一句话

接入主流程的**最小正确路径**是：新增 `vm.WSL2`（实现 `vm.Backend`）→ 在 `internal/cli/app.go` 与 `internal/workbench` 两个硬编码点加 `wsl2.IsWSLCommand()` 分支 → Windows 走 WSL2、失败回退 Lima、macOS/Linux 恒走 Lima；而「镜像/VHDX 生成」与「SSH→wsl.exe 传输替换 + netns 网络接线」是两大真正风险与工作量所在，建议分 4-A（保留 SSH）/4-B（完全对齐）两步落地。

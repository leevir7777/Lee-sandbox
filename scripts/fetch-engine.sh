#!/usr/bin/env bash
#
# fetch-engine.sh — 获取并验证 fingerprint-chromium 引擎（Lee Sandbox 自建引擎流程）
#
# 用途：
#   Lee Sandbox 的指纹浏览器引擎采用 adryfish/fingerprint-chromium 官方
#   预编译产物（与 Code Sandbox 同源技术路线），而非从源码编译。
#   原因：该项目的 patch 源码延迟一个版本发布，且从源码构建需要完整
#   Chromium 工具链（depot_tools + MSVC + Ninja，十余小时、数十 GB）。
#   官方 release 直接提供 Windows / Linux / macOS 预编译产物，1:1 可用。
#
# 用法：
#   ./fetch-engine.sh <版本tag> <平台>
#   平台可选: windows-x64 | linux-x64 | macos
#   默认版本: 150.0.7871.186，默认平台: windows-x64
#
# 产物：解压到 ./fingerprint-chromium-<版本>/，并做指纹补丁验证。
#   平台对应引擎二进制：
#     windows-x64 -> fingerprint-chromium-<版本>/chrome.exe
#     linux-x64   -> fingerprint-chromium-<版本>/chrome
#     macos       -> fingerprint-chromium-<版本>/Chromium.app/Contents/MacOS/Chromium
set -euo pipefail

VERSION="${1:-150.0.7871.186}"
PLATFORM="${2:-windows-x64}"

BASE="https://github.com/adryfish/fingerprint-chromium/releases/download/${VERSION}"

case "${PLATFORM}" in
  windows-x64)
    FILE="ungoogled-chromium_${VERSION}-1.1_windows_x64.zip"
    ;;
  linux-x64)
    FILE="ungoogled-chromium-${VERSION}-1-x86_64_linux.tar.xz"
    ;;
  macos)
    FILE="ungoogled-chromium_${VERSION}-1.1_macos.dmg"
    ;;
  *)
    echo "未知平台: ${PLATFORM}（可选 windows-x64 | linux-x64 | macos）" >&2
    exit 1
    ;;
esac

URL="${BASE}/${FILE}"
OUT_DIR="fingerprint-chromium-${VERSION}"

echo "==> 下载: ${URL}"
curl -L --fail -o "dl.tmp" "${URL}"

echo "==> 解压到 ${OUT_DIR}"
mkdir -p "${OUT_DIR}"
case "${FILE}" in
  *.zip)
    unzip -q -o "dl.tmp" -d "${OUT_DIR}"
    ;;
  *.tar.xz)
    tar -xf "dl.tmp" -C "${OUT_DIR}"
    ;;
  *.dmg)
    # macOS 磁盘镜像：hdiutil 挂载 -> 复制 Chromium.app -> 卸载。
    # 只在 macOS 上可执行（hdiutil 是 macOS 专有）；其余平台提示在 Mac 上跑。
    if ! command -v hdiutil >/dev/null 2>&1; then
      echo "!! 挂载 dmg 需要 macOS 的 hdiutil，请在 Mac 上运行本脚本（或手动挂载复制 Chromium.app）" >&2
      rm -f "dl.tmp"
      exit 1
    fi
    MOUNT_DIR="$(mktemp -d)"
    echo "    挂载 dmg ..."
    hdiutil attach "dl.tmp" -mountpoint "${MOUNT_DIR}" -nobrowse -quiet
    APP_DIR="$(find "${MOUNT_DIR}" -maxdepth 2 -name 'Chromium.app' -type d | head -1)"
    if [ -z "${APP_DIR}" ]; then
      echo "!! dmg 中未找到 Chromium.app" >&2
      hdiutil detach "${MOUNT_DIR}" -quiet || true
      rm -f "dl.tmp"
      exit 1
    fi
    echo "    复制 ${APP_DIR} -> ${OUT_DIR}/"
    cp -R "${APP_DIR}" "${OUT_DIR}/"
    hdiutil detach "${MOUNT_DIR}" -quiet
    rmdir "${MOUNT_DIR}"
    rm -f "dl.tmp"
    ;;
esac
rm -f "dl.tmp"

# 展平一层目录（release 里通常包了一层 ungoogled-chromium_<版本> 目录）
FLAT=$(find "${OUT_DIR}" -maxdepth 2 -name "chrome.exe" -o -maxdepth 2 -name "chrome" -o -maxdepth 2 -name "Chromium.app" | head -1)
if [ -n "${FLAT}" ]; then
  PARENT=$(dirname "${FLAT}")
  # 将内容上提到 OUT_DIR 根（Chromium.app 是目录，需整体移动）
  cp -R "${PARENT}/." "${OUT_DIR}/" 2>/dev/null || true
  rm -rf "${PARENT}"
fi

# 验证指纹补丁：chrome.dll（Windows）或 chrome（Linux）或 Chromium（macOS）
# 中必须含 fingerprint 开关
echo "==> 验证指纹补丁"
BIN=""
for c in \
  "${OUT_DIR}/chrome.dll" \
  "${OUT_DIR}/chrome" \
  "${OUT_DIR}/Chromium.app/Contents/MacOS/Chromium"; do
  [ -f "${c}" ] && BIN="${c}" && break
done
if [ -z "${BIN}" ]; then
  echo "!! 未找到引擎二进制，无法验证" >&2
else
  # 用 python 在二进制里搜 fingerprint 关键字（跨平台可靠）
  python - "${BIN}" <<'PYEOF'
import sys
data = open(sys.argv[1], 'rb').read()
checks = [b'fingerprint-platform', b'fingerprint-brand', b'fingerprinting-canvas']
ok = all(data.count(k) > 0 for k in checks)
print(f"    二进制大小: {len(data)} bytes")
for k in checks:
    print(f"    {k.decode()}: {data.count(k)} 次")
if ok:
    print("==> 验证通过：该产物含 fingerprint-chromium 指纹补丁")
else:
    print("!! 警告：未检出指纹补丁关键字，可能不是 fingerprint 版")
    sys.exit(1)
PYEOF
fi

# 平台对应的最终引擎二进制路径（用于后续提示）
ENGINE_BIN=""
case "${PLATFORM}" in
  windows-x64) ENGINE_BIN="${OUT_DIR}/chrome.exe" ;;
  linux-x64)   ENGINE_BIN="${OUT_DIR}/chrome" ;;
  macos)       ENGINE_BIN="${OUT_DIR}/Chromium.app/Contents/MacOS/Chromium" ;;
esac

echo "==> 完成。引擎二进制位于: ${ENGINE_BIN}"
echo "    部署：设置环境变量 LEE_SANDBOX_FINGERPRINT_ENGINE=<绝对路径>"
echo "    或将整个目录放到 LeeSandbox/browser-engines/fingerprint-chromium/ 下"

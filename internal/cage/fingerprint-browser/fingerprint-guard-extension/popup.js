// Sandbox Browser 隔离标识弹层脚本（MV3）。无框架原生 DOM，零依赖，无任何定时器。
// popup 自身不发 fetch——仅读取 service worker 写入 chrome.storage.local 的缓存
// （egressStatus/egressIp/egressCheckedAt），经 {type:"egress-refresh"} 消息触发
// SW 重新探测并接收 {status,ip,checkedAt}，然后渲染。一切取值经 textContent 渲染，
// 绝不做标记拼接，公网来源的 IP 字符串即便被污染也只能显示为文本（XSS 防护）。
"use strict";

const KEY_STATUS = "egressStatus";
const KEY_IP = "egressIp";
const KEY_CHECKED_AT = "egressCheckedAt";

const statusDot = document.getElementById("status-dot");
const statusText = document.getElementById("status-text");
const ipValue = document.getElementById("ip-value");
const timestamp = document.getElementById("timestamp");
const errorText = document.getElementById("error-text");
const recheckBtn = document.getElementById("recheck-btn");

// 最后检测时间戳：HH:MM:SS（24 小时制，本地时区）。
function formatTime(checkedAt) {
  return new Date(checkedAt).toLocaleTimeString("zh-CN", {hour12: false});
}

// render 按状态机渲染面板（UI-SPEC 状态）：
//   ok         → 绿「安全隔离已开启」+ 实测 IP（等宽）+ 时间戳
//   unknown    → 灰（中性）「隔离状态未知」+ 实测 IP + 说明正文（未配置预期出口，绝不转绿，WR-03）
//   mismatch   → 红「出口 IP 与预期不符」+ 当前实际 IP（仅一个值，绝不罗列预期集合）
//   unreachable→ 红「出口检测失败 · 断网保护中」+ IP 值「检测失败」（绝不渲染残缺/旧 IP）+ 错误正文
//   无缓存      → 「正在检测出口 IP…」+ 首启说明，不渲染占位 IP、不留空白
function render(state) {
  const status = state ? state[KEY_STATUS] : undefined;
  const ip = state ? state[KEY_IP] : undefined;
  const checkedAt = state ? state[KEY_CHECKED_AT] : undefined;

  // 复位消息行为默认弱化样式（empty 说明正文用），按需转红/显示。
  errorText.classList.remove("error");
  errorText.hidden = true;
  ipValue.hidden = true;
  timestamp.hidden = true;

  if (!status) {
    // empty：首次打开、尚无任何检测结果缓存。
    statusDot.className = "dot";
    statusText.textContent = "正在检测出口 IP…";
    errorText.hidden = false;
    errorText.textContent = "首次打开时自动检测，请稍候。";
    return;
  }

  if (status === "ok") {
    statusDot.className = "dot ok";
    statusText.textContent = "安全隔离已开启";
    ipValue.hidden = false;
    ipValue.textContent = ip || "";
  } else if (status === "unknown") {
    // unknown：可达但无预期出口可比对（未配置）→ 隔离未被校验。中性灰点 + 中性说明，
    // 绝不显示绿色「安全隔离已开启」（fail-closed，WR-03）。复用默认 .dot（弱化灰）；
    // 说明正文用中性色（不加 .error），非错误态。
    statusDot.className = "dot";
    statusText.textContent = "隔离状态未知";
    ipValue.hidden = false;
    ipValue.textContent = ip || "";
    errorText.hidden = false;
    errorText.textContent = "未配置预期出口 IP，无法校验隔离状态。";
  } else if (status === "mismatch") {
    statusDot.className = "dot bad";
    statusText.textContent = "出口 IP 与预期不符";
    ipValue.hidden = false;
    // 只显示当前实际出口 IP 一个值，绝不罗列预期 IP 集合，避免泄露内部配置（zero-one-many）。
    ipValue.textContent = ip || "";
  } else {
    // unreachable：断网保护中。绝不渲染残缺/旧 IP。
    statusDot.className = "dot bad";
    statusText.textContent = "出口检测失败 · 断网保护中";
    ipValue.hidden = false;
    ipValue.textContent = "检测失败";
    errorText.hidden = false;
    errorText.classList.add("error");
    errorText.textContent = "无法检测出口 IP。请检查网络连接后点「重新检测」。";
  }

  if (checkedAt) {
    timestamp.hidden = false;
    timestamp.textContent = "更新于 " + formatTime(checkedAt);
  }
}

// setLoading 切换按钮 loading 文案；状态区保留上一次结果不清空，避免闪烁。
function setLoading(loading) {
  recheckBtn.disabled = loading;
  recheckBtn.textContent = loading ? "检测中…" : "重新检测";
}

// refresh 触发 SW 重新探测（Plan 02 onMessage 契约）：先进入 loading（禁用按钮、
// 文案「检测中…」，状态区保留上次结果），sendResponse 后据 {status,ip,checkedAt}
// 重渲染。chrome.runtime.lastError / 无响应时不误报、不卡 loading、不空白——保持
// 上一次渲染（打开时已按缓存渲染）。
function refresh() {
  setLoading(true);
  try {
    chrome.runtime.sendMessage({type: "egress-refresh"}, (resp) => {
      setLoading(false);
      if (chrome.runtime.lastError || !resp || !resp.status) {
        return;
      }
      render({
        [KEY_STATUS]: resp.status,
        [KEY_IP]: resp.ip,
        [KEY_CHECKED_AT]: resp.checkedAt,
      });
    });
  } catch (e) {
    setLoading(false);
  }
}

// 打开弹层：先读缓存渲染缓存态（或 empty），再立即刷新取最新。
function init() {
  chrome.storage.local.get([KEY_STATUS, KEY_IP, KEY_CHECKED_AT], (cached) => {
    render(cached || {});
    refresh();
  });
}

recheckBtn.addEventListener("click", refresh);
document.addEventListener("DOMContentLoaded", init);

// Sandbox Browser 隔离标识 service worker（MV3）。经全局 --proxy-server socks5
// 实测出口 IP（扩展自带 host_permissions，fetch 自动经代理，无需 native messaging），
// 实测 IP ∈ 预期集合 → 绿；IP 不符或探测失败/断网 → 红（断网保护）；
// 无预期集合（未配置出口）→ 灰（unknown 未知，fail-closed，绝不转绿，WR-03）。
const EXPECTED_IPS = Object.freeze([]);
const COLOR_OK = "#2E9E5B";
const COLOR_BAD = "#C7332B";
const COLOR_UNKNOWN = "#6B7180";
const BADGE_OK = "✓";
const BADGE_BAD = "!";
const BADGE_UNKNOWN = "?";
const KEY_STATUS = "egressStatus";
const KEY_IP = "egressIp";
const KEY_CHECKED_AT = "egressCheckedAt";
const ALARM_NAME = "egress-probe";
const PROBE_TIMEOUT_MS = 12000;
const ENDPOINTS = Object.freeze(["https://ip.me", "https://api.ipify.org"]);

const IPV4_RE = /^(?:\d{1,3}\.){3}\d{1,3}$/;
const IPV6_RE = /^[0-9a-fA-F:]+:[0-9a-fA-F:]*$/;

function isValidIp(value) {
  if (typeof value !== "string" || value === "") return false;
  if (IPV4_RE.test(value)) {
    return value.split(".").every((part) => Number(part) <= 255);
  }
  return IPV6_RE.test(value) && value.includes(":");
}

// parseEgressIp 镜像 Go 侧 parseEgressIP：优先取 JSON .ip 字段（ipify/ipinfo），
// 否则按空白/标点切分扫描首个合法 IP 字面量。仅返回经校验的 IP 或空串，
// 绝不 eval/innerHTML 注入公网响应（T-02-06）。
function parseEgressIp(text) {
  if (typeof text !== "string" || text.trim() === "") return "";
  try {
    const parsed = JSON.parse(text);
    if (parsed && typeof parsed.ip === "string" && isValidIp(parsed.ip.trim())) {
      return parsed.ip.trim();
    }
  } catch (e) {}
  const tokens = text.split(/[\s"',]+/);
  for (const token of tokens) {
    const candidate = token.trim();
    if (isValidIp(candidate)) return candidate;
  }
  return "";
}

async function fetchText(url) {
  const resp = await fetch(url, {signal: AbortSignal.timeout(PROBE_TIMEOUT_MS)});
  if (!resp.ok) throw new Error("HTTP " + resp.status);
  return await resp.text();
}

// probeEgressIp 先 ip.me 后 api.ipify.org（镜像 testBrowserEgressThroughSocks 端点顺序）。
async function probeEgressIp() {
  for (const url of ENDPOINTS) {
    try {
      const ip = parseEgressIp(await fetchText(url));
      if (ip !== "") return {reachable: true, ip: ip};
    } catch (e) {}
  }
  return {reachable: false, ip: ""};
}

// classify 镜像 Go 侧 egressFailureProfile 结构化分类：仅命中预期集合归 ok；
// 可达但 IP 不符归 mismatch；不可达/失败归 unreachable（断网保护 → 红）。
// 预期集合为空 = 无可比对项 = 隔离未被校验 → 中性 unknown（绝不转绿）：安全指示器
// 在「未知/未配置」时必须中性，fail-open 转绿会把未隔离沙箱误报为已隔离（WR-03）。
function classify(ip, reachable) {
  if (!reachable || ip === "") return "unreachable";
  if (EXPECTED_IPS.length === 0) return "unknown";
  return EXPECTED_IPS.includes(ip) ? "ok" : "mismatch";
}

// applyBadge 三态着色：ok → 绿（已校验隔离）；unknown → 灰（未配置预期出口，隔离
// 未校验，中性态绝不转绿，WR-03）；其余（mismatch / unreachable）→ 红（出口异常或
// 断网保护）。
function applyBadge(status) {
  let text, color, title;
  if (status === "ok") {
    text = BADGE_OK;
    color = COLOR_OK;
    title = "Lee Sandbox · 安全隔离已开启";
  } else if (status === "unknown") {
    text = BADGE_UNKNOWN;
    color = COLOR_UNKNOWN;
    title = "Lee Sandbox · 未配置预期出口，隔离状态未知";
  } else {
    text = BADGE_BAD;
    color = COLOR_BAD;
    title = "Lee Sandbox · 出口异常，点击查看";
  }
  chrome.action.setBadgeText({text: text});
  chrome.action.setBadgeBackgroundColor({color: color});
  chrome.action.setTitle({title: title});
  try {
    chrome.action.setBadgeTextColor({color: "#FFFFFF"}).catch(() => {});
  } catch (e) {}
}

async function runProbe() {
  const result = await probeEgressIp();
  const status = classify(result.ip, result.reachable);
  const checkedAt = Date.now();
  const ip = result.reachable ? result.ip : "";
  try {
    await chrome.storage.local.set({
      [KEY_STATUS]: status,
      [KEY_IP]: ip,
      [KEY_CHECKED_AT]: checkedAt,
    });
  } catch (e) {}
  applyBadge(status);
  return {status: status, ip: ip, checkedAt: checkedAt};
}

// paintFromCache 按 chrome.storage.local 缓存着色，供冷启动先着色再后台刷新。
function paintFromCache() {
  chrome.storage.local.get([KEY_STATUS], (cached) => {
    if (cached && cached[KEY_STATUS]) applyBadge(cached[KEY_STATUS]);
  });
}

// ensureAlarm 周期兜底（30s，service-worker 安全的唯一时序机制，绝不用 JS 定时器）。
function ensureAlarm() {
  chrome.alarms.create(ALARM_NAME, {periodInMinutes: 0.5});
}

// popup → SW 刷新契约（Plan 03 消费）：收到 {type:"egress-refresh"} 即探测并异步响应。
chrome.runtime.onMessage.addListener((message, sender, sendResponse) => {
  if (message && message.type === "egress-refresh") {
    runProbe().then(sendResponse);
    return true;
  }
  return false;
});

chrome.alarms.onAlarm.addListener((alarm) => {
  if (alarm.name === ALARM_NAME) runProbe();
});

chrome.runtime.onInstalled.addListener(() => {
  paintFromCache();
  ensureAlarm();
  runProbe();
});

chrome.runtime.onStartup.addListener(() => {
  paintFromCache();
  ensureAlarm();
  runProbe();
});

// 顶层立即按缓存着色一次（不阻塞），随后后台探测。
paintFromCache();
runProbe();

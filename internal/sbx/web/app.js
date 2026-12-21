'use strict';

// Lee Sandbox 工作台：无构建步骤的单页界面，只与本机 sbx serve 的 API 通信。

const $ = (id) => document.getElementById(id);
const state = {
  sandboxes: [],
  egresses: [],
  tab: 'sandboxes',
  busy: new Map(), // key: sandbox id or "new" -> label
};

const STATUS_LABEL = { creating: '创建中', running: '运行中', stopped: '已停止', error: '出错' };
const POLL_MS = 3000;

// ---------- helpers ----------

function el(tag, attrs, ...children) {
  const node = document.createElement(tag);
  for (const [k, v] of Object.entries(attrs || {})) {
    if (k === 'class') node.className = v;
    else if (k === 'text') node.textContent = v;
    else if (k.startsWith('on')) node.addEventListener(k.slice(2), v);
    else node.setAttribute(k, v);
  }
  for (const c of children) if (c != null) node.append(c);
  return node;
}

function fmtTime(iso) {
  if (!iso) return '—';
  const d = new Date(iso);
  return isNaN(d) ? iso : d.toLocaleString('zh-CN', { hour12: false });
}

function toast(message, isError) {
  const box = $('toast');
  box.textContent = message;
  box.classList.toggle('is-error', !!isError);
  box.hidden = false;
  clearTimeout(toast.timer);
  toast.timer = setTimeout(() => { box.hidden = true; }, isError ? 6000 : 2500);
}

async function copyText(text) {
  try {
    await navigator.clipboard.writeText(text);
    toast('已复制');
  } catch {
    const input = $('ssh-command');
    input.select();
    if (document.execCommand('copy')) toast('已复制');
    else toast('复制失败，请手动选择复制', true);
  }
}

// ---------- API ----------

async function getJSON(url) {
  const res = await fetch(url, { cache: 'no-store' });
  const body = await res.json().catch(() => ({}));
  if (!res.ok) throw new Error(body.error || `请求失败（HTTP ${res.status}）`);
  return body;
}

// POST 一个长操作：逐行读取服务器返回的进度，返回最后一行的结果对象。
async function postStream(url, body) {
  const res = await fetch(url, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(body || {}),
  });
  if (!res.ok) {
    const err = await res.json().catch(() => ({}));
    throw new Error(err.error || `请求失败（HTTP ${res.status}）`);
  }
  const reader = res.body.getReader();
  const decoder = new TextDecoder();
  let buffer = '';
  let final = null;
  for (;;) {
    const { value, done } = await reader.read();
    if (done) break;
    buffer += decoder.decode(value, { stream: true });
    let nl;
    while ((nl = buffer.indexOf('\n')) >= 0) {
      const line = buffer.slice(0, nl).trim();
      buffer = buffer.slice(nl + 1);
      if (!line) continue;
      let obj;
      try { obj = JSON.parse(line); } catch { continue; }
      if (obj.log) appendLog(obj.log);
      else final = obj;
    }
  }
  if (!final) throw new Error('连接中断，操作结果未知');
  if (!final.ok) throw new Error(final.error || '操作失败');
  return final;
}

// ---------- log panel ----------

function appendLog(text, kind) {
  const body = $('log-body');
  const time = new Date().toLocaleTimeString('zh-CN', { hour12: false });
  body.append(el('span', { class: 't', text: `${time} ` }));
  body.append(el('span', { class: kind || '', text: text }));
  body.append('\n');
  body.scrollTop = body.scrollHeight;
}

// ---------- rendering ----------

function renderTabs() {
  const isSandbox = state.tab === 'sandboxes';
  $('view-sandboxes').hidden = !isSandbox;
  $('view-egresses').hidden = isSandbox;
  $('tab-sandboxes').classList.toggle('is-active', isSandbox);
  $('tab-egresses').classList.toggle('is-active', !isSandbox);
  $('tab-sandboxes').setAttribute('aria-selected', String(isSandbox));
  $('tab-egresses').setAttribute('aria-selected', String(!isSandbox));
}

function actionButton(label, onClick, opts) {
  const btn = el('button', { class: 'btn btn-small' + (opts && opts.danger ? ' btn-danger' : ''), type: 'button', text: label, onclick: onClick });
  if (opts && opts.title) btn.title = opts.title;
  return btn;
}

function renderSandboxes() {
  const rows = $('sandbox-rows');
  rows.replaceChildren();
  const items = state.sandboxes;
  $('sandbox-empty').hidden = items.length > 0;
  $('sandbox-table').hidden = items.length === 0;
  $('sandbox-count').textContent = items.length ? `${items.length} 个` : '';
  for (const sb of items) {
    const isRunning = sb.status === 'running';
    const isBusy = state.busy.has(sb.id);
    const name = el('div', { class: 'cell-main', text: sb.name, title: sb.name });
    name.append(el('div', { class: 'cell-sub', text: sb.id }));
    const egress = sb.egress || '—';
    const errorCell = sb.last_error
      ? el('td', { class: 'cell-error', text: sb.last_error, title: sb.last_error })
      : el('td', { class: 'muted', text: '—' });
    const actions = el('div', { class: 'actions' },
      actionButton('启动', () => runAction(sb, 'start'), { title: '启动沙箱：发行版、SSH 访问和宿主代理' }),
      actionButton('停止', () => runAction(sb, 'stop'), { title: '停止沙箱，文件保留' }),
      actionButton('打开浏览器', () => runAction(sb, 'browser'), { title: '经沙箱代理打开指纹浏览器' }),
      actionButton('SSH', () => showSSH(sb), { title: '显示 SSH 连接命令和端口' }),
      actionButton('删除', () => deleteSandbox(sb), { danger: true, title: '彻底删除沙箱及其数据' }),
    );
    const buttons = actions.querySelectorAll('button');
    buttons[0].disabled = isBusy || isRunning || sb.status === 'creating';
    buttons[1].disabled = isBusy || !isRunning;
    buttons[2].disabled = isBusy || !isRunning;
    buttons[3].disabled = isBusy;
    buttons[4].disabled = isBusy;
    rows.append(el('tr', {},
      el('td', {}, name),
      el('td', {}, el('span', { class: `badge badge-${sb.status}`, text: STATUS_LABEL[sb.status] || sb.status })),
      el('td', { text: egress, title: sb.egress_id || '' }),
      el('td', { class: 'muted cell-tz', text: `${sb.timezone || '—'} / ${sb.locale || '—'}` }),
      errorCell,
      el('td', { class: 'muted', text: fmtTime(sb.created_at) }),
      el('td', { class: 'col-actions' }, actions),
    ));
  }
}

function renderEgresses() {
  const rows = $('egress-rows');
  rows.replaceChildren();
  const items = state.egresses;
  $('egress-empty').hidden = items.length > 0;
  $('egress-table').hidden = items.length === 0;
  $('egress-count').textContent = items.length ? `${items.length} 个` : '';
  for (const e of items) {
    rows.append(el('tr', {},
      el('td', { class: 'cell-main', text: e.name }),
      el('td', { class: 'id', text: e.id }),
      el('td', { class: 'muted', text: fmtTime(e.created_at) }),
    ));
  }
  const select = $('create-egress');
  const previous = select.value;
  select.replaceChildren();
  if (items.length === 0) select.append(el('option', { value: '', text: '（尚无出口，请粘贴分享链接）' }));
  for (const e of items) select.append(el('option', { value: e.id, text: e.name }));
  if (items.some((e) => e.id === previous)) select.value = previous;
}

function renderAll() {
  renderSandboxes();
  renderEgresses();
  updatePollHint();
}

function updatePollHint() {
  $('poll-hint').hidden = state.busy.size === 0;
}

// ---------- data ----------

async function refresh() {
  const [sandboxes, egresses] = await Promise.all([getJSON('/api/sandboxes'), getJSON('/api/egresses')]);
  state.sandboxes = sandboxes.sandboxes || [];
  state.egresses = egresses.egresses || [];
  renderAll();
}

setInterval(() => {
  if (state.busy.size > 0 && !document.hidden) refresh().catch(() => {});
}, POLL_MS);

// ---------- operations ----------

function setBusy(key, label) {
  state.busy.set(key, label);
  renderSandboxes();
  updatePollHint();
}

function clearBusy(key) {
  state.busy.delete(key);
  renderSandboxes();
  updatePollHint();
}

async function runAction(sb, action) {
  const label = { start: '启动', stop: '停止', browser: '打开浏览器' }[action];
  appendLog(`▶ ${label}沙箱 ${sb.name}`);
  setBusy(sb.id, label);
  try {
    const result = await postStream(`/api/sandboxes/${encodeURIComponent(sb.id)}/${action}`);
    if (action === 'browser' && result.debug_port) appendLog(`浏览器调试端口 ${result.debug_port}`);
    appendLog(`✓ ${sb.name}：${label}完成`, 'ok');
    toast(`${sb.name}：${label}完成`);
  } catch (err) {
    appendLog(`✗ ${sb.name}：${label}失败：${err.message}`, 'err');
    toast(`${sb.name}：${label}失败：${err.message}`, true);
  } finally {
    clearBusy(sb.id);
    refresh().catch((err) => toast(err.message, true));
  }
}

function deleteSandbox(sb) {
  if (!confirm(`确定删除沙箱「${sb.name}」？\n它的发行版、浏览器配置和持久数据都会被删除，此操作不可撤销。`)) return;
  const label = '删除';
  appendLog(`▶ 删除沙箱 ${sb.name}`);
  setBusy(sb.id, label);
  postStream(`/api/sandboxes/${encodeURIComponent(sb.id)}/delete`)
    .then(() => {
      appendLog(`✓ ${sb.name}：删除完成`, 'ok');
      toast(`${sb.name}：已删除`);
    })
    .catch((err) => {
      appendLog(`✗ ${sb.name}：删除失败：${err.message}`, 'err');
      toast(`${sb.name}：删除失败：${err.message}`, true);
    })
    .finally(() => {
      clearBusy(sb.id);
      refresh().catch((err) => toast(err.message, true));
    });
}

async function showSSH(sb) {
  try {
    const ssh = await getJSON(`/api/sandboxes/${encodeURIComponent(sb.id)}/ssh`);
    $('ssh-title').textContent = `· ${sb.name}`;
    $('ssh-user').textContent = ssh.user;
    $('ssh-port').textContent = String(ssh.port);
    $('ssh-alias').textContent = ssh.alias;
    $('ssh-command').value = ssh.command;
    $('ssh-config').textContent = ssh.config;
    $('ssh-dialog').showModal();
  } catch (err) {
    toast(err.message, true);
  }
}

// ---------- create dialog ----------

function openCreate() {
  const form = $('create-form');
  form.reset();
  $('create-error').hidden = true;
  $('create-link-fields').hidden = true;
  renderEgresses();
  const noEgress = state.egresses.length === 0;
  document.querySelector('input[name="egress-mode"][value="link"]').checked = noEgress;
  document.querySelector('input[name="egress-mode"][value="existing"]').checked = !noEgress;
  $('create-link-fields').hidden = noEgress ? false : true;
  $('create-egress').disabled = noEgress;
  $('create-dialog').showModal();
  $('create-name').focus();
}

async function submitCreate(event) {
  event.preventDefault();
  const name = $('create-name').value.trim();
  const mode = document.querySelector('input[name="egress-mode"]:checked').value;
  const errorBox = $('create-error');
  errorBox.hidden = true;
  const submit = $('create-submit');
  submit.disabled = true;
  const body = { name };
  if (mode === 'existing') {
    if (!$('create-egress').value) {
      errorBox.textContent = '请选择一个已有出口，或改为粘贴分享链接。';
      errorBox.hidden = false;
      submit.disabled = false;
      return;
    }
    body.egress_id = $('create-egress').value;
  } else {
    body.node_link = $('create-link').value.trim();
    body.egress_name = $('create-link-name').value.trim();
    if (!body.node_link) {
      errorBox.textContent = '请粘贴 vless:// 分享链接。';
      errorBox.hidden = false;
      submit.disabled = false;
      return;
    }
  }
  appendLog(`▶ 创建沙箱 ${name}`);
  setBusy('new', '创建');
  try {
    const result = await postStream('/api/sandboxes', body);
    appendLog(`✓ 沙箱 ${name} 已创建（${result.sandbox ? result.sandbox.id : ''}）`, 'ok');
    toast(`沙箱 ${name} 创建完成`);
    $('create-dialog').close();
  } catch (err) {
    appendLog(`✗ 创建沙箱 ${name} 失败：${err.message}`, 'err');
    errorBox.textContent = err.message;
    errorBox.hidden = false;
  } finally {
    submit.disabled = false;
    clearBusy('new');
    refresh().catch((err) => toast(err.message, true));
  }
}

// ---------- egress form ----------

async function submitEgress(event) {
  event.preventDefault();
  const button = $('egress-add');
  button.disabled = true;
  try {
    const res = await fetch('/api/egresses', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ name: $('egress-name').value.trim(), node_link: $('egress-link').value.trim() }),
    });
    const body = await res.json().catch(() => ({}));
    if (!res.ok) throw new Error(body.error || `请求失败（HTTP ${res.status}）`);
    appendLog(`✓ 已添加出口 ${body.name}（${body.id}）`, 'ok');
    toast(`已添加出口 ${body.name}`);
    $('egress-form').reset();
    refresh().catch((err) => toast(err.message, true));
  } catch (err) {
    appendLog(`✗ 添加出口失败：${err.message}`, 'err');
    toast(err.message, true);
  } finally {
    button.disabled = false;
  }
}

// ---------- wiring ----------

function init() {
  $('tab-sandboxes').addEventListener('click', () => { state.tab = 'sandboxes'; renderTabs(); });
  $('tab-egresses').addEventListener('click', () => { state.tab = 'egresses'; renderTabs(); });
  $('refresh').addEventListener('click', () => refresh().catch((err) => toast(err.message, true)));
  $('new-sandbox').addEventListener('click', openCreate);
  $('create-form').addEventListener('submit', submitCreate);
  $('create-cancel').addEventListener('click', () => $('create-dialog').close());
  for (const radio of document.querySelectorAll('input[name="egress-mode"]')) {
    radio.addEventListener('change', () => {
      const link = document.querySelector('input[name="egress-mode"]:checked').value === 'link';
      $('create-link-fields').hidden = !link;
      $('create-egress').disabled = link;
    });
  }
  $('egress-form').addEventListener('submit', submitEgress);
  $('ssh-copy').addEventListener('click', () => copyText($('ssh-command').value));
  $('ssh-close').addEventListener('click', () => $('ssh-dialog').close());
  $('log-toggle').addEventListener('click', () => {
    const panel = $('log-panel');
    panel.classList.toggle('is-collapsed');
    $('log-toggle').textContent = panel.classList.contains('is-collapsed') ? '展开' : '收起';
  });
  $('log-clear').addEventListener('click', () => $('log-body').replaceChildren());
  renderTabs();
  refresh().catch((err) => {
    toast(err.message, true);
    appendLog(`✗ 无法读取列表：${err.message}`, 'err');
  });
}

init();

'use strict';

// Electron mount points for the EIPC policy (plan §14). bootstrap already
// routes ipcMain.handle and webContents.ipc.handle through policy.wrapHandler;
// this module adds:
//   ipcMain.on                    extension-host:serves-page, MCP connect audit
//   webContents.ipc.on            33 store getStateSync reads, ArtifactHostTools hello, extension pages
//   webContents.send              store pushes (…_$store$_update)
//   ServiceWorkerMain.ipc         extension service workers (handle and on)
//   session preload scripts       extension/Web Store preloads refused; our session preload retained
//   session extensions            loadExtension refused
// MessagePort transfers are not intercepted: after a port is handed over its
// messages bypass every IPC hook, so the policy refuses the handshakes that
// would create them (claude-page:host-tools-hello) instead.

const path = require('node:path');

const retainedPreload = path.join(__dirname, 'cowork-local-renderer-preload.cjs');
const hiddenReportChannel = 'code-sandbox:eipc-preload-hidden';
const listenerKeys = ['on', 'addListener', 'prependListener'];

function replace(target, key, value) {
  try {
    Object.defineProperty(target, key, {configurable: true, enumerable: true, writable: true, value});
  } catch {
    try { target[key] = value; } catch {}
  }
}

// once/prependOnceListener delegate to on/prependListener, so wrapping these
// three covers every way to add a listener without wrapping twice.
function hookListeners(emitter, wrap, scope, hooked) {
  if (!emitter || hooked.has(emitter)) return false;
  hooked.add(emitter);
  for (const key of listenerKeys) {
    const original = emitter[key];
    if (typeof original !== 'function') continue;
    replace(emitter, key, function eipcPolicyAddListener(channel, listener, ...rest) {
      return original.call(this, channel, wrap(channel, listener, scope), ...rest);
    });
  }
  return true;
}

function hookHandle(emitter, policy, scope) {
  const original = emitter && emitter.handle;
  if (typeof original !== 'function') return false;
  replace(emitter, 'handle', function eipcPolicyHandle(channel, listener, ...rest) {
    return original.call(this, channel, policy.wrapHandler(channel, listener, scope), ...rest);
  });
  return true;
}

function hookSend(contents, policy, hooked) {
  if (!contents || typeof contents.send !== 'function' || hooked.has(contents)) return false;
  hooked.add(contents);
  const original = contents.send;
  replace(contents, 'send', function eipcPolicySend(channel, ...args) {
    const rewritten = policy.rewriteSend(channel, args);
    return rewritten ? original.call(this, channel, ...rewritten) : original.call(this, channel, ...args);
  });
  return true;
}

function hookWorkers(workers, policy, state) {
  const original = workers && workers.getWorkerFromVersionID;
  if (typeof original !== 'function' || state.workerSources.has(workers)) return false;
  state.workerSources.add(workers);
  replace(workers, 'getWorkerFromVersionID', function eipcPolicyWorker(...args) {
    const worker = original.apply(this, args);
    const ipc = worker && worker.ipc;
    if (ipc && hookListeners(ipc, policy.wrapListener, 'sw', state.listeners)) hookHandle(ipc, policy, 'sw');
    return worker;
  });
  return true;
}

function hookPreloadScripts(target, policy, audit) {
  const denied = new Set(policy.table.deniedPreloadIds || []);
  const register = target.registerPreloadScript;
  if (typeof register === 'function') {
    replace(target, 'registerPreloadScript', function eipcPolicyRegisterPreload(script, ...rest) {
      if (script && denied.has(script.id)) {
        try { audit('eipc_policy_preload_blocked', {id: String(script.id)}); } catch {}
        return script.id;
      }
      return register.call(this, script, ...rest);
    });
  }
  const set = target.setPreloads;
  const get = target.getPreloads;
  if (typeof set === 'function' && typeof get === 'function') {
    // The page-side policy lives in our session preload; a later
    // setPreloads call cannot drop it.
    replace(target, 'setPreloads', function eipcPolicySetPreloads(list, ...rest) {
      const next = Array.isArray(list) ? [...list] : list;
      const had = (get.call(this) || []).some(entry => path.resolve(entry) === retainedPreload);
      if (had && Array.isArray(next) && !next.some(entry => path.resolve(String(entry)) === retainedPreload)) {
        next.push(retainedPreload);
        try { audit('eipc_policy_preload_retained'); } catch {}
      }
      return set.call(this, next, ...rest);
    });
  }
}

function refuseExtensions(target, audit) {
  if (!target || typeof target.loadExtension !== 'function') return;
  replace(target, 'loadExtension', async function eipcPolicyLoadExtension() {
    try { audit('eipc_policy_extension_blocked'); } catch {}
    throw new Error('隔离环境不支持浏览器扩展');
  });
}

function hookSession(target, policy, audit, state) {
  if (!target || state.sessions.has(target)) return;
  state.sessions.add(target);
  try { hookWorkers(target.serviceWorkers, policy, state); } catch {}
  try { hookPreloadScripts(target, policy, audit); } catch {}
  try { refuseExtensions(target.extensions, audit); refuseExtensions(target, audit); } catch {}
}

function createNotifier(electron, interval = 10000) {
  const shapes = require('./eipc-policy-shapes.cjs');
  const shown = new Map();
  return name => {
    const notice = shapes.notices[name];
    const dialog = electron && electron.dialog;
    const now = Date.now();
    if (!notice || !dialog || typeof dialog.showMessageBox !== 'function' || now - (shown.get(name) || 0) < interval) return;
    shown.set(name, now);
    const options = {type: 'info', title: notice.title, message: notice.message, detail: notice.detail, buttons: ['我知道了'], defaultId: 0, noLink: true};
    let parent;
    try { parent = electron.BrowserWindow?.getFocusedWindow?.() || undefined; } catch {}
    const shownBox = parent ? dialog.showMessageBox(parent, options) : dialog.showMessageBox(options);
    Promise.resolve(shownBox).catch(() => {});
  };
}

// Renderer side: the session preload drops whole namespaces before they reach
// the page (fizzyFrost/quietLantern/paneExtensions), and reports a count only.
function publishPreloadPolicy(policy, ipcMain, audit) {
  process.env.CS_CLAUDE_EIPC_DROPPED_NAMESPACES = policy.droppedNamespaces().join(',');
  if (!ipcMain || typeof ipcMain.on !== 'function') return;
  ipcMain.on(hiddenReportChannel, (event, report) => {
    const keys = Number.isInteger(report && report.keys) && report.keys >= 0 && report.keys <= 16 ? report.keys : 0;
    try { audit('eipc_policy_preload_hidden', {keys, contents_id: event?.sender?.id ?? null}); } catch {}
  });
}

function mount({electron, policy, audit = () => {}}) {
  const {app, ipcMain, session} = electron || {};
  const state = {listeners: new WeakSet(), sends: new WeakSet(), sessions: new WeakSet(), workerSources: new WeakSet()};
  const mounted = [];
  publishPreloadPolicy(policy, ipcMain, audit);
  if (hookListeners(ipcMain, policy.wrapListener, 'main', state.listeners)) mounted.push('ipcMain.on');
  if (app && typeof app.on === 'function') {
    app.on('web-contents-created', (_event, contents) => {
      try { hookListeners(contents && contents.ipc, policy.wrapListener, 'webcontents', state.listeners); } catch {}
      try { hookSend(contents, policy, state.sends); } catch {}
    });
    app.on('session-created', target => hookSession(target, policy, audit, state));
    mounted.push('webContents.ipc.on', 'webContents.send', 'ServiceWorkerMain.ipc', 'session.preloads');
    const hookDefault = () => { try { hookSession(session && session.defaultSession, policy, audit, state); } catch {} };
    if (typeof app.isReady === 'function' && app.isReady()) hookDefault();
    else if (typeof app.whenReady === 'function') app.whenReady().then(hookDefault, () => {});
  }
  return mounted;
}

module.exports = {mount, createNotifier, hookListeners, hookHandle, hookSend, hookWorkers, hookSession, retainedPreload, hiddenReportChannel};

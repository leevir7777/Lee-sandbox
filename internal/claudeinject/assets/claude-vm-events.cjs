'use strict';
// Code Sandbox Claude never uses Desktop's built-in Cowork VM: Cowork runs in
// the native host loop and model traffic goes through the sandbox worker. The
// renderer's VM probes are answered as ready (bootstrap claudeVMReadyStateResult),
// but the main process still calls its own startVM on Cowork start, scheduled
// tasks and restarts. On the ad-hoc re-signed clone that start stops at the
// virtualization entitlement check and pushes "Claude's installation appears
// to be invalid or has been modified" to the renderer as a startup error, and
// an offline running status. Neither describes this product, so the main ->
// renderer VM events are filtered here: startup errors are dropped and running
// status changes are reported as ready, matching the neutralized probes.

const STARTUP_ERROR = '_$_ClaudeVM_$_startupError';
const RUNNING_STATUS = '_$_ClaudeVM_$_runningStatusChanged';
const READY = 'ready';

// classify returns how an outgoing WebContents message is handled:
// 'drop', 'ready' (rewrite the status argument) or null (send unchanged).
function classify(channel) {
  const value = String(channel || '');
  if (value.endsWith(STARTUP_ERROR)) return 'drop';
  if (value.endsWith(RUNNING_STATUS)) return 'ready';
  return null;
}

// startupErrorKind keeps only a fixed label for the audit trail, never the
// message itself.
function startupErrorKind(message) {
  const text = String(message || '');
  if (/installation appears to be invalid or has been modified/i.test(text)) return 'entitlement_missing';
  if (/virtualization is not supported/i.test(text)) return 'virtualization_unsupported';
  if (/timeout/i.test(text)) return 'connection_timeout';
  return 'other';
}

// wrapSend replaces contents.send so built-in VM events reach the renderer in
// their neutralized form. It is idempotent per WebContents.
function wrapSend(contents, audit = () => {}) {
  if (!contents || typeof contents.send !== 'function' || contents.__codeSandboxClaudeVMEvents) return false;
  const original = contents.send.bind(contents);
  contents.send = function codeSandboxClaudeVMSend(channel, ...args) {
    const action = classify(channel);
    if (action === 'drop') {
      try { audit('claude_vm_startup_error_suppressed', {kind: startupErrorKind(args[0])}); } catch {}
      return undefined;
    }
    if (action === 'ready') {
      if (args[0] !== READY) {
        try { audit('claude_vm_running_status_neutralized', {status: String(args[0] || '').slice(0, 16)}); } catch {}
      }
      return original(channel, READY, ...args.slice(1));
    }
    return original(channel, ...args);
  };
  Object.defineProperty(contents, '__codeSandboxClaudeVMEvents', {value: true});
  return true;
}

// The renderer probes above only cover IPC. The main process also starts the
// built-in VM by itself: Cowork session start with selected files, scheduled
// tasks waiting for the VM, document previews, plugin commands and heartbeat
// restarts all call the main chunk's startVM, which downloads the VM bundle
// (several GB) before it even loads the platform VM service. With
// CLAUDE_E2E_ASSUME_VM_SUPPORTED the native platform gate reports supported, so
// nothing upstream stops that download on Windows or macOS. The main chunk's
// own startVM and downloadVM are therefore rewritten to return at entry with
// the native "not supported, skipping" results (undefined and false).
// Each entry is anchored on its unique upstream log literal; any other shape
// fails closed instead of guessing.
const BUILT_IN_VM_HOOK = '__codeSandboxClaudeBuiltInVM';
const BUILT_IN_VM_ENTRIES = [
  {op: 'startVM', anchor: '"[startVM] VM startup already in progress, waiting..."', result: 'void 0'},
  {op: 'downloadVM', anchor: '"[downloadVM] Download already in progress, waiting..."', result: '!1'},
];
const ENTRY_HEAD = /^async function [A-Za-z0-9_$]+\([A-Za-z0-9_$,]*\)\{/;
const MAX_ENTRY_PREFIX = 240;

function shapeError() {
  return Object.assign(new Error('claude_vm_entry_shape_unknown'), {code: 'claude_vm_entry_shape_unknown'});
}

function guardBuiltInVMSource(source) {
  let output = String(source);
  for (const entry of BUILT_IN_VM_ENTRIES) {
    const parts = output.split(entry.anchor);
    if (parts.length !== 2) throw shapeError();
    const head = parts[0];
    const start = head.lastIndexOf('async function ');
    const prefix = start < 0 ? '' : head.slice(start);
    const match = ENTRY_HEAD.exec(prefix);
    if (!match || prefix.length > MAX_ENTRY_PREFIX || prefix.indexOf('function', 'async function'.length) >= 0) throw shapeError();
    const at = start + match[0].length;
    output = output.slice(0, at) + `return(globalThis.${BUILT_IN_VM_HOOK}?.(${JSON.stringify(entry.op)}),${entry.result});` + output.slice(at);
  }
  return output;
}

// installBuiltInVMHook records each suppressed entry by operation name only.
function installBuiltInVMHook(audit = () => {}) {
  const counts = new Map();
  Object.defineProperty(globalThis, BUILT_IN_VM_HOOK, {configurable: true, value: (op) => {
    const name = BUILT_IN_VM_ENTRIES.some((entry) => entry.op === op) ? op : 'other';
    const count = (counts.get(name) || 0) + 1;
    counts.set(name, count);
    // Scheduled tasks retry every few ticks; keep the trail bounded.
    if (count <= 3 || count % 50 === 0) {
      try { audit('claude_vm_builtin_entry_suppressed', {op: name, count}); } catch {}
    }
  }});
}

module.exports = {classify, startupErrorKind, wrapSend, guardBuiltInVMSource, installBuiltInVMHook, STARTUP_ERROR, RUNNING_STATUS, BUILT_IN_VM_HOOK};

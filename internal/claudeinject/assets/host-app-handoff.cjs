'use strict';
// Office and Claude hand-offs to apps outside the isolated Desktop (plan
// high-risk H30). shell.openExternal already allows only http(s)/mailto
// (login-guide.cjs); this module covers the two other ways the main process
// gives work to another app:
//
// 1. shell.openPath of an Office document (Excel/Word/PowerPoint, where the
//    Claude add-in runs under the person's own account) or of a document type
//    the official Claude app owns (.dxt/.mcpb/.skill, which would open in the
//    official Claude, not this one). Upstream already asks the person before
//    it opens any other file, so every other path keeps working.
// 2. osascript scripts that address another application (`tell application`,
//    JXA `Application(...)`): the Office add-in task-pane click and the Chrome
//    restart. Scripts that only read this process (osEntryPoints' getenv) pass.
//
// Audits carry the file extension and a fixed kind, never a path or script.

const path = require('node:path');

const OFFICE_EXTENSIONS = new Set(['.doc', '.docx', '.docm', '.dot', '.dotx', '.dotm', '.xls', '.xlsx', '.xlsm', '.xlsb', '.xlt', '.xltx', '.xltm',
  '.ppt', '.pptx', '.pptm', '.pot', '.potx', '.potm', '.pps', '.ppsx', '.ppsm']);
// CFBundleDocumentTypes of the official Claude.app (18.35363.2) that it owns.
const CLAUDE_DOCUMENT_EXTENSIONS = new Set(['.dxt', '.mcpb', '.skill']);
const OPEN_PATH_REFUSED = '隔离版 Claude 不会把这个文件交给其他应用打开';

function extensionOf(target) {
  const value = String(target || '').replaceAll('\\', '/').replace(/\/+$/, '');
  return path.posix.extname(value).toLowerCase();
}

// openPathRefusal returns {kind, ext} when the path must not leave Claude.
function openPathRefusal(target) {
  const ext = extensionOf(target);
  if (OFFICE_EXTENSIONS.has(ext)) return {kind: 'office_document', ext};
  if (CLAUDE_DOCUMENT_EXTENSIONS.has(ext)) return {kind: 'claude_document', ext};
  return null;
}

const OTHER_APP_SCRIPT = /\btell\s+application\b|\bApplication\s*\(|\bdo\s+shell\s+script\b/i;
function isOsascript(command) {
  const base = path.posix.basename(String(command || '').replaceAll('\\', '/')).toLowerCase();
  return base === 'osascript';
}
// osascriptRefusal: argv form (spawn/execFile) or a whole shell command (exec).
function osascriptRefusal(command, args) {
  if (Array.isArray(args)) {
    if (!isOsascript(command)) return null;
    return OTHER_APP_SCRIPT.test(args.map(String).join('\n')) ? 'other_application' : null;
  }
  const text = String(command || '');
  if (!/(^|[\s;&|/(])osascript(\s|$)/.test(text)) return null;
  return OTHER_APP_SCRIPT.test(text) ? 'other_application' : null;
}

function refusedScriptError() {
  const error = new Error('隔离版 Claude 不会通过脚本控制本机的其他应用');
  error.code = 'CODE_SANDBOX_HOST_APP_HANDOFF_REFUSED';
  return error;
}

function installOpenPathGuard({shell, replaceFunction, audit}) {
  if (!shell || typeof shell.openPath !== 'function') return false;
  const openPath = shell.openPath.bind(shell);
  replaceFunction(shell, 'openPath', async function guardedOpenPath(target) {
    const refusal = openPathRefusal(target);
    if (!refusal) return openPath(target);
    try { audit('host_open_path_refused', refusal); } catch {}
    // Electron resolves openPath with an error message instead of rejecting.
    return OPEN_PATH_REFUSED;
  });
  return true;
}

function installOsascriptGuard({childProcess, replaceFunction, audit}) {
  const refuse = (command, args) => {
    const reason = osascriptRefusal(command, args);
    if (!reason) return;
    try { audit('host_app_script_refused', {kind: 'osascript', reason}); } catch {}
    throw refusedScriptError();
  };
  for (const method of ['spawn', 'spawnSync', 'execFile', 'execFileSync']) {
    const original = childProcess[method];
    if (typeof original !== 'function') continue;
    replaceFunction(childProcess, method, function guardedHostApp(command, args, ...rest) {
      refuse(command, Array.isArray(args) ? args : []);
      return original.call(this, command, args, ...rest);
    });
  }
  for (const method of ['exec', 'execSync']) {
    const original = childProcess[method];
    if (typeof original !== 'function') continue;
    replaceFunction(childProcess, method, function guardedHostAppShell(command, ...rest) {
      refuse(command, null);
      return original.call(this, command, ...rest);
    });
  }
}

function install({shell, childProcess, replaceFunction, audit = () => {}}) {
  const openPath = installOpenPathGuard({shell, replaceFunction, audit});
  if (childProcess) installOsascriptGuard({childProcess, replaceFunction, audit});
  try { audit('host_app_handoff_guarded', {open_path: openPath, osascript: !!childProcess}); } catch {}
}

module.exports = {OFFICE_EXTENSIONS, CLAUDE_DOCUMENT_EXTENSIONS, OPEN_PATH_REFUSED, openPathRefusal, osascriptRefusal, install};

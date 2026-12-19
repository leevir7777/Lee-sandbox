'use strict';

// Installed beside app.asar and required before its upstream main entry.
// Finder, login items, taskbar and direct EXE launches have no managed owner.
const {app, dialog} = require('electron');
const fs = require('node:fs');
const path = require('node:path');
const warning = '只能从 Code Sandbox 中打开此隔离应用。绕过 Code Sandbox 启动会导致环境泄露，隔离与伪装失效。请关闭此窗口，返回 Code Sandbox 启动。';
function rejectLaunch() {
  try { dialog.showErrorBox('请从 Code Sandbox 打开', warning); }
  finally { app.exit(78); }
  throw new Error('Managed launch rejected');
}
const owner = Number(process.env.CS_CLAUDE_OWNER_PID);
if (!Number.isSafeInteger(owner) || owner <= 1 || owner !== process.ppid) rejectLaunch();
const bootstrapPath = process.env.CS_C;
const profilePath = process.env.CS_CLAUDE_PROFILE;
if (!bootstrapPath || !profilePath || !path.isAbsolute(bootstrapPath) || !path.isAbsolute(profilePath)) rejectLaunch();
let profile = null;
try {
  profile = JSON.parse(fs.readFileSync(profilePath, 'utf8'));
  if (!profile.launch_id || !profile.proxy_url || !profile.desktop_contract || !profile.split_sdk) rejectLaunch();
  process.kill(owner, 0);
} catch { rejectLaunch(); }
// On Windows the owner pipe (fd 0) first carries the split SDK worker grant
// frame, which the bootstrap reads synchronously while it loads. Start the
// liveness reader only afterwards so it can never consume that frame.
// A bootstrap that cannot load installs no isolation, so Desktop must not run.
// Exit code 79 is the bootstrap's own fatal exit; Code Sandbox shows the error.
try {
  require(bootstrapPath);
} catch (error) {
  if (!(error && error.codeSandboxBootstrapFatal)) {
    try {
      fs.appendFileSync(profile.audit_log, JSON.stringify({at: new Date().toISOString(), event: 'bootstrap_fatal', launch_id: profile.launch_id,
        step: 'load', message: String(error && error.message || error).slice(0, 300)}) + '\n', {mode: 0o600});
    } catch {}
  }
  app.exit(79);
  throw error;
}
// Owner-channel failure is not a user Quit. Keep the existing window and
// credentials; backend requests will report unavailable until service recovery.
// Node's stdio pipe uses libuv polling. An fs stream can leave a blocking
// read on its worker pool while Electron waits for Node cleanup.
const ownerPipe = process.stdin;
let disconnected = false;
function retainWithOwnerUnavailable(reason) {
  if (disconnected) return;
  disconnected = true;
  process.emit('code-sandbox-owner-disconnected', reason);
}
const ownerPipeKind = String(ownerPipe && ownerPipe.constructor && ownerPipe.constructor.name || 'unknown');
ownerPipe.on('end', () => retainWithOwnerUnavailable('end:' + ownerPipeKind));
ownerPipe.on('error', (error) => retainWithOwnerUnavailable('error:' + ownerPipeKind + ':' + String(error && (error.code || error.message) || 'unknown')));
process.once('code-sandbox-native-quit-released', () => {
  // Explicit Quit can release this local read after a failed checkpoint.
  // The parent retains ownership until it proves process and writer exit.
  disconnected = true;
  ownerPipe.destroy();
});
ownerPipe.resume();

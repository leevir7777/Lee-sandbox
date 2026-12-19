'use strict';

// Loaded before the upstream Claude Desktop main bundle by the patched ASAR.
// Keep this bootstrap dependency-free: it executes inside Claude's Electron
// runtime and deliberately leaves the upstream preload/EIPC surface intact.
const fs = require('node:fs');
const path = require('node:path');
const os = require('node:os');

const profilePath = process.env.CS_CLAUDE_PROFILE;
if (!profilePath) throw new Error('CS_CLAUDE_PROFILE is required');
const profile = JSON.parse(fs.readFileSync(profilePath, 'utf8'));
const auditPath = profile.audit_log;
// Desktop has one execution path: Code and Cowork tools run on this computer
// through the split SDK while model requests go to the sandbox worker.
if (!profile.split_sdk) throw new Error('split SDK configuration is required');
const splitSDKHook = require(path.join(path.dirname(path.resolve(profilePath)), 'split-sdk.cjs')).installDesktopSplit({config: profile.split_sdk, spawn: require('node:child_process').spawn, audit: (event, details) => audit(event, details), trackChild: (child, drain) => {
      // Keep native Node exit proof in the existing Desktop writer owner.
      // Signals map only in this private receipt view; SDK sees its real event.
      const code = (value, signal) => Number.isInteger(value) ? value : signal && Number.isInteger(os.constants.signals[signal]) ? 128 + os.constants.signals[signal] : null;
      const handle = {get exitCode() { return code(child.exitCode, child.signalCode); }, once(event, listener) {
        child.once(event, (value, signal) => listener(code(value, signal))); return handle;
      }};
      desktopLifecycle.spawn(() => handle, 'sdk', (value, exit) => value === handle && Number.isInteger(exit) && handle.exitCode === exit, drain);
    }});
const desktopPrompts = require(path.join(path.dirname(path.resolve(profilePath)), 'desktop-prompts.cjs'));
// Present only while the sandbox belongs to a Claude session group.
const sessionGroupCatalog = typeof profile.session_group_catalog === 'string' && profile.session_group_catalog
  ? require(path.join(path.dirname(path.resolve(profilePath)), 'session-group-catalog.cjs')) : null;
const sessionGroupSidebar = sessionGroupCatalog && require(path.join(path.dirname(path.resolve(profilePath)), 'session-group-sidebar.cjs'))
  .createSidebarSync({userData: profile.user_data_dir, catalog: profile.session_group_catalog, audit});
delete process.env.CS_CLAUDE_GROUP_SIDEBAR_ENABLED;
if (sessionGroupSidebar) process.env.CS_CLAUDE_GROUP_SIDEBAR_ENABLED = '1';
delete process.env.CS_CLAUDE_GROUP_SIDEBAR_SEED_B64;
const sessionGroupSidebarSeed = sessionGroupSidebar && sessionGroupSidebar.prepare();
if (sessionGroupSidebarSeed) {
  process.env.CS_CLAUDE_GROUP_SIDEBAR_SEED_B64 = Buffer.from(JSON.stringify({...sessionGroupSidebarSeed, launch:profile.launch_id})).toString('base64');
}
const desktopPermissions = require(path.join(path.dirname(path.resolve(profilePath)), 'desktop-permissions.cjs'));
const claudeVMEvents = require(path.join(path.dirname(path.resolve(profilePath)), 'claude-vm-events.cjs'));
claudeVMEvents.installBuiltInVMHook(audit);
function desktopPermissionHandler(channel, listener) {
  return desktopPermissions.wrapHandler(channel, listener, {
    initializeThinkingView: async sessionId => {
      // Use the original Desktop view dispatcher, scoped to this attested app.
      // No UI clicking, model prompt, reasoning-budget change or stdout filter.
      const root = path.join(app.getAppPath(), '.vite', 'build') + path.sep;
      const owner = Object.values(require.cache).find(module => module.filename?.startsWith(root) &&
        typeof module.exports?.requestSessionView === 'function' && typeof module.exports?.completeSessionViewRequest === 'function');
      if (!owner) throw new Error('Native Desktop transcript view dispatcher unavailable');
      const layout = await owner.exports.requestSessionView({sessionId, op: 'get_layout'});
      if (layout?.transcriptView === 'thinking' || layout?.transcriptView === 'verbose') return;
      const result = await owner.exports.requestSessionView({sessionId, op: 'set_transcript_view', transcriptView: 'thinking'});
      if (result?.transcriptView !== 'thinking') throw new Error('Native Desktop thinking view was not acknowledged');
      audit('desktop_thinking_view_initialized');
    },
    readPreferences: () => {
      try { return JSON.parse(fs.readFileSync(path.join(app.getPath('userData'), 'claude_desktop_config.json'), 'utf8')).preferences || {}; }
      catch { return null; }
    },
  });
}

let managedDesktopAccountAPI = null;

function audit(event, details = {}) {
  try {
    fs.mkdirSync(path.dirname(auditPath), {recursive: true, mode: 0o700});
    fs.appendFileSync(auditPath, `${JSON.stringify({at: new Date().toISOString(), event, launch_id: profile.launch_id, ...details})}\n`, {mode: 0o600});
  } catch {}
}

// BEGIN CODE_SANDBOX_BOOTSTRAP_FATAL
// A containment step that did not install ends Desktop with exit code 79 (78 is
// the launch guard's refusal) instead of running without it. Code Sandbox shows
// the user-facing error and ends the process tree; no dialog is shown here.
function fatal(step, error) {
  audit('bootstrap_fatal', {step, message: String(error && error.message || error).slice(0, 300)});
  const failure = new Error('isolation bootstrap aborted: ' + step);
  failure.codeSandboxBootstrapFatal = true;
  try { require('electron').app.exit(79); } catch { process.exit(79); }
  throw failure;
}
// END CODE_SANDBOX_BOOTSTRAP_FATAL

audit('bootstrap_entered', {launch_id: profile.launch_id});

// BEGIN CODE_SANDBOX_NATIVE_HOST_COMPUTER
// Keep Anthropic's actual computer-use server and native executor. Only the
// location filters change in our private, attested Desktop process. Code
// tools run on this computer through the split SDK host.
// User settings, account gates, OS permissions and session grants stay intact.
function transformManagedHostComputerSource(source, contract) {
  const crypto = require('node:crypto');
  if (!contract || crypto.createHash('sha256').update(source).digest('hex') !== contract.sha256) {
    throw new Error('Native host computer module hash mismatch');
  }
  const gates = contract.preserve_native_gates === true ? [] : [[contract.allowlist_before, contract.allowlist_after], [contract.gate_before, contract.gate_after]];
  if (contract.preserve_native_gates === true &&
      (contract.allowlist_before || contract.allowlist_after || contract.gate_before || contract.gate_after ||
       !source.includes('cliUntrusted(e){') || !source.includes('&&!e.cliUntrusted'))) {
    throw new Error('Native host trust gate contract changed');
  }
  if (contract.browser_gate_before || contract.browser_gate_after) gates.push([contract.browser_gate_before, contract.browser_gate_after]);
  for (const [before, after] of gates) {
    if (!before || !after || source.split(before).length !== 2) throw new Error('Native host computer gate contract changed');
    source = source.replace(before, after);
  }
  return source;
}
// Upstream Cowork prompts describe Anthropic's Linux VM: a workspace bash tool,
// `/sessions/<id>/mnt/...` path tables and sandbox-only scratch space. Bash and
// file tools run on this computer, so the versioned contract replaces exactly
// those sections of the attested prompt builder. Anchors are verified when the
// patched Desktop is built; drift here fails before compilation.
function transformManagedCoworkPromptSource(original, source, contract) {
  const crypto = require('node:crypto');
  if (!contract || crypto.createHash('sha256').update(original).digest('hex') !== contract.sha256) {
    throw new Error('Cowork prompt module hash mismatch');
  }
  if (!Array.isArray(contract.patches) || contract.patches.length === 0) throw new Error('Cowork prompt contract changed');
  for (const patch of contract.patches) {
    if (!patch || !patch.before || typeof patch.after !== 'string' || source.split(patch.before).length !== 2) {
      throw new Error('Cowork prompt contract changed');
    }
    source = source.replace(patch.before, () => patch.after);
  }
  return source;
}
function installManagedHostComputerLoader() {
  const contract = profile.desktop_contract && profile.desktop_contract.host_computer;
  if (!contract || !/^\.vite\/build\/[^/]+\.js$/.test(contract.chunk || '')) {
    throw new Error('Native host computer contract missing');
  }
  const prompt = profile.desktop_contract.cowork_prompt;
  if (!prompt || !/^\.vite\/build\/[^/]+\.js$/.test(prompt.chunk || '')) {
    throw new Error('Cowork prompt contract missing');
  }
  const Module = require('node:module');
  const original = Module._extensions['.js'];
  Module._extensions['.js'] = function (module, filename) {
    const normalized = String(filename).replaceAll('\\', '/');
    const computer = normalized.endsWith('/app.asar/' + contract.chunk);
    const cowork = normalized.endsWith('/app.asar/' + prompt.chunk);
    if (!computer && !cowork) return original(module, filename);
    const upstream = fs.readFileSync(filename, 'utf8');
    let source = computer ? transformManagedHostComputerSource(upstream, contract) : upstream;
    if (cowork) source = transformManagedCoworkPromptSource(upstream, source, prompt);
    module._compile(source, filename);
    if (computer) audit('native_host_computer_adapter_loaded', {target: 'host', native_handler: true});
    if (cowork) audit('cowork_local_prompt_loaded', {patches: prompt.patches.length});
  };
}
installManagedHostComputerLoader();
// END CODE_SANDBOX_NATIVE_HOST_COMPUTER

// BEGIN CODE_SANDBOX_DESKTOP_LIFECYCLE
const desktopLifecycleModule = require(path.join(path.dirname(path.resolve(profilePath)), 'desktop-lifecycle.cjs'));
const desktopLifecycle = new desktopLifecycleModule.DesktopLifecycle({owner:profile.owner,platform:profile.host_platform,flush:async()=>{await splitSDKHook.close();}});
if (profile.lifecycle_control) desktopLifecycleModule.startChannel(desktopLifecycle, profile.lifecycle_control);
process.on('code-sandbox-owner-disconnected', (reason) => {
  // Kept separate from host containment fences: the authenticated lifecycle
  // channel lifts it once the same owner answers again (BUG-20260927-08).
  desktopLifecycle.ownerChannelFenced = true;
  desktopLifecycle.unknown.add('owner_pipe_lost');
  audit('desktop_owner_unavailable', {launch_id: profile.launch_id, reason: typeof reason === 'string' ? reason.slice(0, 64) : 'unknown'});
});
function installDesktopLifecycleLoader() {
 const Module=require('node:module'), original=Module._extensions['.js'];
 const contract=profile.desktop_contract||{};
 Module._extensions['.js']=function(module,filename){
  const name=String(filename).replaceAll('\\','/');
  const kind=name.endsWith('/app.asar/'+contract.code_session_chunk)?'code':name.endsWith('/app.asar/'+contract.transcript_chunk)?'cowork':name.endsWith('/app.asar/'+contract.main_chunk)?'main':null;
  if(kind)desktopLifecycle.attest(fs.readFileSync(filename,'utf8'),kind);
  if(kind==='main'){
   const source=claudeVMEvents.guardBuiltInVMSource(desktopLifecycleModule.guardNativeOSEntrySource(desktopLifecycle,fs.readFileSync(filename,'utf8'),{guardQuit:!!profile.lifecycle_control}));
   return module._compile(splitSDKHook.transform(source,filename),filename);
  }
  return original(module,filename);
 };
}
installDesktopLifecycleLoader();
function registerDesktopLifecycle(exports,request){
 const contract=profile.desktop_contract||{},name=path.basename(String(request||''));
 const kind=name===path.basename(contract.code_session_chunk||'')?'code':name===path.basename(contract.transcript_chunk||'')?'cowork':name===path.basename(contract.main_chunk||'')?'main':null;
 return kind?desktopLifecycle.register(exports,kind):exports;
}
// END CODE_SANDBOX_DESKTOP_LIFECYCLE

// BEGIN CODE_SANDBOX_DESKTOP_CHUNK_LOADER
// Attest the exact Code session and Cowork (transcript) chunks, then apply the
// split SDK source adapter on the attested original bytes. Every module the
// split SDK lists in sourceChunks() must pass through the adapter: together
// they register Desktop's native Cowork spawn and query options with the split
// SDK. Without them every Cowork query fails (261130-j43; the branch was lost
// with the retained-history removal in a86e7a401). Since 18.35363.2 the native
// spawn factory sits in a shared module that is neither the Code nor the
// transcript chunk, so the list comes from the split SDK, not the Go contract.
function installManagedChunkLoader() {
  const contract = profile.desktop_contract || {};
  if (!/^\.vite\/build\/[^/]+\.js$/.test(contract.code_session_chunk || '') || !/^[a-f0-9]{64}$/.test(contract.code_session_chunk_sha256 || '')) throw new Error('Code session module contract missing');
  const coworkChunk = /^\.vite\/build\/[^/]+\.js$/.test(contract.transcript_chunk || '') ? contract.transcript_chunk : '';
  if (typeof splitSDKHook.sourceChunks !== 'function') throw new Error('split SDK source module list missing');
  // Main keeps its lifecycle loader (VM and OS entry guards run first).
  const splitChunks = splitSDKHook.sourceChunks().map(({chunk}) => String(chunk))
    .filter(chunk => /^\.vite\/build\/[^/]+\.js$/.test(chunk) && chunk !== contract.main_chunk);
  // Contracts that also list these modules (split_sdk_chunks) must agree.
  if (Array.isArray(contract.split_sdk_chunks)) {
    const pinned = contract.split_sdk_chunks.map(entry => String(entry && entry.chunk || ''))
      .filter(chunk => chunk !== contract.main_chunk && chunk !== contract.code_session_chunk);
    if (pinned.length !== splitChunks.length || pinned.some(chunk => !splitChunks.includes(chunk))) throw new Error('split SDK source modules differ from the Desktop contract');
  }
  const Module = require('node:module');
  const original = Module._extensions['.js'];
  Module._extensions['.js'] = function(module, filename) {
    const normalized = String(filename).replaceAll('\\', '/');
    const kind = normalized.endsWith('/app.asar/' + contract.code_session_chunk) ? 'code'
      : coworkChunk && normalized.endsWith('/app.asar/' + coworkChunk) ? 'cowork' : null;
    const split = splitChunks.some(chunk => normalized.endsWith('/app.asar/' + chunk));
    if (!kind && !split) return original(module, filename);
    const source = fs.readFileSync(filename, 'utf8');
    if (kind) desktopLifecycle.attest(source, kind);
    module._compile(splitSDKHook.transform(source, filename), filename);
  };
}
installManagedChunkLoader();
// The current upstream preloader installs its bytecode-cache loader after our
// early network/persona bootstrap. Reinstall exact-source adapters immediately
// before its first main import; network protection remains active throughout.
// 4.23118.1 calls __csb() from index.pre.js; since 18.35363.2 index.pre.js is
// left byte-identical (its V8 code cache stays valid) and the Module._load
// wrapper below calls it when index.pre.js requires ./index.js. Both may run.
Object.defineProperty(globalThis, '__csb', {value: (() => {
  let installed = false;
  return () => {
    if (installed) return;
    installed = true;
    installManagedHostComputerLoader();
    installDesktopLifecycleLoader();
    installManagedChunkLoader();
    applyLateSwitches();
    audit('native_module_hooks_refreshed');
  };
})()});
// END CODE_SANDBOX_DESKTOP_CHUNK_LOADER

process.once('uncaughtExceptionMonitor', (error) => {
  audit('bootstrap_uncaught', {launch_id: profile.launch_id, message: String(error && error.stack || error)});
});

// The ad-hoc re-signed clone lacks the virtualization entitlement, so the
// native probe would gate Cowork as unsupported even though Cowork runs on
// this computer through the split SDK. Claude reads CLAUDE_E2E_ASSUME_VM_SUPPORTED
// (set by the launcher) only when this upstream switch is enabled.
globalThis.isDeveloperApprovedE2eTestHooksEnabled = true;
audit('e2e_test_hooks_enabled', {launch_id: profile.launch_id});

function replaceFunction(target, key, replacement) {
  try {
    Object.defineProperty(target, key, {configurable: true, enumerable: true, writable: true, value: replacement});
  } catch {
    try { target[key] = replacement; } catch {}
  }
}

try {
  const Module = require('node:module');
  const originalLoad = Module._load;
  const desktopMainChunk = String(profile.desktop_contract && profile.desktop_contract.main_chunk || '');
  // The split SDK owns Code execution. Only account instructions are added to
  // the native start options; tools still run through the local SDK host.
  const wrapSessionManager = (exports, resolved) => {
    // Code scheduled tasks live in the same account catalog folder but are
    // saved by a manager in a shared Desktop chunk under a minified export.
    if (String(resolved || '').replaceAll('\\', '/').includes('/app.asar/.vite/build/') && sessionGroupCatalog) {
      sessionGroupCatalog.installScheduledTaskStorageFromExports(exports, {catalog: profile.session_group_catalog, userData: profile.user_data_dir}, audit);
    }
    const manager = exports && exports.claudeCodeSessionManager;
    if (manager && !manager.__codeSandboxSplitSDK && typeof manager.startSession === 'function') {
      const original = manager.startSession;
      replaceFunction(manager, 'startSession', async function (options, ...rest) {
        await splitSDKHook.prepare();
        const prepared = desktopPrompts.accountIdentity(this)
          ? await desktopPrompts.accountOptions(this, options, managedDesktopAccountAPI, audit)
          : desktopPrompts.withoutAccountInstructions(options);
        desktopPrompts.assertAccountIdentity(this, prepared);
        return original.call(this, prepared, ...rest);
      });
      Object.defineProperty(manager, '__codeSandboxSplitSDK', {value: true});
      audit('session_manager_hook_installed', {launch_id: profile.launch_id});
    }
    if (manager && sessionGroupCatalog) {
      sessionGroupCatalog.installSessionGroupCatalog(manager, {catalog: profile.session_group_catalog, userData: profile.user_data_dir}, audit);
    }
    return exports;
  };
  const upstreamPreloader = /[\\/]app\.asar[\\/]\.vite[\\/]build[\\/]index\.pre\.js$/;
  replaceFunction(Module, '_load', function (request, parent, isMain) {
    // Same moment as the `__csb(),` 4.23118.1 carries before require("./index.js").
    if (request === './index.js' && upstreamPreloader.test(String(parent?.filename || ''))) globalThis.__csb();
    const originalExports = originalLoad.apply(this, arguments);
    const resolved = Module._resolveFilename(request, parent);
    // A circular require can expose the singleton before its native constructor
    // and our attested suffix have run. The outer completed _load decorates it;
    // touching partial exports here would reject valid current Desktop modules.
    const loaded = Module._cache[resolved]?.loaded !== false;
    const raw = splitSDKHook.observe(originalExports, resolved, loaded);
    if (!loaded) return raw;
    if (String(resolved).replaceAll('\\', '/').endsWith('/app.asar/' + desktopMainChunk)) {
      const account = profile.desktop_contract && profile.desktop_contract.account_api;
      if (account && raw && [account.fetch_export, account.origin_export, account.expected_account_export, account.mode_export].every(key => key && typeof raw[key] === 'function')) {
        managedDesktopAccountAPI = {fetch: raw[account.fetch_export], origin: raw[account.origin_export], expectedAccount: raw[account.expected_account_export], localProfile: () => raw[account.mode_export]().type === '3p'};
      }
    }
    try {
      return registerDesktopLifecycle(wrapSessionManager(raw, resolved), request);
    } catch (error) {
      audit('bootstrap_module_contract_failed', {request: path.basename(String(request || '')), message: String(error && error.message || error)});
      throw error;
    }
  });
  audit('desktop_module_hooks_installed', {launch_id: profile.launch_id});
} catch (error) {
  // Without the Module._load wrapper __csb() never runs on 18.x: no late DNS or
  // keychain switches and no session hooks. Never continue without it.
  audit('desktop_module_hooks_failed', {message: String(error && error.message || error)});
  fatal('module_hooks', error);
}


// Main-process system reads use the persona's identifiers; machine values (OS
// version, CPU, memory) stay real, as Claude Code and crash reports see them
// (plan §12 P3).
// os.uptime is replaced in identity-surface.cjs.
replaceFunction(os, 'hostname', () => profile.hostname);
replaceFunction(os, 'homedir', () => profile.home_dir);
replaceFunction(os, 'tmpdir', () => profile.temp_dir);
replaceFunction(os, 'userInfo', () => profile.host_platform === 'windows'
  ? {username: 'workspace', uid: -1, gid: -1, shell: null, homedir: profile.home_dir}
  : {username: 'workspace', uid: 501, gid: 20, shell: '/bin/zsh', homedir: profile.home_dir});
replaceFunction(os, 'networkInterfaces', () => ({[profile.host_platform === 'windows' ? 'Loopback Pseudo-Interface 1' : 'lo0']: [
  {address: '127.0.0.1', netmask: '255.0.0.0', family: 'IPv4', mac: '00:00:00:00:00:00', internal: true, cidr: '127.0.0.1/8'},
  {address: '::1', netmask: 'ffff:ffff:ffff:ffff:ffff:ffff:ffff:ffff', family: 'IPv6', mac: '00:00:00:00:00:00', internal: true, cidr: '::1/128', scopeid: 0},
]}));
audit('bootstrap_os_patched', {launch_id: profile.launch_id});

// A local Claude Code CLI is never an allowed path: it would send identity
// requests from this computer. The split SDK host is started by the captured
// native spawn above and is not subject to this guard.
const childProcess = require('node:child_process');
// The sidecar's own bundle (…/Claude 隔离环境.app/Contents/…) ships helper
// executables whose paths lowercase-match the naive `claude` guard below (e.g.
// Contents/Helpers/disclaimer). Those are first-party components, not a host
// Claude Code degradation path, so they must never trip the guard. Derive the
// bundle contents root from the running executable and exempt anything inside.
const ownBundleContents = (() => {
  try {
    const exe = String(process.execPath || '').replaceAll('\\', '/');
    const marker = '/Contents/MacOS/';
    const index = exe.indexOf(marker);
    if (index > 0) return exe.slice(0, index + '/Contents'.length).toLowerCase();
  } catch {}
  return '';
})();
function isOwnBundlePath(executable) {
  const value = String(executable || '').replaceAll('\\', '/').toLowerCase();
  return ownBundleContents !== '' && value.startsWith(ownBundleContents + '/');
}
function commandText(command, args) {
  return [command, ...(Array.isArray(args) ? args : [])].filter(Boolean).join(' ');
}
function executableBase(command) {
  const base = path.posix.basename(String(command || '').replaceAll('\\', '/')).toLowerCase();
  return profile.host_platform === 'windows' && base.endsWith('.exe') ? base.slice(0, -4) : base;
}
function isClaudeCodeCommand(command, args) {
  if (isOwnBundlePath(command)) return false;
  const value = commandText(command, args).toLowerCase().replaceAll('\\\\', '/');
  const executable = String(command || '').toLowerCase().replaceAll('\\\\', '/');
  const base = path.posix.basename(executable);
  return base === 'claude' ||
    value.includes('/claude/versions/') ||
    value.includes('/claude-code/') ||
    value.includes('claude-code-linux-') ||
    /(^|[\s;&|])claude(?:\s|$)/.test(value);
}
function blockedSpawn(command, args) {
  if (profile.block_host_processes) {
    audit('host_process_blocked', {command: String(command || '')});
    const error = new Error('Host process execution is disabled in the isolated Windows sidecar');
    error.code = 'CODE_SANDBOX_HOST_PROCESS_BLOCKED';
    throw error;
  }
  if (!isClaudeCodeCommand(command, args)) return;
  audit('host_claude_code_blocked', {command: String(command || '')});
  const error = new Error('Host Claude Code execution is disabled in the isolated Desktop');
  error.code = 'CODE_SANDBOX_HOST_CLAUDE_BLOCKED';
  throw error;
}
// Desktop also starts what it believes is Claude Code by itself, for example
// the Remote Control tool host (`--attach-serve`) with this account's real
// OAuth token in its environment. For the split host such a launch must carry
// no real credentials, no refused mode, and stdin token pushes are scrubbed
// (BUG-20261206-60). The split SDK service applies the same rules to the
// sessions it starts with the native spawn.
const splitHostCredentialGuard = require(path.join(path.dirname(path.resolve(profilePath)), 'split-sdk.cjs'));
function isSplitHostCommand(command) {
  const host = profile.split_sdk && profile.split_sdk.hostExecutable;
  if (!host || typeof command !== 'string' || command === '') return false;
  const normalize = value => path.resolve(value).replaceAll('\\', '/').toLowerCase();
  return normalize(command) === normalize(host);
}
function splitHostLaunchOptions(command, args, rest) {
  if (!isSplitHostCommand(command)) return null;
  const refusal = splitHostCredentialGuard.hostLaunchRefusal(Array.isArray(args) ? args : []);
  if (refusal) {
    audit('split_host_launch_refused', {reason: refusal});
    const error = new Error('隔离版不允许以这种方式启动 Claude Code');
    error.code = 'CODE_SANDBOX_HOST_LAUNCH_REFUSED';
    throw error;
  }
  const hasOptions = rest[0] && typeof rest[0] === 'object';
  const options = hasOptions ? rest[0] : {};
  const {env, removed} = splitHostCredentialGuard.scrubCredentialEnv(options.env || process.env);
  if (removed.length > 0) audit('split_host_env_scrubbed', {names: removed});
  return [{...options, env}, ...(hasOptions ? rest.slice(1) : rest)];
}
for (const method of ['spawn', 'spawnSync', 'execFile', 'execFileSync']) {
  const original = childProcess[method];
  replaceFunction(childProcess, method, function guarded(command, args, ...rest) {
    blockedSpawn(command, args);
    const hostLaunch = splitHostLaunchOptions(command, args, rest);
    const result = original.call(this, command, args, ...(hostLaunch || rest));
    if (hostLaunch && result && result.stdin) {
      splitHostCredentialGuard.guardHostStdin(result.stdin, names => audit('split_host_env_update_scrubbed', {names}));
    }
    return result;
  });
}
for (const method of ['exec', 'execSync']) {
  const original = childProcess[method];
  replaceFunction(childProcess, method, function guarded(command, ...rest) {
    blockedSpawn(command, []);
    return original.call(this, command, ...rest);
  });
}
const originalFork = childProcess.fork;
replaceFunction(childProcess, 'fork', function guardedFork(modulePath, args, options) {
  blockedSpawn(modulePath, []);
  return originalFork.call(this, modulePath, args, options);
});
audit('bootstrap_process_guarded', {launch_id: profile.launch_id});

// Do not block @ant/claude-swift at process.dlopen.  macOS needs the addon's
// non-VM features.  Its keychain group (login keychain and browser Safe
// Storage reads) is replaced on the native image before upstream memoizes it
// (native-keychain-guard.cjs, H15).  Windows has no Swift addon.
const nativeKeychainGuard = require(path.join(path.dirname(path.resolve(profilePath)), 'native-keychain-guard.cjs'));
nativeKeychainGuard.installNativeModuleGuard({Module: require('node:module'), audit, replaceFunction});

function normalizedHost(value) {
  let host = String(value || '').trim().toLowerCase();
  if (host.startsWith('[')) {
    const end = host.indexOf(']');
    return end >= 0 ? host.slice(1, end) : host;
  }
  if (require('node:net').isIP(host)) return host;
  return host.replace(/:\d+$/, '');
}
function isLoopback(value) {
  const host = normalizedHost(value);
  return host === '' || host === 'localhost' || host === '127.0.0.1' || host === '::1';
}
function hostFromConnectArgs(args) {
  const first = args[0];
  if (typeof first === 'string' && !/^\d+$/.test(first)) return first.startsWith('/') ? '' : args[1];
  if (first && typeof first === 'object') return first.host || first.hostname || (first.path ? '' : undefined);
  return args[1];
}
function blockExternalNodeSocket(kind, host) {
  if (isLoopback(host)) return;
  audit('node_external_network_blocked', {kind, host: normalizedHost(host)});
  const error = new Error(`Direct Node network access is disabled for ${normalizedHost(host)}`);
  error.code = 'CODE_SANDBOX_DIRECT_NETWORK_BLOCKED';
  throw error;
}

// These Symbols are private to this bootstrap closure.  They are deliberately
// not exported on a module/global object: a caller cannot mark an arbitrary
// already-connected socket as proxy-routed to escape the direct-network guard.
const isolatedSocksSocketMarker = Symbol('code-sandbox-isolated-socks-socket');
const isolatedSocksAgentMarker = Symbol('code-sandbox-isolated-socks-agent');
let isolatedNodeHTTPSAgent = null;
function isIsolatedSocksSocket(socket) {
  return Boolean(socket && socket[isolatedSocksSocketMarker] === true);
}
function isIsolatedSocksHTTPSAgent(agent) {
  return Boolean(agent && agent[isolatedSocksAgentMarker] === true);
}
function nodeRequestHost(args) {
  const first = args[0];
  const second = args[1];
  try {
    if (typeof first === 'string' || first instanceof URL) {
      const override = second && typeof second === 'object' && !(second instanceof URL) ? second : null;
      return override && (override.hostname || override.host) || new URL(first).hostname;
    }
    if (first && typeof first === 'object') return first.hostname || first.host || '';
  } catch {}
  return '';
}
function routeExternalHTTPSRequest(args, host) {
  if (!isolatedNodeHTTPSAgent || !isIsolatedSocksHTTPSAgent(isolatedNodeHTTPSAgent)) {
    const error = new Error('Isolated HTTPS SOCKS agent is unavailable');
    error.code = 'CODE_SANDBOX_HTTPS_PROXY_UNAVAILABLE';
    throw error;
  }
  const rewritten = [...args];
  const first = rewritten[0];
  const firstIsURL = typeof first === 'string' || first instanceof URL;
  const optionsIndex = firstIsURL ?
    (rewritten[1] && typeof rewritten[1] === 'object' && !(rewritten[1] instanceof URL) ? 1 : -1) : 0;
  const options = optionsIndex >= 0 ? rewritten[optionsIndex] : null;
  if (options && options.agent !== undefined && options.agent !== isolatedNodeHTTPSAgent) {
    audit('node_https_socks_proxy_rejected', {host: normalizedHost(host), reason: 'custom_agent'});
    const error = new Error(`External HTTPS agent is disabled for ${normalizedHost(host)}`);
    error.code = 'CODE_SANDBOX_DIRECT_NETWORK_BLOCKED';
    throw error;
  }
  if (optionsIndex >= 0) {
    rewritten[optionsIndex] = Object.assign({}, options, {agent: isolatedNodeHTTPSAgent});
  } else {
    // Preserve a URL/string callback as the third argument: request(url,
    // callback) becomes request(url, {agent}, callback).
    rewritten.splice(1, 0, {agent: isolatedNodeHTTPSAgent});
  }
  return rewritten;
}

// Chromium traffic is forced through the Electron Session proxy below. These
// guards prevent updater/SDK/library fallbacks from opening a second Node path.
const net = require('node:net');
for (const method of ['connect', 'createConnection']) {
  const original = net[method];
  replaceFunction(net, method, function guarded(...args) {
    blockExternalNodeSocket(`net.${method}`, hostFromConnectArgs(args));
    return original.apply(this, args);
  });
}
const tls = require('node:tls');
const originalTLSConnect = tls.connect;
replaceFunction(tls, 'connect', function guarded(...args) {
  // An external TLS name is valid only after the private SOCKS agent has
  // completed CONNECT on a loopback socket.  Direct tls.connect remains
  // denied even if its caller provides a socket of its own.
  const socket = args[0] && typeof args[0] === 'object' ? args[0].socket : null;
  if (isIsolatedSocksSocket(socket)) return originalTLSConnect.apply(this, args);
  blockExternalNodeSocket('tls.connect', hostFromConnectArgs(args));
  return originalTLSConnect.apply(this, args);
});
for (const moduleName of ['node:http', 'node:https']) {
  const transport = require(moduleName);
  for (const method of ['request', 'get']) {
    const original = transport[method];
    replaceFunction(transport, method, function guarded(...args) {
      const host = nodeRequestHost(args);
      if (moduleName === 'node:https' && !isLoopback(host)) {
        return original.apply(this, routeExternalHTTPSRequest(args, host));
      }
      blockExternalNodeSocket(`${moduleName}.${method}`, host);
      return original.apply(this, args);
    });
  }
}
const dns = require('node:dns');
for (const method of ['lookup', 'resolve', 'resolve4', 'resolve6', 'resolveAny', 'resolveCaa', 'resolveCname', 'resolveMx', 'resolveNaptr', 'resolveNs', 'resolvePtr', 'resolveSoa', 'resolveSrv', 'resolveTxt', 'reverse']) {
  if (typeof dns[method] !== 'function') continue;
  const original = dns[method];
  replaceFunction(dns, method, function guarded(host, ...args) {
    blockExternalNodeSocket(`dns.${method}`, host);
    return original.call(this, host, ...args);
  });
}
if (dns.promises) {
  for (const method of ['lookup', 'resolve', 'resolve4', 'resolve6', 'resolveAny', 'resolveCaa', 'resolveCname', 'resolveMx', 'resolveNaptr', 'resolveNs', 'resolvePtr', 'resolveSoa', 'resolveSrv', 'resolveTxt', 'reverse']) {
    if (typeof dns.promises[method] !== 'function') continue;
    const original = dns.promises[method];
    replaceFunction(dns.promises, method, function guarded(host, ...args) {
      blockExternalNodeSocket(`dns.promises.${method}`, host);
      return original.call(this, host, ...args);
    });
  }
}
const dgram = require('node:dgram');
replaceFunction(dgram, 'createSocket', function blockedDatagram() {
  audit('node_external_network_blocked', {kind: 'dgram.createSocket', host: 'udp'});
  const error = new Error('Direct Node UDP access is disabled');
  error.code = 'CODE_SANDBOX_DIRECT_NETWORK_BLOCKED';
  throw error;
});
if (typeof globalThis.fetch === 'function') {
  const originalFetch = globalThis.fetch;
  replaceFunction(globalThis, 'fetch', function guarded(input, ...rest) {
    let host = '';
    try { host = new URL(typeof input === 'string' ? input : input.url).hostname; } catch {}
    blockExternalNodeSocket('global.fetch', host);
    return originalFetch.call(this, input, ...rest);
  });
}
audit('bootstrap_network_guarded', {launch_id: profile.launch_id});

// Some Code-session control traffic is issued by Claude's main-process Node
// runtime rather than Chromium (notably bridge.claudeusercontent.com). Electron
// session.setProxy does not apply to node:https, while the outer Seatbelt rightly
// rejects a direct external socket. Route the default HTTPS agent through the
// already-mandatory loopback SOCKS gateway: DNS is delegated to SOCKS and the
// only socket this process opens is localhost. The net/dns guards above stay in
// force for every other direct Node path.
function isolatedLoopbackSocksEndpoint() {
  try {
    const parsed = new URL(String(profile.proxy_url || ''));
    const port = Number(parsed.port || 1080);
    if (parsed.protocol !== 'socks5:' || !isLoopback(parsed.hostname) || !Number.isInteger(port) || port < 1 || port > 65535) return null;
    return {host: normalizedHost(parsed.hostname) || '127.0.0.1', port, username: parsed.username || '', password: parsed.password || ''};
  } catch {
    return null;
  }
}
function readSocketBytes(socket, size, callback) {
  let received = Buffer.alloc(0);
  let done = false;
  const finish = (error, value) => {
    if (done) return;
    done = true;
    socket.removeListener('data', onData);
    socket.removeListener('error', onError);
    socket.removeListener('close', onClose);
    callback(error, value);
  };
  const onError = (error) => finish(error);
  const onClose = () => finish(new Error('SOCKS gateway closed before its reply'));
  const onData = (chunk) => {
    received = Buffer.concat([received, chunk]);
    if (received.length < size) return;
    const remainder = received.subarray(size);
    finish(null, received.subarray(0, size));
    // `unshift` can synchronously emit `data`. Detach this frame's listener
    // (and let its callback install the next reader) before returning a
    // coalesced reply tail, otherwise this reader consumes its own remainder.
    if (remainder.length) socket.unshift(remainder);
  };
  socket.on('data', onData);
  socket.once('error', onError);
  socket.once('close', onClose);
}
function socksConnectRequest(host, port) {
  const ipKind = net.isIP(host);
  let address;
  if (ipKind === 4) {
    address = Buffer.from(host.split('.').map((part) => Number(part)));
    address = Buffer.concat([Buffer.from([0x01]), address]);
  } else if (ipKind === 6) {
    address = Buffer.concat([Buffer.from([0x04]), managedIPv6Bytes(host)]);
  } else {
    const domain = Buffer.from(host, 'utf8');
    if (domain.length === 0 || domain.length > 255) throw new Error('unsupported SOCKS destination host');
    address = Buffer.concat([Buffer.from([0x03, domain.length]), domain]);
  }
  return Buffer.concat([Buffer.from([0x05, 0x01, 0x00]), address, Buffer.from([(port >> 8) & 0xff, port & 0xff])]);
}
function socksAuthGreeting(endpoint) {
  return Buffer.from([0x05, 0x01, endpoint.username || endpoint.password ? 0x02 : 0x00]);
}
function socksAuthRequest(endpoint) {
  const user = Buffer.from(endpoint.username || '', 'utf8');
  const pass = Buffer.from(endpoint.password || '', 'utf8');
  return Buffer.concat([Buffer.from([0x01, user.length]), user, Buffer.from([pass.length]), pass]);
}
function createIsolatedSocksHTTPSAgent(endpoint) {
  const https = require('node:https');
  const tls = require('node:tls');
  const agent = new https.Agent({keepAlive: true, maxSockets: 32});
  Object.defineProperty(agent, isolatedSocksAgentMarker, {value: true});
  agent.createConnection = function createSocksConnection(options, callback) {
    let completed = false, deadline;
    const complete = (error, socket) => {
      if (completed) return;
      completed = true; clearTimeout(deadline);
      if (typeof callback === 'function') callback(error, socket);
    };
    const host = normalizedHost(options.host || options.hostname || options.servername);
    const port = Number(options.port || 443);
    if (isLoopback(host)) {
      const secure = tls.connect(options);
      secure.once('secureConnect', () => complete(null, secure));
      secure.once('error', complete);
      return undefined;
    }
    if (!host || !Number.isInteger(port) || port < 1 || port > 65535) {
      complete(new Error('invalid HTTPS destination for isolated SOCKS agent'));
      return undefined;
    }
    const socket = net.createConnection({host: endpoint.host, port: endpoint.port});
    const fail = (error) => {
      socket.destroy();
      complete(error);
    };
    deadline = setTimeout(() => fail(new Error('Isolated HTTPS gateway handshake timed out')), 10000);
    deadline.unref?.();
    socket.once('connect', () => {
      socket.write(socksAuthGreeting(endpoint));
      readSocketBytes(socket, 2, (error, greeting) => {
        if (error) return fail(error);
        const method = endpoint.username || endpoint.password ? 0x02 : 0x00;
        if (greeting[0] !== 0x05 || greeting[1] !== method) return fail(new Error('SOCKS gateway rejected authentication'));
        const proceed = () => resolveManagedSOCKSAddress(host).then(address => {
        // Pin the TCP destination to the checked answer; SNI/cert validation
        // still use the original hostname. Bootstrap DoH has a fixed public IP.
        let request;
        try { request = socksConnectRequest(address, port); } catch (requestError) { return fail(requestError); }
        socket.write(request);
        readSocketBytes(socket, 4, (replyError, header) => {
          if (replyError) return fail(replyError);
          if (header[0] !== 0x05 || header[1] !== 0x00) return fail(new Error(`SOCKS gateway connect failed (${header[1]})`));
          const tailLength = header[3] === 0x01 ? 6 : header[3] === 0x04 ? 18 : header[3] === 0x03 ? 1 : 0;
          if (tailLength === 0) return fail(new Error('SOCKS gateway returned an invalid address type'));
          readSocketBytes(socket, tailLength, (tailError, tail) => {
            if (tailError) return fail(tailError);
            const remaining = header[3] === 0x03 ? tail[0] + 2 : 0;
            const startTLS = () => {
              socket.removeListener('error', fail);
              Object.defineProperty(socket, isolatedSocksSocketMarker, {value: true});
              const secure = tls.connect(Object.assign({}, options, {socket, servername: options.servername || host}));
              secure.once('secureConnect', () => complete(null, secure));
              secure.once('error', complete);
            };
            if (remaining > 0) readSocketBytes(socket, remaining, (extraError) => extraError ? fail(extraError) : startTLS());
            else startTLS();
          });
        });
        }, fail);
        if (method === 0x02) {
          socket.write(socksAuthRequest(endpoint));
          readSocketBytes(socket, 2, (authError, authReply) => {
            if (authError) return fail(authError);
            if (authReply[0] !== 0x01 || authReply[1] !== 0x00) return fail(new Error('SOCKS gateway rejected username/password authentication'));
            proceed();
          });
        } else {
          proceed();
        }
      });
    });
    socket.once('error', fail);
    return undefined;
  };
  return agent;
}
try {
  const endpoint = isolatedLoopbackSocksEndpoint();
  if (!endpoint) throw new Error('isolated loopback SOCKS proxy unavailable');
  isolatedNodeHTTPSAgent = createIsolatedSocksHTTPSAgent(endpoint);
  require('node:https').globalAgent = isolatedNodeHTTPSAgent;
  audit('node_https_socks_proxy_ready', {host: endpoint.host, port: endpoint.port});
} catch (error) {
  audit('node_https_socks_proxy_failed', {message: String(error && error.message || error)});
}

const electron = require('electron');
const {app, session, shell, autoUpdater, safeStorage, dialog, BrowserWindow, Menu} = electron;
const identitySurface = require(path.join(path.dirname(path.resolve(profilePath)), 'identity-surface-main.cjs')).create({profile, audit, replaceFunction});
// Keep protocol/User-Agent identity ASCII; macOS uses the branded bundle name.
if (process.platform === 'darwin' && typeof app.setName === 'function') app.setName('Claude');
// BEGIN CODE_SANDBOX_SPLIT_CACHE
// Electron session cache options are fixed when each Session is created.
// Disable HTTP cache before that point so route responses remain inspectable.
app.commandLine.appendSwitch('disable-http-cache');
// END CODE_SANDBOX_SPLIT_CACHE

// BEGIN CODE_SANDBOX_SPLIT_DESKTOP_IDENTITY
// The branded bundle name is not the web client's desktop capability token.
// Keep the actual pinned Desktop version discoverable without changing its UI
// name, in the position Electron gives the app token in the official Desktop:
//   Mozilla/5.0 (…) AppleWebKit/537.36 (KHTML, like Gecko) Claude/<ver> Chrome/<ver> Electron/<ver> Safari/537.36
// Any other product token in that slot (the branded name) is dropped.
function splitDesktopUserAgent(value) {
  const version = app.getVersion();
  if (!/^\d+\.\d+\.\d+$/.test(version)) throw new Error('split_desktop_version_invalid');
  const base = String(value).replace(/\sClaude\/[^\s]+/g, '');
  const slot = /(\(KHTML, like Gecko\))(?:\s+[^\s()]+\/[^\s()]+)*?(\s+Chrome\/)/;
  return slot.test(base) ? base.replace(slot, `$1 Claude/${version}$2`) : base + ` Claude/${version}`;
}
app.userAgentFallback = splitDesktopUserAgent(app.userAgentFallback);
// END CODE_SANDBOX_SPLIT_DESKTOP_IDENTITY

// BEGIN CODE_SANDBOX_SPLIT_COWORK_WEB_ROUTE
// claude.ai deploys continuously, so the minified names and byte hash of the
// Cowork route hook change between deploys. The hook is located by what it
// means rather than what it is called (anchor cowork-plan-route/v1):
//   if(<plan>!==!1){<r>=…{…isRemote:!0,…planRouted:!0,…forcedLocalOverride:!1…}…;break <L>}
//   if(<forceLocal>&&<pinnable>){<r>=…{…isRemote:!1,…forcedLocalOverride:!0…}…;break <L>}
// must occur exactly once in the bundle, and the same function scope (no
// function/arrow boundary, at most maxScopeBytes back) must bind
// <forceLocal>=…("dramatic_shrimp_force_local"), <plan>=…(),
// <pinnable>=…==="pinnable" and already return the org-policy denial
// (==="off_by_policy" … localDisabledByPolicy:!0) before the plan branch.
// claude.ai re-chunks freely (11-05: the hook moved from shared-1 to
// shared-4), so every shared-<segments>-<hash>.js chunk is inspected. A chunk
// without either producer literal (planRouted:!0, forcedLocalOverride:!0) is
// not the hook and passes through unchanged; consumers that only read the
// force-local key or destructure planRouted are such chunks. A chunk with a
// producer literal must bind exactly or is rejected. A long-lived page loads
// a later deploy's hook chunk without a main-frame navigation (observed every
// ~2h on 11-25), so a different asset that also binds exactly rebinds instead
// of degrading Cowork. Readiness still requires a bound chunk.
// Anything else is rejected; the route hook is never delivered unpatched.
const splitCoworkWebRoute = Object.freeze({
  urlPattern: 'https://assets-proxy.anthropic.com/claude-ai/v2/assets/v1/shared-*.js*',
  assetPath: /^\/claude-ai\/v2\/assets\/v1\/shared-(?:[a-z0-9]+-)+[A-Za-z0-9_-]+\.js$/,
  anchor: 'cowork-plan-route/v1',
  forceLocalKey: 'dramatic_shrimp_force_local',
  maxScopeBytes: 16 * 1024,
});
function isSplitCoworkWebRouteURL(value) {
  try {
    const u = new URL(value);
    const query = typeof profile !== 'undefined' && profile.launch_id ? '?cs_native_route=' + encodeURIComponent(profile.launch_id) : '';
    return u.origin === 'https://assets-proxy.anthropic.com' && (!u.search || !!query && u.search === query) && !u.hash
      && splitCoworkWebRoute.assetPath.test(u.pathname);
  } catch { return false; }
}
function splitCoworkWebRouteRedirect(value) {
  try {
    const url = new URL(value);
    if (url.origin !== 'https://assets-proxy.anthropic.com' || url.hash
      || !splitCoworkWebRoute.assetPath.test(url.pathname)
      || url.search && !/^\?cs_native_route=[a-f0-9]{32}$/.test(url.search)) return null;
    const search = '?cs_native_route=' + encodeURIComponent(profile.launch_id);
    if (url.search === search) return null;
    url.search = search;
    return url.toString();
  } catch { return null; }
}
function splitCoworkWebRouteProps(text) {
  const props = new Map();
  for (const part of text.split(',')) {
    const colon = part.indexOf(':');
    if (colon > 0) props.set(part.slice(0, colon), part.slice(colon + 1));
  }
  return props;
}
function splitCoworkWebRouteAsset(value) {
  try { return new URL(value).pathname.split('/').pop(); } catch { return ''; }
}
// Producer literals only: other chunks read the force-local key, destructure
// planRouted and read .forcedLocalOverride without producing the route.
function splitCoworkWebRouteFeatures(source) {
  const features = [];
  if (/\bplanRouted:!0\b/.test(source)) features.push('plan_routed_literal');
  if (/\bforcedLocalOverride:!0\b/.test(source)) features.push('forced_local_literal');
  return features;
}
// Chunk names are content-hashed and immutable; one already found unrelated
// in this process skips the response body read on later loads.
const splitCoworkWebRouteSkippedAssets = new Set();
function splitCoworkWebRouteKnownUnrelated(value) {
  const asset = splitCoworkWebRouteAsset(value);
  return !!asset && splitCoworkWebRouteSkippedAssets.has(asset);
}
// A still-encoded body cannot be told apart from an unrelated chunk by markers.
function splitCoworkWebRouteUndecoded(bytes) {
  const head = bytes.subarray(0, 4).toString('hex');
  return head.startsWith('1f8b') || head === '28b52ffd' || head === '5e2a4d18' || head.startsWith('ff4443')
    || bytes.subarray(0, 4096).includes(0);
}
function transformSplitCoworkWebRoute(source, contract = splitCoworkWebRoute) {
  if (typeof source !== 'string') throw new Error('split_cowork_web_route_missing');
  const id = '[A-Za-z_$][\\w$]*', quote = name => name.replace(/\$/g, '\\$');
  const branch = new RegExp(`if\\((${id})!==!1\\)\\{(${id})=[^{}]*\\{([^{}]*)\\}[^{};]*;break (${id})\\}`
    + `if\\((${id})&&(${id})\\)\\{\\2=[^{}]*\\{([^{}]*)\\}[^{};]*;break \\4\\}`, 'g');
  const matches = [...source.matchAll(branch)].filter(m => {
    const plan = splitCoworkWebRouteProps(m[3]), local = splitCoworkWebRouteProps(m[7]);
    return plan.get('isRemote') === '!0' && plan.get('planRouted') === '!0' && plan.get('forcedLocalOverride') === '!1'
      && local.get('isRemote') === '!1' && local.get('forcedLocalOverride') === '!0';
  });
  if (matches.length === 0) throw new Error('split_cowork_web_route_missing');
  if (matches.length > 1) throw new Error('split_cowork_web_route_ambiguous');
  const [route, planVar, , , , forceLocalVar, pinnableVar] = matches[0];
  const at = matches[0].index;
  const windowStart = Math.max(0, at - contract.maxScopeBytes);
  const decl = [...source.slice(windowStart, at).matchAll(new RegExp(
    `(?:^|[,;{(\\s])${quote(forceLocalVar)}=${id}\\(${JSON.stringify(contract.forceLocalKey)}\\)`, 'g'))].pop();
  if (!decl) throw new Error('split_cowork_web_route_changed');
  const scope = source.slice(windowStart + decl.index, at);
  if (/\bfunction\b|=>/.test(scope)
      || !new RegExp(`[,{]${quote(planVar)}=${id}\\(\\)[,;]`).test(scope)
      || !new RegExp(`[,{]${quote(pinnableVar)}=${id}==="pinnable"[,;]`).test(scope)
      || !scope.includes('==="off_by_policy"') || !scope.includes('localDisabledByPolicy:!0'))
    throw new Error('split_cowork_web_route_changed');
  // forceLocalVar is the existing force-local choice. Native Desktop, org
  // policy, account and pinnable capability checks keep their order/branches.
  const condition = `if(${planVar}!==!1)`;
  const body = source.slice(0, at) + `if(${planVar}!==!1&&!${forceLocalVar})` + source.slice(at + condition.length);
  const sha256 = value => require('node:crypto').createHash('sha256').update(value).digest('hex');
  return {body, anchor: contract.anchor, routeSHA256: sha256(route)};
}
async function interceptSplitCoworkWebRoute(contents, params, sessionId) {
  const send = (name, args) => sessionId
    ? contents.debugger.sendCommand(name, args, sessionId)
    : contents.debugger.sendCommand(name, args);
  const asset = splitCoworkWebRouteAsset(params.request?.url);
  const encoding = (params.responseHeaders || []).find(h => String(h.name).toLowerCase() === 'content-encoding')?.value || '';
  let evidence = {};
  try {
    if (params.responseStatusCode !== 200) {
      audit('split_sdk_route_response_status', {status: params.responseStatusCode, asset});
      await send('Fetch.continueRequest', {requestId: params.requestId}); return;
    }
    const result = await send('Fetch.getResponseBody', {requestId: params.requestId});
    const bytes = typeof result?.body !== 'string' ? null
      : result.base64Encoded ? Buffer.from(result.body, 'base64') : Buffer.from(result.body, 'utf8');
    if (!bytes || bytes.length > 4 * 1024 * 1024) throw new Error('split_cowork_web_route_size');
    const source = bytes.toString('utf8');
    evidence = {source_sha256: require('node:crypto').createHash('sha256').update(source).digest('hex'),
      bytes: bytes.length, content_encoding: encoding};
    if (splitCoworkWebRouteUndecoded(bytes)) {
      evidence.leading_hex = bytes.subarray(0, 4).toString('hex');
      throw new Error('split_cowork_web_route_undecoded');
    }
    evidence.features = splitCoworkWebRouteFeatures(source);
    if (evidence.features.length === 0) {
      if (asset) splitCoworkWebRouteSkippedAssets.add(asset);
      audit('split_sdk_cowork_web_route_skipped', {anchor: splitCoworkWebRoute.anchor, asset, ...evidence});
      await send('Fetch.continueRequest', {requestId: params.requestId}); return;
    }
    const {body, anchor, routeSHA256} = transformSplitCoworkWebRoute(source);
    const state = coworkLocalRouteState(contents);
    const responseHeaders = (params.responseHeaders || []).filter(h =>
      !['content-length', 'content-encoding', 'cache-control', 'etag', 'content-md5'].includes(h.name.toLowerCase()));
    responseHeaders.push({name: 'Cache-Control', value: 'no-store'});
    await send('Fetch.fulfillRequest', {requestId: params.requestId, responseCode: 200,
      responseHeaders, body: Buffer.from(body).toString('base64')});
    // Every delivered hook chunk is the exactly-bound rewrite, so the most
    // recently delivered one (for example a later deploy loaded in place)
    // becomes the binding; an earlier one cannot route Cowork remotely either.
    const previous = state.splitWebRouteAsset || '';
    state.splitWebRouteAsset = asset;
    state.splitWebRouteBound = true;
    audit(previous && previous !== asset ? 'split_sdk_cowork_web_route_rebound' : 'split_sdk_cowork_web_route_bound',
      {anchor, asset, ...(previous && previous !== asset ? {previous_asset: previous} : {}),
        source_sha256: evidence.source_sha256, route_sha256: routeSHA256});
    maybeSettleCoworkLocalRouteReady(contents, coworkLocalRouteState(contents));
  } catch (error) {
    audit('split_sdk_cowork_web_route_rejected', {code: String(error?.message || 'unknown'),
      anchor: splitCoworkWebRoute.anchor, asset, ...evidence});
    await send('Fetch.failRequest', {requestId: params.requestId, errorReason: 'BlockedByClient'}).catch(() => {});
  }
}
// A new main-frame document loads its chunks afresh; its first bound hook
// chunk is reported as a fresh binding rather than a rebind.
function resetSplitCoworkWebRouteDocument(state) {
  state.splitWebRouteAsset = '';
}
// END CODE_SANDBOX_SPLIT_COWORK_WEB_ROUTE

// BEGIN CODE_SANDBOX_WINDOWS_ICON
// Preserve Claude's runtime/HTTP identity; only the isolated native windows
// receive the existing macOS isolation artwork and a separate taskbar group.
if (process.platform === 'win32') {
  const isolatedAppID = 'CodeSandbox.ClaudeIsolated';
  const iconPath = path.join(path.dirname(path.resolve(profilePath)), 'claude-isolation-icon.png');
  const icon = electron.nativeImage.createFromPath(iconPath);
  const originalSetAppUserModelId = app.setAppUserModelId.bind(app);
  originalSetAppUserModelId(isolatedAppID);
  replaceFunction(app, 'setAppUserModelId', () => originalSetAppUserModelId(isolatedAppID));
  function applyIsolatedWindowIcon(window) {
    if (!window || window.isDestroyed()) return;
    try {
      if (icon.isEmpty()) throw new Error('Code Sandbox Claude window icon is empty');
      window.setIcon(icon);
      window.setAppDetails({appId: isolatedAppID});
    } catch (error) {
      audit('isolated_window_icon_failed', {message: String(error && error.message || error)});
    }
  }
  app.on('browser-window-created', (_event, window) => {
    applyIsolatedWindowIcon(window);
    window.on('show', () => applyIsolatedWindowIcon(window));
    window.webContents?.on('did-finish-load', () => applyIsolatedWindowIcon(window));
  });
}
// END CODE_SANDBOX_WINDOWS_ICON

// BEGIN CODE_SANDBOX_ROUTED_DNS
// Native preview guards call Session.resolveHost before navigation. Chromium's
// direct DNS path cannot escape the platform isolation boundary. Resolve public
// names via the existing private SOCKS HTTPS agent instead; return real addresses
// to the unchanged native private-address and site-permission checks.
const managedDNSSessions = new WeakSet();
const managedBrowserPartitions = new WeakSet();
const nativeSessionFromPartition = session.fromPartition.bind(session);
replaceFunction(session, 'fromPartition', function fromPartition(partition, ...options) {
  const target = nativeSessionFromPartition(partition, ...options);
  if (/^(?:persist:)?launch-preview(?:-|$)/.test(String(partition))) managedBrowserPartitions.add(target);
  return target;
});
function isManagedBrowserSession(target) {
  return managedBrowserPartitions.has(target) || (app.isReady() && target === session.defaultSession);
}
const managedDNSCache = new Map();
function managedDNSFailure() {
  const error = new Error('Isolated browser hostname resolution failed');
  error.code = 'CODE_SANDBOX_DNS_LOOKUP_FAILED';
  return error;
}
function managedDNSHostname(host) {
  const name = require('node:url').domainToASCII(host).toLowerCase().replace(/\.$/, '');
  if (!name || name.length > 253 || !name.includes('.') || /\.(?:local|lan|internal)$/.test(name)
      || name.split('.').some(label => !/^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$/.test(label))) throw managedDNSFailure();
  return name;
}
function queryManagedDNS(host, type, fresh) {
  if (!isolatedNodeHTTPSAgent || !isIsolatedSocksHTTPSAgent(isolatedNodeHTTPSAgent)) return Promise.reject(managedDNSFailure());
  const key = host + ':' + type;
  const cached = managedDNSCache.get(key);
  if (!fresh && cached && cached.expires > Date.now()) return cached.promise;
  const number = type === 'AAAA' ? 28 : 1;
  const url = new URL('https://cloudflare-dns.com/dns-query');
  url.searchParams.set('name', host); url.searchParams.set('type', type);
  let ttl = 0;
  const promise = new Promise((resolve, reject) => {
    let settled = false, request;
    const finish = (error, endpoints) => {
      if (settled) return;
      settled = true; clearTimeout(timer);
      if (error) { request?.destroy(); reject(error); } else resolve(endpoints);
    };
    const timer = setTimeout(() => finish(managedDNSFailure()), 6000);
    timer.unref?.();
    try {
      request = require('node:https').request(url, {agent: isolatedNodeHTTPSAgent, headers: {Accept: 'application/dns-json'}}, response => {
        const mime = String(response.headers['content-type'] || '').split(';')[0].trim();
        if (response.statusCode !== 200 || !['application/dns-json', 'application/json'].includes(mime)) {
          response.destroy(); finish(managedDNSFailure()); return;
        }
        let bytes = 0; const chunks = [];
        response.on('data', chunk => {
          bytes += chunk.length;
          if (bytes > 65536) { response.destroy(); finish(managedDNSFailure()); return; }
          chunks.push(chunk);
        });
        response.once('error', () => finish(managedDNSFailure()));
        response.once('aborted', () => finish(managedDNSFailure()));
        response.once('end', () => {
          if (settled) return;
          try {
            const answer = JSON.parse(Buffer.concat(chunks).toString('utf8'));
            if (answer.Status !== 0 || !Array.isArray(answer.Question) || answer.Question.length !== 1
                || answer.Question[0].type !== number || String(answer.Question[0].name).toLowerCase().replace(/\.$/, '') !== host
                || (answer.Answer !== undefined && (!Array.isArray(answer.Answer) || answer.Answer.length > 128))) throw managedDNSFailure();
            const endpoints = [], seen = new Set(); ttl = 60;
            for (const record of answer.Answer || []) {
              if (record.type !== number) continue;
              if (typeof record.data !== 'string' || require('node:net').isIP(record.data) !== (number === 1 ? 4 : 6)) throw managedDNSFailure();
              ttl = Math.min(ttl, Number.isFinite(record.TTL) ? Math.max(0, record.TTL) : 0);
              if (!seen.has(record.data)) { seen.add(record.data); endpoints.push({address: record.data, family: number === 1 ? 'ipv4' : 'ipv6'}); }
            }
            finish(null, endpoints);
          } catch { finish(managedDNSFailure()); }
        });
      });
      request.once('error', () => finish(managedDNSFailure()));
      request.end();
    } catch { finish(managedDNSFailure()); }
  });
  const entry = {promise, expires: 0};
  if (managedDNSCache.size >= 256) managedDNSCache.delete(managedDNSCache.keys().next().value);
  managedDNSCache.set(key, entry);
  promise.then(() => { if (managedDNSCache.get(key) === entry) entry.expires = Date.now() + ttl * 1000; }, () => {
    if (managedDNSCache.get(key) === entry) managedDNSCache.delete(key);
  });
  return promise;
}
function installManagedDNSResolver(targetSession) {
  if (managedDNSSessions.has(targetSession) || typeof targetSession.resolveHost !== 'function') return;
  const native = targetSession.resolveHost.bind(targetSession);
  replaceFunction(targetSession, 'resolveHost', async function resolveHost(host, options) {
    if (!isManagedBrowserSession(targetSession)) return native(host, options);
    if (typeof host !== 'string') throw managedDNSFailure();
    const literal = host.replace(/^\[|\]$/g, '');
    if (require('node:net').isIP(literal) || host.toLowerCase() === 'localhost'
        || options?.source === 'localOnly' || options?.source === 'mdns') return native(host, options);
    const name = managedDNSHostname(host);
    const types = options?.queryType === undefined ? ['A', 'AAAA'] : [options.queryType];
    if (types.some(type => !['A', 'AAAA'].includes(type))) throw managedDNSFailure();
    // A malformed/failed family must not hide a private answer behind a
    // successful public answer from the other family. Valid NODATA is empty.
    const replies = await Promise.all(types.map(type => queryManagedDNS(name, type, options?.cacheUsage === 'disallowed')));
    const endpoints = replies.flat();
    if (!endpoints.length) { audit('native_dns_resolution_failed', {transport: 'owned-socks-https'}); throw managedDNSFailure(); }
    return {endpoints};
  });
  managedDNSSessions.add(targetSession);
}
app.on('session-created', installManagedDNSResolver);
if (app.isReady()) installManagedDNSResolver(session.defaultSession);
else app.prependOnceListener('ready', () => installManagedDNSResolver(session.defaultSession));
// END CODE_SANDBOX_ROUTED_DNS

// BEGIN CODE_SANDBOX_PINNED_BROWSER_PROXY
// Chromium keeps the original URL, Host and TLS SNI. Only its local SOCKS hop
// resolves names, then submits the actual checked IP to the existing gateway.
// This closes the gap between public DNS preflight and a gateway's host resolver.
const managedForbiddenV4 = new (require('node:net').BlockList)();
for (const [address, prefix] of [['0.0.0.0',8],['10.0.0.0',8],['100.64.0.0',10],['127.0.0.0',8],['169.254.0.0',16],
  ['172.16.0.0',12],['192.0.0.0',24],['192.0.2.0',24],['192.168.0.0',16],['198.18.0.0',15],['198.51.100.0',24],['203.0.113.0',24],['224.0.0.0',3]]) {
  managedForbiddenV4.addSubnet(address, prefix, 'ipv4');
}
const managedGlobalV6 = new (require('node:net').BlockList)();
managedGlobalV6.addSubnet('2000::', 3, 'ipv6');
const managedForbiddenV6 = new (require('node:net').BlockList)();
for (const [address,prefix] of [['2001::',32],['2001:db8::',32],['2002::',16]]) managedForbiddenV6.addSubnet(address,prefix,'ipv6');
function managedPublicAddress(address) {
  const family = require('node:net').isIP(address);
  return family === 4 ? !managedForbiddenV4.check(address, 'ipv4')
    : family === 6 && managedGlobalV6.check(address, 'ipv6') && !managedForbiddenV6.check(address, 'ipv6');
}
function managedIPv6Bytes(address) {
  if (address.includes('%') || require('node:net').isIP(address) !== 6) throw managedDNSFailure();
  let value = address;
  if (value.includes('.')) {
    const index = value.lastIndexOf(':'); const octets = value.slice(index + 1).split('.').map(Number);
    value = value.slice(0, index + 1) + ((octets[0] << 8) | octets[1]).toString(16) + ':' + ((octets[2] << 8) | octets[3]).toString(16);
  }
  const sides = value.split('::'); const left = sides[0] ? sides[0].split(':') : [];
  const right = sides.length > 1 && sides[1] ? sides[1].split(':') : [];
  const groups = sides.length === 1 ? left : [...left, ...Array(8 - left.length - right.length).fill('0'), ...right];
  if (groups.length !== 8) throw managedDNSFailure();
  const bytes = Buffer.alloc(16); groups.forEach((group,index) => bytes.writeUInt16BE(parseInt(group,16),index*2)); return bytes;
}
async function resolveManagedSOCKSAddress(host) {
  if (require('node:net').isIP(host)) return host;
  const name = managedDNSHostname(host);
  if (name === 'cloudflare-dns.com') return '1.1.1.1';
  const results = await Promise.all(['A','AAAA'].map(type => queryManagedDNS(name, type, false)));
  const addresses = results.flat().map(endpoint => endpoint.address);
  if (!addresses.length || addresses.some(address => !managedPublicAddress(address))) throw managedDNSFailure();
  return addresses.find(address => require('node:net').isIP(address) === 4) || addresses[0];
}
let managedBrowserProxyPromise;
const managedBrowserProxySockets = new Set();
const managedBrowserSessionProxies = new WeakMap();
function readPinnedBrowserBytes(socket, count) {
  // Non-flowing reads retain coalesced TCP tails across await boundaries.
  return new Promise((resolve,reject) => {
    const cleanup = () => {socket.removeListener('readable',read); socket.removeListener('error',fail); socket.removeListener('close',closed);};
    const fail = error => {cleanup(); reject(error);};
    const closed = () => fail(new Error('Browser gateway closed during handshake'));
    const read = () => {const bytes=socket.read(count); if (bytes) {cleanup(); bytes.length===count ? resolve(bytes) : reject(new Error('Truncated browser gateway handshake'));}};
    socket.on('readable',read); socket.once('error',fail); socket.once('close',closed); read();
  });
}
function managedBrowserProxyEndpoint() {
  if (managedBrowserProxyPromise) return managedBrowserProxyPromise;
  managedBrowserProxyPromise = new Promise((resolve,reject) => {
    const endpoint = isolatedLoopbackSocksEndpoint();
    if (!endpoint) { reject(managedDNSFailure()); return; }
    const server = require('node:net').createServer(client => {
      if (managedBrowserProxySockets.size >= 128) { client.destroy(); return; }
      managedBrowserProxySockets.add(client); let upstream;
      const close = () => { client.destroy(); upstream?.destroy(); managedBrowserProxySockets.delete(client); };
      client.once('error',close); client.once('close',close); client.setTimeout(15000,close);
      const read = count => readPinnedBrowserBytes(client,count);
      (async () => {
        const greeting = await read(2);
        if (greeting[0] !== 5 || greeting[1] < 1 || greeting[1] > 32) throw managedDNSFailure();
        const methods = await read(greeting[1]); if (!methods.includes(0)) throw managedDNSFailure(); client.write(Buffer.from([5,0]));
        const header = await read(4); if (header[0] !== 5 || header[1] !== 1 || header[2] !== 0) throw managedDNSFailure();
        let host;
        if (header[3] === 1) host = [...await read(4)].join('.');
        else if (header[3] === 4) { const bytes = await read(16); host = Array.from({length:8},(_,i)=>bytes.readUInt16BE(i*2).toString(16)).join(':'); }
        else if (header[3] === 3) { const length = (await read(1))[0]; if (!length) throw managedDNSFailure(); host = (await read(length)).toString('utf8').toLowerCase(); }
        else throw managedDNSFailure();
        const port = (await read(2)).readUInt16BE(0); if (!port) throw managedDNSFailure();
        const address = await resolveManagedSOCKSAddress(host);
        upstream = require('node:net').createConnection({host:endpoint.host,port:endpoint.port});
        upstream.once('error',close); upstream.once('close',close);
        await new Promise((done,fail)=> { upstream.once('connect',done); upstream.once('error',fail); });
        const upread = count => readPinnedBrowserBytes(upstream,count);
        const method = endpoint.username || endpoint.password ? 2 : 0;
        upstream.write(socksAuthGreeting(endpoint)); const accepted = await upread(2);
        if (accepted[0] !== 5 || accepted[1] !== method) throw managedDNSFailure();
        if (method === 2) {
          upstream.write(socksAuthRequest(endpoint)); const authReply = await upread(2);
          if (authReply[0] !== 1 || authReply[1] !== 0) throw managedDNSFailure();
        }
        upstream.write(socksConnectRequest(address,port)); const reply = await upread(4);
        if (reply[0] !== 5 || reply[1] !== 0) throw managedDNSFailure();
        let tail;
        if (reply[3] === 1) tail = await upread(6);
        else if (reply[3] === 4) tail = await upread(18);
        else if (reply[3] === 3) { const length = await upread(1); tail = Buffer.concat([length,await upread(length[0]+2)]); }
        else throw managedDNSFailure();
        client.setTimeout(0); client.write(Buffer.concat([reply,tail])); client.pipe(upstream); upstream.pipe(client);
      })().catch(close);
    });
    server.once('error',reject);
    server.listen(0,'127.0.0.1',()=>resolve({host:'127.0.0.1',port:server.address().port}));
    app.once('before-quit',()=> {server.close(); for (const socket of managedBrowserProxySockets) socket.destroy();});
  });
  return managedBrowserProxyPromise;
}
function managedBrowserSessionProxyReady(target) {
  // File/artifact/PAC partitions keep their upstream closed-network settings.
  if (!isManagedBrowserSession(target)) return Promise.resolve();
  let pending = managedBrowserSessionProxies.get(target);
  if (!pending) {
    pending = managedBrowserProxyEndpoint().then(endpoint => target.setProxy({proxyRules:`socks5://${endpoint.host}:${endpoint.port}`,proxyBypassRules:'localhost;127.0.0.1;[::1]'}));
    managedBrowserSessionProxies.set(target,pending);
  }
  return pending;
}
// END CODE_SANDBOX_PINNED_BROWSER_PROXY

// BEGIN CODE_SANDBOX_SESSION_REQUEST_BOUNDARY
// Electron keeps only the latest onBeforeRequest listener. Compose upstream
// registrations rather than letting navigation/debugger teardown remove the
// cloud-session boundary or replacing Claude's own request policy.
const managedRequestSessions = new WeakSet();
const splitRendererGuards = new Map();
function waitForSplitRouteAsset(details) {
  if (!isSplitCoworkWebRouteURL(details.url)) return Promise.resolve();
  const entry = splitRendererGuards.get(details.webContentsId);
  if (!entry) return Promise.reject(new Error('Unowned Claude route script request'));
  return Promise.resolve(entry.ready).then(() => {
    const state = coworkLocalRouteState(entry.contents);
    if (!state.networkBlockReady || state.blockerPhase !== 'active' || entry.contents.isDestroyed?.())
      throw new Error('Claude route response interception is unavailable');
  });
}
function managedRequestBoundaryReady(contents) {
  return !!contents?.session && managedRequestSessions.has(contents.session);
}
function requestFilterMatches(filter, rawURL) {
  if (!filter || !Array.isArray(filter.urls)) return true;
  return filter.urls.some((pattern) => {
    if (pattern === '<all_urls>') return true;
    const match = /^(\*|[a-z][a-z0-9+.-]*):\/\/([^/]*)(\/.*)$/.exec(String(pattern));
    if (!match) return false;
    let url;
    try { url = new URL(rawURL); } catch { return false; }
    if (match[1] === '*' ? !['http:', 'https:'].includes(url.protocol) : url.protocol !== match[1] + ':') return false;
    const host = match[2];
    if (host !== '*' && !(host.startsWith('*.') ? url.hostname === host.slice(2) || url.hostname.endsWith(host.slice(1)) : url.host === host)) return false;
    const glob = match[3].replace(/[.+?^${}()|[\]\\]/g, '\\$&').replaceAll('*', '.*');
    return new RegExp('^' + glob + '$').test(url.pathname + url.search);
  });
}
function installManagedRequestBoundary(targetSession) {
  if (managedRequestSessions.has(targetSession)) return;
  const requests = targetSession.webRequest;
  const nativeRegister = requests.onBeforeRequest.bind(requests);
  let upstream = null;
  let upstreamFilter = null;
  const handler = (details, callback) => {
    if (identitySurface.cancelTelemetryRequest(details, callback)) return;
    let url;
    try { url = new URL(details.url); } catch {}
    if (url && url.protocol === 'https:' && url.hostname === 'claude.ai' && String(details.method).toUpperCase() === 'POST'
        && /^\/(?:api|edge-api)\/organizations\/[^/]+\/cowork\/sessions\/?$/.test(url.pathname)) {
      audit('cowork_local_remote_session_blocked', {layer: 'session', path_family: url.pathname.split('/')[1] || ''});
      callback({cancel: true});
      return;
    }
    // Give each launch a distinct cache key for the one attested route module.
    // The redirected request stays on its original HTTPS origin and is still
    // verified by the response adapter; account requests are not redirected.
    const routeRedirect = splitCoworkWebRouteRedirect(details.url);
    if (routeRedirect) {
      callback({redirectURL: routeRedirect});
      return;
    }
    Promise.all([managedBrowserSessionProxyReady(targetSession), waitForSplitRouteAsset(details)]).then(() => {
    if (!upstream || !requestFilterMatches(upstreamFilter, details.url)) { callback({}); return; }
    let answered = false;
    const answer = (response) => { if (!answered) { answered = true; callback(response || {}); } };
    try { upstream(details, answer); }
    catch { answer({cancel: true}); }
    }, () => callback({cancel:true}));
  };
  // Keep the no-filter overload used by upstream for custom preview/artifact
  // schemes. <all_urls> is not a substitute for those scheme registrations.
  nativeRegister(handler);
  Object.defineProperty(requests, 'onBeforeRequest', {configurable: false, writable: true, value(filter, listener) {
    if (typeof filter === 'function' || filter === null) { listener = filter; filter = null; }
    if (listener !== null && typeof listener !== 'function') throw new TypeError('Invalid onBeforeRequest listener');
    upstream = listener; upstreamFilter = filter;
  }});
  managedRequestSessions.add(targetSession);
  audit('managed_request_boundary_ready');
}
app.on('session-created', installManagedRequestBoundary);
function installDefaultManagedRequestBoundary() { installManagedRequestBoundary(session.defaultSession); }
if (app.isReady()) installDefaultManagedRequestBoundary();
else app.prependOnceListener('ready', installDefaultManagedRequestBoundary);
// END CODE_SANDBOX_SESSION_REQUEST_BOUNDARY
const isolatedProductName = '隔离 Claude 环境';
const isolatedLoginGuide = require(path.join(path.dirname(path.resolve(profilePath)), 'login-guide.cjs'));
process.env.CS_CLAUDE_LOGIN_GUIDE_B64 = Buffer.from(isolatedLoginGuide.rendererSource(), 'utf8').toString('base64');

// Login launch is forbidden for the managed copy, including upstream IPC calls.
// Do not remove a separate official Claude login item sharing the same OS name.
if (typeof app.setLoginItemSettings === 'function') {
  const nativeSetLogin = app.setLoginItemSettings.bind(app);
  if (process.platform === 'darwin') nativeSetLogin({openAtLogin: false, openAsHidden: false, path: process.execPath});
  else if (typeof app.getLoginItemSettings === 'function') {
    const existing = app.getLoginItemSettings({path: process.execPath, args: []});
    for (const item of existing.launchItems || []) {
      if (String(item.path || '').toLowerCase() === process.execPath.toLowerCase()) {
        nativeSetLogin({openAtLogin: false, enabled: false, path: process.execPath, args: [], name: item.name});
      }
    }
  }
  replaceFunction(app, 'setLoginItemSettings', () => audit('isolated_login_start_blocked'));
}
if (typeof app.getLoginItemSettings === 'function') {
  replaceFunction(app, 'getLoginItemSettings', () => ({openAtLogin: false, openAsHidden: false, wasOpenedAtLogin: false, wasOpenedAsHidden: false, restoreState: false, executableWillLaunchAtLogin: false, launchItems: []}));
}

// The native settings window is upstream React. Remove this control from its
// accessible UI on first paint and subsequent client-side navigation.
const isolatedLoginSettingsGuard = `(() => {
  if (globalThis.__codeSandboxLoginSettingsGuard) return;
  globalThis.__codeSandboxLoginSettingsGuard = true;
  const forbidden = /^(?:launch|open|start) (?:claude )?(?:at|on) (?:login|startup)$|^(?:开机启动|登录时启动|开机时启动|登录时启动 Claude|开机时启动 Claude)$/i;
  const selector = 'label, [role="switch"], button, span, p';
  const removeControls = (root) => {
    const candidates = [...root.querySelectorAll(selector)];
    if (root.nodeType === 1 && root.matches(selector)) candidates.unshift(root);
    for (const label of candidates) {
      const text = (label.getAttribute('aria-label') || label.textContent || '').trim();
      if (!forbidden.test(text)) continue;
      let control = label.control;
      if (!control) {
        let row = label;
        for (let depth = 0; depth < 3 && row; depth++, row = row.parentElement) {
          const switches = row.querySelectorAll('[role="switch"], input[type="checkbox"]');
          if (switches.length === 1 && (row.textContent || '').length < 600) { control = switches[0]; break; }
        }
      }
      if (!control && !label.matches('[role="switch"],button,label')) continue;
      control = control || label;
      label.hidden = true; label.setAttribute('aria-hidden', 'true');
      control.hidden = true; control.setAttribute('aria-hidden', 'true'); control.setAttribute('tabindex', '-1');
      label.style.setProperty('display', 'none', 'important');
      control.style.setProperty('display', 'none', 'important');
    }
  };
  removeControls(document);
  const observer = new MutationObserver(records => {
    const roots = new Set();
    for (const record of records) {
      for (const node of record.addedNodes) if (node.nodeType === 1) roots.add(node);
      const parent = record.target.nodeType === 1 ? record.target : record.target.parentElement;
      const label = parent?.closest(selector);
      if (label) roots.add(label);
    }
    for (const root of roots) if (root.isConnected) removeControls(root);
  });
  observer.observe(document.documentElement, {childList: true, subtree: true});
  addEventListener('pagehide', () => observer.disconnect(), {once: true});
})()`;

// Authentication callbacks carry profile authority, while claude:/MSAL are
// global OS schemes. An isolated per-sandbox clone must never claim them or
// accept an upstream open-url listener. The safe first-stage login surface is
// the email/OTP flow completed inside the current Desktop window.
if (typeof app.setAsDefaultProtocolClient === 'function') {
  replaceFunction(app, 'setAsDefaultProtocolClient', function blockIsolatedProtocolRegistration(scheme) {
    audit('isolated_protocol_registration_blocked', {scheme: String(scheme || '').toLowerCase()});
    return false;
  });
}
if (typeof app.isDefaultProtocolClient === 'function') {
  replaceFunction(app, 'isDefaultProtocolClient', () => false);
}
const originalAppOn = app.on.bind(app);
replaceFunction(app, 'on', function guardIsolatedAppEvent(eventName, listener) {
  if (eventName === 'open-url') {
    audit('isolated_protocol_listener_blocked', {event: 'open-url'});
    return app;
  }
  if (eventName === 'second-instance' && typeof listener === 'function') {
    return originalAppOn(eventName, function guardedSecondInstance(event, argv, ...rest) {
      const values = Array.isArray(argv) ? argv : [];
      if (values.some((value) => /^(claude|msauth|msal)[^:]*:/i.test(String(value || '')))) {
        audit('isolated_protocol_second_instance_blocked');
        return;
      }
      return listener.call(this, event, argv, ...rest);
    });
  }
  return originalAppOn(eventName, listener);
});
// Preserve Electron's upstream internal product identity (`Claude`). It is
// part of the default User-Agent and claude.ai's desktop-app detection. The
// visible Finder/Dock name comes from CFBundleDisplayName, while the menu hook
// below applies the localized label without contaminating HTTP ByteStrings.
function placeMacWindowControls(window) {
  if (process.platform !== 'darwin' || !window || typeof window.setWindowButtonPosition !== 'function') return;
  try {
    const url = window.webContents && window.webContents.getURL ? window.webContents.getURL() : '';
    if (String(url).startsWith('devtools://')) return;
    // Claude renders its wordmark in the first sidebar row. The upstream
    // hidden titlebar currently places the native traffic lights on that same
    // baseline; pin them to the narrow top strip so both remain readable.
    window.setWindowButtonPosition({x: 16, y: 7});
    audit('isolated_window_controls_positioned', {x: 16, y: 7});
  } catch (error) {
    audit('isolated_window_controls_position_failed', {message: String(error && error.message || error)});
  }
}
app.on('browser-window-created', (_event, window) => {
  placeMacWindowControls(window);
  window.webContents?.once('did-finish-load', () => placeMacWindowControls(window));
});
if (Menu) {
  const originalBuildFromTemplate = Menu.buildFromTemplate.bind(Menu);
  replaceFunction(Menu, 'buildFromTemplate', function brandedMenuTemplate(template) {
    const branded = Array.isArray(template) && template.length > 0
      ? [{...template[0], label: isolatedProductName}, ...template.slice(1)]
      : template;
    return originalBuildFromTemplate(branded);
  });
  const originalSetApplicationMenu = Menu.setApplicationMenu.bind(Menu);
  replaceFunction(Menu, 'setApplicationMenu', function brandedApplicationMenu(menu) {
    try {
      if (menu && Array.isArray(menu.items) && menu.items[0]) menu.items[0].label = isolatedProductName;
    } catch {}
    audit('isolated_application_menu_branded', {name: isolatedProductName});
    return originalSetApplicationMenu(menu);
  });
}
// Avoid coupling the isolated profile to the host login keychain. The upstream
// safeStorage implementation otherwise calls SecItemAdd during startup and may
// present a host authorization prompt. Keep a private AES-GCM key inside the
// mode-0700 profile root instead; this also makes profile migration explicit.
if (safeStorage) {
  const crypto = require('node:crypto');
  const keyPath = path.join(profile.user_data_dir, '.code-sandbox-safe-storage-key');
  let safeStorageKey;
  try {
    safeStorageKey = fs.readFileSync(keyPath);
    if (safeStorageKey.length !== 32) throw new Error('invalid isolated safe-storage key');
  } catch {
    safeStorageKey = crypto.randomBytes(32);
    fs.mkdirSync(profile.user_data_dir, {recursive: true, mode: 0o700});
    fs.writeFileSync(keyPath, safeStorageKey, {mode: 0o600, flag: 'wx'});
  }
  replaceFunction(safeStorage, 'isEncryptionAvailable', () => true);
  replaceFunction(safeStorage, 'encryptString', (plaintext) => {
    const iv = crypto.randomBytes(12);
    const cipher = crypto.createCipheriv('aes-256-gcm', safeStorageKey, iv);
    const encrypted = Buffer.concat([cipher.update(String(plaintext), 'utf8'), cipher.final()]);
    return Buffer.concat([Buffer.from('CS1'), iv, cipher.getAuthTag(), encrypted]);
  });
  replaceFunction(safeStorage, 'decryptString', (value) => {
    const buffer = Buffer.from(value);
    if (buffer.length < 31 || buffer.subarray(0, 3).toString() !== 'CS1') throw new Error('unsupported isolated safe-storage payload');
    const decipher = crypto.createDecipheriv('aes-256-gcm', safeStorageKey, buffer.subarray(3, 15));
    decipher.setAuthTag(buffer.subarray(15, 31));
    return Buffer.concat([decipher.update(buffer.subarray(31)), decipher.final()]).toString('utf8');
  });
  // H16: the asynchronous methods reach the keychain on their own.
  nativeKeychainGuard.installAsyncSafeStorage(safeStorage, {replaceFunction, audit});
  audit('isolated_safe_storage_ready', {launch_id: profile.launch_id});
}
// The signed upstream bundle configures Touch ID with Anthropic's certificate-
// bound keychain access group. The ad-hoc research clone cannot join that group;
// allowing the call would block startup in SecItemAdd waiting for authorization.
// Keep Chromium's default WebAuthn configuration instead.
if (typeof app.configureWebAuthn === 'function') {
  replaceFunction(app, 'configureWebAuthn', () => {
    audit('upstream_keychain_group_blocked', {launch_id: profile.launch_id});
  });
}
app.setPath('userData', profile.user_data_dir);
// Electron places the macOS logs folder under the account's Library, not
// HOME, so without this the isolated main.log is written into the real
// ~/Library/Logs/Claude beside the official app's (BUG-20261206-03). Windows
// already keeps logs under userData; the explicit path changes nothing there.
app.setAppLogsPath(path.join(profile.user_data_dir, 'logs'));
const desktopLogsInsideProfile = path.resolve(app.getPath('logs')).startsWith(path.resolve(profile.user_data_dir));
audit('desktop_logs_path_isolated', {inside_profile: desktopLogsInsideProfile});
if (!desktopLogsInsideProfile) fatal('logs_path', 'Desktop logs path is outside the profile');
// Locale, appData, uptime, computer name, telemetry and one policy for every session.
identitySurface.install({app, session, os, childProcess, electron, ipcMain: electron.ipcMain, userAgent: () => splitDesktopUserAgent(profile.user_agent || app.userAgentFallback), preloadPath: path.join(path.dirname(path.resolve(profilePath)), 'identity-renderer-preload.cjs')});
// Windows-only host surfaces: real registry, Start menu shortcuts, the CLI
// spawn host and the official Cowork VM service pipe (windows-host-surface.cjs).
if (profile.host_platform === 'windows') {
  try {
    require(path.join(path.dirname(path.resolve(profilePath)), 'windows-host-surface.cjs')).create({profile, audit, replaceFunction})
      .install({electron, Module: require('node:module'), net, env: process.env});
  } catch (error) { fatal('windows_host_surface', error); }
}
app.setPath('downloads', profile.download_dir);
// HOME/USERPROFILE is intentionally redirected to the per-sandbox profile.
// Bind Electron's known-folder lookups to directories created by the host
// launcher; otherwise the Windows native picker opens the isolated Desktop path
// before it exists and displays "Location is not available".
app.setPath('desktop', path.join(profile.home_dir, 'Desktop'));
app.setPath('documents', path.join(profile.home_dir, 'Documents'));
app.commandLine.appendSwitch('proxy-server', profile.proxy_url);
app.commandLine.appendSwitch('proxy-bypass-list', 'localhost;127.0.0.1;[::1]');
app.commandLine.appendSwitch('disable-quic');
app.commandLine.appendSwitch('webrtc-ip-handling-policy', 'disable_non_proxied_udp');
app.commandLine.appendSwitch('force-webrtc-ip-handling-policy', 'disable_non_proxied_udp');
app.commandLine.appendSwitch('lang', profile.language);
if (profile.user_agent) app.commandLine.appendSwitch('user-agent', profile.user_agent);
audit('bootstrap_electron_configured', {launch_id: profile.launch_id});

// BEGIN CODE_SANDBOX_LATE_SWITCHES
// Since 18.35363.2 the upstream preloader refuses to start when
// host-resolver-rules is on the command line, and removes use-mock-keychain
// (Chromium would then key cookies with the official Claude's login-keychain
// item). Both checks run once, synchronously, before require("./index.js").
// The switches are therefore added from __csb(), after those checks and
// before app ready; upstream never reads them again. Removal of the mock
// keychain switch is refused outright, and app ready re-checks both.
const lateHostResolverRules = 'MAP * ~NOTFOUND , EXCLUDE localhost , EXCLUDE 127.0.0.1 , EXCLUDE [::1]';
const lateMockKeychain = profile.host_platform !== 'windows';
if (lateMockKeychain && app.commandLine && typeof app.commandLine.removeSwitch === 'function') {
  const commandLine = app.commandLine, removeSwitch = commandLine.removeSwitch.bind(commandLine);
  const guardedRemoveSwitch = (name, ...rest) => {
    if (String(name) === 'use-mock-keychain') { audit('mock_keychain_remove_blocked'); return; }
    return removeSwitch(name, ...rest);
  };
  replaceFunction(commandLine, 'removeSwitch', guardedRemoveSwitch);
  if (commandLine.removeSwitch !== guardedRemoveSwitch) audit('mock_keychain_remove_guard_unavailable');
}
function lateSwitchState() {
  return {hrr: app.commandLine.getSwitchValue('host-resolver-rules') === lateHostResolverRules,
    mock_keychain: !lateMockKeychain || app.commandLine.hasSwitch('use-mock-keychain'),
    proxy: app.commandLine.getSwitchValue('proxy-server') === profile.proxy_url};
}
function applyLateSwitches() {
  // No local name resolution: lookups happen at the proxy or fail closed.
  // The literal is the one lateHostResolverRules names (late-switches_test.cjs).
  if (!app.commandLine.hasSwitch('host-resolver-rules')) app.commandLine.appendSwitch('host-resolver-rules', 'MAP * ~NOTFOUND , EXCLUDE localhost , EXCLUDE 127.0.0.1 , EXCLUDE [::1]');
  if (lateMockKeychain && !app.commandLine.hasSwitch('use-mock-keychain')) app.commandLine.appendSwitch('use-mock-keychain');
  const state = lateSwitchState();
  audit('late_switches_applied', state);
  // Local name resolution, the official login keychain or a replaced proxy
  // would each run Desktop outside the sandbox network or identity.
  if (!state.hrr || !state.mock_keychain || !state.proxy) fatal('late_switches', 'late switch verification failed');
}
app.whenReady().then(() => {
  const state = lateSwitchState();
  if (state.hrr && state.mock_keychain && state.proxy) return;
  audit('dns_boundary_missing', state);
  app.exit(78);
});
// END CODE_SANDBOX_LATE_SWITCHES

// User-clicked web links open in the host's default browser; authorization
// URLs, Claude callback schemes and opens with no recent user input stay
// blocked (login-guide.cjs). Only protocol and host are audited, never the path.
const externalLinkPolicy = isolatedLoginGuide.createExternalLinkPolicy();
if (shell && typeof shell.openExternal === 'function') {
  const originalOpenExternal = shell.openExternal.bind(shell);
  replaceFunction(shell, 'openExternal', async function guardedExternal(target, options) {
    const decision = externalLinkPolicy.decide(target, {blockHostProcesses: !!profile.block_host_processes});
    if (!decision.allow) {
      audit('external_browser_blocked', {protocol: decision.protocol, host: decision.host, reason: decision.reason});
      if (decision.reason === 'anthropic_domain') identitySurface.showAnthropicLinkNotice(dialog);
      throw new Error('External browser navigation is disabled in Code Sandbox Claude');
    }
    audit('external_browser_opened', {protocol: decision.protocol, host: decision.host});
    return originalOpenExternal(target, options);
  });
}
// H30: Office documents and official-Claude document types never leave
// through shell.openPath; osascript never drives another application.
require(path.join(path.dirname(path.resolve(profilePath)), 'host-app-handoff.cjs')).install({shell, childProcess, replaceFunction, audit});
// This is a customized, ad-hoc-signed isolated build. It can never self-update:
// the upstream autoUpdater would replace our patched ASAR and break isolation.
// Any update entry point (menu button, IPC-driven check, quitAndInstall) shows a
// static notice instead of contacting the update server. The notice directs the
// user to the developer for an updated isolated build.
function showIsolatedUpdateNotice() {
  audit('upstream_update_blocked');
  try {
    if (!dialog || typeof dialog.showMessageBox !== 'function') return;
    const parent = (() => {
      try {
        const wins = BrowserWindow ? BrowserWindow.getAllWindows() : [];
        return wins && wins.length > 0 ? wins[0] : undefined;
      } catch { return undefined; }
    })();
    const options = {
      type: 'info',
      title: '隔离版本',
      message: '这是隔离定制版本，无法直接更新',
      detail: '这是我们定制的隔离版本 Claude，无法直接更新，也不可以直接更新。\n\n如有更新需求，请联系开发者 zanel1u 进行更新。',
      buttons: ['我知道了'],
      defaultId: 0,
      noLink: true,
    };
    if (parent) dialog.showMessageBox(parent, options).catch(() => {});
    else dialog.showMessageBox(options).catch(() => {});
  } catch {}
}
if (autoUpdater) {
  // checkForUpdates 会被 Claude 启动后的自动后台周期检查触发——静默阻止(只记 audit),
  // 不弹窗打扰。只有用户主动点「重启更新/下载更新」(quitAndInstall/downloadUpdate)才弹提示。
  replaceFunction(autoUpdater, 'checkForUpdates', function silentBlockAutoUpdate() {
    audit('upstream_update_blocked', {silent: true});
  });
  replaceFunction(autoUpdater, 'quitAndInstall', showIsolatedUpdateNotice);
  if (typeof autoUpdater.downloadUpdate === 'function') {
    replaceFunction(autoUpdater, 'downloadUpdate', showIsolatedUpdateNotice);
  }
}

// Cowork stays an upstream LocalAgentMode session that runs on this computer
// through the split SDK. It must never receive sshConfig, remoteTarget or
// wslConfig, and its renderer must have attested the local route first.
const forceDisableHostLoopSuffix = '_$_ClaudeVM_$_setForceDisableHostLoop';
const coworkLocalStartSuffix = '_$_LocalAgentModeSessions_$_start';

// BEGIN CODE_SANDBOX_COWORK_REMOTE_FOLDER_FENCE
// A cloud (cse_*) Cowork session reaches folders on this computer only
// through this main-process grant (the remote-tools device bridge then serves
// them). The isolated Desktop runs Cowork in the local sandbox only, so the
// grant is refused with a readable reason instead of letting local files
// leave the device. Folder paths are never logged.
const remoteFolderGrantSuffix = '_$_LocalAgentModeSessions_$_grantRemoteSessionFolders';
const remoteFolderGrantBlockedMessage = '隔离环境只允许在本地沙箱运行 Cowork，已阻止把本机文件夹交给云端会话。';
function isRemoteFolderGrantChannel(channel) {
  return String(channel || '').endsWith(remoteFolderGrantSuffix);
}
function remoteFolderGrantTarget(sessionId) {
  if (typeof sessionId !== 'string') return typeof sessionId;
  if (sessionId.startsWith('cse_')) return 'cloud_session';
  return sessionId === '' ? 'empty' : 'other';
}
function remoteFolderGrantBlockedHandler(channel, scope, notify) {
  return async function (_event, sessionId, folders) {
    audit('cowork_remote_folder_grant_blocked', {channel: String(channel || ''), scope, target: remoteFolderGrantTarget(sessionId),
      folder_count: Array.isArray(folders) ? folders.length : 0});
    try { notify(); } catch {}
    throw new Error(remoteFolderGrantBlockedMessage);
  };
}
// END CODE_SANDBOX_COWORK_REMOTE_FOLDER_FENCE

// BEGIN CODE_SANDBOX_DESKTOP_APP_FEATURES
// Diagnostics: the composer routes Cowork locally only when the Desktop
// reports yukonSilver "supported". Record each distinct status/code pair it
// hands the renderer (no other feature data, no account data).
const appFeaturesSuffix = '_$_AppFeatures_$_getSupportedFeatures';
function isAppFeaturesChannel(channel) {
  return String(channel || '').endsWith(appFeaturesSuffix);
}
function appFeatureSummary(feature) {
  if (!feature || typeof feature !== 'object') return null;
  return {status: String(feature.status || ''), code: typeof feature.unsupportedCode === 'string' ? feature.unsupportedCode : null};
}
// Cowork runs on this computer through the split SDK and never in Claude's
// built-in VM, so a yukonSilver refusal that only describes that VM's host
// requirements (packaging, Hyper-V compute service, OS build, virtualization)
// must not push the composer to a cloud session. Policy and user refusals
// (disabled_by_*) are reported unchanged.
const yukonSilverVMOnlyCodes = new Set(['msix_required', 'hcs_not_available', 'unsupported_os_version',
  'virtualization_entitlement_missing', 'virtualization_not_available']);
function localCoworkAppFeatures(result) {
  const feature = result && result.yukonSilver;
  if (!feature || feature.status !== 'unsupported' || !yukonSilverVMOnlyCodes.has(feature.unsupportedCode)) return result;
  const next = {...result};
  for (const key of ['yukonSilver', 'yukonSilverGems', 'yukonSilverGemsCache']) {
    if (next[key] && next[key].status === 'unsupported' && yukonSilverVMOnlyCodes.has(next[key].unsupportedCode)) next[key] = {status: 'supported'};
  }
  return next;
}
function observedAppFeaturesHandler(listener, scope) {
  let last = '';
  return async function (...args) {
    const upstream = await listener.apply(this, args);
    let result = upstream;
    try {
      result = localCoworkAppFeatures(upstream);
      const summary = {scope, yukon_silver: appFeatureSummary(upstream && upstream.yukonSilver), local_override: result !== upstream};
      const key = JSON.stringify(summary);
      if (key !== last) { last = key; audit('desktop_app_features_observed', summary); }
    } catch {}
    return result;
  };
}
// END CODE_SANDBOX_DESKTOP_APP_FEATURES

// One notice per burst: a composer can ask for several folders at once.
let remoteCoworkNoticeShownAt = 0;
function showRemoteCoworkBlockedNotice() {
  const now = Date.now();
  if (now - remoteCoworkNoticeShownAt < 10000) return;
  remoteCoworkNoticeShownAt = now;
  if (!dialog || typeof dialog.showMessageBox !== 'function') return;
  const parent = (() => {
    try {
      const focused = BrowserWindow && BrowserWindow.getFocusedWindow ? BrowserWindow.getFocusedWindow() : null;
      if (focused) return focused;
      const wins = BrowserWindow ? BrowserWindow.getAllWindows() : [];
      return wins && wins.length > 0 ? wins[0] : undefined;
    } catch { return undefined; }
  })();
  const options = {
    type: 'warning',
    title: 'Cowork 只在本地沙箱运行',
    message: remoteFolderGrantBlockedMessage,
    detail: '这次 Cowork 被 Claude 安排成了云端会话。为避免本机文件被上传，已拒绝把文件夹交给它。请重新打开 Claude 后再试；如果仍出现，请把诊断信息发给我们。',
    buttons: ['我知道了'],
    defaultId: 0,
    noLink: true,
  };
  if (parent) dialog.showMessageBox(parent, options).catch(() => {});
  else dialog.showMessageBox(options).catch(() => {});
}
function isForceDisableHostLoopChannel(channel) {
  return String(channel || '').endsWith(forceDisableHostLoopSuffix);
}
function isCoworkLocalStartChannel(channel) {
  return String(channel || '').endsWith(coworkLocalStartSuffix);
}
function coworkLocalStartHandler(listener, scope, registeredContents = null) {
  return async function (event, ...args) {
    const requestContents = registeredContents || event && event.sender || null;
    if (requestContents) {
      const routeState = coworkLocalRouteState(requestContents);
      if (routeState.failure || !routeState.routeAttested || !routeState.networkBlockReady
        || profile.desktop_contract?.split_web_route_required !== false && !routeState.splitWebRouteBound) {
        audit('cowork_local_start_rejected_unattested_renderer', {scope, contents_id: requestContents.id, failure: String(routeState.failure || '')});
        throw new Error('Cowork renderer has not completed local route and network attestation');
      }
    } else if (coworkLocalRouteOutcome !== 'ready') {
      throw new Error('Cowork local route and network attestation is not ready');
    }
    const info = args[0];
    if (!info || typeof info !== 'object') throw new Error('Cowork start request is missing session info');
    if (info.sshConfig || info.remoteTarget || info.wslConfig) {
      audit('cowork_local_start_rejected_remote_target', {
        scope,
        ssh: !!info.sshConfig,
        remote: !!info.remoteTarget,
        wsl: !!info.wslConfig,
      });
      throw new Error('Cowork cannot start with a remote target');
    }
    await splitSDKHook.prepare();
    if (!splitSDKHook.coworkEnabled()) throw new Error('当前组织策略不允许在本机运行 Cowork');
    audit('split_sdk_cowork_start_requested');
    audit('cowork_local_start_requested', {
      scope,
      folder_count: Array.isArray(info.userSelectedFolders) ? info.userSelectedFolders.length : 0,
      file_count: Array.isArray(info.userSelectedFiles) ? info.userSelectedFiles.length : 0,
    });
    const result = await listener.call(this, event, ...args);
    const sessionID = result && typeof result.sessionId === 'string' ? result.sessionId : '';
    if (!sessionID.startsWith('local_')) {
      audit('cowork_local_start_rejected_session_identity', {scope, session_id: sessionID.slice(0, 24)});
      throw new Error('Cowork did not create a local session');
    }
    audit('cowork_local_session_started', {scope, session_id: sessionID});
    return result;
  };
}
// Cowork runs in the native host loop. The ad-hoc clone cannot use Claude's
// built-in VM, so the renderer's built-in VM state probes are answered as a
// ready, supported platform and VM start/download requests are acknowledged
// without starting anything. Return shapes match the native handlers.
function claudeVMProbeResult(channel, scope) {
  const value = String(channel || '');
  const neutralized = claudeVMReadyStateResult(value);
  if (neutralized) {
    audit('claude_vm_state_neutralized', {channel: value, scope});
    return neutralized;
  }
  if (value.includes('_$_ClaudeVM_$_')) {
    audit('claude_vm_channel_seen', {channel: value, scope});
  }
  return null;
}
function claudeVMReadyStateResult(value) {
  if (value.endsWith('_$_ClaudeVM_$_isHostLoopModeEnabled')) return () => splitSDKHook.coworkEnabled();
  if (value.endsWith('_$_ClaudeVM_$_isHostLoopDevOverrideActive')) return () => false;
  if (value.endsWith('_$_ClaudeVM_$_startVM') || value.endsWith('_$_ClaudeVM_$_download')) return () => ({success: true});
  if (value.endsWith('_$_ClaudeVM_$_getDownloadStatus') || value.endsWith('_$_ClaudeVM_$_getRunningStatus')) return () => 'ready';
  if (value.endsWith('_$_ClaudeVM_$_checkVirtualMachinePlatform')) return () => true;
  if (value.endsWith('_$_ClaudeVM_$_enableVirtualMachinePlatform')) return () => ({success: true, restartNeeded: false});
  if (value.endsWith('_$_ClaudeVM_$_restartAfterVMPInstall')) return () => false;
  if (value.endsWith('_$_ClaudeVM_$_apiReachability')) return () => true;
  if (value.endsWith('_$_ClaudeVM_$_setYukonSilverConfig')) return () => ({success: true});
  return null;
}
// Shared by the global ipcMain.handle hook and each WebContents' scoped
// ipc.handle hook (Electron 36+ registers EIPC handlers per WebContents).
function guardedDesktopHandler(channel, listener, scope, contents = null) {
  const channelName = String(channel || '');
  listener = eipcPolicy.wrapHandler(channel, listener, scope, contents);
  listener = isolatedLoginGuide.guardGoogleLoginHandler(channel, listener, audit);
  listener = desktopPermissionHandler(channel, listener);
  if (sessionGroupSidebar) listener = sessionGroupSidebar.wrapHandler(channel, listener);
  if (isForceDisableHostLoopChannel(channel)) {
    // Keep the native host loop enabled: Cowork runs on this computer.
    audit('cowork_local_host_loop_force_registered', {channel: channelName, scope});
    return function (event) { return listener.call(this, event, false); };
  }
  if (isRemoteFolderGrantChannel(channel)) {
    audit('cowork_remote_folder_grant_fence_registered', {channel: channelName, scope});
    return remoteFolderGrantBlockedHandler(channelName, scope, showRemoteCoworkBlockedNotice);
  }
  if (isAppFeaturesChannel(channel)) return observedAppFeaturesHandler(listener, scope);
  if (isCoworkLocalStartChannel(channel)) {
    if (contents) markCoworkLocalContents(contents);
    audit('cowork_local_start_hook_registered', {channel: channelName, scope});
    return coworkLocalStartHandler(listener, scope, contents);
  }
  const vmResult = claudeVMProbeResult(channel, scope);
  if (vmResult) return function () { return vmResult(); };
  return listener;
}
const {ipcMain} = electron;
// BEGIN CODE_SANDBOX_EIPC_POLICY
// Table-driven EIPC policy (eipc-policy*.cjs). It runs innermost in
// guardedDesktopHandler and mounts its own ipc.on, send, service worker and
// session preload hooks. Draft-ahead joins the Cowork local route attestation.
const eipcPolicy = require(path.join(path.dirname(path.resolve(profilePath)), 'eipc-policy.cjs')).install({electron, audit,
  checks: {coworkRouteUnready: (_args, {event, contents}) => !coworkLocalDraftReady(contents || event?.sender || null)}});
function coworkLocalDraftReady(contents) {
  // Read-only: an unregistered WebContents never gets a route state here.
  const state = contents && !contents.isDestroyed?.() ? coworkLocalRouteStates.get(contents) : null;
  return !!state && !state.failure && state.routeAttested && state.networkBlockReady && splitSDKHook.coworkEnabled()
    && (profile.desktop_contract?.split_web_route_required === false || !!state.splitWebRouteBound);
}
// END CODE_SANDBOX_EIPC_POLICY
if (ipcMain && typeof ipcMain.on === 'function') {
  if (sessionGroupSidebar) ipcMain.on('code-sandbox:sidebar-user-input', (event) => {
    const sender = event?.sender;
    if (sender && !sender.isDestroyed?.() && trustedClaudeURL(event.senderFrame?.url) &&
        splitRendererGuards.get(sender.id)?.contents === sender) sessionGroupSidebar.markInteraction();
  });
  ipcMain.on('code-sandbox:bootstrap-complete', (event) => {
    const contents = event && event.sender;
    if (coworkLocalAppQuitting || !contents || contents.isDestroyed?.() || !coworkLocalRouteStates.has(contents) || !trustedClaudeRenderer(contents)) return;
    refreshCoworkLocalRendererMode(contents);
    void probeCoworkLocalRoute(contents);
  });
  // The session preload hides the page's way to lend folders to a cloud
  // session. Record whether that happened (a count only) so a page that still
  // offers it is visible in the audit; the main-process fence stays either way.
  ipcMain.on('code-sandbox:remote-folder-lending', (event, report) => {
    const contents = event && event.sender;
    if (!contents || contents.isDestroyed?.() || !trustedClaudeURL(event.senderFrame?.url)) return;
    const outcome = report && report.outcome === 'hidden' ? 'hidden' : 'unpatched';
    const hidden = Number.isInteger(report && report.hidden) && report.hidden >= 0 && report.hidden <= 2 ? report.hidden : 0;
    audit('cowork_remote_folder_lending_' + outcome, {launch_id: profile.launch_id, contents_id: contents.id, hidden});
  });
}
if (ipcMain && typeof ipcMain.handle === 'function') {
  const originalHandle = ipcMain.handle.bind(ipcMain);
  replaceFunction(ipcMain, 'handle', function guardedHandle(channel, listener, ...rest) {
    return originalHandle(channel, guardedDesktopHandler(channel, listener, 'main'), ...rest);
  });
  audit('guarded_handle_installed', {launch_id: profile.launch_id});
}
// 诊断探针:拦截对 vm-support-probe.json 的写,记录 Claude 实际 probe 出的 virtSupport,
// 用以确认 CLAUDE_E2E_ASSUME_VM_SUPPORTED 是否真让门禁短路(若仍写 entitlement_missing 则未生效)。
try {
  for (const writeFn of ['writeFileSync', 'writeFile']) {
    const original = fs[writeFn];
    if (typeof original !== 'function') continue;
    replaceFunction(fs, writeFn, function (target, data, ...rest) {
      try {
        if (typeof target === 'string' && target.includes('vm-support-probe.json')) {
          audit('vm_support_probe_written', {content: String(data).slice(0, 200), env: String(process.env.CLAUDE_E2E_ASSUME_VM_SUPPORTED || '')});
        }
      } catch {}
      return original.call(this, target, data, ...rest);
    });
  }
} catch {}

// BEGIN CODE_SANDBOX_WORKSPACE_LABELS
// Read the existing verified mapping registry; labels never become paths or
// repository identities. No Git metadata or source files are consulted.
function readWorkspaceDisplayLabels(includeAdditional = false) {
  try {
    const file = path.join(profile.user_data_dir, 'code-workspaces.json');
    const stat = fs.lstatSync(file);
    if (!stat.isFile() || stat.isSymbolicLink() || stat.size > 1024 * 1024) return [];
    const registry = JSON.parse(fs.readFileSync(file, 'utf8'));
    if (registry.version !== 2 || !Array.isArray(registry.entries)) return [];
    return registry.entries.slice(0, 512).flatMap((entry) => {
      if ((entry.scope !== 'cwd' && !(includeAdditional && entry.scope === 'additional')) || typeof entry.host_path !== 'string' ||
          !/^\/workspace\/hot\/[^/]+--cs-[0-9a-f]{8}$/.test(entry.guest_path || '') ||
          !Array.isArray(entry.session_ids)) return [];
      const label = entry.host_path.replaceAll('\\', '/').replace(/\/+$/, '').split('/').pop();
      if (!label || /[\x00-\x1f\x7f]/.test(label) || label.length > 255) return [];
      const sessionIds = entry.session_ids.filter((id) => /^local_[a-zA-Z0-9-]{1,100}$/.test(id));
      return [{label, guestPath: entry.guest_path, sessionIds}];
    });
  } catch { return []; }
}
// END CODE_SANDBOX_WORKSPACE_LABELS

const rendererPersona = JSON.stringify({
  platform: profile.navigator_platform,
  language: profile.language,
  languages: profile.languages,
  timezone: profile.timezone,
  forceLocalFeatureKey: profile.desktop_contract && profile.desktop_contract.force_local_feature_key,
  workspaceLabels: readWorkspaceDisplayLabels(),
});
const rendererGuard = `(() => {
  const guardMarker = '__codeSandboxIsolatedGuardLoaded';
  if (globalThis[guardMarker]) return;
  try { Object.defineProperty(globalThis, guardMarker, {configurable: false, value: true}); }
  catch { globalThis[guardMarker] = true; }
  const p = ${rendererPersona};
  const define = (o, k, v) => { try { Object.defineProperty(o, k, {configurable: true, get: () => v}); } catch {} };

  // Claude's web composer defaults Cowork submissions to cloud cse_* sessions
  // even when Desktop local APIs exist.  Its official
  // dramatic_shrimp_force_local flag selects the built-in local route before
  // submission. Overlay only the raw org_growthbook feature inside bootstrap
  // responses in this renderer; no cloud account setting is written and every
  // other response is byte-for-byte untouched.
  const routeMarker = '__codeSandboxCoworkLocalRouteOverlay';
  const forceLocalFeatureKey = String(p.forceLocalFeatureKey || '');
  // org_growthbook keys every feature by the Java string hash of its name.
  const growthbookFeatureKey = (name) => String([...name].reduce((hash, ch) => (Math.imul(hash, 31) + ch.charCodeAt(0)) >>> 0, 0));
  const servedFeatureValue = (feature) => feature === undefined ? 'missing'
    : typeof feature?.defaultValue === 'boolean' ? feature.defaultValue : typeof feature?.defaultValue;
  const coworkGateFeatureKey = growthbookFeatureKey('yukon_silver');
  const keylessDeviceRoutingFeatureKey = growthbookFeatureKey('cowork_keyless_device_routing');
  const deviceGateFeatureKeys = ['cowork_keyless_device_routing', 'trusted_device_self_attestation', 'cowork_remote_device_revoked_reenroll']
    .map((name) => [name, growthbookFeatureKey(name)]);
  const nativeFetch = typeof globalThis.fetch === 'function' ? globalThis.fetch.bind(globalThis) : null;
  const routeState = {featureKey: forceLocalFeatureKey, bootstrapRoute: null, authRequired: false, originalKeyPresent: false, hits: 0, failures: 0, challenges: 0, bootstrapUnavailable: false, remoteBlocked: 0, lastError: null};
  const routeSnapshot = () => Object.freeze({...routeState});
  const notifyRoute = () => { try { globalThis.dispatchEvent?.(new Event('code-sandbox:bootstrap-complete')); } catch {} };
  try { Object.defineProperty(globalThis, routeMarker, {configurable: false, get: routeSnapshot}); }
  catch { globalThis[routeMarker] = routeSnapshot(); }
  if (nativeFetch) {
    const routedFetch = async (...args) => {
      let requestUrl;
      try {
        const input = args[0];
        requestUrl = new URL(typeof input === 'string' || input instanceof URL ? String(input) : String(input && input.url || ''), location.href);
      } catch { return nativeFetch(...args); }
      const input = args[0];
      const init = args[1];
      const method = String(init && init.method || input && input.method || 'GET').toUpperCase();
      const pathParts = requestUrl.pathname.split('/').filter(Boolean);
      if (method === 'POST' && pathParts.length === 5 && (pathParts[0] === 'api' || pathParts[0] === 'edge-api') && pathParts[1] === 'organizations' && pathParts[2] !== '' && pathParts[3] === 'cowork' && pathParts[4] === 'sessions') {
        routeState.remoteBlocked += 1;
        routeState.lastError = 'remote_session_blocked';
        throw new Error('Remote Cowork session creation is disabled by Cowork Local');
      }
      const bootstrapRequest = requestUrl.pathname === '/api/bootstrap' || requestUrl.pathname.startsWith('/api/bootstrap/') || requestUrl.pathname === '/edge-api/bootstrap' || requestUrl.pathname.startsWith('/edge-api/bootstrap/');
      let response;
      try { response = await nativeFetch(...args); }
      catch (error) {
        if (bootstrapRequest) {
          routeState.bootstrapUnavailable = true;
          routeState.bootstrapHTTP = null;
          routeState.bootstrapResponse = 'transport_error';
          routeState.lastError = 'fetch_failed';
          notifyRoute();
        }
        // Preserve the original rejection for Claude's own error/retry UI.
        throw error;
      }
      if (!bootstrapRequest) return response;
      routeState.bootstrapRoute = requestUrl.pathname.startsWith('/edge-api/') ? 'edge-api' : 'api';
      routeState.authRequired = response.status === 401 || response.status === 403;
      routeState.bootstrapHTTP = response.status;
      routeState.bootstrapResponse = response.headers.get('cf-mitigated') === 'challenge' ? 'cloudflare_challenge' : ((response.headers.get('content-type') || '').startsWith('application/json') ? 'json' : 'other');
      routeState.bootstrapUnavailable = !response.ok;
      if (!response.ok) {
        // HTTP availability and account access are owned by the upstream UI.
        // An error response cannot attest the feature overlay. The independent
        // host-loop acknowledgement AND active request blockers remain required.
        routeState.lastError = 'http_' + response.status;
        if (response.headers.get('cf-mitigated') === 'challenge') routeState.challenges += 1;
        notifyRoute();
        return response;
      }
      let payload;
      try { payload = await response.clone().json(); }
      catch (error) {
        routeState.bootstrapUnavailable = true;
        routeState.lastError = 'invalid_json';
        notifyRoute();
        return response;
      }
      routeState.authRequired = false;
      if (!payload || typeof payload !== 'object' || !payload.org_growthbook) { notifyRoute(); return response; }
      const growthbook = payload.org_growthbook;
      if (typeof growthbook !== 'object' || !growthbook.features || typeof growthbook.features !== 'object' || Array.isArray(growthbook.features)) {
        routeState.failures += 1;
        routeState.lastError = 'invalid_shape';
        notifyRoute();
        throw new Error('Cowork Local feature contract shape changed');
      }
      if (!/^\\d{1,20}$/.test(forceLocalFeatureKey)) {
        routeState.failures += 1;
        routeState.lastError = 'invalid_feature_key';
        notifyRoute();
        throw new Error('Cowork Local force-local feature key is invalid');
      }
      if (!Object.prototype.hasOwnProperty.call(growthbook.features, forceLocalFeatureKey)) {
        routeState.failures += 1;
        routeState.originalKeyPresent = false;
        routeState.lastError = 'missing_feature';
        notifyRoute();
        throw new Error('Cowork Local force-local feature is missing from bootstrap');
      }
      routeState.originalKeyPresent = true;
      const previous = growthbook.features[forceLocalFeatureKey];
      // Diagnostics only: what the account was served before the overlay.
      routeState.originalDefault = typeof previous?.defaultValue === 'boolean' ? previous.defaultValue : typeof previous?.defaultValue;
      routeState.originalRules = Array.isArray(previous?.rules) ? previous.rules.length : 0;
      // Diagnostics only: the Cowork rollout gate ("yukon_silver"), keyed like
      // every org_growthbook feature by the Java string hash of its name.
      const coworkGate = growthbook.features[coworkGateFeatureKey];
      routeState.coworkGate = servedFeatureValue(coworkGate);
      // A folder picked in Chat becomes a cloud chat that drives this computer
      // through the remote-tools device whenever the page holds a device
      // election, and the election comes from keyless device routing. With the
      // gate off the page has no election, so the pick turns the draft into a
      // local Cowork task (as on a Desktop that is served the gate off). Record
      // what was served, then serve it off in this renderer only.
      routeState.deviceGates = {};
      for (const [name, key] of deviceGateFeatureKeys) routeState.deviceGates[name] = servedFeatureValue(growthbook.features[key]);
      const keyless = growthbook.features[keylessDeviceRoutingFeatureKey];
      if (keyless !== undefined && keyless !== null && typeof keyless === 'object') {
        growthbook.features[keylessDeviceRoutingFeatureKey] = {...keyless, defaultValue: false, rules: []};
      }
      growthbook.features[forceLocalFeatureKey] = {
        ...(previous && typeof previous === 'object' ? previous : {}),
        defaultValue: true,
        rules: [],
      };
      routeState.hits += 1;
      routeState.failures = 0;
      routeState.lastError = null;
      notifyRoute();
      const headers = new Headers(response.headers);
      headers.delete('content-length');
      headers.delete('content-encoding');
      return new Response(JSON.stringify(payload), {status: response.status, statusText: response.statusText, headers});
    };
    // Claude's Datadog bootstrap wraps window.fetch by assignment. Keep the
    // property non-configurable, but permit that supported wrapper: it captures
    // this routedFetch as its inner transport, so the force-local overlay and
    // remote-session block remain in the call chain.
    try { Object.defineProperty(globalThis, 'fetch', {configurable: false, writable: true, value: routedFetch}); }
    catch { globalThis.fetch = routedFetch; }
  }
  // Presentation only: keep upstream Git URLs, cwd, session keys and actions.
  if (typeof document !== 'undefined' && typeof MutationObserver === 'function') {
    let labels = Array.isArray(p.workspaceLabels) ? p.workspaceLabels : [];
    let scheduled = false;
    let stopped = false;
    let projected = false;
    let bySession = new Map();
    const indexLabels = () => {
      bySession = new Map();
      for (const entry of labels) for (const id of entry.sessionIds) bySession.set(id, entry);
    };
    indexLabels();
    const remembered = new WeakMap();
    const rememberedAria = new WeakMap();
    const setAriaLabel = (button, label) => {
      const current = button.getAttribute('aria-label');
      const prior = rememberedAria.get(button);
      rememberedAria.set(button, {original: prior && current === prior.label ? prior.original : current, label});
      if (current !== label) button.setAttribute('aria-label', label);
    };
    const restoreLabel = (button) => {
      if (!button) return;
      const nodes = [button, ...button.querySelectorAll('span')];
      const walker = document.createTreeWalker(button, NodeFilter.SHOW_TEXT);
      for (let node = walker.nextNode(); node; node = walker.nextNode()) nodes.push(node);
      for (const node of nodes) {
        const prior = remembered.get(node);
        if (prior && node.textContent === prior.label && node.textContent !== prior.original) node.textContent = prior.original;
        remembered.delete(node);
      }
      const prior = rememberedAria.get(button);
      if (prior && button.getAttribute('aria-label') === prior.label) {
        if (prior.original === null) button.removeAttribute('aria-label');
        else if (prior.original !== prior.label) button.setAttribute('aria-label', prior.original);
      }
      rememberedAria.delete(button);
    };
    const setLabel = (button, label, expectedText) => {
      if (!button) return;
      const spans = [...button.querySelectorAll('span')];
      const leaf = spans.find((span) => span.classList.contains('truncate') && span.children.length === 0 && (!expectedText || span.textContent.trim() === expectedText));
      const walker = document.createTreeWalker(button, NodeFilter.SHOW_TEXT);
      let textNode = null;
      for (let next = walker.nextNode(); next; next = walker.nextNode()) {
        if (next.textContent.trim() === (expectedText || button.textContent.trim())) { textNode = next; break; }
      }
      const node = leaf || textNode || (button.children.length === 0 ? button : null);
      if (!node) return;
      const prior = remembered.get(node);
      const original = prior && node.textContent === prior.label ? prior.original : node.textContent;
      if (node.textContent !== label) node.textContent = label;
      remembered.set(node, {original, label});
      if (button.hasAttribute('aria-label')) setAriaLabel(button, label);
    };
    const apply = () => {
      scheduled = false;
      if (stopped || !document.body) return;
      if (labels.length === 0 && !projected) return;
      projected = labels.length > 0;
      // Presentation writes must not enqueue another presentation pass. Observe
      // upstream changes again after this synchronous projection has settled.
      observer.disconnect();
      try {
      // Resolve sidebar labels through real session rows, never a repository
      // string match: two folders may point to the same Git repository.
      const groups = new Map();
      for (const row of document.querySelectorAll('[data-row-key]')) {
        const key = row.getAttribute('data-row-key') || '';
        const entry = bySession.get(key.replace(/^code:/, ''));
        let group = row.parentElement;
        while (group && group !== document.body && !group.classList.contains('group/section')) group = group.parentElement;
        if (!group || group === document.body) continue;
        if (!groups.has(group)) groups.set(group, []);
        groups.get(group).push(entry);
      }
      // A shared heading has one owner. Mixed/unknown roots retain upstream
      // grouping; row-by-row writes would observe and retrigger each other.
      for (const [group, entries] of groups) {
        const entry = entries[0];
        const belongsToGroup = node => node.closest('[class~="group/section"]') === group;
        const toggle = [...group.querySelectorAll('[data-group-toggle]')].find(belongsToGroup);
        const adds = [...group.querySelectorAll('button[aria-label^="New session in "]')].filter(belongsToGroup);
        if (!entry || entries.some(other => !other || other.guestPath !== entry.guestPath || other.label !== entry.label)) {
          restoreLabel(toggle);
          for (const add of adds) restoreLabel(add);
          continue;
        }
        setLabel(toggle, entry.label);
        for (const add of adds) {
          const value = 'New session in ' + entry.label;
          setAriaLabel(add, value);
        }
      }
      // New-session folder pickers show the actual guest basename before a
      // session exists. Match that exact registered basename, never a repo name.
      const pickerButtons = document.querySelectorAll('button, [role="button"], [role="combobox"]');
      for (const entry of labels) {
        const leaf = entry.guestPath.split('/').pop();
        for (const button of pickerButtons) {
          if (button.textContent.includes(leaf) || button.getAttribute('aria-label') === leaf) setLabel(button, entry.label, leaf);
        }
      }
      const active = bySession.get(location.pathname.split('/').filter(Boolean).pop());
      if (!active || !location.pathname.includes('/epitaxy/')) return;
      const pane = document.querySelector('[aria-label="Primary pane"]') || document.querySelector('.epitaxy-root');
      if (!pane) return;
      const origin = pane.querySelector('[data-testid="epitaxy-origin-label"]');
      const button = origin?.closest('button') || [...pane.querySelectorAll('button')].find((item) => item.className.includes('max-w-[160px]') && item.querySelector('span.truncate'));
      if (button) {
        setLabel(button, active.label);
        const title = active.label + ' · 沙箱路径：' + active.guestPath;
        if (button.getAttribute('title') !== title) button.setAttribute('title', title);
      }
      } finally {
        if (!stopped && labels.length > 0) observer.observe(document, {childList: true, subtree: true, characterData: true});
      }
    };
    const schedule = () => { if (!scheduled) { scheduled = true; queueMicrotask(apply); } };
    Object.defineProperty(globalThis, '__codeSandboxWorkspaceDisplay', {value: Object.freeze({
      update(next) { labels = Array.isArray(next) ? next : []; indexLabels(); schedule(); },
    })});
    const selector = 'button, [role="button"], [role="combobox"], [data-row-key], [class~="group/section"]';
    const containsControl = node => node.nodeType === 1 && (node.matches(selector) || node.querySelector(selector));
    const observer = new MutationObserver(records => {
      const relevant = records.some(record => {
        const target = record.target.nodeType === 1 ? record.target : record.target.parentElement;
        if (target?.closest(selector)) return true;
        return record.type === 'childList' && [...record.addedNodes, ...record.removedNodes].some(containsControl);
      });
      if (relevant) schedule();
    });
    if (labels.length > 0) observer.observe(document, {childList: true, subtree: true, characterData: true});
    addEventListener('pagehide', () => { stopped = true; observer.disconnect(); }, {once: true});
    schedule();
  }
  define(Navigator.prototype, 'platform', p.platform);
  define(Navigator.prototype, 'language', p.language);
  define(Navigator.prototype, 'languages', Object.freeze([...p.languages]));
  // Hardware, screen and Intl stay native (plan §12 P3); the time zone comes
  // from the process TZ and the CDP override, not from a patched Intl.
})();`;

const coworkLocalRendererPreloadPath = path.join(path.dirname(path.resolve(profilePath)), 'cowork-local-renderer-preload.cjs');
process.env.CS_COWORK_LOCAL_RENDERER_GUARD_B64 = Buffer.from(rendererGuard, 'utf8').toString('base64');
function installCoworkLocalSessionPreload() {
  try {
    const current = session.defaultSession.getPreloads();
    const normalized = path.resolve(coworkLocalRendererPreloadPath);
    const next = current.some((entry) => path.resolve(entry) === normalized) ? current : [...current, normalized];
    session.defaultSession.setPreloads(next);
    if (!session.defaultSession.getPreloads().some((entry) => path.resolve(entry) === normalized)) {
      throw new Error('session.setPreloads did not retain the Cowork Local preload');
    }
    audit('cowork_local_session_preload_installed', {launch_id: profile.launch_id, preload_count: next.length});
  } catch (error) {
    audit('cowork_local_session_preload_failed', {launch_id: profile.launch_id, message: String(error && error.message || error)});
    throw error;
  }
}
if (app.isReady()) installCoworkLocalSessionPreload();
else app.prependOnceListener('ready', installCoworkLocalSessionPreload);

let coworkLocalAppQuitting = false;
app.once('before-quit', (_event) => {
  coworkLocalAppQuitting = true;
  audit('app_before_quit', {
    window_count: BrowserWindow ? BrowserWindow.getAllWindows().length : -1,
    exit_code: Number.isInteger(process.exitCode) ? process.exitCode : null,
  });
});
function releaseNativeQuitOwnerRead() {
  process.emit('code-sandbox-native-quit-released');
}
if(profile.lifecycle_control)Object.defineProperty(globalThis,'__codeSandboxBeforeNativeQuit',{value:desktopLifecycleModule.createNativeQuitGate(desktopLifecycle,profile.lifecycle_control,{onBegin:()=>audit('desktop_native_quit_drain_started',{launch_id:profile.launch_id}),onFailure:error=>{
 audit('desktop_writer_exit_unproven',{code:String(error.code||'unavailable')});
},onInterrupted:async()=>{},resumeQuit:()=>{releaseNativeQuitOwnerRead();app.quit();},forceQuit:()=>{releaseNativeQuitOwnerRead();app.exit(0);}})});
app.on('will-quit', (event) => {
 if(profile.lifecycle_control)globalThis.__codeSandboxBeforeNativeQuit(event);
});
app.once('will-quit', () => {
  audit('app_will_quit', {
    window_count: BrowserWindow ? BrowserWindow.getAllWindows().length : -1,
    exit_code: Number.isInteger(process.exitCode) ? process.exitCode : null,
  });
});
app.on('render-process-gone', (_event, contents, details) => {
  audit('render_process_gone', {
    contents_id: contents && contents.id,
    reason: String(details && details.reason || ''),
    exit_code: Number.isInteger(details && details.exitCode) ? details.exitCode : null,
  });
  void recoverManagedRenderer(contents, details).catch(() => audit('renderer_recovery_failed', {reason: 'recovery_error'}));
});

// BEGIN CODE_SANDBOX_RENDERER_RECOVERY
const managedRendererRecoveries = new WeakMap();
async function recoverManagedRenderer(contents, details) {
  if (coworkLocalAppQuitting || !contents || contents.isDestroyed?.() || !trustedClaudeRenderer(contents)
      || !['crashed', 'oom', 'killed', 'abnormal-exit'].includes(String(details && details.reason))) return;
  const attempts = managedRendererRecoveries.get(contents) || 0;
  if (attempts >= 1) {
    audit('renderer_recovery_failed', {contents_id: contents.id, reason: 'retry_exhausted'});
    const window = BrowserWindow.fromWebContents(contents);
    if (window && !window.isDestroyed()) {
      const decision = await dialog.showMessageBox(window, {type: 'warning', title: '桌面页面异常',
        message: '页面暂时无法恢复，已有会话数据仍保留。', detail: '可以重新加载页面，也可以稍后从 Code Sandbox 重新打开桌面。不会自动重新发送任务。',
        buttons: ['重新加载', '稍后'], defaultId: 0, cancelId: 1}).catch(() => ({response: 1}));
      if (decision.response === 0 && !coworkLocalAppQuitting && !contents.isDestroyed?.()) {
        managedRendererRecoveries.set(contents, 0);
        return recoverManagedRenderer(contents, details);
      }
    }
    return;
  }
  managedRendererRecoveries.set(contents, attempts + 1);
  audit('renderer_recovery_started', {contents_id: contents.id, attempt: attempts + 1});
  const state = coworkLocalRouteState(contents);
  state.failure = null; state.routeAttested = false; state.hostLoopForced = false;
  state.networkBlockReady = false; state.snapshot = null; state.document = null;
  try {
    await registerCoworkLocalRendererGuard(contents);
    if (!coworkLocalAppQuitting && !contents.isDestroyed?.()) contents.reload();
  } catch {
    audit('renderer_recovery_failed', {contents_id: contents.id, reason: 'registration_failed'});
  }
}
// END CODE_SANDBOX_RENDERER_RECOVERY
app.on('child-process-gone', (_event, details) => {
  audit('child_process_gone', {
    process_type: String(details && details.type || ''),
    reason: String(details && details.reason || ''),
    exit_code: Number.isInteger(details && details.exitCode) ? details.exitCode : null,
    service_name: String(details && details.serviceName || ''),
  });
});
// BEGIN CODE_SANDBOX_WINDOW_DIAGNOSTICS
function isolatedWindowStructure(window) {
  if (!window || window.isDestroyed?.()) return {destroyed: true};
  return {
    visible: window.isVisible?.() === true,
    bounds: window.getContentBounds?.(),
    contentProtected: window.isContentProtected?.() === true,
    children: (window.contentView?.children || []).map(view => ({
      bounds: view.getBounds?.(), visible: view.getVisible?.(),
      contents_id: view.webContents?.id,
      loading: view.webContents?.isLoading?.(),
      destroyed: view.webContents?.isDestroyed?.(),
    })),
  };
}
// END CODE_SANDBOX_WINDOW_DIAGNOSTICS
app.on('browser-window-created', (_event, window) => {
  const contentsID = window && window.webContents && window.webContents.id;
  audit('browser_window_created', {contents_id: contentsID});
  window.webContents?.once('did-finish-load', () => {
    const timer = setTimeout(() => {
      try { audit('browser_window_structure', {contents_id: contentsID, ...isolatedWindowStructure(window)}); }
      catch { audit('browser_window_structure_unavailable', {contents_id: contentsID}); }
    }, 5000);
    timer.unref?.();
  });
  window.once('ready-to-show', () => audit('browser_window_ready_to_show', {contents_id: contentsID}));
  window.on('show', () => audit('browser_window_shown', {contents_id: contentsID}));
  window.once('closed', () => audit('browser_window_closed', {contents_id: contentsID}));
  window.on('unresponsive', () => audit('browser_window_unresponsive', {contents_id: contentsID}));
});

function ensureRendererDebugger(contents) {
  if (!contents.debugger.__csFetchObserved) {
    Object.defineProperty(contents.debugger, '__csFetchObserved', {value: true});
    const original = contents.debugger.sendCommand.bind(contents.debugger);
    replaceFunction(contents.debugger, 'sendCommand', function(method, options, ...args) {
      if (method === 'Fetch.enable' || method === 'Fetch.disable')
        audit('split_sdk_fetch_configuration', {contents_id: contents.id, method, stages: (options?.patterns || []).map(p => p.requestStage || 'Request')});
      return original(method, options, ...args);
    });
  }
  if (!contents.debugger.isAttached()) contents.debugger.attach('1.3');
}

function isStaleCoworkLocalContinueError(error) {
  const message = String(error && error.message || error).toLowerCase();
  return message.includes('invalid interceptionid')
    || message.includes('no request with given id')
    || message.includes('no resource with given identifier')
    || message.includes('request no longer paused');
}

function isCoworkLocalDebuggerTeardownError(error) {
  const message = String(error && error.message || error).toLowerCase();
  return message.includes('target closed')
    || message.includes('session closed')
    || message.includes('debugger is not attached')
    || message.includes('debugger detached')
    || message.includes('no target with given id');
}

function failCoworkLocalRequestBlocker(contents, reason, details = {}) {
  const state = coworkLocalRouteState(contents);
  if (details.epoch !== undefined && (state.blockerEpoch !== details.epoch || state.blockerPhase !== 'active')) {
    audit('cowork_local_request_blocker_stale_epoch', {launch_id: profile.launch_id, contents_id: contents.id, reason, ...details});
    return;
  }
  if (typeof managedRequestBoundaryReady === 'function' && managedRequestBoundaryReady(contents)) {
    // CDP is a persona/compatibility aid, not the lifetime of the cloud-request
    // boundary. The independent session policy still denies those requests.
    state.networkBlockReady = true;
    state.blockerPhase = 'active';
    audit('cowork_local_debugger_degraded', {contents_id: contents.id, reason});
    return;
  }
  state.blockerPhase = 'failed';
  state.networkBlockReady = false;
  audit('cowork_local_request_blocker_failed', {launch_id: profile.launch_id, contents_id: contents.id, reason, ...details});
  settleCoworkLocalRouteFailure(contents, state, reason);
}

async function failCoworkLocalRequestBlockerAfterTeardownGrace(contents, reason, details, error) {
  if (isCoworkLocalDebuggerTeardownError(error)) {
    // CDP rejects pending commands in a microtask before Electron emits the
    // matching webContents destroyed/detach events. Give those lifecycle
    // events a bounded grace period to retire this epoch before treating a
    // live target as compromised. Unknown command failures remain immediately
    // fail-closed.
    // The permanent per-WebContents destroyed handler above retires the state.
    // Do not add a listener per paused request: a navigation can reject many
    // CDP commands at once and would otherwise exceed EventEmitter limits
    // before those short-lived listeners are released.
    await new Promise((resolve) => setTimeout(resolve, 50));
  }
  const state = coworkLocalRouteState(contents);
  const epoch = details && details.epoch;
  if (coworkLocalAppQuitting || contents.isDestroyed?.()) {
    if ((epoch === undefined || state.blockerEpoch === epoch) && state.blockerPhase === 'active') {
      state.blockerPhase = 'retired';
      state.networkBlockReady = false;
      audit('cowork_local_request_blocker_retired', {launch_id: profile.launch_id, contents_id: contents.id, reason, ...details});
    } else {
      audit('cowork_local_request_blocker_stale_epoch', {launch_id: profile.launch_id, contents_id: contents.id, reason, ...details});
    }
    return false;
  }
  if (epoch !== undefined && (state.blockerEpoch !== epoch || state.blockerPhase !== 'active')) {
    audit('cowork_local_request_blocker_stale_epoch', {launch_id: profile.launch_id, contents_id: contents.id, reason, ...details});
    return false;
  }
  failCoworkLocalRequestBlocker(contents, reason, details);
  return true;
}

function installCoworkLocalDebuggerRequestBlocker(contents) {
  const state = coworkLocalRouteState(contents);
  state.blockerEpoch = (state.blockerEpoch || 0) + 1;
  state.blockerPhase = 'active';
  if (contents.__codeSandboxCoworkLocalRequestBlockerInstalled) return;
  Object.defineProperty(contents, '__codeSandboxCoworkLocalRequestBlockerInstalled', {value: true});
  // Electron passes navigation details on the event (newer) and positionally (older).
  contents.on?.('did-start-navigation', (event, _url, isInPlace, isMainFrame) => {
    const main = typeof event?.isMainFrame === 'boolean' ? event.isMainFrame : isMainFrame;
    const sameDocument = typeof event?.isSameDocument === 'boolean' ? event.isSameDocument : isInPlace;
    if (main && !sameDocument) resetSplitCoworkWebRouteDocument(coworkLocalRouteState(contents));
  });
  contents.debugger.on('message', (_event, method, params, sessionId) => {
    const epoch = coworkLocalRouteState(contents).blockerEpoch;
    if (method !== 'Fetch.requestPaused' || !params || !params.requestId) return;
    if (isSplitCoworkWebRouteURL(params.request?.url))
      audit('split_sdk_route_intercept', {contents_id: contents.id, status: params.responseStatusCode || 0, resource: params.resourceType,
        asset: splitCoworkWebRouteAsset(params.request?.url)});
    if (isSplitCoworkWebRouteURL(params.request?.url)) {
      if (params.responseStatusCode || params.responseErrorReason) {
        void interceptSplitCoworkWebRoute(contents, params, sessionId);
      } else {
        const args = splitCoworkWebRouteKnownUnrelated(params.request?.url)
          ? {requestId: params.requestId} : {requestId: params.requestId, interceptResponse: true};
        const pending = sessionId ? contents.debugger.sendCommand('Fetch.continueRequest', args, sessionId)
          : contents.debugger.sendCommand('Fetch.continueRequest', args);
        void pending.catch(error => failCoworkLocalRequestBlockerAfterTeardownGrace(contents, 'request_intercept_failed', {epoch}, error));
      }
      return;
    }
    let block = false, pathFamily = '';
    try {
      const requestURL = new URL(String(params.request && params.request.url || ''));
      block = String(params.request && params.request.method || '').toUpperCase() === 'POST'
        && requestURL.protocol === 'https:'
        && requestURL.hostname === 'claude.ai'
        && /^\/(?:api|edge-api)\/organizations\/[^/]+\/cowork\/sessions\/?$/.test(requestURL.pathname);
      pathFamily = requestURL.pathname.split('/')[1] || '';
    } catch {}
    const command = block ? 'Fetch.failRequest' : 'Fetch.continueRequest';
    const commandParams = block
      ? {requestId: params.requestId, errorReason: 'BlockedByClient'}
      : {requestId: params.requestId};
    if (block) audit('cowork_local_remote_session_blocked', {launch_id: profile.launch_id, contents_id: contents.id, layer: 'debugger', path_family: pathFamily});
    // Electron reports the root CDP target with an empty session id. Passing
    // that empty string as the optional third argument is not equivalent to
    // omitting it: sendCommand rejects it with "Empty session id is not
    // allowed". Preserve child-target routing, but use the root overload for
    // root-target events.
    const commandPromise = typeof sessionId === 'string' && sessionId !== ''
      ? contents.debugger.sendCommand(command, commandParams, sessionId)
      : contents.debugger.sendCommand(command, commandParams);
    void commandPromise
      .catch((error) => {
        const current = coworkLocalRouteState(contents);
        const details = {blocked: block, epoch, message: String(error && error.message || error)};
        if (current.blockerEpoch !== epoch || current.blockerPhase !== 'active') {
          audit('cowork_local_request_blocker_stale_epoch', {launch_id: profile.launch_id, contents_id: contents.id, reason: 'request_intercept_failed', ...details});
          return;
        }
        if (!block && isStaleCoworkLocalContinueError(error)) {
          if (contents.debugger.isAttached?.() === true) {
            audit('cowork_local_request_continue_stale', {launch_id: profile.launch_id, contents_id: contents.id, ...details});
            return;
          }
          void failCoworkLocalRequestBlockerAfterTeardownGrace(
            contents,
            'request_intercept_failed',
            details,
            new Error(`debugger detached during stale continuation: ${details.message}`),
          );
          return;
        }
        void failCoworkLocalRequestBlockerAfterTeardownGrace(contents, 'request_intercept_failed', details, error);
      });
  });
  contents.debugger.on('detach', (_event, reason) => {
    const epoch = coworkLocalRouteState(contents).blockerEpoch;
    const detachReason = String(reason || '');
    void failCoworkLocalRequestBlockerAfterTeardownGrace(
      contents,
      'request_blocker_detached',
      {epoch, detach_reason: detachReason},
      new Error(`debugger detached: ${detachReason}`),
    );
  });
}

async function registerCoworkLocalRendererGuard(contents) {
  let epoch;
  try {
    ensureRendererDebugger(contents);
    installCoworkLocalDebuggerRequestBlocker(contents);
    epoch = coworkLocalRouteState(contents).blockerEpoch;
    // The native route patch is response-bound. Reusing a previous HTTP script
    // cache skips that boundary on upgrade; cookies and account storage stay put.
    await contents.debugger.sendCommand('Network.setCacheDisabled', {cacheDisabled: true});
    const registration = await contents.debugger.sendCommand('Page.addScriptToEvaluateOnNewDocument', {source: rendererGuard});
    if (!registration || typeof registration.identifier !== 'string' || registration.identifier === '') {
      throw new Error('Page.addScriptToEvaluateOnNewDocument returned no identifier');
    }
    // claude.ai serves the same API under /api and /edge-api; a cloud Cowork
    // session (including the composer's "__warming__" prewarm) can be created
    // through either, so both are fenced.
    const patterns = [{urlPattern: '*://claude.ai/api/organizations/*/cowork/sessions*', requestStage: 'Request'},
      {urlPattern: '*://claude.ai/edge-api/organizations/*/cowork/sessions*', requestStage: 'Request'},
      {urlPattern: splitCoworkWebRoute.urlPattern, requestStage: 'Request'}];
    await contents.debugger.sendCommand('Fetch.enable', {patterns});
    const state = coworkLocalRouteState(contents);
    if (state.blockerEpoch !== epoch || state.blockerPhase !== 'active' || coworkLocalAppQuitting || contents.isDestroyed?.()) {
      audit('cowork_local_route_guard_retired', {contents_id: contents.id, launch_id: profile.launch_id, epoch});
      return;
    }
    state.networkBlockReady = true;
    audit('cowork_local_request_blocker_ready', {contents_id: contents.id, launch_id: profile.launch_id});
    maybeSettleCoworkLocalRouteReady(contents, state);
    audit('cowork_local_route_guard_registered', {contents_id: contents.id, launch_id: profile.launch_id, identifier: registration.identifier});
  } catch (error) {
    const details = {epoch, message: String(error && error.message || error)};
    const failed = await failCoworkLocalRequestBlockerAfterTeardownGrace(contents, 'guard_registration_failed', details, error);
    if (!failed) {
      audit('cowork_local_route_guard_retired', {contents_id: contents && contents.id, launch_id: profile.launch_id, epoch});
      return;
    }
    audit('cowork_local_route_guard_failed', {contents_id: contents && contents.id, launch_id: profile.launch_id, ...details});
    if (typeof managedRequestBoundaryReady === 'function' && managedRequestBoundaryReady(contents)) return;
    throw error;
  }
}

async function applyRendererPersona(contents) {
  return identitySurface.applyRendererIdentity(contents);
}

const coworkLocalRouteStates = new WeakMap();
let resolveCoworkLocalRouteReady;
let rejectCoworkLocalRouteReady;
let coworkLocalRouteSettled = false;
let coworkLocalRouteOutcome = 'pending';
let managedBootstrapCoreReady = false;
let initialSplitRouteReloaded = false;
const coworkLocalRouteReadyPromise = new Promise((resolve, reject) => {
  resolveCoworkLocalRouteReady = resolve;
  rejectCoworkLocalRouteReady = reject;
});
// A renderer can fail before app.whenReady attaches its await. Mark the
// rejection handled here while preserving the original promise for the
// fail-closed startup gate below.
void coworkLocalRouteReadyPromise.catch(() => {});

function coworkLocalRouteState(contents) {
  let state = coworkLocalRouteStates.get(contents);
  if (!state) {
    state = {coworkCapable: false, routeAttested: false, hostLoopForced: false, networkBlockReady: false, probing: false, snapshot: null, document: null, failure: null, blockerEpoch: 0, blockerPhase: 'registering'};
    coworkLocalRouteStates.set(contents, state);
  }
  return state;
}

function settleCoworkLocalRouteFailure(contents, state, reason, snapshot) {
  if (coworkLocalAppQuitting || contents && contents.isDestroyed?.()) {
    state.blockerPhase = 'retired';
    state.networkBlockReady = false;
    audit('cowork_local_route_failure_retired', {launch_id: profile.launch_id, contents_id: contents && contents.id, reason});
    return;
  }
  state.failure = reason;
  state.routeAttested = false;
  state.snapshot = snapshot || state.snapshot;
  audit('cowork_local_route_failed', {launch_id: profile.launch_id, contents_id: contents && contents.id, reason, snapshot: state.snapshot, document: state.document});
  if (state.coworkCapable) {
    if (coworkLocalRouteOutcome === 'pending') {
      coworkLocalRouteSettled = true;
      coworkLocalRouteOutcome = 'degraded';
      resolveCoworkLocalRouteReady({degraded: true});
    } else if (coworkLocalRouteOutcome === 'ready') {
      coworkLocalRouteOutcome = 'degraded';
      audit('bootstrap_degraded', {reason: 'cowork_route_unavailable'});
    }
  }
  // Main-process request policy independently denies cloud Cowork creation.
  // The per-renderer failure gates local start IPC; login/sign-out remain usable.
}

function maybeSettleCoworkLocalRouteReady(contents, state) {
  if (coworkLocalAppQuitting || contents.isDestroyed?.()) {
    state.blockerPhase = 'retired';
    state.networkBlockReady = false;
    audit('cowork_local_request_blocker_retired', {launch_id: profile.launch_id, contents_id: contents.id, epoch: state.blockerEpoch, reason: 'contents_destroyed'});
    return;
  }
  // A document that reported no guard before the route bound is looked at
  // once more after binding (its refreshed successor may carry the guard);
  // without this nothing would probe it again.
  if (state.failure === 'guard_missing_first_document' && state.splitWebRouteBound && !state.reprobedAfterBind) {
    state.reprobedAfterBind = true;
    audit('cowork_local_route_reprobe', {launch_id: profile.launch_id, contents_id: contents.id});
    void Promise.resolve().then(() => probeCoworkLocalRoute(contents)).catch(() => {});
    return;
  }
  if (!state.coworkCapable || state.failure || !state.routeAttested || !state.networkBlockReady || state.blockerPhase !== 'active') return;
  // The claude.ai route rewrite must be bound unless the attested release
  // contract says otherwise; a release without the field requires it.
  if (profile.desktop_contract?.split_web_route_required !== false && !state.splitWebRouteBound) return;
  const snapshot = state.snapshot || {};
  const bootstrapOverlayAttested = snapshot.hits >= 1
    && snapshot.bootstrapUnavailable !== true && snapshot.authRequired !== true
    && snapshot.failures === 0
    && snapshot.originalKeyPresent === true
    && String(snapshot.featureKey || '') === String(profile.desktop_contract && profile.desktop_contract.force_local_feature_key || '');
  const hostLoopAttested = state.hostLoopForced === true
    && snapshot.failures === 0
    && snapshot.remoteBlocked === 0;
  if ((!bootstrapOverlayAttested && !hostLoopAttested) || !(state.document && state.document.bodyTextLength > 0)) {
    settleCoworkLocalRouteFailure(contents, state, 'invalid_attestation', snapshot);
    return;
  }
  const firstSettlement = !coworkLocalRouteSettled;
  const recovering = coworkLocalRouteOutcome === 'degraded';
  coworkLocalRouteSettled = true;
  coworkLocalRouteOutcome = 'ready';
  const mode = bootstrapOverlayAttested ? 'bootstrap_overlay' : 'host_loop_forced';
  audit('cowork_local_route_ready', {launch_id: profile.launch_id, contents_id: contents.id, reloads: 0, mode, snapshot, document: state.document});
  if (recovering && typeof managedBootstrapCoreReady !== 'undefined' && managedBootstrapCoreReady) audit('bootstrap_ready', {launch_id: profile.launch_id});
  if (firstSettlement) resolveCoworkLocalRouteReady({contentsId: contents.id, reloads: 0, mode, snapshot, document: state.document});
}

// A startup that already degraded (for example the first document loaded
// before the guard registered, guard_missing_first_document) still gets its
// one refresh: without it the route rewrite can never bind and the route
// never recovers. Only a route that reached ready is left alone.
function refreshInitialSplitRoute(contents, state) {
  if (profile.desktop_contract?.split_web_route_required === false || state.splitWebRouteBound || initialSplitRouteReloaded
    || coworkLocalRouteOutcome === 'ready' || !state.coworkCapable || !state.networkBlockReady
    || coworkLocalAppQuitting || contents.isDestroyed?.()) return false;
  if (!desktopLifecycle.idleForMaintenance()) {
    if (!state.splitRefreshTimer && (state.splitRefreshRetries || 0) < 20) {
      state.splitRefreshRetries = (state.splitRefreshRetries || 0) + 1;
      state.splitRefreshTimer = setTimeout(() => {
        state.splitRefreshTimer = null;
        refreshInitialSplitRoute(contents, state);
      }, 250);
      state.splitRefreshTimer?.unref?.();
    }
    return false;
  }
  // A cached initial document can finish before Electron attaches its debugger.
  // Revisit it once while task admission is still fenced; never reload live work.
  initialSplitRouteReloaded = true;
  audit('split_sdk_initial_document_refresh');
  contents.reloadIgnoringCache();
  return true;
}

function markCoworkLocalContents(contents) {
  const state = coworkLocalRouteState(contents);
  state.coworkCapable = true;
  audit('cowork_local_contents_registered', {launch_id: profile.launch_id, contents_id: contents.id});
  if (state.failure) settleCoworkLocalRouteFailure(contents, state, state.failure, state.snapshot);
  else maybeSettleCoworkLocalRouteReady(contents, state);
}

function trustedClaudeURL(rawURL) {
  try {
    const url = new URL(String(rawURL || ''));
    return url.protocol === 'https:' && url.hostname === 'claude.ai';
  } catch { return false; }
}

function trustedClaudeRenderer(contents) {
  return trustedClaudeURL(contents && contents.getURL ? contents.getURL() : '');
}

async function readCoworkLocalRouteSnapshot(contents) {
  const raw = await contents.executeJavaScript(`JSON.stringify({route: globalThis.__codeSandboxCoworkLocalRouteOverlay || null, document: {bodyTextLength: ((document.body && document.body.innerText) || '').trim().length}})`, true);
  if (typeof raw !== 'string') return null;
  try { return JSON.parse(raw); } catch { return null; }
}

async function probeCoworkLocalRoute(contents) {
  const state = coworkLocalRouteState(contents);
  if (coworkLocalAppQuitting || contents.isDestroyed?.() || state.probing || !trustedClaudeRenderer(contents)) return;
  if (state.routeRetryTimer) { clearTimeout(state.routeRetryTimer); state.routeRetryTimer = null; }
  state.probing = true;
  try {
    let observed = await readCoworkLocalRouteSnapshot(contents);
    if (!observed || !observed.route) {
      // The initial Claude document escaped the navigation gate. Install the
      // remote-session blocker in that document, then fail closed; reloading
      // Claude's in-memory bootstrap produces a permanent blank window.
      await contents.executeJavaScript(rendererGuard, true);
      settleCoworkLocalRouteFailure(contents, state, 'guard_missing_first_document');
      return;
    }
    for (let attempt = 0; attempt < 32; attempt += 1) {
      const snapshot = observed && observed.route;
      state.snapshot = snapshot;
      state.document = observed && observed.document;
      if (snapshot && snapshot.failures > 0) {
        settleCoworkLocalRouteFailure(contents, state, String(snapshot.lastError || 'renderer_contract_failure'), snapshot);
        return;
      }
      if (snapshot && snapshot.hits >= 1 && snapshot.bootstrapUnavailable !== true && snapshot.authRequired !== true && snapshot.failures === 0 && snapshot.originalKeyPresent === true && state.document && state.document.bodyTextLength > 0) {
        state.failure = null;
        state.routeAttested = true;
        audit('cowork_local_route_attested', {launch_id: profile.launch_id, contents_id: contents.id, reloads: 0, mode: 'bootstrap_overlay', snapshot, document: state.document});
        if (refreshInitialSplitRoute(contents, state)) return;
        maybeSettleCoworkLocalRouteReady(contents, state);
        return;
      }
      // Claude can hydrate org_growthbook in the first renderer and then open
      // Cowork in a second WebContents without issuing another bootstrap fetch.
      // An absent or unavailable bootstrap can therefore use
      // the exact upstream setForceDisableHostLoop(true) EIPC acknowledgement
      // as route attestation; it does not attest account access or connectivity.
      // The CDP POST blocker remains
      // mandatory, so a renderer can never fall through to remote Cowork.
      if (snapshot && snapshot.failures === 0 && state.hostLoopForced === true && state.document && state.document.bodyTextLength > 0) {
        state.failure = null;
        state.routeAttested = true;
        audit('cowork_local_route_attested', {launch_id: profile.launch_id, contents_id: contents.id, reloads: 0, mode: 'host_loop_forced', snapshot, document: state.document});
        if (refreshInitialSplitRoute(contents, state)) return;
        maybeSettleCoworkLocalRouteReady(contents, state);
        return;
      }
      await new Promise((resolve) => setTimeout(resolve, 250));
      observed = await readCoworkLocalRouteSnapshot(contents);
    }
    settleCoworkLocalRouteFailure(contents, state, state.snapshot && state.snapshot.hits >= 1 ? 'renderer_dom_empty' : 'bootstrap_overlay_timeout', state.snapshot);
    scheduleCoworkLocalRouteRetry(contents, state);
  } catch (error) {
    settleCoworkLocalRouteFailure(contents, state, 'probe_error:' + String(error && error.message || error), state.snapshot);
  } finally {
    state.probing = false;
  }
}

// Re-observe a slow initial document; never reload a live composer or relax a
// failed contract/network proof. A document gets at most two extra attempts.
function scheduleCoworkLocalRouteRetry(contents, state) {
  const retryable = () => ['renderer_dom_empty','bootstrap_overlay_timeout'].includes(state.failure);
  if (!state.coworkCapable || !retryable() || (state.routeRetryCount || 0) >= 2 || coworkLocalAppQuitting || contents.isDestroyed?.()) return;
  const epoch = state.blockerEpoch;
  const delay = state.routeRetryCount ? 4000 : 1000;
  state.routeRetryCount = (state.routeRetryCount || 0) + 1;
  state.routeRetryTimer = setTimeout(() => {
    state.routeRetryTimer = null;
    if (coworkLocalAppQuitting || contents.isDestroyed?.() || state.blockerEpoch !== epoch || !retryable()) return;
    void probeCoworkLocalRoute(contents);
  }, delay);
  state.routeRetryTimer?.unref?.();
}

function installCoworkLocalRouteAttestation(contents) {
  coworkLocalRouteState(contents);
  contents.on('did-finish-load', () => { const state = coworkLocalRouteState(contents); state.routeRetryCount = 0; void probeCoworkLocalRoute(contents); });
  contents.once?.('destroyed', () => { const state = coworkLocalRouteStates.get(contents); if (state?.routeRetryTimer) clearTimeout(state.routeRetryTimer); });
}

async function awaitCoworkLocalRouteReady() {
  // A cold sandbox start can take over 30 s to load the first claude.ai
  // document (observed 35 s). Only feature readiness waits this long:
  // isolation is attested separately, fail-closed, before this wait begins.
  const coworkLocalRouteAttestationTimeoutMs = 60000;
  let timeout;
  try {
    return await Promise.race([
      coworkLocalRouteReadyPromise,
      new Promise((_, reject) => { timeout = setTimeout(() => reject(new Error('Cowork Local route attestation timed out')), coworkLocalRouteAttestationTimeoutMs); }),
    ]);
  } finally {
    if (timeout) clearTimeout(timeout);
  }
}

// 诊断(260824 code-tab onboarding):「Set up and start coding」是远程 claude.ai 网页在
// 检测不到可用 code 运行环境时渲染的落地页(该文案不在本地 app.asar,已 grep 证实)。主进程
// 日志看不到网页内部判定,故在 claude.ai 页面加载后用 CDP Runtime.evaluate 抓取渲染态:
// 是否含 onboarding 文案、window.claude / eipc bridge 是否就位。不得记录 href、标题或
// body 文本；这些字段可能含会话 UUID、用户提示或签名 URL。
const codeTabDiagnosticExpr = `(() => {
  const out = {};
  try {
    const text = (document.body && document.body.innerText) || '';
    out.hasOnboarding = /set up and start coding|download for macos|start coding/i.test(text);
    out.bodyTextLength = text.trim().length;
    const visible = element => {
      const style = getComputedStyle(element);
      const box = element.getBoundingClientRect();
      return style.visibility === 'visible' && style.display !== 'none' && Number(style.opacity) > 0 && box.width > 0 && box.height > 0;
    };
    out.documentVisible = document.visibilityState === 'visible';
    out.visibleControls = [...document.querySelectorAll('button,a,input')].filter(visible).length;
    out.bodyVisible = Boolean(document.body && visible(document.body));
    out.viewport = {width: innerWidth, height: innerHeight};
  } catch (e) { out.textErr = String(e); }
  try { out.hasClaudeAppBindings = typeof window.claudeAppBindings !== 'undefined'; } catch (e) {}
  try { out.hasClaudeWeb = typeof globalThis['claude.web'] !== 'undefined'; } catch (e) {}
  // Cowork is "pinnable" (local) only when the renderer has the local start API.
  try { out.localAgentStart = typeof globalThis['claude.web']?.LocalAgentModeSessions?.start; } catch (e) {}
  try { out.remoteFolderLending = typeof globalThis['claude.web']?.LocalAgentModeSessions?.grantRemoteSessionFolders; } catch (e) {}
  try { out.coworkLocalRouteOverlay = globalThis.__codeSandboxCoworkLocalRouteOverlay ? {...globalThis.__codeSandboxCoworkLocalRouteOverlay} : null; } catch (e) {}
  try { out.readyState = document.readyState; } catch (e) {}
  return JSON.stringify(out);
})()`;
function installCodeTabDiagnostic(contents) {
  try {
    if (!contents || contents.isDestroyed()) return;
    const run = () => {
      try {
        const url = contents.getURL ? String(contents.getURL()) : '';
        if (!/claude\.ai|localhost|127\.0\.0\.1/.test(url)) return;
        setTimeout(() => {
          try {
            if (contents.isDestroyed()) return;
            contents.executeJavaScript(codeTabDiagnosticExpr, true)
              .then((result) => {
                let parsed = null;
                try { parsed = typeof result === 'string' ? JSON.parse(result) : result; } catch {}
                audit('renderer_code_tab_state', parsed || {invalid_result: true});
              })
              .catch((error) => audit('renderer_code_tab_state_failed', {message: String(error && error.message || error)}));
          } catch (error) {
            audit('renderer_code_tab_state_failed', {message: String(error && error.message || error)});
          }
        }, 3500);
      } catch {}
    };
    contents.on('did-finish-load', run);
    contents.on('did-navigate-in-page', run);
    const refreshLabels = () => {
      if (!contents.isDestroyed() && trustedClaudeURL(contents.getURL())) {
        const labels = JSON.stringify(readWorkspaceDisplayLabels());
        void contents.executeJavaScript('globalThis.__codeSandboxWorkspaceDisplay?.update(' + labels + ')', true).catch(() => {});
      }
    };
    contents.on('did-finish-load', refreshLabels);
    contents.on('did-navigate-in-page', refreshLabels);
    // Atomic registry publications during Local attachment/resume should
    // update an already-open picker/header without requiring navigation.
    let labelRefreshTimer = null;
    let labelWatcher = null;
    try {
      labelWatcher = fs.watch(profile.user_data_dir, {persistent: false}, (_event, filename) => {
        if (filename && String(filename) !== 'code-workspaces.json') return;
        if (labelRefreshTimer) clearTimeout(labelRefreshTimer);
        labelRefreshTimer = setTimeout(() => { labelRefreshTimer = null; refreshLabels(); }, 100);
      });
      labelWatcher.on('error', () => {
        labelWatcher?.close(); labelWatcher = null;
        audit('workspace_label_watch_unavailable', {});
      });
    } catch { audit('workspace_label_watch_unavailable', {}); }
    contents.once('destroyed', () => {
      if (labelRefreshTimer) clearTimeout(labelRefreshTimer);
      labelWatcher?.close();
    });
  } catch (error) {
    audit('renderer_code_tab_diag_install_failed', {message: String(error && error.message || error)});
  }
}

// Cowork runs through the native host loop on this computer. Persist the
// upstream preference through its own EIPC method; the main-process handler
// above clamps every call to false so web code cannot disable the host loop.
const forceCoworkLocalRendererModeExpr = `(() => new Promise((resolve) => {
  let attempts = 0;
  const apply = () => {
    try {
      const api = globalThis['claude.web'] && globalThis['claude.web'].ClaudeVM;
      if (api && typeof api.setForceDisableHostLoop === 'function') {
        Promise.resolve(api.setForceDisableHostLoop(false)).then(() => resolve('forced'), (error) => resolve('error:' + String(error)));
        return;
      }
    } catch (error) { resolve('error:' + String(error)); return; }
    if (++attempts >= 50) { resolve('unavailable'); return; }
    setTimeout(apply, 100);
  };
  apply();
}))()`;
function refreshCoworkLocalRendererMode(contents) {
  if (!contents || contents.isDestroyed() || !trustedClaudeRenderer(contents)) return;
  const state = coworkLocalRouteState(contents);
  if (state.hostLoopForced || state.forcing) return;
  state.forcing = true;
  Promise.resolve().then(() => contents.executeJavaScript(forceCoworkLocalRendererModeExpr, true))
    .then((result) => {
      if (coworkLocalAppQuitting || contents.isDestroyed()) return;
      const normalized = String(result || '');
      if (normalized === 'forced') state.hostLoopForced = true;
      audit('cowork_local_host_loop_forced', {contents_id: contents.id, result: normalized});
      if (state.hostLoopForced) void probeCoworkLocalRoute(contents);
    })
    .catch((error) => audit('cowork_local_host_loop_force_failed', {message: String(error && error.message || error)}))
    .finally(() => { state.forcing = false; });
}
function installCoworkLocalRendererMode(contents) {
  const run = () => refreshCoworkLocalRendererMode(contents);
  contents.on('did-finish-load', run);
}
app.on('web-contents-created', (_event, contents) => {
  claudeVMEvents.wrapSend(contents, audit);
  isolatedLoginGuide.installNavigationGuard(contents, audit);
  contents.on('input-event', (_event, input) => externalLinkPolicy.noteInput(input));
  contents.on('before-input-event', (_event, input) => externalLinkPolicy.noteInput(input));
  contents.on('dom-ready', () => { void contents.executeJavaScript(desktopPermissions.languageGuardSource()).catch(error => audit('isolated_language_guard_failed', {message: String(error)})); });
  contents.on('dom-ready', () => { void contents.executeJavaScript(isolatedLoginSettingsGuard).catch(error => audit('isolated_login_settings_guard_failed', {message: String(error)})); });
  installCoworkLocalRouteAttestation(contents);
  const routeReady = registerCoworkLocalRendererGuard(contents);
  const entry = {contents, ready: routeReady};
  splitRendererGuards.set(contents.id, entry);
  contents.once('destroyed', () => { if (splitRendererGuards.get(contents.id) === entry) splitRendererGuards.delete(contents.id); });
  // The guard above attached the debugger synchronously; apply the time zone
  // and language at once rather than after the route guard settles.
  void applyRendererPersona(contents);
  installCodeTabDiagnostic(contents);
  installCoworkLocalRendererMode(contents);
  // EIPC registers per-WebContents handlers through the scoped ipc.handle
  // (Electron 36+); the global ipcMain.handle hook never sees them.
  try {
    const scopedIpc = contents && contents.ipc;
    if (scopedIpc && typeof scopedIpc.handle === 'function') {
      const originalScopedHandle = scopedIpc.handle.bind(scopedIpc);
      replaceFunction(scopedIpc, 'handle', function guardedScopedHandle(channel, listener, ...rest) {
        return originalScopedHandle(channel, guardedDesktopHandler(channel, listener, 'webcontents', contents), ...rest);
      });
    }
  } catch (error) {
    audit('scoped_ipc_hook_failed', {message: String(error && error.message || error)});
  }
});
audit('bootstrap_ready_handler_registered', {launch_id: profile.launch_id, app_ready: app.isReady()});

app.whenReady().then(async () => {
  await managedBrowserSessionProxyReady(session.defaultSession);
  const userAgent = splitDesktopUserAgent(profile.user_agent || session.defaultSession.getUserAgent());
  session.defaultSession.setUserAgent(userAgent, profile.accept_languages);
  managedBootstrapCoreReady = true;
  const route = await awaitCoworkLocalRouteReady();
  if (route && route.degraded) audit('bootstrap_degraded', {reason: 'cowork_route_unavailable'});
  else audit('bootstrap_ready', {persona_id: profile.persona_id, launch_id: profile.launch_id});
}).catch((error) => {
  audit('bootstrap_failed', {message: String(error && error.message || error)});
  if (managedBootstrapCoreReady && !coworkLocalAppQuitting && coworkLocalRouteOutcome === 'pending') coworkLocalRouteOutcome = 'degraded';
  audit('bootstrap_degraded', {reason: 'startup_dependency_unavailable'});
});

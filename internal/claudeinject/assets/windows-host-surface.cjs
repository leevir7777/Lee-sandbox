'use strict';

// Windows-only host surfaces of the isolated Desktop 18.35363.2 (Windows
// static review W1 §7). Each one would otherwise reach this computer outside
// the profile:
//  W-A  the CLI spawn host: a utility process (cliSpawnHostWorker.js) that
//       starts Claude Code without the bootstrap. Its gates are pinned off in
//       the main chunk; the E2E variables that also enable it are removed and
//       the worker itself is never forked.
//  W-B  claude-native writes the real HKCU: it deletes or repoints the
//       browser native-messaging host keys the official Claude shares, adds
//       an Explorer "Open in Claude Code" verb and "Open with" entries, and
//       rewrites the user PATH. Only keys under this profile's own prefix
//       may be written; everything else is refused and audited.
//  W-C  installing an artifact as an app writes .lnk shortcuts into the real
//       Start menu and taskbar.
//  W-E  the official Cowork VM service pipe, which a computer with the
//       official Claude installed would answer.
//  W-I  "Start from scratch" folders live under userData\scratch-workspaces\<account>\<org>\;
//       inside the per-sandbox profile that is past the 260-character path
//       limit (BUG-20261209-54). The folders really live at the short
//       <data root>\s\<id>\scratch-workspaces and the main chunk's scratch
//       root reads it (contract scratchRootPatch). It must be a real folder,
//       not a junction: Claude Code resolves a session folder to its real
//       path and starts every shell there, and a real path past ~258
//       characters makes CreateProcess fail before the shell exists.
// Registry reads stay allowed: Desktop reads its own and system settings.

const VM_SERVICE_PIPE = 'cowork-vm-service';
const SPAWN_HOST_WORKER = '/cli-spawn-host/clispawnhostworker.js';
const SPAWN_HOST_VARIABLES = ['CLAUDE_E2E_CLI_SPAWN_HOST', 'CLAUDE_E2E_COWORK_CLI_SPAWN_HOST'];
const REGISTRY_WRITES = ['writeRegistryValue', 'deleteRegistryKey', 'deleteRegistryValue'];
const PATH_WRITES = ['writeUserPathValueRaw'];
const PIPE_CONNECTS = ['connectNamedPipeSystemOwned', 'connectNamedPipeSameUserOwned'];

const SCRATCH_ROOT_HOOK = '__CODE_SANDBOX_SCRATCH_ROOT__';

// shortScratchPlan derives the short scratch folder for a profile laid out as
// <data root>\code-sandbox-claude\profiles\sbx-<id>\profile; any other
// layout keeps Desktop's own path. The last segment stays
// "scratch-workspaces": Desktop recognises scratch folders by that name.
// owner records the profile, so the folder goes when the profile is deleted.
function shortScratchPlan(userData, crypto = require('node:crypto')) {
  const p = require('node:path').win32;
  const profileDir = p.resolve(String(userData || ''));
  const sandbox = p.dirname(profileDir), profiles = p.dirname(sandbox), claudeRoot = p.dirname(profiles);
  if (p.basename(profileDir).toLowerCase() !== 'profile' || !/^sbx-[a-z0-9_-]+$/i.test(p.basename(sandbox))
    || p.basename(profiles).toLowerCase() !== 'profiles' || p.basename(claudeRoot).toLowerCase() !== 'code-sandbox-claude') return null;
  const id = crypto.createHash('sha256').update(p.basename(sandbox).toLowerCase()).digest('hex').slice(0, 8);
  const base = p.join(p.dirname(claudeRoot), 's');
  return {base, profileDir, link: p.join(base, id, 'scratch-workspaces'), owner: p.join(base, id, 'owner'),
    target: p.join(profileDir, 'scratch-workspaces')};
}

function samePath(a, b) {
  const clean = value => String(value || '').replace(/^\\\\\?\\/, '').replace(/[\\/]+$/, '').toLowerCase();
  return clean(a) === clean(b);
}

function isLink(fs, path) {
  try { return fs.lstatSync(path).isSymbolicLink(); } catch (error) { if (error.code === 'ENOENT') return false; throw error; }
}

function readOwner(fs, path) {
  try { return String(fs.readFileSync(path, 'utf8')).trim(); } catch { return ''; }
}

// Removes the short folders of profiles that are gone (deleted sandboxes),
// as deleting the profile used to remove its scratch folders. A folder
// without a readable owner is never touched; a junction (earlier layout)
// loses only the link itself.
function pruneScratchRoots(fs, base, keep) {
  const p = require('node:path').win32;
  let entries = [];
  try { entries = fs.readdirSync(base); } catch { return; }
  for (const entry of entries) {
    const slot = p.join(base, entry), folder = p.join(slot, 'scratch-workspaces');
    if (samePath(folder, keep)) continue;
    try {
      if (isLink(fs, folder)) {
        if (fs.existsSync(fs.readlinkSync(folder))) continue;
        fs.rmdirSync(folder);
        fs.rmdirSync(slot);
        continue;
      }
      const owner = readOwner(fs, p.join(slot, 'owner'));
      if (!owner || fs.existsSync(owner)) continue;
      fs.rmSync(slot, {recursive: true, force: true});
    } catch {}
  }
}

// placeScratchFolder makes plan.link a real folder. A junction from the
// earlier layout is dropped (only the link), and folders still inside the
// profile move to the short place once; a profile folder that cannot move
// keeps Desktop's own path so nothing is split or lost.
function placeScratchFolder(fs, plan) {
  if (isLink(fs, plan.link)) fs.rmdirSync(plan.link);
  if (fs.existsSync(plan.link)) return 'kept';
  fs.mkdirSync(require('node:path').win32.dirname(plan.link), {recursive: true});
  if (fs.existsSync(plan.target) && !isLink(fs, plan.target)) { fs.renameSync(plan.target, plan.link); return 'moved'; }
  fs.mkdirSync(plan.link, {recursive: true});
  return 'created';
}

function installScratchRoot({fs = require('node:fs'), userData, audit = () => {}}) {
  const plan = shortScratchPlan(userData);
  if (!plan) { audit('scratch_root_kept', {reason: 'layout'}); return null; }
  let placed;
  try {
    pruneScratchRoots(fs, plan.base, plan.link);
    const owner = readOwner(fs, plan.owner);
    if (owner && !samePath(owner, plan.profileDir)) { audit('scratch_root_kept', {reason: 'occupied'}); return null; }
    placed = placeScratchFolder(fs, plan);
    if (!owner) fs.writeFileSync(plan.owner, plan.profileDir, 'utf8');
  } catch (error) {
    audit('scratch_root_kept', {reason: 'short_folder_failed', code: String(error && error.code || '')});
    return null;
  }
  Object.defineProperty(globalThis, SCRATCH_ROOT_HOOK, {value: () => plan.link, configurable: true});
  audit('scratch_root_shortened', {length: plan.link.length, placed});
  return plan.link;
}

function coded(message, code) {
  return Object.assign(new Error(message), {code});
}

// The registry prefix this profile may write; nothing upstream writes there
// today, so every upstream registry write is refused.
function ownRegistryPrefix(profile) {
  const id = String(profile && profile.sandbox_id || '').replace(/[^A-Za-z0-9_.-]/g, '');
  return id ? 'software\\code sandbox\\claude\\' + id.toLowerCase() : '';
}

function normalizeKey(keyPath) {
  return String(keyPath || '').replaceAll('/', '\\').replace(/\\+/g, '\\').replace(/^\\|\\$/g, '').toLowerCase();
}

function registryWriteAllowed(prefix, hive, keyPath) {
  const key = normalizeKey(keyPath);
  return !!prefix && String(hive || '').toUpperCase() === 'HKCU' && (key === prefix || key.startsWith(prefix + '\\'));
}

function isVMServicePipe(target) {
  const value = typeof target === 'string' ? target : target && typeof target === 'object' ? target.path : '';
  return typeof value === 'string' && /^[\\/]{2}[.?][\\/]pipe[\\/]/i.test(value) &&
    value.replace(/^.*[\\/]/, '').toLowerCase() === VM_SERVICE_PIPE;
}

function isSpawnHostWorker(modulePath) {
  return String(modulePath || '').replaceAll('\\', '/').toLowerCase().endsWith(SPAWN_HOST_WORKER);
}

function isClaudeNative(request, resolved) {
  if (request === '@ant/claude-native') return true;
  const file = String(resolved || '').replaceAll('\\', '/').toLowerCase();
  return file.endsWith('/node_modules/@ant/claude-native/index.js') || file.endsWith('/claude-native-binding.node');
}

function create({profile, audit = () => {}, replaceFunction}) {
  const prefix = ownRegistryPrefix(profile);
  const counts = new Map();
  // Desktop retries OS entry points with back-off; keep the trail bounded.
  const refused = (event, details) => {
    const key = event + JSON.stringify(details);
    const count = (counts.get(key) || 0) + 1;
    counts.set(key, count);
    if (count <= 3 || count % 50 === 0) audit(event, {...details, count});
  };

  function guardRegistry(name, original) {
    return function codeSandboxRegistryGuard(hive, keyPath, ...rest) {
      if (registryWriteAllowed(prefix, hive, keyPath)) return original.call(this, hive, keyPath, ...rest);
      refused('registry_write_refused', {op: name, hive: String(hive || ''), key: String(keyPath || '').slice(0, 260)});
      throw coded('The isolated Desktop does not change the Windows registry', 'EACCES');
    };
  }
  function guardPath(name) {
    return function codeSandboxUserPathGuard() {
      refused('registry_write_refused', {op: name, hive: 'HKCU', key: 'Environment\\Path'});
      throw coded('The isolated Desktop does not change the user PATH', 'EACCES');
    };
  }
  function guardPipe(name, original) {
    return function codeSandboxPipeGuard(target, ...rest) {
      if (!isVMServicePipe(target)) return original.call(this, target, ...rest);
      refused('vm_service_pipe_refused', {op: name});
      return Promise.reject(coded('The Cowork VM service is not available in the isolated Desktop', 'ENOENT'));
    };
  }

  // claude-native's exports come from a native addon whose properties may be
  // read-only, so callers receive a copy with the guarded members replaced.
  const wrapped = new WeakMap();
  function wrapNative(native) {
    if (!native || (typeof native !== 'object' && typeof native !== 'function')) return native;
    if (wrapped.has(native)) return wrapped.get(native);
    const copy = {};
    for (const [key, descriptor] of Object.entries(Object.getOwnPropertyDescriptors(native))) {
      Object.defineProperty(copy, key, {...descriptor, configurable: true, ...('value' in descriptor ? {writable: true} : {})});
    }
    for (const name of REGISTRY_WRITES) if (typeof native[name] === 'function') copy[name] = guardRegistry(name, native[name]);
    for (const name of PATH_WRITES) if (typeof native[name] === 'function') copy[name] = guardPath(name);
    for (const name of PIPE_CONNECTS) if (typeof native[name] === 'function') copy[name] = guardPipe(name, native[name]);
    wrapped.set(native, copy);
    wrapped.set(copy, copy);
    return copy;
  }

  function installNativeHook(Module) {
    const previous = Module._load;
    replaceFunction(Module, '_load', function codeSandboxWindowsNativeLoad(request, parent, isMain) {
      const exports = previous.apply(this, arguments);
      if (!String(request || '').includes('claude-native')) return exports;
      let resolved = '';
      try { resolved = Module._resolveFilename(request, parent, isMain); } catch {}
      return isClaudeNative(request, resolved) ? wrapNative(exports) : exports;
    });
    if (Module._load === previous) throw new Error('claude-native hook unavailable');
  }

  function installSpawnHostGuard(utilityProcess, env) {
    const removed = SPAWN_HOST_VARIABLES.filter(name => Object.hasOwn(env, name));
    for (const name of removed) delete env[name];
    if (removed.length) audit('cli_spawn_host_env_removed', {names: removed});
    if (!utilityProcess || typeof utilityProcess.fork !== 'function') return;
    const fork = utilityProcess.fork;
    const guarded = function codeSandboxUtilityFork(modulePath, ...rest) {
      if (!isSpawnHostWorker(modulePath)) return fork.call(this, modulePath, ...rest);
      refused('cli_spawn_host_refused', {});
      throw coded('The isolated Desktop starts Claude Code only through the split SDK', 'CODE_SANDBOX_CLI_SPAWN_HOST_REFUSED');
    };
    replaceFunction(utilityProcess, 'fork', guarded);
    if (utilityProcess.fork !== guarded) throw new Error('utility process guard unavailable');
  }

  function installShortcutGuard(shell) {
    if (!shell || typeof shell.writeShortcutLink !== 'function') return;
    const guarded = function codeSandboxShortcutGuard(_shortcutPath, operation) {
      refused('shortcut_write_refused', {operation: String(operation || 'create')});
      return false;
    };
    replaceFunction(shell, 'writeShortcutLink', guarded);
    if (shell.writeShortcutLink !== guarded) throw new Error('shortcut guard unavailable');
  }

  function installPipeGuard(net) {
    for (const method of ['connect', 'createConnection']) {
      const original = net[method];
      replaceFunction(net, method, function codeSandboxVMPipeGuard(...args) {
        if (!isVMServicePipe(args[0])) return original.apply(this, args);
        refused('vm_service_pipe_refused', {op: 'net.' + method});
        throw coded('The Cowork VM service is not available in the isolated Desktop', 'ENOENT');
      });
    }
  }

  function install({electron, Module, net, env = process.env, fs}) {
    installScratchRoot({fs, userData: profile.user_data_dir, audit});
    installNativeHook(Module);
    installSpawnHostGuard(electron.utilityProcess, env);
    installShortcutGuard(electron.shell);
    installPipeGuard(net);
    audit('windows_host_surface_installed', {registry: true, spawn_host: true, shortcuts: true, vm_pipe: true, own_registry_prefix: !!prefix});
  }

  return {install, wrapNative};
}

module.exports = {create, ownRegistryPrefix, registryWriteAllowed, isVMServicePipe, isSpawnHostWorker, isClaudeNative,
  shortScratchPlan, installScratchRoot, SCRATCH_ROOT_HOOK};

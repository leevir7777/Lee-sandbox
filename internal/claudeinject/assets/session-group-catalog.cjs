'use strict';
// Links the signed-in account's Code session catalog to the sandbox's Claude
// session group the moment Desktop resolves it, so an account signed in for
// the first time lists the group's sessions without restarting Claude. The
// App links every account it already knows before launch; this covers only an
// account no member has used. A catalog that already holds files is left for
// the next launch to fold losslessly; nothing here ever deletes a file.
//
// Desktop 4.23118 makes its storage folder with mkdirPrivate, which opens the
// folder itself with O_DIRECTORY|O_NOFOLLOW to prove no link was planted
// there. The group link is such a link, so every session record save failed
// with ENOTDIR and new sessions stayed out of the shared catalog. Its Windows
// branch lstat()s the folder instead and refuses any link there, junctions
// included (Node reports a junction as a symbolic link), as a "symlink/file
// plant", so on Windows no record was saved at all. For a link that resolves
// exactly to this group's catalog the same proof is made on the real folder
// instead; any other folder still goes through Desktop's check.
const fs = require('node:fs');
const path = require('node:path');

// accountCatalogDir reports whether dir is exactly
// <userData>/claude-code-sessions/<account>/<org>, the only folder the group
// link may replace.
function accountCatalogDir(dir, catalog, userData) {
  if (typeof dir !== 'string' || !path.isAbsolute(dir) || typeof catalog !== 'string' || !path.isAbsolute(catalog)
      || typeof userData !== 'string' || !path.isAbsolute(userData)) return false;
  const parts = path.relative(path.join(userData, 'claude-code-sessions'), dir).split(path.sep);
  return parts.length === 2 && parts.every(part => part && part !== '..' && !part.startsWith('.'));
}

function linkCatalog(dir, catalog, userData) {
  if (!accountCatalogDir(dir, catalog, userData)) return 'skipped';
  let info = null;
  try { info = fs.lstatSync(dir); } catch (e) { if (e.code !== 'ENOENT') throw e; }
  if (info && info.isSymbolicLink()) return 'linked';
  if (info && !info.isDirectory()) return 'skipped';
  if (info) {
    if (fs.readdirSync(dir).length > 0) return 'private';
    fs.rmdirSync(dir);
  }
  fs.mkdirSync(catalog, {recursive: true, mode: 0o700});
  fs.mkdirSync(path.dirname(dir), {recursive: true, mode: 0o700});
  // Windows: a junction needs no symlink privilege; other platforms ignore the type.
  fs.symlinkSync(catalog, dir, 'junction');
  return 'created';
}

// linkedStorage returns dir when it is a link into the group catalog whose real
// folder passed Desktop's private-folder proof for this platform, and null for
// anything else, which then goes through Desktop's own check unchanged.
function linkedStorage(dir, catalog, platform = process.platform) {
  if (typeof dir !== 'string' || !path.isAbsolute(dir) || typeof catalog !== 'string' || !path.isAbsolute(catalog)) return null;
  let info;
  try { info = fs.lstatSync(dir); } catch (e) { if (e.code === 'ENOENT') return null; throw e; }
  if (!info.isSymbolicLink()) return null;
  const windows = platform === 'win32';
  // Desktop resolves with the native realpath on Windows, which also follows
  // substituted drives; both sides use the same resolver so they compare.
  const resolve = windows && fs.realpathSync.native ? fs.realpathSync.native : fs.realpathSync;
  const real = resolve(dir);
  if (!samePath(real, resolve(catalog), windows)) return null;
  if (windows) proveWindowsFolder(real);
  else provePosixFolder(real);
  return dir;
}

function samePath(a, b, windows) {
  return windows ? a.toLowerCase() === b.toLowerCase() : a === b;
}

// provePosixFolder repeats mkdirPrivate's open of the folder itself.
function provePosixFolder(real) {
  const fd = fs.openSync(real, fs.constants.O_RDONLY | (fs.constants.O_DIRECTORY || 0) | (fs.constants.O_NOFOLLOW || 0));
  try {
    const stat = fs.fstatSync(fd);
    if (!stat.isDirectory()) throw Object.assign(new Error('session group catalog is not a directory'), {code: 'ENOTDIR'});
    if (typeof process.getuid === 'function' && stat.uid !== process.getuid()) {
      throw Object.assign(new Error('session group catalog is owned by another user'), {code: 'ENOTOWNED'});
    }
    fs.fchmodSync(fd, 0o700);
  } finally {
    fs.closeSync(fd);
  }
}

// proveWindowsFolder repeats what Desktop's Windows mkdirPrivate demands of a
// folder: a real directory, not a link, that does not reach a network or WSL
// location. It sets no mode; Desktop's Windows branch does not either.
function proveWindowsFolder(real) {
  if (remoteWindowsPath(real)) {
    throw Object.assign(new Error('session group catalog is on a network or WSL path'), {code: 'EREMOTE'});
  }
  const stat = fs.lstatSync(real);
  if (stat.isSymbolicLink() || !stat.isDirectory()) {
    throw Object.assign(new Error('session group catalog is not a directory'), {code: 'ENOTDIR'});
  }
}

// remoteWindowsPath reports UNC and device paths (\\server\share, \\?\UNC,
// \\wsl$, \\wsl.localhost); a resolved local folder starts with a drive letter.
function remoteWindowsPath(p) {
  return /^[\\/]{2}/.test(p);
}

function installSessionGroupCatalog(manager, options, audit = () => {}) {
  if (!manager || manager.__codeSandboxSessionGroup || typeof manager.getStorageDir !== 'function') return false;
  const ensure = self => {
    try {
      const dir = self.getStorageDir();
      const result = linkCatalog(dir, options.catalog, options.userData);
      if (result === 'created' || result === 'private') audit('session_group_catalog_' + result, {});
      if (result === 'created' || result === 'linked') return dir;
    } catch (e) {
      audit('session_group_catalog_failed', {code: String(e && e.code || 'error')});
    }
    return null;
  };
  let linkedReported = false;
  const ensureLinked = dir => {
    if (!dir) return null;
    try {
      const verified = linkedStorage(dir, options.catalog, options.platform);
      if (verified && !linkedReported) {
        linkedReported = true;
        audit('session_group_catalog_storage_linked', {});
      }
      return verified;
    } catch (e) {
      audit('session_group_catalog_storage_failed', {code: String(e && e.code || 'error')});
      return null;
    }
  };
  const wrappers = {
    loadSessionRecords: original => function (...args) { ensure(this); return original.apply(this, args); },
    ensureStorageDir: original => function (...args) {
      const dir = ensureLinked(ensure(this));
      return dir ? Promise.resolve(dir) : original.apply(this, args);
    },
  };
  for (const [name, wrap] of Object.entries(wrappers)) {
    const original = manager[name];
    if (typeof original !== 'function') continue;
    Object.defineProperty(manager, name, {configurable: true, enumerable: true, writable: true, value: wrap(original)});
  }
  Object.defineProperty(manager, '__codeSandboxSessionGroup', {value: true});
  return true;
}

// Desktop keeps each account's Code scheduled tasks in scheduled-tasks.json
// inside the same account catalog folder, but saves it through a separate
// manager whose ensureStorageDir(file) is mkdirPrivate(dirname(file)). Behind
// the group link that failed the same way (ENOTDIR on macOS, a "symlink/file
// plant" on Windows) and no scheduled task was saved. The manager is not a
// named export, so it is recognized by shape; only a file directly inside this
// account's catalog folder, linked exactly to this group, skips Desktop's
// check, after the same proof is made on the real folder.
function scheduledTaskManager(value) {
  return Boolean(value) && typeof value === 'object'
    && typeof value.ensureStorageDir === 'function' && typeof value.writeSnapshotToDisk === 'function'
    && Object.prototype.hasOwnProperty.call(value, '_scheduledTasksFilePath');
}

function installScheduledTaskStorage(manager, options, audit = () => {}) {
  if (!scheduledTaskManager(manager) || manager.__codeSandboxSessionGroupTasks) return false;
  const original = manager.ensureStorageDir;
  let linkedReported = false;
  const linkedDir = file => {
    if (typeof file !== 'string' || !path.isAbsolute(file)) return null;
    const dir = path.dirname(file);
    if (!accountCatalogDir(dir, options.catalog, options.userData)) return null;
    try {
      const verified = linkedStorage(dir, options.catalog, options.platform);
      if (verified && !linkedReported) {
        linkedReported = true;
        audit('session_group_scheduled_tasks_linked', {});
      }
      return verified;
    } catch (e) {
      audit('session_group_scheduled_tasks_failed', {code: String(e && e.code || 'error')});
      return null;
    }
  };
  Object.defineProperty(manager, 'ensureStorageDir', {configurable: true, enumerable: true, writable: true, value: function (file, ...rest) {
    return linkedDir(file) ? Promise.resolve() : original.call(this, file, ...rest);
  }});
  Object.defineProperty(manager, '__codeSandboxSessionGroupTasks', {value: true});
  return true;
}

// installScheduledTaskStorageFromExports looks once at every export of a
// Desktop chunk for scheduled task managers. A getter that throws is skipped;
// nothing else is read or changed.
const scannedExports = new WeakSet();
function installScheduledTaskStorageFromExports(exports, options, audit = () => {}) {
  if (!exports || typeof exports !== 'object' || scannedExports.has(exports)) return 0;
  scannedExports.add(exports);
  let installed = 0;
  for (const key of Object.keys(exports)) {
    let value;
    try { value = exports[key]; } catch { continue; }
    if (scheduledTaskManager(value) && installScheduledTaskStorage(value, options, audit)) installed++;
  }
  return installed;
}

module.exports = {
  linkCatalog, linkedStorage, remoteWindowsPath, installSessionGroupCatalog,
  installScheduledTaskStorage, installScheduledTaskStorageFromExports,
};

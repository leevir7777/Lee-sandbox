'use strict';
// Keeps the isolated Desktop off this computer's login keychain where our
// Electron safeStorage replacement cannot reach (plan high-risk H15, H16).
//
// H15: @ant/claude-swift's native image (swift_addon.node) exposes a
// `keychain` group. Four of its five methods call the keychain directly:
// defaultKeychainState (SecKeychainCopyDefault/GetStatus), lookAtOwnSafeStorage
// and accessToOwnSafeStorage (SecItemCopyMatching on the official Claude's
// "Claude Safe Storage" item and its ACL), and deriveBrowserSafeStorageKey
// (reads Chrome/Brave/Edge/Arc Safe Storage passwords for "import from
// browser"). ownCodeValidity only checks this app's code signature and is kept.
// Every upstream caller guards with `?.()`/typeof, so the stubs below answer
// the values upstream already handles when the binding is unavailable.
//
// H16: Electron 45 also has isAsyncEncryptionAvailable / encryptStringAsync /
// decryptStringAsync, which go to the keychain independently of the
// synchronous methods bootstrap replaces. They are bound to the same
// profile-local key here.

const SWIFT_ADDON = /\/@ant\/claude-swift\/build\/Release\/swift_addon\.node$/;
// Methods that touch the keychain or a real browser's keychain item.
const REFUSED = ['defaultKeychainState', 'lookAtOwnSafeStorage', 'accessToOwnSafeStorage', 'deriveBrowserSafeStorageKey'];

function isSwiftAddon(filename) {
  return SWIFT_ADDON.test(String(filename || '').replaceAll('\\', '/'));
}

// The keychain group the Desktop sees. Refused calls are recorded by method
// name only (first three per method).
function keychainStub(native, audit) {
  const counts = new Map();
  const refused = method => {
    const count = (counts.get(method) || 0) + 1;
    counts.set(method, count);
    if (count <= 3) { try { audit('claude_swift_keychain_refused', {method, count}); } catch {} }
  };
  const stub = {
    // DSr/r(): anything but locked/unlocked reads as "no binding".
    defaultKeychainState: async () => { refused('defaultKeychainState'); return 'no_binding'; },
    lookAtOwnSafeStorage: async () => { refused('lookAtOwnSafeStorage'); return {status: 'no_binding'}; },
    accessToOwnSafeStorage: async () => { refused('accessToOwnSafeStorage'); return 'no_binding'; },
  };
  // ChromeImport checks `typeof k?.deriveBrowserSafeStorageKey != "function"`
  // and then reports "unavailable"; the property read itself is the attempt.
  Object.defineProperty(stub, 'deriveBrowserSafeStorageKey', {enumerable: true, get() { refused('deriveBrowserSafeStorageKey'); return undefined; }});
  const codeValidity = native && native.ownCodeValidity;
  if (typeof codeValidity === 'function') stub.ownCodeValidity = (...args) => codeValidity.apply(native, args);
  return Object.freeze(stub);
}

// guardSwiftAddon returns the native image with its keychain group replaced.
// Everything else (vm, computer use, notifications, setLogDirectory, events…)
// reaches the original image unchanged, with `this` bound to it.
function guardSwiftAddon(raw, audit = () => {}) {
  if (!raw || (typeof raw !== 'object' && typeof raw !== 'function')) return raw;
  let keychain;
  return new Proxy(raw, {
    get(target, key) {
      if (key === 'keychain') {
        if (!keychain) keychain = keychainStub(Reflect.get(target, key, target), audit);
        return keychain;
      }
      const value = Reflect.get(target, key, target);
      return typeof value === 'function' ? value.bind(target) : value;
    },
  });
}

// installNativeModuleGuard wraps Module._load once more so the guarded image
// is what claude-swift's #s() memoizes (it copies `keychain` off the image).
function installNativeModuleGuard({Module, audit = () => {}, replaceFunction}) {
  const load = Module._load;
  const guarded = new WeakMap();
  replaceFunction(Module, '_load', function codeSandboxNativeKeychainLoad(request, parent) {
    const exports = load.apply(this, arguments);
    if (!String(request || '').includes('swift_addon')) return exports;
    let filename = '';
    try { filename = Module._resolveFilename(request, parent); } catch { return exports; }
    if (!isSwiftAddon(filename) || !exports || (typeof exports !== 'object' && typeof exports !== 'function')) return exports;
    if (!guarded.has(exports)) {
      guarded.set(exports, guardSwiftAddon(exports, audit));
      try { audit('claude_swift_keychain_stubbed', {methods: REFUSED}); } catch {}
    }
    return guarded.get(exports);
  });
}

// installAsyncSafeStorage binds Electron's asynchronous safeStorage methods to
// the already replaced synchronous ones (profile-local AES-GCM key).
function installAsyncSafeStorage(safeStorage, {replaceFunction, audit = () => {}}) {
  if (!safeStorage) return false;
  const encrypt = safeStorage.encryptString, decrypt = safeStorage.decryptString;
  replaceFunction(safeStorage, 'isAsyncEncryptionAvailable', async () => true);
  replaceFunction(safeStorage, 'encryptStringAsync', async plaintext => encrypt.call(safeStorage, plaintext));
  replaceFunction(safeStorage, 'decryptStringAsync', async value => {
    if (!Buffer.isBuffer(value)) throw new TypeError('Expected the first argument of decryptStringAsync() to be a buffer');
    return {shouldReEncrypt: false, result: decrypt.call(safeStorage, value)};
  });
  try { audit('isolated_safe_storage_async_ready', {}); } catch {}
  return true;
}

module.exports = {REFUSED, isSwiftAddon, keychainStub, guardSwiftAddon, installNativeModuleGuard, installAsyncSafeStorage};

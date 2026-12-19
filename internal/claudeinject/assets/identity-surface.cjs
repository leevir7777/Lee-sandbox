'use strict';

// Session preload installed on every session (identity-surface.cjs). It runs
// before Claude's own preload, so what that preload exposes to the page is
// rewritten on the way: the system languages become the persona's and no home
// folder shows the wrapper's profile path. The page's navigator language is
// set before any page script as a second layer behind --lang. This preload
// must never break a page: any failure leaves the page as it is.
const {contextBridge} = require('electron');

// Desktop 18 runs claude.ai in sandboxed renderers, whose preloads have no
// Node Buffer; atob and TextDecoder exist in every renderer.
function decodeBase64UTF8(value) {
  const binary = atob(String(value || ''));
  const bytes = new Uint8Array(binary.length);
  for (let index = 0; index < binary.length; index += 1) bytes[index] = binary.charCodeAt(index);
  return new TextDecoder('utf-8').decode(bytes);
}

function readIdentity() {
  try {
    const value = JSON.parse(decodeBase64UTF8(process.env.CS_CLAUDE_IDENTITY_B64));
    return value && Array.isArray(value.languages) && value.languages.length > 0 ? value : null;
  } catch { return null; }
}

function rewriteExposedValue(key, value, identity) {
  if (key === 'desktopPreferredLanguages') return [...identity.languages];
  if (key === 'desktopHomePath') return typeof value === 'string' && identity.displayHome ? identity.displayHome : value;
  if (!value || typeof value !== 'object' || Array.isArray(value)) return value;
  const changes = {};
  if (typeof value.homePath === 'string' && identity.displayHome) changes.homePath = identity.displayHome;
  if (Array.isArray(value.preferredSystemLanguages)) changes.preferredSystemLanguages = [...identity.languages];
  return Object.keys(changes).length ? {...value, ...changes} : value;
}

function defineNavigatorLanguage(language, languages) {
  const define = (key, value) => {
    try { Object.defineProperty(Navigator.prototype, key, {configurable: true, get: () => value}); } catch {}
  };
  define('language', language);
  define('languages', Object.freeze([...languages]));
}

const identity = readIdentity();
if (identity && contextBridge) {
  try {
    const exposeInMainWorld = contextBridge.exposeInMainWorld;
    if (typeof exposeInMainWorld === 'function') {
      contextBridge.exposeInMainWorld = function exposeWithIsolatedIdentity(key, api) {
        return exposeInMainWorld.call(this, key, rewriteExposedValue(key, api, identity));
      };
    }
  } catch {}
  try {
    if (typeof contextBridge.executeInMainWorld === 'function') {
      contextBridge.executeInMainWorld({func: defineNavigatorLanguage, args: [identity.language, identity.languages]});
    } else if (typeof Navigator !== 'undefined') {
      defineNavigatorLanguage(identity.language, identity.languages);
    }
  } catch {}
}

if (typeof module !== 'undefined' && module) module.exports = {rewriteExposedValue, defineNavigatorLanguage}

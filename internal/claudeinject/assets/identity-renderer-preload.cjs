'use strict';

// Session preloads run before Claude's normal preload and before any page
// script. Install the renderer guard synchronously in the main world so the
// very first bootstrap fetch is forced through Cowork Local. CDP registration
// is intentionally only a later attestation/fallback: its target does not
// exist early enough on a newly-created WebContents.
const {contextBridge, ipcRenderer} = require('electron');

// Desktop 18 runs claude.ai in sandboxed renderers, whose preloads have no
// Node Buffer; atob and TextDecoder exist in every renderer.
function decodeBase64UTF8(value) {
  const binary = atob(String(value || ''));
  const bytes = new Uint8Array(binary.length);
  for (let index = 0; index < binary.length; index += 1) bytes[index] = binary.charCodeAt(index);
  return new TextDecoder('utf-8').decode(bytes);
}
// Only an invalidation signal crosses this bridge. Main re-reads its own
// guarded snapshot; no account data, response body or readiness claim is sent.
if (ipcRenderer && typeof ipcRenderer.send === 'function' && typeof window !== 'undefined') {
  window.addEventListener('code-sandbox:bootstrap-complete', () => ipcRenderer.send('code-sandbox:bootstrap-complete'));
}

// Cowork in the isolated Desktop runs only in the local sandbox. Claude's own
// preload (which runs after this one, in the same context) gives the web page
// LocalAgentModeSessions.grantRemoteSessionFolders/grantRemoteSessionFolder:
// a way to lend this computer's folders to a cloud session. When the page sees
// it and the account has a remote-tools device, a folder picked in Chat stays a
// cloud chat that borrows the folder ("runs in the cloud") instead of becoming a
// local Cowork task. Hide only those two methods before the API reaches the
// page, so the page picks the local route; main still refuses the channel.
// Only a count crosses the bridge, never account data or folder paths.
const remoteFolderLendingMethods = ['grantRemoteSessionFolders', 'grantRemoteSessionFolder'];
function withoutRemoteFolderLending(key, api) {
  const sessions = key === 'claude.web' && api && typeof api === 'object' ? api.LocalAgentModeSessions : null;
  if (!sessions || typeof sessions !== 'object') return {api, hidden: 0};
  const hidden = remoteFolderLendingMethods.filter(name => Object.prototype.hasOwnProperty.call(sessions, name));
  if (hidden.length === 0) return {api, hidden: 0};
  const localSessions = {...sessions};
  for (const name of hidden) delete localSessions[name];
  return {api: {...api, LocalAgentModeSessions: localSessions}, hidden: hidden.length};
}
function reportRemoteFolderLending(outcome, hidden) {
  try { ipcRenderer?.send?.('code-sandbox:remote-folder-lending', {outcome, hidden}); } catch {}
}
if (contextBridge && typeof contextBridge.exposeInMainWorld === 'function') {
  const exposeInMainWorld = contextBridge.exposeInMainWorld;
  try {
    contextBridge.exposeInMainWorld = function exposeWithoutRemoteFolderLending(key, api) {
      const filtered = withoutRemoteFolderLending(key, api);
      if (filtered.hidden > 0) reportRemoteFolderLending('hidden', filtered.hidden);
      return exposeInMainWorld.call(this, key, filtered.api);
    };
    if (contextBridge.exposeInMainWorld === exposeInMainWorld) reportRemoteFolderLending('unpatched', 0);
  } catch {
    reportRemoteFolderLending('unpatched', 0);
  }
}

// The EIPC policy (eipc-policy-table.cjs) drops whole namespaces before the
// page sees them: 1Password bridges and built-in browser extensions. Main
// still refuses their channels. Only a count crosses the bridge.
const droppedNamespaces = new Set(String(process.env.CS_CLAUDE_EIPC_DROPPED_NAMESPACES || '').split(',').filter(Boolean));
if (droppedNamespaces.size > 0 && contextBridge && typeof contextBridge.exposeInMainWorld === 'function') {
  const exposeKept = contextBridge.exposeInMainWorld;
  let droppedKeys = 0;
  try {
    contextBridge.exposeInMainWorld = function exposeWithoutDroppedNamespaces(key, api) {
      if (!droppedNamespaces.has(key)) return exposeKept.call(this, key, api);
      droppedKeys++;
      try { ipcRenderer?.send?.('code-sandbox:eipc-preload-hidden', {keys: droppedKeys}); } catch {}
      return undefined;
    };
  } catch {}
}

const encoded = String(process.env.CS_COWORK_LOCAL_RENDERER_GUARD_B64 || '');
if (!encoded) throw new Error('CS_COWORK_LOCAL_RENDERER_GUARD_B64 is required');
if (!contextBridge || typeof contextBridge.executeInMainWorld !== 'function') {
  throw new Error('Electron contextBridge.executeInMainWorld is required');
}

const source = decodeBase64UTF8(encoded);
if (!source.startsWith('(() => {') || !source.includes('__codeSandboxCoworkLocalRouteOverlay')) {
  throw new Error('Cowork Local renderer guard payload is invalid');
}

// Build the function in the trusted preload context, then let Electron
// serialize and execute that function directly in the page's main world. This
// avoids eval/new Function in the page and therefore does not depend on its
// Content-Security-Policy.
const install = new Function(`${source}\nreturn {guard: globalThis.__codeSandboxIsolatedGuardLoaded === true, route: Boolean(globalThis.__codeSandboxCoworkLocalRouteOverlay)};`);
const result = contextBridge.executeInMainWorld({func: install, args: []});
if (!result || result.guard !== true || result.route !== true) {
  throw new Error('Cowork Local renderer guard did not attest in the main world');
}

// Authentication guidance runs at document-start too: Google cannot become
// clickable during hydration. This separate payload leaves route attestation
// and the upstream email/OTP handlers intact.
const loginGuideEncoded = String(process.env.CS_CLAUDE_LOGIN_GUIDE_B64 || '');
if (!loginGuideEncoded) throw new Error('CS_CLAUDE_LOGIN_GUIDE_B64 is required');
const loginGuideSource = decodeBase64UTF8(loginGuideEncoded);
if (!loginGuideSource.includes('__codeSandboxLoginGuideInstalled')) throw new Error('Isolated login guide payload is invalid');
contextBridge.executeInMainWorld({func: new Function(loginGuideSource), args: []});


// Native Code preferences are the source of truth. Keep the renderer's
// allowed local cache in step before Claude hydrates its sidebar.
// Only trusted input can move the group out of startup hydration.
if (process.env.CS_CLAUDE_GROUP_SIDEBAR_ENABLED === '1' && typeof window !== 'undefined' &&
    window.location?.origin === 'https://claude.ai') {
  const markSidebarInput = event => {
    if (!event.isTrusted) return;
    window.removeEventListener('pointerdown', markSidebarInput, true);
    window.removeEventListener('keydown', markSidebarInput, true);
    window.removeEventListener('click', markSidebarInput, true);
    ipcRenderer.send('code-sandbox:sidebar-user-input');
  };
  window.addEventListener('pointerdown', markSidebarInput, true);
  window.addEventListener('keydown', markSidebarInput, true);
  window.addEventListener('click', markSidebarInput, true);
}

const sidebarSeed = process.env.CS_CLAUDE_GROUP_SIDEBAR_SEED_B64;
if (sidebarSeed) {
  try {
    const seed = JSON.parse(decodeBase64UTF8(sidebarSeed));
    contextBridge.executeInMainWorld({func: ({account, order, filter, pins, sectionScope, sections, launch}) => {
      if (location.origin !== 'https://claude.ai' || !/^[a-f0-9]{8}(?:-[a-f0-9]{4}){3}-[a-f0-9]{12}$/i.test(account)) return;
      const marker = 'code-sandbox.group-sidebar-launch';
      if (typeof launch !== 'string' || sessionStorage.getItem(marker) === launch) return;

      const prefix = 'LSS-persisted.';
      const sectionKey = prefix + 'dframe-code-sections';
      const stamp = value => JSON.stringify({value, tabId: '', timestamp: Date.now()});
      const authoritative = new Map([
        [prefix + 'code-projects-order.' + account, order === null ? null : stamp(order)],
        [prefix + 'code-sessions-status-filter.' + account, filter === null ? null : stamp(filter)],
        [prefix + 'starred-local-code-sessions', pins === null ? null : stamp(pins)],
      ]);
      const store = localStorage;
      const proto = Storage.prototype;
      const set = proto.setItem, remove = proto.removeItem, get = proto.getItem;
      function reconcileSections(raw) {
        let previous;
        try { previous = JSON.parse(raw || '{}').value; } catch {}
        const existing = previous && typeof previous === 'object' && !Array.isArray(previous) ? previous : {};
        return stamp({...existing, [sectionScope]: {...existing[sectionScope], sections, prefsSeeded:true}});
      }
      const shareSections = typeof sectionScope === 'string' && sectionScope.startsWith(account + '/') && Array.isArray(sections);
      if (shareSections) authoritative.set(sectionKey, reconcileSections(get.call(store,sectionKey)));
      for (const [key, value] of authoritative) {
        if (value === null) remove.call(store,key);
        else set.call(store,key,value);
      }
      // `dframe-code-sections` only mirrors the page's sidebar store outward;
      // once a scope is seeded Claude reads its sections from `dframe-store`
      // and, on sign-in, from the account's synced `ccd/dframe-store` row.
      // Put the group sections into that store and mark them as an unsent
      // local edit for this exact account/org, so Claude uploads them instead
      // of replacing them with the account's server copy.
      if (shareSections) {
        const nativeKey = 'dframe-store';
        const isObject = value => value !== null && typeof value === 'object' && !Array.isArray(value);
        let record = null;
        let readable = true;
        try { record = JSON.parse(get.call(store,nativeKey) || 'null'); } catch { readable = false; }
        if (readable && (record === null || (isObject(record) && isObject(record.state)))) {
          const state = record === null ? {} : record.state;
          const scopes = isObject(state.codeSidebarByScope) ? state.codeSidebarByScope : {};
          const current = isObject(scopes[sectionScope]) ? scopes[sectionScope] : {};
          const local = new Map((Array.isArray(current.sections) ? current.sections : [])
            .filter(row => isObject(row) && typeof row.id === 'string').map(row => [row.id, row]));
          const merged = sections.map(row => {
            const own = local.get(row.id) || {};
            return {...own, ...row, show: {...(isObject(own.show) ? own.show : {}), ...(isObject(row.show) ? row.show : {})}};
          });
          set.call(store,nativeKey,JSON.stringify({...(record === null ? {version:1} : record), state:{...state,
            codeSidebarByScope:{...scopes, [sectionScope]:{...current, sections:merged, prefsSeeded:true}}}}));
          set.call(store,'ccd-sync-pending:ccd/' + nativeKey, sectionScope);
        }
      }
      sessionStorage.setItem(marker, launch);

      // The page can replay its own cached layout before it sees the current
      // native profile. Protect only these Code sidebar values until user input.
      function guardedSet(key, value) {
        if (this !== store || !authoritative.has(key)) return set.call(this,key,value);
        if (key === sectionKey && shareSections) return set.call(this,key,reconcileSections(value));
        const shared = authoritative.get(key);
        if (shared === null) return remove.call(this,key);
        return set.call(this,key,shared);
      }
      function guardedRemove(key) {
        if (this !== store || !authoritative.has(key) || authoritative.get(key) === null) return remove.call(this,key);
      }
      proto.setItem = guardedSet;
      proto.removeItem = guardedRemove;
      const inputTypes = ['pointerdown','keydown','click'];
      function release(event) {
        if (!event.isTrusted) return;
        if (proto.setItem === guardedSet) proto.setItem = set;
        if (proto.removeItem === guardedRemove) proto.removeItem = remove;
        for (const type of inputTypes) window.removeEventListener(type,release,true);
      }
      for (const type of inputTypes) window.addEventListener(type,release,true);
    }, args: [seed]});
  } catch { /* Sidebar storage is optional and cannot block Claude startup. */ }
}

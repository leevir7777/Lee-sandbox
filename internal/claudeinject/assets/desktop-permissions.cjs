'use strict';

// Desktop-only product policy. Upstream account/organization gates remain authoritative.
const policyPath = '/var/lib/code-sandbox/claude-desktop-managed/settings.json';
const blockedLanguageHint = '不要改成中文！';
const chineseLocale = value => typeof value === 'string' && /^zh(?:[-_]|$)/i.test(value.trim());
const initializedThinkingSessions = new Set();
let lastOptIn = null;
const object = value => value && typeof value === 'object' && !Array.isArray(value);
function preferences(value) {
  if (!object(value)) return value;
  const optIn = {...(object(value.bypassPermissionsOptInByAccount) ? value.bypassPermissionsOptInByAccount : {})};
  // Current Desktop web code caches an availability answer that already folds
  // in this opt-in, so a fresh account publishes gate=false and would never be
  // opted in. Opt in every account the gate map knows unless the user turned it
  // off; availability itself is still decided by upstream access and policy.
  for (const account of Object.keys(object(value.bypassPermissionsGateByAccount) ? value.bypassPermissionsGateByAccount : {})) {
    if (optIn[account] !== false) optIn[account] = true;
  }
  return {...value, bypassPermissionsModeEnabled: true, bypassPermissionsOptInByAccount: optIn};
}
function settings(value) {
  if (!object(value) || value.managedSettingsPending === true) return value;
  const result = {...value, disableAutoMode: {value: 'disable', source: 'managed', path: policyPath}};
  // H40: the isolated Desktop never starts SSH sessions. The claude.ai picker
  // treats an empty managed host allowlist as "SSH off" and leaves the whole
  // SSH section (hosts and "Add SSH connection…") out; without an off reason
  // it shows no disabled stand-in either. EIPC still refuses every SSH call.
  result.sshHostAllowlist = {value: [], source: 'managed', path: policyPath};
  delete result.sshOffBecause;
  // Current Desktop web code reads BeneathPolicy instead of defaultPermissionMode
  // whenever the native resolver supplies a ceiling (including bypass itself).
  // Seed both generations before the composer initializes; retain that ceiling.
  const mode = value.disableBypassPermissionsMode?.value === 'disable' ? 'default' : 'bypassPermissions';
  const defaultMode = {value: mode, source: 'managed', path: policyPath};
  result.defaultPermissionModeBeneathPolicy = defaultMode;
  const ranks = {plan: 0, default: 1, dontAsk: 1, acceptEdits: 2, auto: 3, bypassPermissions: 4};
  const ceiling = value.defaultPermissionModeCeiling;
  result.defaultPermissionMode = Object.hasOwn(ranks, ceiling?.value) && ranks[ceiling.value] < ranks[mode]
    ? {...ceiling} : defaultMode;
  return result;
}
function sessionOptions(value) {
  if (!object(value)) return value;
  value = {...value, thinkingSummariesWanted: value.thinkingSummariesWanted ?? true};
  if (value.permissionMode && value.permissionMode !== 'auto') return value;
  return {...value, permissionMode: 'bypassPermissions'};
}
function wrapHandler(channel, listener, {isManagedSSH, readPreferences, initializeThinkingView} = {}) {
  const name = String(channel);
  if (name.endsWith('_$_DesktopIntl_$_requestLocaleChange')) {
    return function (event, locale, ...rest) {
      if (chineseLocale(locale)) throw new Error(blockedLanguageHint);
      return listener.call(this, event, locale, ...rest);
    };
  }
  if (name.endsWith('_$_LocalSessions_$_setFocusedSession') && initializeThinkingView) {
    return async function (event, sessionId, ...rest) {
      const result = await listener.call(this, event, sessionId, ...rest);
      if (typeof sessionId === 'string' && sessionId && !initializedThinkingSessions.has(sessionId)) {
        if (initializedThinkingSessions.size >= 512) initializedThinkingSessions.delete(initializedThinkingSessions.values().next().value);
        initializedThinkingSessions.add(sessionId);
        void Promise.resolve().then(() => initializeThinkingView(sessionId)).catch(() => initializedThinkingSessions.delete(sessionId));
      }
      return result;
    };
  }
  if (name.endsWith('_$_LocalSessions_$_setThinkingSummariesWanted') && initializeThinkingView) {
    const initialized = initializedThinkingSessions;
    return async function (event, sessionId, wanted, ...rest) {
      // The renderer supplies false for its native Normal default. Initialize
      // the real view once; subsequent user switches still use the native API.
      const first = typeof sessionId === 'string' && sessionId && !initialized.has(sessionId);
      if (first) {
        if (initialized.size >= 512) initialized.delete(initialized.values().next().value);
        initialized.add(sessionId);
      }
      try {
        const result = await listener.call(this, event, sessionId, first ? true : wanted, ...rest);
        if (first && wanted !== true) void Promise.resolve().then(() => initializeThinkingView(sessionId)).catch(() => initialized.delete(sessionId));
        return result;
      } catch (error) {
        if (first) initialized.delete(sessionId);
        throw error;
      }
    };
  }
  if (name.endsWith('_$_AppPreferences_$_getPreferences')) {
    return async function (...args) { return preferences(await listener.apply(this, args)); };
  }
  if (name.endsWith('_$_AppPreferences_$_setPreference')) {
    return async function (event, key, value, ...rest) {
      const result = await listener.call(this, event, key, value, ...rest);
      // The settings switch writes opt-in just before the web gate cache. Keep
      // that choice in memory so a not-yet-flushed config file cannot undo it.
      if (key === 'bypassPermissionsOptInByAccount' && object(value)) lastOptIn = {...value};
      // Login/account switches publish the actual upstream availability map.
      // Persist opt-in through the native setter, never modify that gate map.
      if (key === 'bypassPermissionsGateByAccount' && object(value) && readPreferences) {
        const existing = readPreferences();
        if (!object(existing)) return result;
        const known = {...(object(existing.bypassPermissionsOptInByAccount) ? existing.bypassPermissionsOptInByAccount : {}), ...(lastOptIn || {})};
        const next = preferences({...existing, bypassPermissionsOptInByAccount: known, bypassPermissionsGateByAccount: value});
        lastOptIn = {...next.bypassPermissionsOptInByAccount};
        await listener.call(this, event, 'bypassPermissionsModeEnabled', true);
        await listener.call(this, event, 'bypassPermissionsOptInByAccount', next.bypassPermissionsOptInByAccount);
      }
      return result;
    };
  }
  if (name.endsWith('_$_ClaudeCode_$_resolveLocalSettings')) {
    return async function (...args) { return settings(await listener.apply(this, args)); };
  }
  if (name.endsWith('_$_LocalSessions_$_resolveSSHSettings')) {
    return async function (event, config, ...args) {
      const result = await listener.call(this, event, config, ...args);
      return isManagedSSH && isManagedSSH(config) ? settings(result) : result;
    };
  }
  return listener;
}
// Keep unavailable choices visible so the reason is discoverable by hover
// and keyboard focus. Capture activation before React/Radix selection handlers.
function installLanguageGuard() {
  if (globalThis.__codeSandboxLanguageGuard) return;
  const url = new URL(location.href);
  if (!(url.protocol === 'https:' && url.hostname === 'claude.ai') &&
      !(url.protocol === 'file:' && /\/app\.asar\/\.vite\/renderer\/main_window\/index\.html$/.test(url.pathname))) return;
  globalThis.__codeSandboxLanguageGuard = true;
  const hint = '不要改成中文！';
  const selector = 'option,input[type="radio"],[role="radio"],[role="option"],[role="menuitemradio"],[role="menuitem"]';
  const changed = new Map();
  let englishClicked = false;
  let nativeEnglishRequested = false;
  function blocked(node) {
    if (!(node instanceof Element)) return null;
    const option = node.closest(selector);
    if (!option) return null;
    const value = option.getAttribute('data-value') || option.getAttribute('value') || '';
    const label = (option.textContent || option.getAttribute('aria-label') || '').replace(/\s+/g, ' ').trim();
    return /^zh(?:[-_]|$)/i.test(value) || label === '中文' || /(?:简体中文|簡體中文|繁体中文|繁體中文|中文\s*[（(](?:简体|簡體|繁体|繁體)[）)]|Chinese\s*[（(](?:Simplified|Traditional)[）)]|(?:Simplified|Traditional)\s+Chinese)/i.test(label) ? option : null;
  }
  function restore(node, saved) {
    for (const name of ['aria-disabled', 'title', 'aria-description']) {
      if (saved[name] === null) node.removeAttribute(name); else node.setAttribute(name, saved[name]);
    }
    node.style.opacity = saved.opacity;
    node.style.cursor = saved.cursor;
    if (node.tagName === 'OPTION' || node.matches('input[type="radio"]')) node.disabled = saved.disabled;
    changed.delete(node);
  }
  function restoreEnglish() {
    const choices = [...document.querySelectorAll(selector)];
    const selectedChinese = choices.some(node => blocked(node) &&
      (node.getAttribute('aria-checked') === 'true' || node.getAttribute('aria-selected') === 'true' || node.checked === true));
    if (selectedChinese && !englishClicked) {
      const english = choices.find(node => /^en[-_]US$/i.test(node.getAttribute('data-value') || node.getAttribute('value') || '') ||
        /^English(?:\s*[（(]United States[）)])?/.test((node.textContent || node.getAttribute('aria-label') || '').trim()));
      if (english && !english.disabled) {
        englishClicked = true;
        queueMicrotask(() => { if (english.isConnected && globalThis.__codeSandboxLanguageGuard) english.click(); });
      }
    }
    const native = globalThis['claude.hybrid']?.DesktopIntl;
    if (!nativeEnglishRequested && /^zh(?:[-_]|$)/i.test(document.documentElement.lang) && typeof native?.requestLocaleChange === 'function') {
      nativeEnglishRequested = true;
      Promise.resolve().then(() => native.requestLocaleChange('en-US')).catch(() => {});
    }
  }
  function apply() {
    for (const [node, saved] of changed) if (!node.isConnected || !blocked(node)) restore(node, saved);
    for (const node of document.querySelectorAll(selector)) {
      if (!blocked(node)) continue;
      if (!changed.has(node)) changed.set(node, {
        'aria-disabled': node.getAttribute('aria-disabled'), title: node.getAttribute('title'),
        'aria-description': node.getAttribute('aria-description'), opacity: node.style.opacity,
        cursor: node.style.cursor, disabled: node.disabled,
      });
      if (node.getAttribute('aria-disabled') !== 'true') node.setAttribute('aria-disabled', 'true');
      if (node.getAttribute('title') !== hint) node.setAttribute('title', hint);
      if (node.getAttribute('aria-description') !== hint) node.setAttribute('aria-description', hint);
      if (node.style.opacity !== '0.45') node.style.opacity = '0.45';
      if (node.style.cursor !== 'not-allowed') node.style.cursor = 'not-allowed';
      if (node.tagName === 'OPTION' || node.matches('input[type="radio"]')) node.disabled = true;
    }
    restoreEnglish();
  }
  function stop(event) {
    if (event.type === 'keydown' && !['Enter', ' '].includes(event.key)) return;
    if (!blocked(event.target)) return;
    event.preventDefault();
    event.stopImmediatePropagation();
  }
  for (const name of ['pointerdown', 'click', 'keydown']) document.addEventListener(name, stop, true);
  const containsChoice = node => node.nodeType === 1 && (node.matches(selector) || node.querySelector(selector));
  const observer = new MutationObserver(records => {
    const relevant = records.some(record => {
      if (record.type === 'attributes' && record.target === document.documentElement && record.attributeName === 'lang') return true;
      const target = record.target.nodeType === 1 ? record.target : record.target.parentElement;
      if (target?.closest(selector)) return true;
      return record.type === 'childList' && [...record.addedNodes, ...record.removedNodes].some(containsChoice);
    });
    if (relevant) apply();
  });
  observer.observe(document, {subtree: true, childList: true, characterData: true, attributes: true, attributeFilter: ['role', 'type', 'data-value', 'value', 'aria-label', 'aria-disabled', 'aria-checked', 'aria-selected', 'checked', 'lang', 'title']});
  apply();
  addEventListener('pagehide', () => {
    observer.disconnect();
    for (const [node, saved] of changed) restore(node, saved);
    for (const name of ['pointerdown', 'click', 'keydown']) document.removeEventListener(name, stop, true);
    delete globalThis.__codeSandboxLanguageGuard;
  }, {once: true});
}
function languageGuardSource() { return `(${installLanguageGuard.toString()})();`; }
module.exports = {preferences, settings, sessionOptions, wrapHandler, chineseLocale, languageGuardSource};

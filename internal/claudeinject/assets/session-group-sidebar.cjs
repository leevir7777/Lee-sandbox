'use strict';

const fs = require('node:fs');
const path = require('node:path');

const layoutFilename = 'sidebar-layout.json';
const orderKey = 'code-projects-order.';
const filterKey = 'code-sessions-status-filter.';
const pinsKey = 'starred-local-code-sessions';
const sectionsKey = 'dframe-code-sections';
const uuid = /^[a-f\d]{8}(?:-[a-f\d]{4}){3}-[a-f\d]{12}$/i;
const safeSetting = /^[a-z][a-z\d_-]{0,31}$/i;
const maxBytes = 256 * 1024;
const fieldTypes = {
  id: 'string', kind: 'string', name: 'string', v: 'number', order: 'number',
  sortBy: 'string', groupBy: 'string', ascending: 'boolean', collapsed: 'boolean', shown: 'boolean',
};

function object(value) {
  return value && typeof value === 'object' && !Array.isArray(value);
}

function optionalStrings(value) {
  if (!Array.isArray(value) || value.length > 1000 ||
      value.some(item => typeof item !== 'string' || item.length > 2048)) return null;
  return value;
}

function sectionLayout(value) {
  if (!object(value) || !Array.isArray(value.sections) || value.sections.length > 50) return null;
  const sections = [];
  for (const row of value.sections) {
    if (!object(row) || typeof row.id !== 'string' || typeof row.kind !== 'string') return null;
    const section = {};
    for (const [key, type] of Object.entries(fieldTypes)) {
      const value = row[key];
      if (typeof value === type && (type !== 'string' || value.length <= 512) &&
          (type !== 'number' || Number.isFinite(value))) section[key] = value;
    }
    if (!section.id || !section.kind) return null;
    if (section.kind === 'sessions' && !section.groupBy) section.groupBy = 'folder';
    if (object(row.show)) {
      section.show = {};
      for (const key of ['emptyGroups', 'metadata', 'sideChats', 'slack']) {
        if (typeof row.show[key] === 'boolean') section.show[key] = row.show[key];
      }
    }
    sections.push(section);
  }
  return sections;
}

function readJSON(file) {
  try {
    const info = fs.lstatSync(file);
    if (!info.isFile() || info.size > maxBytes) throw new Error('sidebar preferences file is not a bounded regular file');
    return JSON.parse(fs.readFileSync(file, 'utf8'));
  } catch (error) {
    if (error?.code === 'ENOENT') return null;
    throw error;
  }
}

function writeJSON(file, value) {
  const text = JSON.stringify(value) + '\n';
  if (Buffer.byteLength(text) > maxBytes) throw new Error('sidebar preferences exceed the size limit');
  const staging = file + '.' + require('node:crypto').randomUUID() + '.tmp';
  try {
    fs.writeFileSync(staging, text, {mode: 0o600, flag: 'wx', flush: true});
    fs.renameSync(staging, file);
  } finally {
    try { fs.unlinkSync(staging); } catch (error) {
      if (error?.code !== 'ENOENT') throw error;
    }
  }
}

function scopeFor(userData, prefs) {
  const account = readJSON(path.join(userData, 'config.json'))?.lastKnownAccountUuid;
  if (!uuid.test(account || '')) return null;
  // A renderer profile can retain cache entries for other signed-in accounts
  // and organizations. Read only the current account and an unambiguous org.
  const known = Object.keys(prefs[sectionsKey] || {}).filter(key =>
    key.startsWith(account + '/') && uuid.test(key.slice(account.length + 1)));
  if (known.length === 1) return {account, sectionScope: known[0]};
  const base = path.join(userData, 'claude-code-sessions', account);
  let orgs;
  try {
    orgs = fs.readdirSync(base,{withFileTypes:true}).filter(entry =>
      uuid.test(entry.name) && (entry.isDirectory() || entry.isSymbolicLink()));
  } catch (error) {
    if (error?.code !== 'ENOENT') throw error;
    orgs = [];
  }
  return {account, sectionScope: orgs.length === 1 ? account + '/' + orgs[0].name : null};
}

function extract(prefs, scope) {
  const filter = prefs[filterKey + scope.account];
  return {
    order: optionalStrings(prefs[orderKey + scope.account]),
    filter: typeof filter === 'string' && safeSetting.test(filter) ? filter : null,
    pins: optionalStrings(prefs[pinsKey]),
    sections: scope.sectionScope ? sectionLayout(prefs[sectionsKey]?.[scope.sectionScope]) : null,
  };
}

function storedLayout(record) {
  if (!object(record) || record.version !== 1 || !object(record.layout)) throw new Error('unsupported sidebar layout');
  const {order, filter, pins, sections} = record.layout;
  if ((order !== null && !optionalStrings(order)) ||
      (filter !== null && !(typeof filter === 'string' && safeSetting.test(filter))) ||
      (pins !== null && !optionalStrings(pins)) ||
      (sections !== null && !sectionLayout({sections}))) throw new Error('invalid sidebar layout');
  return {order, filter, pins, sections: sections === null ? null : sectionLayout({sections})};
}

function setOptional(prefs, key, value) {
  if (value === null) delete prefs[key];
  else prefs[key] = value;
}

function apply(prefs, scope, layout) {
  const result = {...prefs};
  setOptional(result, orderKey + scope.account, layout.order);
  setOptional(result, filterKey + scope.account, layout.filter);
  setOptional(result, pinsKey, layout.pins);
  if (scope.sectionScope && layout.sections !== null) {
    const existing = object(prefs[sectionsKey]) ? prefs[sectionsKey] : {};
    result[sectionsKey] = {...existing, [scope.sectionScope]: {
      ...(object(existing[scope.sectionScope]) ? existing[scope.sectionScope] : {prefsSeeded:true}),
      sections: layout.sections,
    }};
  }
  return result;
}

function createSidebarSync({userData, catalog, audit = () => {}}) {
  const nativeConfig = path.join(userData, 'claude_desktop_config.json');
  const sharedFile = path.join(path.dirname(catalog), layoutFilename);
  let interacted = false;
  function put(layout) { writeJSON(sharedFile, {version:1, layout}); }
  function layoutOrSeed(prefs, scope) {
    const saved = readJSON(sharedFile);
    if (saved !== null) return storedLayout(saved);
    const layout = extract(prefs, scope);
    put(layout);
    return layout;
  }

  function prepare() {
    try {
      const config = readJSON(nativeConfig);
      const prefs = config?.preferences?.epitaxyPrefs;
      if (!object(prefs)) return null;
      const scope = scopeFor(userData, prefs);
      if (!scope) return null;
      const layout = layoutOrSeed(prefs, scope);
      const next = apply(prefs, scope, layout);
      if (JSON.stringify(next) !== JSON.stringify(prefs)) {
        writeJSON(nativeConfig, {...config, preferences:{...config.preferences, epitaxyPrefs:next}});
      }
      audit('session_group_sidebar_prepared');
      // The upstream renderer also hydrates these three display settings out
      // of localStorage. Seed the same values before its first script runs.
      return {account:scope.account, order:layout.order, filter:layout.filter, pins:layout.pins,
        sectionScope:scope.sectionScope, sections:layout.sections};
    } catch {
      audit('session_group_sidebar_prepare_failed');
      return null;
    }
  }

  function wrapHandler(channel, handler) {
    const name = String(channel);
    if (name.endsWith('_$_AppPreferences_$_getPreferences')) {
      return async function(...args) {
        const result = await handler.apply(this, args);
        try {
          const prefs = result?.epitaxyPrefs;
          if (!object(prefs)) return result;
          const scope = scopeFor(userData, prefs);
          if (!scope) return result;
          const saved = layoutOrSeed(prefs, scope);
          return {...result, epitaxyPrefs:apply(prefs, scope, saved)};
        } catch {
          return result;
        }
      };
    }
    if (!name.endsWith('_$_AppPreferences_$_setPreference')) return handler;
    return async function(event, key, value, ...rest) {
      if (key !== 'epitaxyPrefs' || !object(value)) return handler.call(this, event, key, value, ...rest);
      let scope;
      let before;
      const capture = interacted;
      try {
        const existing = readJSON(nativeConfig)?.preferences?.epitaxyPrefs || {};
        scope = scopeFor(userData, value);
        if (scope) {
          if (capture) before = extract(existing, scope);
          else {
            // Claude can publish a migrated or cached layout during hydration.
            // Accept its other preferences while keeping the shared layout.
            value = apply(value, scope, layoutOrSeed(existing, scope));
          }
        }
      } catch { /* The original preference write still proceeds. */ }
      const result = await handler.call(this, event, key, value, ...rest);
      if (!capture || !scope || !before) return result;
      try {
        const confirmed = readJSON(nativeConfig)?.preferences?.epitaxyPrefs;
        if (!object(confirmed)) return result;
        const currentScope = scopeFor(userData, confirmed);
        if (!currentScope || currentScope.account !== scope.account ||
            currentScope.sectionScope !== scope.sectionScope) return result;
        const after = extract(confirmed, scope);
        const existing = readJSON(sharedFile);
        const next = existing === null ? after : storedLayout(existing);
        let changed = existing === null;
        for (const name of ['order', 'filter', 'pins', 'sections']) {
          if (JSON.stringify(after[name]) === JSON.stringify(before[name])) continue;
          // An unavailable organization cannot clear the preceding member's layout.
          if (name === 'sections' && !scope.sectionScope) continue;
          next[name] = after[name];
          changed = true;
        }
        if (changed) {
          put(next);
          audit('session_group_sidebar_saved');
        }
      } catch {
        audit('session_group_sidebar_save_failed');
      }
      return result;
    };
  }

  return {prepare, wrapHandler, markInteraction() { interacted = true; }};
}

module.exports = {createSidebarSync};

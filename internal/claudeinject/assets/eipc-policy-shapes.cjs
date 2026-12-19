'use strict';

// Named result shapes, argument filters and pure predicates used by the EIPC
// policy table. Each shape matches the upstream result validator of the
// method it answers (18.35363.2), so the page takes its own "unavailable"
// path instead of failing.

const object = value => value && typeof value === 'object' && !Array.isArray(value);
const failedAll = (list, reason) => (Array.isArray(list) ? list : []).map((_, index) => ({index, reason}));

const shapes = {
  // R$e: Remote Control serving status without this computer's name or home path.
  remoteControlServeOff: () => ({available: false, reason: 'gate_off', permitted: false, intent: 'off',
    machineName: '', homePath: '', folders: [], atLimit: false, activeSessions: 0, capacity: 0,
    stayReachable: {requested: false, mode: 'off', onBattery: false}}),
  // n5e / a5e: every requested file fails with the upstream "disabled" reason.
  filesApiStageDisabled: list => ({staged: [], failed: failedAll(list, 'disabled')}),
  filesApiUploadDisabled: list => ({uploaded: [], failed: failedAll(list, 'disabled')}),
  // artifact-app:node-apis-call error envelope (upstream we(message, code)).
  artifactNodeApiRefused: () => ({ok: false, error: {message: '隔离环境不提供这项本机能力', code: 'EPERM'}}),
};

function pinnedPreferences(value, preferences) {
  return object(value) ? {...value, ...preferences} : value;
}
// Supported-feature keys of SSH/WSL remote sessions and the Office hand-off
// (18.35363.2 getSupportedFeatures). Present keys become unavailable; no key
// is added, so the upstream schema still validates.
const remoteHostFeatures = ['sshAttachmentTransport', 'sshBrowserPane', 'sshFolderEntries', 'chillingSlothSshShell',
  'chillingSlothSshWorktreeLocation', 'chillingSlothSshPuttyKeyConversion', 'ccdMcpTurnOnSshHost', 'ccdSshStartsWithoutBlockedPlugins',
  'wslForkSession', 'wslTerminal', 'wslMcp', 'wslPreview', 'wslLocalFiles', 'wslRoutines', 'officeHandoffDeviceSigning'];
function remoteHostFeaturesOff(value) {
  if (!object(value)) return value;
  const next = {...value};
  for (const key of remoteHostFeatures) if (Object.hasOwn(next, key)) next[key] = {status: 'unavailable'};
  return next;
}
const afterShapes = {pinnedPreferences, remoteHostFeaturesOff};

// Keys that would turn Remote Control or Code Mode back on through the
// Claude Code settings file. Other settings pass unchanged.
const blockedEnvKeys = ['CLAUDE_CODE_EXPERIMENTAL_CODE_MODE'];
function withoutBlockedSettings(value) {
  if (!object(value)) return {value, removed: 0};
  const next = {...value};
  let removed = 0;
  if (next.remoteControlAtStartup === true) { delete next.remoteControlAtStartup; removed++; }
  if (next.disableRemoteControl === false) { delete next.disableRemoteControl; removed++; }
  if (object(next.env)) {
    const env = {...next.env};
    for (const key of blockedEnvKeys) if (Object.hasOwn(env, key)) { delete env[key]; removed++; }
    next.env = env;
  }
  return {value: removed ? next : value, removed};
}
function filterArgAt(index) {
  return args => {
    const {value, removed} = withoutBlockedSettings(args[index]);
    if (!removed) return {args, removed};
    const next = [...args];
    next[index] = value;
    return {args: next, removed};
  };
}
function claudeSettingsText(args) {
  let parsed;
  try { parsed = JSON.parse(String(args[1])); } catch { return {args, removed: 0}; }
  const {value, removed} = withoutBlockedSettings(parsed);
  if (!removed) return {args, removed};
  return {args: [args[0], JSON.stringify(value, null, 2), ...args.slice(2)], removed};
}
function pinnedCodePreferences(args, preferences) {
  const changes = Array.isArray(args[0]) ? args[0] : null;
  if (!changes) return {args, removed: 0};
  const kept = changes.filter(change => !(object(change) && pinnedWriteRefused(change.key, change.value, preferences)));
  return kept.length === changes.length ? {args, removed: 0} : {args: [kept, ...args.slice(1)], removed: changes.length - kept.length};
}
const filters = {
  claudeSettingsPatch: filterArgAt(0),
  claudeFlagSettings: filterArgAt(1),
  claudeSettingsText,
  pinnedCodePreferences,
};

function pinnedWriteRefused(key, value, preferences) {
  return typeof key === 'string' && Object.hasOwn(preferences, key) && value !== preferences[key];
}
// Tier 3 ("full-access") artifact app modules run shell, pty and file system
// calls in the Desktop main process; tiers 1 and 2 keep native consent.
const fullAccessModules = new Set(['fs', 'shell', 'childProcess', 'pty']);
function artifactFullAccess(args) {
  const call = object(args[0]) ? args[0] : {};
  if (fullAccessModules.has(call.module)) return true;
  if (call.module === 'os' && call.method === 'info') return true;
  return call.module === 'permissions' && JSON.stringify(call.args ?? null).includes('full-access');
}
const checks = {
  pinnedPreferenceWrite: (args, context) => pinnedWriteRefused(args[0], args[1], context.preferences),
  artifactFullAccess,
};

const notices = {
  artifactInstallUnavailable: {
    title: '暂不支持装到桌面',
    message: '隔离版 Claude 暂不支持把这个应用装到桌面。',
    detail: '你可以继续在 Claude 里打开和使用它。',
  },
};

module.exports = {shapes, afterShapes, filters, checks, notices, withoutBlockedSettings, remoteHostFeatures};

'use strict';

const MAX_PROMPT_BYTES = 1024 * 1024;
const accountBlock = /\n?<code_sandbox_account_instructions>\n[\s\S]*?\n<\/code_sandbox_account_instructions>/g;
const instructionIdentity = Symbol('code-sandbox-account-instruction-identity');

function accountIdentity(manager) {
  const value = manager && typeof manager.managerOAuthAccount === 'function' ? manager.managerOAuthAccount() : null;
  return value && typeof value.accountUuid === 'string' && value.accountUuid && typeof value.orgId === 'string' && value.orgId ? {accountUuid: value.accountUuid, orgId: value.orgId} : null;
}

function withoutAccountInstructions(options) {
  if (!options || typeof options !== 'object' || typeof options.systemPromptAppend !== 'string') return options;
  const preserved = options.systemPromptAppend.replace(accountBlock, '');
  return preserved === options.systemPromptAppend ? options : {...options, systemPromptAppend: preserved.trim()};
}

function assertAccountIdentity(manager, options) {
  const expected = options && options[instructionIdentity];
  if (!expected) return;
  const current = accountIdentity(manager);
  if (!current || current.accountUuid !== expected.accountUuid || current.orgId !== expected.orgId) throw new Error('Desktop account changed before starting the session');
}

async function accountOptions(manager, options, api, audit = () => {}) {
  const identity = accountIdentity(manager);
  if (!identity) return withoutAccountInstructions(options);
  if (!api) throw new Error('Desktop account instruction reader is unavailable');
  const origin = new URL(api.origin());
  if (origin.protocol !== 'https:' || origin.username || origin.password) throw new Error('Desktop account instruction origin is invalid');
  const localProfile = typeof api.localProfile === 'function' && api.localProfile();
  let response;
  try {
    response = await api.fetch(new URL('/api/account_profile', origin).toString(), {
      method: 'GET', timeout: 3000, signal: AbortSignal.timeout(3000),
      headers: {'X-Client-Platform': 'cowork-desktop', 'x-organization-uuid': identity.orgId, ...api.expectedAccount(identity.accountUuid)},
    });
  } catch { throw new Error('Desktop account instructions could not be read'); }
  if (!response.ok) throw new Error('Desktop account instructions could not be read');
  if (Number(response.headers.get('content-length') || 0) > MAX_PROMPT_BYTES) throw new Error('Desktop account profile exceeds its contract');
  const raw = await response.text();
  if (Buffer.byteLength(raw) > MAX_PROMPT_BYTES) throw new Error('Desktop account profile exceeds its contract');
  let value;
  try { value = JSON.parse(raw); } catch { throw new Error('Desktop account profile is not valid JSON'); }
  if (!value || typeof value !== 'object' || Array.isArray(value)) throw new Error('Desktop account profile schema changed');
  if (!localProfile && !Object.hasOwn(value, 'conversation_preferences') && !Object.hasOwn(value, 'cowork_global_instructions')) throw new Error('Desktop account instruction schema is unavailable');
  const now = accountIdentity(manager);
  if (!now || now.accountUuid !== identity.accountUuid || now.orgId !== identity.orgId) throw new Error('Desktop account changed while reading instructions');
  const instructions = [];
  for (const key of ['conversation_preferences', 'cowork_global_instructions']) {
    const text = value[key];
    if (text !== undefined && text !== null && typeof text !== 'string') throw new Error('Desktop account instruction schema changed');
    if (text && text.trim() && !instructions.some(existing => existing === text)) instructions.push(text);
  }
  const previous = typeof options.systemPromptAppend === 'string' ? options.systemPromptAppend : '';
  const preserved = previous.replace(accountBlock, '').trim();
  // Keep an empty current-account block too: on resume it must invalidate
  // an old snapshot containing preferences the user has since cleared.
  const block = ['<code_sandbox_account_instructions>',
    "Apply the signed-in user's account instructions below, including language and communication preferences. Retain project instructions and actual tool permissions.",
    JSON.stringify(instructions).replaceAll('<', '\\u003c'), '</code_sandbox_account_instructions>'].join('\n');
  audit('desktop_account_instructions_loaded', {present: instructions.length > 0});
  const prepared = {...options, systemPromptAppend: [preserved, block].filter(Boolean).join('\n\n')};
  // Object spreads through cwd attachment preserve this; JSON persistence
  // cannot expose or forge the private identity marker.
  Object.defineProperty(prepared, instructionIdentity, {enumerable: true, value: identity});
  return prepared;
}

module.exports = {accountIdentity, accountOptions, assertAccountIdentity, withoutAccountInstructions};

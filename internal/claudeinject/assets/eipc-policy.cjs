'use strict';

// Evaluates the EIPC policy table (eipc-policy-table.cjs) for every channel
// the Desktop main process registers. bootstrap wires this module into its
// ipcMain.handle / webContents.ipc.handle hooks; eipc-policy-mounts.cjs adds
// the remaining mount points. Audit lines carry names, counts and argument
// types only, never argument values (one opt-in exception: an MCP server name).

const defaultTable = require('./eipc-policy-table.cjs');
const defaultShapes = require('./eipc-policy-shapes.cjs');

const channelPattern = /^\$eipc_message\$_[0-9a-f-]+_\$_([A-Za-z][A-Za-z.]*)_\$_([A-Za-z][A-Za-z0-9]*)_\$_([A-Za-z][A-Za-z0-9]*)(?:_\$store\$_(getState|getStateSync|update))?$/;

// $eipc_message$_<uuid>_$_<namespace>_$_<Class>_$_<member>[_$store$_<op>]
function parseChannel(channel) {
  const name = String(channel ?? '');
  const match = channelPattern.exec(name);
  if (!match) return {channel: name, eipc: false};
  const [, ns, cls, member, op] = match;
  return {channel: name, eipc: true, ns, cls, iface: `${ns}.${cls}`, member, store: op ? member : null, op: op || null};
}

function ruleKind(rule) {
  if (rule === 'pass' || rule === undefined || rule === null) return 'pass';
  for (const kind of ['denyIf', 'deny', 'rewrite', 'filterArgs', 'audit']) if (Object.hasOwn(rule, kind)) return kind;
  throw new Error('eipc_policy_rule_invalid');
}

function resolveRule(table, parsed) {
  if (!parsed.eipc) return table.channels[parsed.channel] ?? 'pass';
  const cls = table.classes[parsed.iface];
  const ns = table.namespaces[parsed.ns];
  if (parsed.store) return cls?.stores?.[parsed.store] ?? ns?.stores?.[parsed.store] ?? 'pass';
  return cls?.members?.[parsed.member] ?? ns?.members?.[parsed.member] ?? cls?.default ?? ns?.default ?? 'pass';
}

function countRules(table) {
  let rules = Object.keys(table.channels).length;
  for (const entry of [...Object.values(table.namespaces), ...Object.values(table.classes)]) {
    rules += Object.keys(entry.members || {}).length + Object.keys(entry.stores || {}).length + (entry.default ? 1 : 0);
  }
  return rules;
}

function argumentTypes(args) {
  return args.slice(0, 8).map(value => (Array.isArray(value) ? 'array' : value === null ? 'null' : typeof value));
}

function senderKind(event) {
  let url = '';
  try { url = String(event?.senderFrame?.url || ''); } catch {}
  if (url === 'https://claude.ai' || url.startsWith('https://claude.ai/')) return 'claude.ai';
  if (url.startsWith('app://localhost') || url.startsWith('file:')) return 'app';
  return url ? 'other' : 'unknown';
}

function createPolicy({table = defaultTable, shapes = defaultShapes, audit = () => {}, checks = {}, notify = () => {}} = {}) {
  const counters = new Map();
  const unknown = new Set();
  const registered = new Set();
  const context = {preferences: table.preferences || {}};
  const allChecks = {...shapes.checks, ...checks};
  const reviewed = new Set(table.reviewedInterfaces || []);

  function bounded(event, key, details) {
    const count = (counters.get(key) || 0) + 1;
    counters.set(key, count);
    // First few occurrences in full, then a periodic count: page retries
    // must not flood the audit log.
    if (count <= 3 || count % 100 === 0) {
      try { audit(event, {...details, count}); } catch {}
    }
  }
  const label = parsed => (parsed.eipc ? {interface: parsed.iface, member: parsed.store ? `${parsed.store}:${parsed.op}` : parsed.member} : {channel: parsed.channel});

  function noteRegistration(parsed, rule, scope) {
    if (parsed.eipc && reviewed.size && !reviewed.has(parsed.iface) && !unknown.has(parsed.iface)) {
      unknown.add(parsed.iface);
      try { audit('eipc_unknown_interface', {interface: parsed.iface}); } catch {}
    }
    const kind = ruleKind(rule);
    if (kind === 'pass') return kind;
    const key = `${scope}|${parsed.channel.replace(/^\$eipc_message\$_[0-9a-f-]+_\$_/, '')}`;
    if (!registered.has(key)) {
      registered.add(key);
      try { audit('eipc_policy_registered', {scope, ...label(parsed), rule: kind}); } catch {}
    }
    return kind;
  }

  function denied(spec, args) {
    if (spec.notice) notify(spec.notice);
    if (Object.hasOwn(spec, 'throw')) return {kind: 'throw', message: String(spec.throw)};
    if (spec.shape) return {kind: 'return', value: shapes.shapes[spec.shape](args[spec.arg ?? 0], args)};
    return {kind: 'return', value: spec.result};
  }
  function conditionMet(condition, args, scope) {
    if (condition.check) {
      const check = allChecks[condition.check];
      // A missing predicate fails closed.
      return typeof check !== 'function' || check(args, {...context, ...scope}) === true;
    }
    if (Object.hasOwn(condition, 'equals')) return args[condition.arg] === condition.equals;
    return false;
  }
  function rewritten(spec, args) {
    if (spec.after) return {kind: 'call', args, after: value => shapes.afterShapes[spec.after](value, context.preferences)};
    if (spec.shape) return {kind: 'return', value: shapes.shapes[spec.shape](args)};
    return {kind: 'return', value: spec.result};
  }
  function filtered(name, args) {
    const {args: next, removed} = shapes.filters[name](args, context.preferences);
    return {kind: 'call', args: next, removed};
  }
  const evaluators = {
    pass: (rule, args) => ({kind: 'call', args}),
    audit: (rule, args) => ({kind: 'call', args, audit: rule}),
    deny: (rule, args) => denied(rule.deny, args),
    denyIf: (rule, args, scope) => (conditionMet(rule.denyIf, args, scope) ? denied(rule.deny, args) : {kind: 'call', args}),
    rewrite: (rule, args) => rewritten(rule.rewrite, args),
    filterArgs: (rule, args) => filtered(rule.filterArgs, args),
  };
  function evaluate(rule, args, scope = {}) {
    return evaluators[ruleKind(rule)](rule, args, scope);
  }

  function recordAudit(rule, parsed, scope, args) {
    const details = {tag: String(rule.audit), scope, ...label(parsed), arg_types: argumentTypes(args)};
    const record = rule.record;
    if (record && typeof args[record.arg] === 'string') details[record.as] = args[record.arg].slice(0, 64);
    bounded('eipc_policy_audit', `audit|${parsed.channel}`, details);
  }
  function report(decision, rule, parsed, scope, event, args) {
    if (decision.audit) return recordAudit(decision.audit, parsed, scope, args);
    const kind = ruleKind(rule);
    if (decision.kind === 'throw' || (decision.kind === 'return' && (kind === 'deny' || kind === 'denyIf'))) {
      return bounded('eipc_policy_denied', `deny|${parsed.channel}`, {scope, ...label(parsed), rule: kind, sender: senderKind(event)});
    }
    if (decision.kind === 'return' || decision.after) return bounded('eipc_policy_rewritten', `rewrite|${parsed.channel}`, {scope, ...label(parsed), kind: 'result'});
    if (decision.removed) bounded('eipc_policy_rewritten', `args|${parsed.channel}`, {scope, ...label(parsed), kind: 'args', removed: decision.removed});
  }

  // Store getState/getStateSync/update all answer the same rewritten state.
  function storeValue(parsed) {
    const rule = resolveRule(table, parsed);
    if (ruleKind(rule) !== 'rewrite') return null;
    const spec = rule.rewrite;
    return {value: spec.shape ? shapes.shapes[spec.shape]() : spec.result};
  }

  function wrapHandler(channel, listener, scope = 'webcontents', contents = null) {
    if (typeof listener !== 'function') return listener;
    const parsed = parseChannel(channel);
    const rule = resolveRule(table, parsed);
    if (noteRegistration(parsed, rule, scope) === 'pass') return listener;
    if (parsed.store) {
      return async function eipcPolicyStoreHandler(...args) {
        const state = storeValue(parsed);
        if (!state) return listener.apply(this, args);
        bounded('eipc_policy_rewritten', `store|${parsed.channel}`, {scope, ...label(parsed), kind: 'store'});
        return state.value;
      };
    }
    return async function eipcPolicyHandler(event, ...args) {
      const decision = evaluate(rule, args, {event, contents});
      report(decision, rule, parsed, scope, event, args);
      if (decision.kind === 'throw') throw new Error(decision.message);
      if (decision.kind === 'return') return decision.value;
      const result = await listener.call(this, event, ...decision.args);
      return decision.after ? decision.after(result) : result;
    };
  }

  // Synchronous listeners (ipc.on): a refused sendSync must still receive a
  // returnValue, in the EIPC envelope ({result}/{error}) for EIPC channels.
  function wrapListener(channel, listener, scope = 'webcontents') {
    if (typeof listener !== 'function') return listener;
    const parsed = parseChannel(channel);
    const rule = resolveRule(table, parsed);
    if (noteRegistration(parsed, rule, scope) === 'pass') return listener;
    const wrapper = function eipcPolicyListener(event, ...args) {
      const state = parsed.store ? storeValue(parsed) : null;
      if (state) {
        bounded('eipc_policy_rewritten', `store|${parsed.channel}`, {scope, ...label(parsed), kind: 'store'});
        if (event) event.returnValue = {result: state.value};
        return undefined;
      }
      const decision = evaluate(rule, args, {event, contents: event?.sender || null});
      report(decision, rule, parsed, scope, event, args);
      if (decision.kind === 'call') return listener.call(this, event, ...decision.args);
      if (event) event.returnValue = envelope(parsed, decision);
      return undefined;
    };
    // EventEmitter.removeListener matches wrapper.listener, so upstream can
    // still remove its own listener.
    wrapper.listener = listener;
    return wrapper;
  }
  function envelope(parsed, decision) {
    if (!parsed.eipc) return decision.kind === 'throw' ? null : decision.value ?? null;
    return decision.kind === 'throw' ? {error: decision.message} : {result: decision.value};
  }

  // Store pushes (webContents.send of …_$store$_update) carry the same state.
  function rewriteSend(channel, args) {
    if (typeof channel !== 'string' || !channel.endsWith('_$store$_update')) return null;
    const parsed = parseChannel(channel);
    if (!parsed.store) return null;
    const state = storeValue(parsed);
    if (!state) return null;
    bounded('eipc_policy_rewritten', `push|${parsed.channel}`, {scope: 'send', ...label(parsed), kind: 'store'});
    return [state.value, ...args.slice(1)];
  }

  return {
    wrapHandler, wrapListener, rewriteSend, evaluate,
    ruleFor: channel => resolveRule(table, parseChannel(channel)),
    ruleCount: () => countRules(table),
    droppedNamespaces: () => Object.keys(table.namespaces).filter(name => table.namespaces[name].drop === true),
    table,
  };
}

// bootstrap entry: build the policy, mount every hook, record the install.
function install({electron, audit = () => {}, checks = {}, table = defaultTable} = {}) {
  const mounts = require('./eipc-policy-mounts.cjs');
  const notify = mounts.createNotifier(electron);
  const policy = createPolicy({table, audit, checks, notify});
  const mounted = mounts.mount({electron, policy, audit});
  audit('eipc_policy_installed', {rules: policy.ruleCount(), namespaces: Object.keys(table.namespaces).length,
    classes: Object.keys(table.classes).length, channels: Object.keys(table.channels).length, mounts: mounted});
  return policy;
}

module.exports = {parseChannel, ruleKind, resolveRule, countRules, senderKind, createPolicy, install};

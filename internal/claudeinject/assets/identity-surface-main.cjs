'use strict';

// Identity surface of the isolated Desktop (adaptation plan §12, §10.5).
//
// P1 region values (time zone, language) come only from the persona, which Go
// derives from the sandbox line's measured exit. P2 identifiers (computer and
// host name, uptime, the home folder shown to claude.ai) are fixed per sandbox.
// P3 machine values (macOS version, CPU, memory, screen, GPU) stay real
// everywhere, so they are never replaced here. Crash and error reports are not
// uploaded. Everything is installed before the upstream main bundle runs and
// applies to every session and window, present or future.
const fs = require('node:fs');
const path = require('node:path');
const {Writable} = require('node:stream');

// Desktop's own reporting: Sentry, or claude.ai's landfill intake that the
// server can switch Desktop to (§10.5 G6). Both carry real hardware details.
function telemetryTarget(raw) {
  let url;
  try { url = new URL(String(raw)); } catch { return ''; }
  const host = url.hostname.toLowerCase();
  if (host === 'sentry.io' || host.endsWith('.sentry.io')) return 'sentry';
  if (host === 'claude.ai' && /^\/api\/landfill(?:\/|$)/i.test(url.pathname)) return 'landfill';
  return '';
}
function requestURL(options) {
  if (typeof options === 'string' || options instanceof URL) return String(options);
  if (!options || typeof options !== 'object') return '';
  if (options.url) return String(options.url);
  if (!options.hostname && !options.host) return '';
  return `${options.protocol || 'https:'}//${options.hostname || options.host}${options.path || '/'}`;
}

// A ClientRequest stand-in that accepts headers and a piped body, then fails
// the way a network error does. Sentry's transport only listens for 'error'.
class RefusedRequest extends Writable {
  constructor(target) {
    super();
    this.target = target;
    this.headers = {};
  }
  setHeader(name, value) { this.headers[String(name).toLowerCase()] = value; }
  getHeader(name) { return this.headers[String(name).toLowerCase()]; }
  removeHeader(name) { delete this.headers[String(name).toLowerCase()]; }
  followRedirect() {}
  abort() { this.destroy(); }
  _write(_chunk, _encoding, callback) { callback(); }
  _final(callback) { callback(new Error(`net::ERR_BLOCKED_BY_CLIENT (${this.target})`)); }
}

// The two names macOS reports for scutil --get; HostName is normally unset.
function scutilKey(command, args) {
  if (path.posix.basename(String(command || '')) !== 'scutil') return '';
  return args.length === 2 && args[0] === '--get' && ['ComputerName', 'LocalHostName', 'HostName'].includes(args[1]) ? args[1] : '';
}
function identityCommand(key, names) {
  if (key === 'ComputerName') return ['/bin/echo', [names.computerName]];
  if (key === 'LocalHostName') return ['/bin/echo', [names.localHostName]];
  return ['/bin/sh', ['-c', 'echo "HostName: not set" >&2; exit 1']];
}
// Desktop runs system tools either directly or through its own
// `Helpers/disclaimer [--pgroup] [--responsible] -- <tool> <args>`.
function rewriteIdentityCommand(command, args, names) {
  if (!Array.isArray(args)) return null;
  const separator = path.posix.basename(String(command || '')) === 'disclaimer' ? args.indexOf('--') : -1;
  const tool = separator >= 0 ? args[separator + 1] : command;
  const toolArgs = separator >= 0 ? args.slice(separator + 2) : args;
  const key = scutilKey(tool, toolArgs);
  if (!key) return null;
  const [file, fileArgs] = identityCommand(key, names);
  if (separator >= 0) return {key, command, args: [...args.slice(0, separator + 1), file, ...fileArgs]};
  return {key, command: file, args: fileArgs};
}
function rewriteIdentityShellCommand(command, names) {
  const match = /^\s*(?:\/usr\/sbin\/)?scutil\s+--get\s+(ComputerName|LocalHostName|HostName)\s*$/.exec(String(command || ''));
  if (!match) return null;
  const [file, fileArgs] = identityCommand(match[1], names);
  const quote = value => `'${String(value).replaceAll("'", "'\\''")}'`;
  return {key: match[1], command: [file, ...fileArgs].map(quote).join(' ')};
}

// Device-registry info read by claude.ai: the computer name and home folder
// shown are the persona's (the profile path names the wrapper).
function rewriteDeviceInfo(result, identity) {
  if (!result || typeof result !== 'object') return result;
  const next = {...result, displayName: identity.computerName};
  if (identity.displayHome && typeof result.homePath === 'string') next.homePath = identity.displayHome;
  return next;
}

function create({profile, audit, replaceFunction}) {
  const languages = Array.isArray(profile.languages) && profile.languages.length ? [...profile.languages] : [profile.language];
  const hostname = String(profile.hostname || '');
  const names = {
    computerName: String(profile.computer_name || hostname),
    localHostName: hostname.replace(/\.local$/i, ''),
  };
  const identity = {language: profile.language, languages, displayHome: String(profile.display_home_dir || ''), computerName: names.computerName};
  const region = (/^[a-z]{2,3}[-_]([A-Z]{2})\b/.exec(String(profile.language || '')) || [])[1] || '';
  const reported = new Set();
  const reportOnce = (event, details) => {
    const key = event + JSON.stringify(details);
    if (reported.has(key)) return;
    reported.add(key);
    audit(event, details);
  };

  function installOS(os) {
    const base = Number(profile.uptime_base_seconds);
    if (Number.isFinite(base) && base > 0) replaceFunction(os, 'uptime', () => Math.floor(base + process.uptime()));
    else audit('identity_uptime_unavailable');
  }

  function installAppLocale(app) {
    replaceFunction(app, 'getPreferredSystemLanguages', () => [...languages]);
    replaceFunction(app, 'getSystemLocale', () => profile.language);
    replaceFunction(app, 'getLocale', () => profile.language);
    if (region) replaceFunction(app, 'getLocaleCountryCode', () => region);
  }

  // Electron derives appData from the known folder, not from HOME (macOS) or
  // %APPDATA% (Windows). Desktop's import wizard scans appData for every
  // Claude* folder, which would list the official Claude's own data as an
  // import source (§12.3 item 6); on Windows Desktop 18 also writes taskbar
  // pins under appData (W1 §7 W-C). The Windows target is the profile's
  // %APPDATA%, which Code Sandbox creates before launch.
  function isolatePaths(app) {
    const root = path.resolve(path.dirname(profile.user_data_dir));
    try {
      const target = profile.host_platform === 'windows'
        ? path.join(profile.home_dir, 'AppData', 'Roaming')
        : path.join(profile.home_dir, 'Library', 'Application Support');
      fs.mkdirSync(target, {recursive: true, mode: 0o700});
      app.setPath('appData', target);
    } catch (error) {
      audit('identity_appdata_path_failed', {message: String(error && error.message || error)});
    }
    const inside = name => {
      try {
        const value = path.resolve(app.getPath(name));
        return value === root || value.startsWith(root + path.sep);
      } catch { return false; }
    };
    const appdata = inside('appData'), logs = inside('logs');
    audit('identity_paths_isolated', {inside_profile: appdata && logs, appdata, logs});
  }

  function installCommandIdentity(childProcess) {
    if (profile.host_platform === 'windows') return;
    for (const method of ['spawn', 'spawnSync', 'execFile', 'execFileSync']) {
      const previous = childProcess[method];
      replaceFunction(childProcess, method, function identityCommandGuard(command, args, ...rest) {
        const rewritten = rewriteIdentityCommand(command, args, names);
        if (!rewritten) return previous.call(this, command, args, ...rest);
        reportOnce('identity_command_answered', {key: rewritten.key});
        return previous.call(this, rewritten.command, rewritten.args, ...rest);
      });
    }
    for (const method of ['exec', 'execSync']) {
      const previous = childProcess[method];
      replaceFunction(childProcess, method, function identityShellGuard(command, ...rest) {
        const rewritten = rewriteIdentityShellCommand(command, names);
        if (rewritten) reportOnce('identity_command_answered', {key: rewritten.key});
        return previous.call(this, rewritten ? rewritten.command : command, ...rest);
      });
    }
  }

  function refuseTelemetry(channel, target, raw) {
    let host = '';
    try { host = new URL(String(raw)).hostname; } catch {}
    reportOnce('telemetry_upload_blocked', {channel, target, host});
  }
  function guardFetch(owner, key, channel) {
    if (!owner || typeof owner[key] !== 'function') return;
    const previous = owner[key];
    replaceFunction(owner, key, function telemetryFetchGuard(input, ...rest) {
      const raw = requestURL(input && typeof input === 'object' && 'url' in input ? input.url : input);
      const target = telemetryTarget(raw);
      if (!target) return previous.call(this, input, ...rest);
      refuseTelemetry(channel, target, raw);
      return Promise.reject(new TypeError('Failed to fetch'));
    });
  }

  // Native crash dumps stay in the profile (Crashpad under userData) and are
  // never uploaded; Sentry and landfill requests fail like a network error.
  function installTelemetryPolicy(electron) {
    const reporter = electron.crashReporter;
    if (reporter && typeof reporter.start === 'function') {
      const start = reporter.start;
      // Windows: Crashpad registers its WER helper module (Claude_wer.dll) in
      // the real HKCU on start, outside anything the profile owns. Dumps are
      // never uploaded anyway, so Crashpad is not started there at all.
      const windows = profile.host_platform === 'windows';
      replaceFunction(reporter, 'start', function localCrashReporter(options = {}) {
        reportOnce('crash_upload_disabled', {source: 'start', crashpad: !windows});
        if (windows) return undefined;
        return start.call(this, {...options, uploadToServer: false});
      });
    }
    if (reporter && typeof reporter.setUploadToServer === 'function') {
      const setUpload = reporter.setUploadToServer;
      replaceFunction(reporter, 'setUploadToServer', function localCrashUpload(value) {
        if (value) reportOnce('crash_upload_disabled', {source: 'set_upload'});
        return setUpload.call(this, false);
      });
    }
    const net = electron.net;
    if (net && typeof net.request === 'function') {
      const request = net.request;
      replaceFunction(net, 'request', function telemetryRequestGuard(options, ...rest) {
        const raw = requestURL(options);
        const target = telemetryTarget(raw);
        if (!target) return request.call(this, options, ...rest);
        refuseTelemetry('net_request', target, raw);
        return new RefusedRequest(target);
      });
    }
    guardFetch(net, 'fetch', 'net_fetch');
  }

  // The request boundary calls this first for every request in every session.
  function cancelTelemetryRequest(details, callback) {
    const target = telemetryTarget(details && details.url);
    if (!target) return false;
    refuseTelemetry('session', target, details.url);
    callback({cancel: true});
    return true;
  }

  const deniedPermissions = new Set(['geolocation', 'geolocation-approximate']);
  function composePermissions(targetSession) {
    let upstreamRequest = null, upstreamCheck = null;
    const nativeRequest = targetSession.setPermissionRequestHandler.bind(targetSession);
    const nativeCheck = targetSession.setPermissionCheckHandler.bind(targetSession);
    nativeRequest((contents, permission, callback, details) => {
      if (deniedPermissions.has(permission)) { reportOnce('geolocation_denied', {kind: 'request'}); callback(false); return; }
      // Electron grants a request when no handler is set; keep that default.
      if (upstreamRequest) upstreamRequest(contents, permission, callback, details);
      else callback(true);
    });
    nativeCheck((contents, permission, origin, details) => {
      if (deniedPermissions.has(permission)) return false;
      return upstreamCheck ? upstreamCheck(contents, permission, origin, details) : true;
    });
    replaceFunction(targetSession, 'setPermissionRequestHandler', handler => { upstreamRequest = typeof handler === 'function' ? handler : null; });
    replaceFunction(targetSession, 'setPermissionCheckHandler', handler => { upstreamCheck = typeof handler === 'function' ? handler : null; });
  }
  function installPreload(targetSession, preloadPath) {
    const normalized = path.resolve(preloadPath);
    const current = targetSession.getPreloads();
    if (!current.some(entry => path.resolve(entry) === normalized)) targetSession.setPreloads([...current, normalized]);
    return targetSession.getPreloads().some(entry => path.resolve(entry) === normalized);
  }

  // One policy for every session, including partitions upstream adds later:
  // the official User-Agent with the persona's Accept-Language (upstream may
  // still pick its own User-Agent), no geolocation, the identity preload and
  // the telemetry guard on session.fetch.
  function installSessionPolicy({app, session, userAgent, preloadPath}) {
    const installed = new WeakMap();
    process.env.CS_CLAUDE_IDENTITY_B64 = Buffer.from(JSON.stringify(identity), 'utf8').toString('base64');
    const apply = targetSession => {
      if (!targetSession || installed.has(targetSession)) return installed.get(targetSession);
      const result = {user_agent: false, permissions: false, preload: false};
      installed.set(targetSession, result);
      try {
        const setUserAgent = targetSession.setUserAgent.bind(targetSession);
        replaceFunction(targetSession, 'setUserAgent', value => setUserAgent(value, profile.accept_languages));
        setUserAgent(userAgent(), profile.accept_languages);
        result.user_agent = true;
      } catch (error) { audit('session_policy_failed', {step: 'user_agent', message: String(error && error.message || error)}); }
      try { composePermissions(targetSession); result.permissions = true; }
      catch (error) { audit('session_policy_failed', {step: 'permissions', message: String(error && error.message || error)}); }
      try { result.preload = installPreload(targetSession, preloadPath); }
      catch (error) { audit('session_policy_failed', {step: 'preload', message: String(error && error.message || error)}); }
      try { guardFetch(targetSession, 'fetch', 'session_fetch'); } catch {}
      return result;
    };
    app.on('session-created', apply);
    const installDefault = () => {
      const result = apply(session.defaultSession);
      if (result.user_agent && result.permissions && result.preload) {
        audit('session_policy_installed', {default_session: true, all_sessions: true, geolocation: 'denied'});
      } else {
        audit('session_policy_failed', {step: 'default_session', ...result});
      }
    };
    if (app.isReady()) installDefault();
    else app.prependOnceListener('ready', installDefault);
  }

  // CDP keeps time zone and language as a second layer behind the process-wide
  // TZ/--lang. Applied as soon as the debugger is attached, independent of the
  // Cowork route guard; User-Agent and hardware overrides are gone (P3).
  async function applyRendererIdentity(contents) {
    const steps = [
      ['timezone', () => contents.debugger.sendCommand('Emulation.setTimezoneOverride', {timezoneId: profile.timezone})],
      ['locale', () => contents.debugger.sendCommand('Emulation.setLocaleOverride', {locale: profile.language})],
    ];
    for (const [step, apply] of steps) {
      try {
        if (!contents.debugger.isAttached()) throw new Error('debugger is not attached');
        await apply();
      } catch (error) {
        audit('renderer_identity_failed', {step, contents_id: contents.id, message: String(error && error.message || error)});
      }
    }
  }

  const deviceInfoSuffix = '_$_DeviceRegistry_$_getLocalDeviceInfo';
  function wrapHandle(target) {
    if (!target || typeof target.handle !== 'function') return;
    const previous = target.handle;
    replaceFunction(target, 'handle', function identityHandle(channel, listener, ...rest) {
      if (!String(channel || '').endsWith(deviceInfoSuffix) || typeof listener !== 'function') return previous.call(this, channel, listener, ...rest);
      return previous.call(this, channel, async function (...args) {
        return rewriteDeviceInfo(await listener.apply(this, args), identity);
      }, ...rest);
    });
  }
  function installDeviceInfo({app, ipcMain}) {
    wrapHandle(ipcMain);
    app.on('web-contents-created', (_event, contents) => wrapHandle(contents && contents.ipc));
  }

  let lastLinkNotice = 0;
  function showAnthropicLinkNotice(dialog) {
    if (!dialog || typeof dialog.showMessageBox !== 'function' || Date.now() - lastLinkNotice < 30000) return;
    lastLinkNotice = Date.now();
    void dialog.showMessageBox({type: 'info', buttons: ['好'], message: '没有用本机浏览器打开这个链接',
      detail: 'Claude 和 Anthropic 的网页只在隔离 Claude 里打开，避免本机浏览器与这个账号产生关联。'}).catch(() => {});
  }

  function install({app, session, os, childProcess, electron, ipcMain, userAgent, preloadPath}) {
    installOS(os);
    installAppLocale(app);
    isolatePaths(app);
    installCommandIdentity(childProcess);
    installTelemetryPolicy(electron);
    installDeviceInfo({app, ipcMain});
    installSessionPolicy({app, session, userAgent, preloadPath});
    audit('identity_region', {line_bound: profile.identity_line_bound === true, country: String(profile.egress_country || '')});
  }

  return {install, applyRendererIdentity, cancelTelemetryRequest, showAnthropicLinkNotice};
}

module.exports = {
  create, telemetryTarget, rewriteIdentityCommand, rewriteIdentityShellCommand,
  rewriteDeviceInfo, RefusedRequest,
};

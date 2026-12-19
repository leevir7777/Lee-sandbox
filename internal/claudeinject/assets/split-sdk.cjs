var __create = Object.create;
var __getProtoOf = Object.getPrototypeOf;
var __defProp = Object.defineProperty;
var __getOwnPropNames = Object.getOwnPropertyNames;
var __getOwnPropDesc = Object.getOwnPropertyDescriptor;
var __hasOwnProp = Object.prototype.hasOwnProperty;
function __accessProp(key) {
  return this[key];
}
var __toESMCache_node;
var __toESMCache_esm;
var __toESM = (mod, isNodeMode, target) => {
  var canCache = mod != null && typeof mod === "object";
  if (canCache) {
    var cache = isNodeMode ? __toESMCache_node ??= new WeakMap : __toESMCache_esm ??= new WeakMap;
    var cached = cache.get(mod);
    if (cached)
      return cached;
  }
  target = mod != null ? __create(__getProtoOf(mod)) : {};
  const to = isNodeMode || !mod || !mod.__esModule || !__hasOwnProp.call(mod, "default") ? __defProp(target, "default", { value: mod, enumerable: true }) : target;
  if (mod && typeof mod === "object" || typeof mod === "function") {
    for (let key of __getOwnPropNames(mod))
      if (!__hasOwnProp.call(to, key))
        __defProp(to, key, {
          get: __accessProp.bind(mod, key),
          enumerable: true
        });
  }
  if (canCache)
    cache.set(mod, to);
  return to;
};
var __toCommonJS = (from) => {
  var entry = (__moduleCache ??= new WeakMap).get(from), desc;
  if (entry)
    return entry;
  entry = __defProp({}, "__esModule", { value: true });
  if (from && typeof from === "object" || typeof from === "function") {
    for (var key of __getOwnPropNames(from))
      if (!__hasOwnProp.call(entry, key))
        __defProp(entry, key, {
          get: __accessProp.bind(from, key),
          enumerable: !(desc = __getOwnPropDesc(from, key)) || desc.enumerable
        });
  }
  __moduleCache.set(from, entry);
  return entry;
};
var __moduleCache;
var __commonJS = (cb, mod) => () => (mod || cb((mod = { exports: {} }).exports, mod), mod.exports);
var __returnValue = (v) => v;
function __exportSetter(name, newValue) {
  this[name] = __returnValue.bind(null, newValue);
}
var __export = (target, all) => {
  for (var name in all)
    __defProp(target, name, {
      get: all[name],
      enumerable: true,
      configurable: true,
      set: __exportSetter.bind(all, name)
    });
};

// tools/claude-split-candidate/desktop-auth-source.cjs
var require_desktop_auth_source = __commonJS(function(exports2, module2) {
  function createDesktopAuthSource({ main, profileId }) {
    for (const name of ["Zz", "oB", "tB", "Ht", "fB", "OB", "uB", "pet", "aB"])
      if (typeof main?.[name] !== "function")
        throw Error("desktop_auth_contract_changed");
    let last = null, revision = 0;
    const listeners = new Set;
    function identity() {
      const accountId = main.Zz(), orgId = main.oB();
      return typeof accountId === "string" && accountId && accountId !== "?" && typeof orgId === "string" && orgId ? { profileId, accountId, orgId } : null;
    }
    const key = (value) => value ? JSON.stringify([value.profileId, value.accountId, value.orgId]) : "";
    let previous = key(identity());
    function changed() {
      const next = key(identity());
      if (next === previous)
        return;
      previous = next;
      revision++;
      last = null;
      for (const listener of listeners)
        listener(identity());
    }
    const unsubscribers = [main.pet(changed), main.aB(changed)];
    function assert(expected, stamp, signal) {
      if (signal?.aborted || stamp !== revision || key(identity()) !== key(expected))
        throw Error("desktop_auth_identity_changed");
    }
    async function read({ signal } = {}) {
      await main.tB();
      const current = key(identity());
      if (current !== previous) {
        previous = current;
        revision++;
        last = null;
      }
      const expected = identity(), stamp = revision;
      if (!expected)
        return null;
      const result = await main.Ht({ account: { accountUuid: expected.accountId, orgId: expected.orgId } });
      assert(expected, stamp, signal);
      if (!result?.ok || typeof result.token !== "string" || !result.token)
        throw Error("desktop_login_unavailable");
      const expiresAt = main.fB(main.OB(), result.token);
      if (!Number.isFinite(expiresAt) || expiresAt <= Date.now())
        throw Error("desktop_token_expiry_unavailable");
      last = { ...expected, accessToken: result.token, expiresAt };
      return { ...last };
    }
    return {
      identity,
      read,
      async refresh(expected, { signal } = {}) {
        const stamp = revision;
        assert(expected, stamp, signal);
        if (last)
          await main.uB(last.accessToken);
        assert(expected, stamp, signal);
        const session = await read({ signal });
        assert(expected, stamp, signal);
        return session;
      },
      async logout() {
        last = null;
      },
      subscribe(listener) {
        listeners.add(listener);
        return () => listeners.delete(listener);
      },
      dispose() {
        listeners.clear();
        last = null;
        for (const unsubscribe of unsubscribers)
          unsubscribe?.();
      }
    };
  }
  module2.exports = { createDesktopAuthSource };
});

// tools/claude-split-candidate/desktop-hook.mjs
var exports_desktop_hook = {};
__export(exports_desktop_hook, {
  desktopContract: () => desktopContract,
  desktopContractFor: () => desktopContractFor,
  desktopContracts: () => desktopContracts,
  guardHostStdin: () => guardHostStdin,
  hostLaunchRefusal: () => hostLaunchRefusal,
  installDesktopSplit: () => installDesktopSplit,
  scrubCredentialEnv: () => scrubCredentialEnv,
  splitDesktopPlatformSupported: () => splitDesktopPlatformSupported,
  windowsDesktopContracts: () => windowsDesktopContracts
});
module.exports = __toCommonJS(exports_desktop_hook);
var import_node_fs3 = require("node:fs");
var import_node_crypto3 = require("node:crypto");
var import_node_path4 = require("node:path");

// tools/claude-split-candidate/desktop-service.mjs
var import_node_child_process2 = require("node:child_process");
var import_node_crypto2 = require("node:crypto");

// tools/claude-split-candidate/flow.mjs
function workerFrame(value) {
  return JSON.stringify(value).replace(/\u2028/g, "\\u2028").replace(/\u2029/g, "\\u2029") + `
`;
}
var FRAME_BYTES = 16 * 1024;
var WINDOW_BYTES = 64 * 1024;
var WORKER_CAPACITY = 16;

// tools/claude-split-candidate/auth-owner.mjs
class AuthFailure extends Error {
  constructor(code, message = code) {
    super(message);
    this.code = code;
  }
}
var WORKER_PREPARING_MESSAGE = "正在准备 Claude Code 组件（首次使用要先装进沙箱），请稍候再试";
var workerPreparing = () => new AuthFailure("worker_preparing", WORKER_PREPARING_MESSAGE);
var DEFAULT_WORKER_RETRY = { baseMs: 5000, maxMs: 60000, automaticAttempts: 23 };
var defaultSchedule = (run, ms) => {
  const timer = setTimeout(run, ms);
  timer.unref?.();
  return timer;
};
var same = (a, b) => !!a && !!b && ["profileId", "accountId", "orgId"].every((k) => a[k] === b[k]);
function sameContext(a, b) {
  return same(a, b) && a.epoch === b.epoch && a.ownerId === b.ownerId;
}
function checked(session) {
  if (!session)
    return null;
  for (const key of ["profileId", "accountId", "orgId"])
    if (typeof session[key] !== "string" || !session[key] || session[key].length > 128)
      throw new AuthFailure("invalid_identity");
  if (typeof session.accessToken !== "string" || !session.accessToken || session.accessToken.length > 16384 || /[\r\n\0]/.test(session.accessToken) || !Number.isFinite(session.expiresAt))
    throw new AuthFailure("invalid_credentials");
  return {
    profileId: session.profileId,
    accountId: session.accountId,
    orgId: session.orgId,
    accessToken: session.accessToken,
    expiresAt: session.expiresAt
  };
}
async function waiting(promise, signal) {
  if (!signal)
    return promise;
  if (signal.aborted)
    throw new AuthFailure("caller_cancelled");
  let onAbort;
  try {
    return await Promise.race([promise, new Promise((_yes, no) => {
      onAbort = () => no(new AuthFailure("caller_cancelled"));
      signal.addEventListener("abort", onAbort, { once: true });
    })]);
  } finally {
    signal.removeEventListener("abort", onAbort);
  }
}

class HostAuthOwner {
  constructor({
    source,
    profileId = "fixture-profile",
    transition = async () => {},
    now = Date.now,
    leaseMs = 30000,
    skewMs = 1000,
    workerRetry = DEFAULT_WORKER_RETRY,
    schedule = defaultSchedule
  }) {
    if (!Number.isSafeInteger(leaseMs) || leaseMs < 1 || leaseMs > 300000 || !Number.isSafeInteger(skewMs) || skewMs < 0)
      throw new AuthFailure("invalid_auth_policy");
    this.source = source;
    this.transition = transition;
    this.now = now;
    this.profileId = profileId;
    this.ownerId = crypto.randomUUID();
    this.leaseMs = leaseMs;
    this.skewMs = skewMs;
    this.epoch = 0;
    this.session = null;
    this.ready = false;
    this.version = 0;
    this.phase = "signed_out";
    this.controller = new AbortController;
    this.refreshing = null;
    this.transitionTail = Promise.resolve();
    this.refreshCount = 0;
    this.workerRetry = workerRetry;
    this.schedule = schedule;
    this.workerFailures = 0;
    this.workerRetryAt = 0;
  }
  noteWorkerFailure(epoch) {
    this.workerFailures++;
    const { baseMs, maxMs, automaticAttempts } = this.workerRetry;
    const delay = Math.min(baseMs * 2 ** (this.workerFailures - 1), maxMs);
    this.workerRetryAt = this.now() + delay;
    if (this.workerFailures > automaticAttempts)
      return;
    this.schedule(() => {
      if (epoch !== this.epoch || this.ready || this.phase !== "worker_unavailable")
        return;
      this.restoreWorker().catch(() => {});
    }, delay);
  }
  workerRecovered() {
    this.workerFailures = 0;
    this.workerRetryAt = 0;
  }
  state() {
    return {
      ready: this.ready,
      phase: this.phase,
      signedIn: !!this.session,
      epoch: this.epoch,
      credentialVersion: this.version,
      context: this.session ? { ...this.identity(), epoch: this.epoch, ownerId: this.ownerId } : null,
      refreshCount: this.refreshCount
    };
  }
  identity() {
    const { profileId, accountId, orgId } = this.session;
    return { profileId, accountId, orgId };
  }
  assert(context) {
    if (!this.session)
      throw new AuthFailure("signed_out_or_unavailable");
    if (!this.ready)
      throw this.phase === "worker_unavailable" ? workerPreparing() : new AuthFailure("signed_out_or_unavailable");
    if (!sameContext(context, this.state().context))
      throw new AuthFailure("stale_auth_context");
  }
  async change(load) {
    const epoch = ++this.epoch;
    this.ready = false;
    this.session = null;
    this.version = 0;
    this.refreshing = null;
    this.phase = "transitioning";
    this.workerRecovered();
    this.controller.abort();
    this.controller = new AbortController;
    const signal = this.controller.signal;
    const operation = this.transitionTail.catch(() => {}).then(async () => {
      await this.transition(null, epoch);
      if (epoch !== this.epoch)
        return this.state();
      const session = checked(await waiting(load(signal), signal));
      if (epoch !== this.epoch || signal.aborted)
        return this.state();
      if (!session) {
        this.phase = "signed_out";
        return this.state();
      }
      if (session.profileId !== this.profileId)
        throw new AuthFailure("login_profile_mismatch");
      this.session = session;
      this.version = 1;
      try {
        await this.transition({ ...this.identity(), epoch, ownerId: this.ownerId }, epoch);
        if (epoch === this.epoch && !signal.aborted) {
          this.ready = true;
          this.phase = "ready";
        }
      } catch {
        if (epoch !== this.epoch || signal.aborted)
          throw new AuthFailure("worker_transition_failed");
        this.ready = false;
        this.phase = "worker_unavailable";
        this.noteWorkerFailure(epoch);
        throw workerPreparing();
      }
      return this.state();
    });
    const guarded = operation.catch((error) => {
      if (epoch === this.epoch && error?.code !== "worker_preparing")
        this.phase = "blocked";
      throw error;
    });
    this.transitionTail = guarded;
    return guarded;
  }
  synchronize() {
    return this.change((signal) => this.source.read({ signal }));
  }
  logout() {
    return this.change(async () => {
      await this.source.logout?.();
      return null;
    });
  }
  async restoreWorker({ signal } = {}) {
    if (this.ready)
      return this.state();
    const epoch = this.epoch;
    if (!this.session || this.phase !== "worker_unavailable")
      throw new AuthFailure("signed_out_or_unavailable");
    if (this.workerRecovery?.epoch !== epoch) {
      if (this.now() < this.workerRetryAt)
        throw workerPreparing();
      const identity = this.identity(), epochSignal = this.controller.signal;
      const operation = this.transitionTail.catch(() => {}).then(async () => {
        const session = checked(await waiting(this.source.read({ signal: epochSignal }), epochSignal));
        if (epoch !== this.epoch || epochSignal.aborted)
          throw new AuthFailure("stale_auth_context");
        if (!same(identity, session))
          throw new AuthFailure("login_changed");
        this.session = session;
        this.version++;
        try {
          await this.transition({ ...identity, epoch, ownerId: this.ownerId }, epoch);
        } catch {
          if (epoch !== this.epoch || epochSignal.aborted)
            throw new AuthFailure("stale_auth_context");
          this.noteWorkerFailure(epoch);
          throw workerPreparing();
        }
        if (epoch !== this.epoch || epochSignal.aborted)
          throw new AuthFailure("stale_auth_context");
        this.ready = true;
        this.phase = "ready";
        this.workerRecovered();
        return this.state();
      });
      const guarded = operation.catch((error) => {
        if (epoch === this.epoch) {
          this.ready = false;
          this.phase = "worker_unavailable";
        }
        throw error;
      });
      this.transitionTail = guarded;
      this.workerRecovery = { epoch, promise: guarded };
      guarded.finally(() => {
        if (this.workerRecovery?.promise === guarded)
          this.workerRecovery = null;
      }).catch(() => {});
    }
    return waiting(this.workerRecovery.promise, signal);
  }
  async acquire(context, { signal, rejectedVersion } = {}) {
    this.assert(context);
    const expired = this.session.expiresAt <= this.now() + this.skewMs;
    const rejected = rejectedVersion !== undefined && rejectedVersion === this.version;
    if (expired || rejected) {
      const epoch = this.epoch;
      if (!this.refreshing) {
        const identity = this.identity();
        const epochSignal = this.controller.signal;
        const promise = Promise.resolve().then(async () => {
          const value = checked(await this.source.refresh(identity, { signal: epochSignal }));
          if (epoch !== this.epoch)
            throw new AuthFailure("stale_refresh");
          if (!same(identity, value))
            throw new AuthFailure("refresh_identity_mismatch");
          if (value.expiresAt <= this.now())
            throw new AuthFailure("refresh_expired");
          this.session = value;
          this.version++;
          this.refreshCount++;
        }).catch((error) => {
          if (epoch === this.epoch) {
            this.ready = false;
            this.phase = "reauth_required";
          }
          throw error instanceof AuthFailure ? error : new AuthFailure("refresh_failed");
        });
        this.refreshing = { epoch, promise };
        promise.finally(() => {
          if (this.refreshing?.promise === promise)
            this.refreshing = null;
        }).catch(() => {});
      }
      await waiting(this.refreshing.promise, signal);
    }
    if (signal?.aborted)
      throw new AuthFailure("caller_cancelled");
    this.assert(context);
    const expiresAt = Math.min(this.session.expiresAt, this.now() + this.leaseMs);
    if (expiresAt <= this.now())
      throw new AuthFailure("credentials_expired");
    return {
      id: crypto.randomUUID(),
      context: { ...context },
      credentialVersion: this.version,
      expiresAt,
      accessToken: this.session.accessToken
    };
  }
}

// tools/claude-split-candidate/worker-peer.mjs
var import_node_child_process = require("node:child_process");
var import_node_readline = require("node:readline");
var import_node_events = require("node:events");

// tools/claude-split-candidate/worker-grant.mjs
var import_node_fs = require("node:fs");
var import_node_crypto = require("node:crypto");
var LABEL = "code-sandbox-worker-bridge/1";
var FRAME_MAGIC = Buffer.from("CSG1");
var GRANT_LIMIT = 1024;
function parseWorkerGrant(raw) {
  let value;
  try {
    value = JSON.parse(raw);
  } catch {
    throw Error("split_sdk_worker_grant_invalid");
  }
  const key = typeof value?.key === "string" ? Buffer.from(value.key, "base64url") : null;
  if (typeof value?.launch_id !== "string" || !/^[0-9a-f]{32}$/.test(value.launch_id) || !key || key.length !== 32)
    throw Error("split_sdk_worker_grant_invalid");
  return Object.freeze({ launchId: value.launch_id, key });
}
function readExact(fd, length, read) {
  const buffer = Buffer.alloc(length);
  let offset = 0;
  while (offset < length) {
    let count;
    try {
      count = read(fd, buffer, offset, length - offset, null);
    } catch {
      throw Error("split_sdk_worker_grant_missing");
    }
    if (!count)
      throw Error("split_sdk_worker_grant_missing");
    offset += count;
  }
  return buffer;
}
function readFramedWorkerGrant(fd, read = import_node_fs.readSync) {
  const header = readExact(fd, 8, read);
  if (!header.subarray(0, 4).equals(FRAME_MAGIC))
    throw Error("split_sdk_worker_grant_invalid");
  const length = header.readUInt32BE(4);
  if (!length || length > GRANT_LIMIT)
    throw Error("split_sdk_worker_grant_invalid");
  return parseWorkerGrant(readExact(fd, length, read).toString("utf8"));
}
function readWorkerGrant(fd) {
  if (fd === 0)
    return readFramedWorkerGrant(0);
  if (!Number.isInteger(fd) || fd < 3)
    throw Error("split_sdk_worker_grant_missing");
  let raw;
  try {
    raw = import_node_fs.readFileSync(fd, "utf8");
  } finally {
    try {
      import_node_fs.closeSync(fd);
    } catch {}
  }
  if (raw.length > GRANT_LIMIT)
    throw Error("split_sdk_worker_grant_invalid");
  return parseWorkerGrant(raw);
}
function workerToken(grant, nonce = import_node_crypto.randomBytes(16).toString("hex")) {
  const mac = import_node_crypto.createHmac("sha256", grant.key).update(LABEL + "\x00" + grant.launchId + "\x00" + nonce).digest("hex");
  return nonce + "." + mac;
}
function spawnWorkerBridge(spawn, command, grant, options = {}) {
  const child = spawn(command[0], command.slice(1), { ...options, windowsHide: true, stdio: ["pipe", "pipe", "pipe", "pipe"] });
  const pipe = child.stdio?.[3];
  if (!pipe) {
    child.kill("SIGKILL");
    throw Error("split_sdk_worker_grant_pipe_missing");
  }
  pipe.on("error", () => {});
  pipe.end(workerToken(grant));
  return child;
}
function stopWorkerBridge(child) {
  if (process.platform === "win32") {
    try {
      child.stdin?.end();
    } catch {}
    return;
  }
  child.kill("SIGTERM");
}

// tools/claude-split-candidate/worker-peer.mjs
class WorkerPeer extends import_node_events.EventEmitter {
  constructor(command, stopCommand, { grant = null, spawn: spawnProcess = import_node_child_process.spawn } = {}) {
    super();
    this.id = crypto.randomUUID();
    this.closed = false;
    this.expectedClose = false;
    this.controls = new Map;
    this.stopCommand = stopCommand;
    this.grant = grant;
    this.exitCode = null;
    this.spawnProcess = spawnProcess;
    this.child = grant ? spawnWorkerBridge(spawnProcess, command, grant) : spawnProcess(command[0], command.slice(1), { stdio: ["pipe", "pipe", "pipe"] });
    this.ready = new Promise((resolve, reject) => {
      this.resolveReady = resolve;
      this.rejectReady = reject;
    });
    this.ready.catch(() => {});
    this.exited = new Promise((resolve) => {
      this.resolveExit = resolve;
    });
    this.timer = setTimeout(() => this.fail(), 1e4);
    const lines = import_node_readline.createInterface({ input: this.child.stdout });
    lines.on("line", (line) => {
      if (Buffer.byteLength(line) > 96 * 1024) {
        this.fail();
        return;
      }
      let event;
      try {
        event = JSON.parse(line);
      } catch {
        this.fail();
        return;
      }
      if (this.closed)
        return;
      if (event.type === "ready") {
        if (event.protocol !== "split-sdk-candidate/2") {
          this.fail();
          return;
        }
        clearTimeout(this.timer);
        this.resolveReady(event);
        return;
      }
      if (["auth_ack", "probe"].includes(event.type)) {
        const control = this.controls.get(event.id);
        if (control) {
          this.controls.delete(event.id);
          clearTimeout(control.timer);
          if (event.ok === false)
            control.reject(Error("worker_auth_rejected"));
          else
            control.resolve(event);
        }
        return;
      }
      this.emit("frame", event);
    });
    this.child.stderr.on("data", () => {});
    this.child.on("error", () => this.fail());
    this.child.on("exit", (code) => {
      this.exitCode = code;
      this.resolveExit();
      this.fail();
    });
  }
  fail() {
    if (this.closed)
      return;
    this.closed = true;
    clearTimeout(this.timer);
    this.rejectReady(Error("worker_disconnected"));
    for (const control of this.controls.values()) {
      clearTimeout(control.timer);
      control.reject(Error("worker_disconnected"));
    }
    this.controls.clear();
    this.emit("lost");
  }
  send(value) {
    if (this.closed || !this.child.stdin.writable)
      throw Error("worker_disconnected");
    this.child.stdin.write(workerFrame(value));
  }
  rpc(type, payload = {}) {
    const id = crypto.randomUUID();
    return new Promise((resolve, reject) => {
      const timer = setTimeout(() => {
        this.controls.delete(id);
        reject(Error("worker_control_timeout"));
      }, 5000);
      this.controls.set(id, { resolve, reject, timer });
      try {
        this.send({ type, id, ...payload });
      } catch (error) {
        clearTimeout(timer);
        this.controls.delete(id);
        reject(error);
      }
    });
  }
  async close() {
    this.expectedClose = true;
    if (!this.closed) {
      try {
        await this.rpc("auth.revoke");
      } catch {}
      try {
        this.send({ type: "close" });
      } catch {}
    }
    const waitExit = async (ms = 2500) => {
      let timer;
      try {
        return await Promise.race([this.exited.then(() => true), new Promise((resolve) => {
          timer = setTimeout(() => resolve(false), ms);
        })]);
      } finally {
        clearTimeout(timer);
      }
    };
    let exited = await waitExit();
    if (this.grant) {
      if (!exited) {
        stopWorkerBridge(this.child);
        exited = await waitExit(12000);
      }
      if (!exited) {
        this.child.kill("SIGKILL");
        await waitExit();
        throw Error("worker_shutdown_unconfirmed");
      }
      if (this.exitCode !== 0)
        throw Error("worker_shutdown_unconfirmed");
      this.fail();
      return { exited: true };
    }
    if (!exited) {
      if (this.stopCommand) {
        const stop = this.spawnProcess(this.stopCommand[0], this.stopCommand.slice(1), { stdio: "ignore" });
        const stopped = await new Promise((resolve) => {
          const timer = setTimeout(() => {
            stop.kill();
            resolve(false);
          }, 3000);
          stop.once("exit", (code) => {
            clearTimeout(timer);
            resolve(code === 0);
          });
          stop.once("error", () => {
            clearTimeout(timer);
            resolve(false);
          });
        });
        if (!stopped)
          throw Error("worker_shutdown_unconfirmed");
      }
      this.child.kill("SIGKILL");
      if (!this.stopCommand || !await waitExit())
        throw Error("worker_shutdown_unconfirmed");
    }
    this.fail();
    return { exited: true };
  }
}

// tools/claude-split-candidate/relay-admission.mjs
var LEGACY_WORKER_CAPACITY = 4;
var CAPACITY_REQUEUES = 8;
var capacityRefused = Symbol("capacity_refused");

class AdmissionFailure extends Error {
  constructor(code, status) {
    super(code);
    this.code = code;
    this.status = status;
  }
}
function workerCapacity(ready) {
  const value = ready?.capacity;
  return Number.isSafeInteger(value) && value >= 1 ? Math.min(value, WORKER_CAPACITY) : LEGACY_WORKER_CAPACITY;
}
function requestRoute(input) {
  if (input?.operation !== "sdk_http")
    return { operation: "messages" };
  const method = String(input.http?.method || "").toUpperCase();
  const path = String(input.http?.path || "").split(/[?#]/)[0];
  return {
    operation: "sdk_http",
    method: /^[A-Z]{1,8}$/.test(method) ? method : "invalid",
    path: /^\/[A-Za-z0-9._~\/-]{0,160}$/.test(path) ? path.split("/").map((part) => part.length >= 12 && /\d/.test(part) ? ":id" : part).join("/") : "invalid"
  };
}
function terminalCode(code) {
  return typeof code === "string" && /^[a-z0-9_]{1,64}$/.test(code) ? code : "unknown";
}
function admissionResponse(error) {
  if (!(error instanceof AdmissionFailure))
    return null;
  if (error.code === "worker_unavailable")
    return new Response("candidate unavailable", { status: 503 });
  if (error.status === 529)
    return Response.json({ type: "error", error: {
      type: "overloaded_error",
      code: error.code,
      message: "Sandbox worker is busy; retry the request."
    } }, { status: 529, headers: { "x-should-retry": "true", "retry-after": "1" } });
  return Response.json({ type: "error", error: {
    type: "api_error",
    code: error.code === "caller_cancelled" ? error.code : "candidate_request_failed"
  } }, { status: error.status });
}
function createAdmission({ current, receipt, trace, queueLimit = 64, queueTimeoutMs = 60000 }) {
  const slots = new Map, waiting = [];
  let peakQueued = 0;
  const capacityOf = (worker) => worker.capacity ?? LEGACY_WORKER_CAPACITY;
  const used = (worker) => slots.get(worker) || 0;
  function take(worker) {
    slots.set(worker, used(worker) + 1);
    return { peer: worker, released: false };
  }
  function release(slot) {
    if (!slot || slot.released)
      return;
    slot.released = true;
    const left = used(slot.peer) - 1;
    if (left > 0)
      slots.set(slot.peer, left);
    else
      slots.delete(slot.peer);
    pump();
  }
  function pump() {
    const worker = current();
    while (waiting.length && worker && waiting[0].peer === worker && used(worker) < capacityOf(worker))
      waiting.shift().settle(null, take(worker));
  }
  function admit(signal, deadline, head = false) {
    const selected = current();
    if (signal.aborted)
      return Promise.reject(new AdmissionFailure("caller_cancelled", 499));
    if (!selected)
      return Promise.reject(new AdmissionFailure("worker_unavailable", 503));
    if (!head && !waiting.length && used(selected) < capacityOf(selected))
      return Promise.resolve(take(selected));
    if (!head && waiting.length >= queueLimit)
      return Promise.reject(new AdmissionFailure("admission_queue_full", 529));
    const remaining = deadline - Date.now();
    if (remaining <= 0)
      return Promise.reject(new AdmissionFailure("admission_queue_timeout", 529));
    return new Promise((resolve, reject) => {
      const entry = { peer: selected, settle(error, slot) {
        clearTimeout(timer);
        signal.removeEventListener("abort", onAbort);
        if (error)
          reject(error);
        else
          resolve(slot);
      } };
      const drop = (error) => {
        const index = waiting.indexOf(entry);
        if (index >= 0) {
          waiting.splice(index, 1);
          entry.settle(error);
        }
      };
      const onAbort = () => drop(new AdmissionFailure("caller_cancelled", 499));
      const timer = setTimeout(() => drop(new AdmissionFailure("admission_queue_timeout", 529)), remaining);
      signal.addEventListener("abort", onAbort, { once: true });
      if (head)
        waiting.unshift(entry);
      else
        waiting.push(entry);
      peakQueued = Math.max(peakQueued, waiting.length);
    });
  }
  function failQueued(worker, code) {
    for (const entry of waiting.filter((entry) => entry.peer === worker)) {
      waiting.splice(waiting.indexOf(entry), 1);
      entry.settle(code.startsWith("auth_") ? new AuthFailure(code) : new AdmissionFailure(code, 502));
    }
  }
  async function run(input, signal, dispatch) {
    const id = crypto.randomUUID(), route = requestRoute(input), started = Date.now(), deadline = started + queueTimeoutMs;
    let slot, attempt = 0;
    const admitted = async (next) => {
      try {
        slot = await next;
      } catch (error) {
        const code = error.code || "admission_failed", cancelled = code === "caller_cancelled";
        receipt({
          id,
          type: cancelled ? "cancelled" : error instanceof AuthFailure ? "revoked" : code === "worker_disconnected" ? "disconnected" : "error",
          outcome: cancelled ? "cancelled" : "failed",
          code,
          phase: "admission",
          ...route,
          attempts: attempt,
          queued_ms: Date.now() - started
        });
        throw error;
      }
    };
    await admitted(admit(signal, deadline));
    while (true) {
      attempt++;
      const result = await dispatch({ id, slot, route, attempt, queuedMs: Date.now() - started });
      if (result !== capacityRefused)
        return result;
      slot.peer.capacity = Math.max(1, Math.min(capacityOf(slot.peer), used(slot.peer) - 1));
      trace("split_sdk_request_requeued", { id, worker_id: slot.peer.id, attempt, capacity: slot.peer.capacity });
      if (attempt > CAPACITY_REQUEUES) {
        release(slot);
        receipt({ id, type: "error", outcome: "failed", code: "worker_capacity", phase: "admission", ...route, attempts: attempt, queued_ms: Date.now() - started });
        throw new AdmissionFailure("worker_capacity", 529);
      }
      const next = admit(signal, deadline, true);
      release(slot);
      await admitted(next);
    }
  }
  return {
    run,
    release,
    pump,
    failQueued,
    status() {
      const worker = current();
      return { queued: waiting.length, peakQueued, capacity: worker ? capacityOf(worker) : null };
    }
  };
}

// tools/claude-split-candidate/usage-observer.mjs
var nodeFS = __toESM(require("node:fs"), 1);
var nodeHTTP = __toESM(require("node:http"), 1);
var import_node_path = require("node:path");
var USAGE_LIMITS_FILE = "claude-usage-limits.json";
var USAGE_REFRESH_FILE = "claude-usage-refresh.request";
var SCHEMA = 1;
var MAX_ACCOUNTS = 16;
var MAX_FILE_BYTES = 1 << 20;
var MAX_USAGE_BODY = 64 * 1024;
var UNIFIED = "anthropic-ratelimit-unified-";
var WINDOWS = [["5h", "five_hour"], ["7d", "seven_day"]];
var USAGE_WINDOWS = ["five_hour", "seven_day", "seven_day_opus", "seven_day_sonnet"];
var NAME = /^[a-z][a-z0-9_]{0,31}$/;
var TIER = /^[a-z0-9][a-z0-9_]{0,63}$/;
var KEY = /^[A-Za-z0-9._:-]{1,128}$/;
var DECIMAL = /^\d{1,4}(\.\d{1,12})?$/;
var SECONDS = /^\d{9,11}$/;
var validSeconds = (value) => Number.isSafeInteger(value) && value >= 1e9 && value < 10000000000 ? value : null;
var percent = (value) => Number.isFinite(value) && value >= 0 && value <= 1000 ? Math.round(value * 100) / 100 : null;
var amount = (value) => typeof value === "number" && Number.isFinite(value) && value >= 0 && value <= 1e9 ? value : null;
var plain = (value) => !!value && typeof value === "object" && !Array.isArray(value);
var usageAccountKey = (value) => typeof value === "string" && KEY.test(value) ? value : "unknown";
function headerMap(headers) {
  const map = new Map;
  const entries = headers instanceof Headers || typeof headers?.entries === "function" && !plain(headers) ? headers.entries() : plain(headers) ? Object.entries(headers) : [];
  for (const [name, value] of entries)
    if (typeof name === "string" && name.toLowerCase().startsWith(UNIFIED) && typeof value === "string")
      map.set(name.toLowerCase().slice(UNIFIED.length), value.trim());
  return map;
}
function parseUnifiedLimits(headers) {
  try {
    const values = headerMap(headers);
    if (!values.size)
      return null;
    const result = {};
    let found = false;
    for (const [prefix, key] of WINDOWS) {
      const raw = values.get(prefix + "-utilization"), reset = values.get(prefix + "-reset"), status = values.get(prefix + "-status");
      const window = {
        utilization: DECIMAL.test(raw || "") ? percent(Number(raw) * 100) : null,
        resets_at: SECONDS.test(reset || "") ? validSeconds(Number(reset)) : null,
        status: NAME.test(status || "") ? status : null
      };
      result[key] = window.utilization === null && window.status === null ? null : window;
      found ||= result[key] !== null;
    }
    const status = values.get("status"), claim = values.get("representative-claim");
    result.status = NAME.test(status || "") ? status : null;
    result.representative_claim = NAME.test(claim || "") ? claim : null;
    return found || result.status ? result : null;
  } catch {
    return null;
  }
}
function isoSeconds(value) {
  if (typeof value !== "string" || value.length > 64)
    return null;
  const ms = Date.parse(value);
  return Number.isFinite(ms) ? validSeconds(Math.floor(ms / 1000)) : null;
}
function parseUsageBody(json) {
  try {
    if (!plain(json) || ![...USAGE_WINDOWS, "extra_usage"].some((key) => (key in json)))
      return null;
    const result = {};
    for (const key of USAGE_WINDOWS) {
      const value = json[key], utilization = plain(value) && typeof value.utilization === "number" ? percent(value.utilization) : null;
      result[key] = utilization === null ? null : { utilization, resets_at: isoSeconds(value.resets_at) };
    }
    const extra = json.extra_usage;
    result.extra_usage = plain(extra) ? {
      is_enabled: extra.is_enabled === true,
      monthly_limit: amount(extra.monthly_limit),
      used_credits: amount(extra.used_credits),
      utilization: typeof extra.utilization === "number" ? percent(extra.utilization) : null
    } : null;
    return USAGE_WINDOWS.some((key) => result[key]) || result.extra_usage ? result : null;
  } catch {
    return null;
  }
}
function parseAccount(value) {
  if (!plain(value))
    return null;
  const text = (input, max) => typeof input === "string" && input && input.length <= max && !/[\u0000-\u001f\u007f]/.test(input) ? input : null;
  const account = {
    email: text(value.email, 320),
    subscription_type: NAME.test(value.subscriptionType || "") ? value.subscriptionType : null,
    rate_limit_tier: TIER.test(value.rateLimitTier || "") ? value.rateLimitTier : null
  };
  return account.email || account.subscription_type || account.rate_limit_tier ? account : null;
}
function readRecord(fs, file) {
  try {
    const info = fs.statSync(file);
    if (!info.isFile() || info.size > MAX_FILE_BYTES)
      return {};
    const value = JSON.parse(fs.readFileSync(file, "utf8"));
    if (value?.schema !== SCHEMA || !plain(value.accounts))
      return {};
    return Object.fromEntries(Object.entries(value.accounts).filter(([key, entry]) => KEY.test(key) && plain(entry)));
  } catch {
    return {};
  }
}
var latest = (entry) => Math.max(...["account", "limits", "usage"].map((key) => Number(entry?.[key]?.observed_at) || 0));
var same2 = (a, b) => JSON.stringify(a) === JSON.stringify(b);
function createUsageObserver({ file, now = Date.now, fs = nodeFS, intervalMs = 2000, timers = globalThis }) {
  const pending = new Map;
  let timer = null, lastWrite = -Infinity;
  function update(accountKey, section, value) {
    try {
      const key = usageAccountKey(accountKey);
      pending.set(key, { ...pending.get(key), [section]: value });
      if (timer)
        return;
      timer = timers.setTimeout(flush, Math.max(0, lastWrite + intervalMs - now()));
      timer?.unref?.();
    } catch {}
  }
  function flush() {
    try {
      if (timer)
        timers.clearTimeout(timer);
      timer = null;
      if (!pending.size)
        return;
      const changes = [...pending];
      pending.clear();
      const accounts = readRecord(fs, file), before = structuredClone(accounts);
      for (const [key, sections] of changes) {
        const entry = { ...accounts[key] };
        for (const [section, value] of Object.entries(sections)) {
          if (section === "account" && plain(entry.account) && same2({ ...entry.account, observed_at: 0 }, { ...value, observed_at: 0 }))
            continue;
          entry[section] = value;
        }
        accounts[key] = entry;
      }
      if (same2(accounts, before))
        return;
      const kept = Object.entries(accounts).sort((a, b) => latest(b[1]) - latest(a[1])).slice(0, MAX_ACCOUNTS);
      lastWrite = now();
      writeAtomic(fs, file, JSON.stringify({ schema: SCHEMA, updated_at: lastWrite, accounts: Object.fromEntries(kept) }) + `
`);
    } catch {}
  }
  return {
    limits(accountKey, headers) {
      const limits = parseUnifiedLimits(headers);
      if (limits)
        update(accountKey, "limits", { ...limits, observed_at: now() });
      return !!limits;
    },
    usage(accountKey, json) {
      const usage = parseUsageBody(json);
      if (usage)
        update(accountKey, "usage", { ...usage, observed_at: now() });
      return !!usage;
    },
    account(accountKey, value) {
      const account = parseAccount(value);
      if (account)
        update(accountKey, "account", { ...account, observed_at: now() });
      return !!account;
    },
    flush
  };
}
function writeAtomic(fs, file, text) {
  const temp = import_node_path.join(import_node_path.dirname(file), "." + USAGE_LIMITS_FILE + "." + process.pid + "." + Math.random().toString(36).slice(2) + ".tmp");
  try {
    const fd = fs.openSync(temp, "wx", 384);
    try {
      fs.writeFileSync(fd, text);
      fs.fsyncSync?.(fd);
    } finally {
      fs.closeSync(fd);
    }
    fs.renameSync(temp, file);
  } catch (error) {
    try {
      fs.unlinkSync(temp);
    } catch {}
    throw error;
  }
}
var MODEL_PATH = "/v1/messages";
var USAGE_PATH = "/api/oauth/usage";
var modelRoute = (route) => route?.operation === "messages" || route?.operation === "sdk_http" && route.method === "POST" && route.path === MODEL_PATH;
var usageRoute = (route) => route?.operation === "sdk_http" && route.method === "GET" && route.path === USAGE_PATH;
function createUsageTap(observer) {
  if (!observer)
    return null;
  return {
    headers(r, event) {
      try {
        if (modelRoute(r.route))
          observer.limits(r.context?.accountId, event.headers);
        else if (usageRoute(r.route) && event.status === 200)
          r.usageBody = { parts: [], bytes: 0 };
      } catch {}
    },
    chunk(r, bytes) {
      try {
        if (!r.usageBody)
          return;
        r.usageBody.bytes += bytes.length;
        if (r.usageBody.bytes > MAX_USAGE_BODY) {
          r.usageBody = null;
          return;
        }
        r.usageBody.parts.push(Buffer.from(bytes));
      } catch {
        r.usageBody = null;
      }
    },
    end(r) {
      try {
        const body = r.usageBody;
        r.usageBody = null;
        if (body)
          observer.usage(r.context?.accountId, JSON.parse(Buffer.concat(body.parts).toString("utf8")));
      } catch {}
    }
  };
}
function requestUsage({ port, secret, context, timeoutMs = 30000, http = nodeHTTP }) {
  return new Promise((resolve) => {
    let settled = false;
    const done = (ok, code) => {
      if (!settled) {
        settled = true;
        resolve(ok ? { ok: true } : { ok: false, code });
      }
    };
    try {
      if (!context) {
        done(false, "signed_out");
        return;
      }
      const payload = JSON.stringify({
        operation: "sdk_http",
        source: "native_sdk_http",
        authContext: context,
        http: { method: "GET", path: USAGE_PATH, headers: {} },
        body: {}
      });
      const request = http.request({
        host: "127.0.0.1",
        port,
        path: "/messages",
        method: "POST",
        agent: false,
        headers: { authorization: "Bearer " + secret, "content-type": "application/json", "content-length": Buffer.byteLength(payload) }
      }, (response) => {
        const status = response.statusCode;
        if (status !== 200) {
          response.resume();
          done(false, status === 401 ? "auth_required" : status === 403 ? "policy_rejected" : status === 429 ? "rate_limited" : status === 503 || status === 529 ? "worker_unavailable" : "upstream_failed");
          return;
        }
        const parts = [];
        let bytes = 0;
        response.on("data", (chunk) => {
          bytes += chunk.length;
          if (bytes > MAX_USAGE_BODY) {
            done(false, "invalid_response");
            response.destroy();
            return;
          }
          parts.push(chunk);
        });
        response.on("end", () => {
          let parsed = null;
          try {
            parsed = parseUsageBody(JSON.parse(Buffer.concat(parts).toString("utf8")));
          } catch {}
          done(!!parsed, "invalid_response");
        });
        response.on("error", () => done(false, "request_failed"));
      });
      request.setTimeout(timeoutMs, () => {
        done(false, "timeout");
        request.destroy();
      });
      request.on("error", () => done(false, "request_failed"));
      request.end(payload);
    } catch {
      done(false, "request_failed");
    }
  });
}
function watchUsageRefresh({ file, run, fs = nodeFS, now = Date.now, pollMs = 5000, cooldownMs = 60000, timers = globalThis }) {
  let running = false, lastRun = -Infinity, closed = false, watcher = null;
  function check() {
    try {
      if (closed || !fs.existsSync(file))
        return;
      try {
        fs.unlinkSync(file);
      } catch {
        return;
      }
      if (running || now() - lastRun < cooldownMs)
        return;
      running = true;
      lastRun = now();
      Promise.resolve().then(run).catch(() => {}).finally(() => {
        running = false;
      });
    } catch {}
  }
  const poll = timers.setInterval(check, pollMs);
  poll?.unref?.();
  try {
    watcher = fs.watch(import_node_path.dirname(file), { persistent: false }, (_event, name) => {
      if (!name || String(name) === USAGE_REFRESH_FILE)
        check();
    });
    watcher.on?.("error", () => {
      try {
        watcher.close();
      } catch {}
    });
  } catch {}
  check();
  return { check, close() {
    closed = true;
    timers.clearInterval(poll);
    try {
      watcher?.close();
    } catch {}
  } };
}

// tools/claude-split-candidate/relay-core.mjs
async function createRelay({ config, source, serve, observe = () => {}, spawn = undefined, usage = null }) {
  const tap = createUsageTap(usage);
  const requests = new Map, receipts = [], retiredWorkers = [], retiring = new Map;
  const clientGrants = new Map;
  let peer = null, peakOutstanding = 0, closing = false, rotations = 0;
  const shutdown = new AbortController;
  const quarantineMs = config.retirementQuarantineMs ?? (config.leaseMs || 30000);
  function trace(event, details) {
    try {
      observe(event, details);
    } catch {}
  }
  function receipt(value) {
    receipts.push(value);
    if (receipts.length > 64)
      receipts.shift();
    trace("split_sdk_request_terminal", value);
  }
  const admission = createAdmission({
    current: () => peer,
    receipt,
    trace,
    queueLimit: config.admissionQueueLimit,
    queueTimeoutMs: config.admissionQueueTimeoutMs
  });
  function quarantine(worker) {
    trace("split_sdk_worker_retirement_unconfirmed", { worker_id: worker.id, quarantine_ms: quarantineMs });
    return new Promise((resolve, reject) => {
      const fail = () => {
        clearTimeout(timer);
        reject(Error("worker_shutdown_unconfirmed"));
      };
      const timer = setTimeout(() => {
        shutdown.signal.removeEventListener("abort", fail);
        trace("split_sdk_worker_retirement_released", { worker_id: worker.id });
        resolve({ exited: false });
      }, quarantineMs);
      if (shutdown.signal.aborted)
        fail();
      else
        shutdown.signal.addEventListener("abort", fail, { once: true });
    });
  }
  function retire(worker) {
    if (retiring.has(worker.id))
      return retiring.get(worker.id);
    const operation = worker.close().catch(() => quarantine(worker)).then((result) => {
      retiredWorkers.push({ id: worker.id, exited: result.exited });
      if (retiredWorkers.length > 32)
        retiredWorkers.shift();
      retiring.delete(worker.id);
    });
    retiring.set(worker.id, operation);
    operation.catch(() => {});
    return operation;
  }
  function failRequests(old, code) {
    admission.failQueued(old, code);
    for (const r of [...requests.values()]) {
      if (r.peer !== old)
        continue;
      r.terminal = true;
      r.detach();
      requests.delete(r.id);
      admission.release(r.slot);
      const error = code.startsWith("auth_") ? new AuthFailure(code) : Error(code);
      r.reject(error);
      try {
        r.controller.error(error);
      } catch {}
      receipt({ id: r.id, type: code.startsWith("auth_") ? "revoked" : "disconnected", outcome: "failed", code, ...r.route });
    }
  }
  const owner = new HostAuthOwner({
    source,
    profileId: config.profileId || "fixture-profile",
    leaseMs: config.leaseMs || 30000,
    transition: async (context, epoch) => {
      if (!context) {
        for (const grant of clientGrants.values())
          grant.controller.abort();
        clientGrants.clear();
        if (config.rotateModelCapabilities)
          config.secret = crypto.randomUUID() + crypto.randomUUID();
      }
      const old = peer;
      peer = null;
      if (old) {
        failRequests(old, "auth_context_revoked");
        await retire(old);
        rotations++;
      }
      await Promise.all([...retiring.values()]);
      if (!context || owner.epoch !== epoch || closing)
        return;
      const next = new WorkerPeer(config.workerCommand, config.workerStopCommand, { grant: config.workerGrant || null, ...spawn ? { spawn } : {} });
      next.capacity = LEGACY_WORKER_CAPACITY;
      peer = next;
      next.on("frame", (event) => {
        if (peer === next)
          onFrame(next, event);
      });
      next.on("lost", () => {
        if (peer !== next)
          return;
        owner.ready = false;
        owner.phase = "worker_unavailable";
        failRequests(next, "worker_disconnected");
        peer = null;
        retire(next);
      });
      try {
        const ready = await next.ready;
        next.capacity = workerCapacity(ready);
        admission.pump();
        trace("split_sdk_worker_ready", {
          worker_id: next.id,
          capacity: next.capacity,
          runtime_os: ["MacOS", "Windows", "Linux"].includes(ready.metadata?.["X-Stainless-OS"]) ? ready.metadata["X-Stainless-OS"] : "unknown"
        });
        if (owner.epoch !== epoch) {
          await retire(next);
          if (peer === next)
            peer = null;
          return;
        }
        await next.rpc("auth.bind", { context });
        if (next.closed || peer !== next)
          throw Error("worker_disconnected");
      } catch {
        if (peer === next)
          peer = null;
        await retire(next);
        throw Error("worker_transition_failed");
      }
    }
  });
  function cancel(r) {
    if (r.cancelSent || r.terminal)
      return;
    r.cancelSent = true;
    trace("split_sdk_request_cancel", { id: r.id, worker_id: r.peer.id });
    try {
      r.peer.send({ type: "cancel", id: r.id });
    } catch {
      failRequests(r.peer, "worker_disconnected");
    }
  }
  async function renew(r, event) {
    if (r.refreshing || r.terminal)
      return;
    r.refreshing = true;
    try {
      const lease = await owner.acquire(r.context, { signal: r.signal, rejectedVersion: event.credentialVersion });
      owner.assert(r.context);
      if (r.terminal || r.cancelSent || peer !== r.peer)
        return;
      await r.peer.rpc("auth.install", { lease });
      owner.assert(r.context);
      if (!r.terminal && !r.cancelSent && peer === r.peer)
        r.peer.send({ type: "auth.renew", id: r.id, leaseId: lease.id });
    } catch {
      if (!r.terminal && peer === r.peer)
        try {
          r.peer.send({ type: "auth.reject", id: r.id });
        } catch {}
    }
  }
  function onFrame(sender, event) {
    if (event.type === "protocol_error") {
      trace("split_sdk_worker_protocol_error", { worker_id: sender.id, code: terminalCode(event.code) });
      failRequests(sender, "worker_protocol_error");
      return;
    }
    const r = requests.get(event.id);
    if (!r || r.peer !== sender || r.terminal)
      return;
    if (event.type === "auth_required") {
      renew(r, event);
      return;
    }
    if (event.type === "accepted") {
      r.accepted = true;
      trace("split_sdk_request_accepted", { id: r.id, worker_id: sender.id });
      return;
    }
    if (event.type === "headers") {
      trace("split_sdk_request_headers", { id: r.id, status: event.status });
      tap?.headers(r, event);
      r.resolve(event);
      return;
    }
    if (event.type === "chunk") {
      const bytes = Buffer.from(event.data, "base64");
      if (bytes.length > FRAME_BYTES || bytes.length > r.outstanding || event.seq !== ++r.seq) {
        cancel(r);
        r.reject(Error("invalid_worker_frame"));
        r.controller.error(Error("invalid_worker_frame"));
        return;
      }
      r.outstanding -= bytes.length;
      r.replenish += bytes.length;
      r.bytes += bytes.length;
      if (r.seq === 1 || Date.now() - r.lastTrace >= 1000) {
        r.lastTrace = Date.now();
        trace("split_sdk_request_progress", { id: r.id, sequence: r.seq, bytes: r.bytes });
      }
      tap?.chunk(r, bytes);
      try {
        r.controller.enqueue(bytes);
      } catch {
        cancel(r);
      }
      return;
    }
    if (event.type === "error" && event.code === "capacity" && !r.accepted) {
      r.terminal = true;
      requests.delete(r.id);
      r.detach();
      r.reject(capacityRefused);
      return;
    }
    if (["end", "error", "cancel_ack"].includes(event.type)) {
      r.terminal = true;
      requests.delete(r.id);
      r.detach();
      admission.release(r.slot);
      receipt({
        id: r.id,
        type: event.type,
        outcome: event.outcome,
        ...event.type === "error" && { code: terminalCode(event.code) },
        maxBuffered: event.maxBuffered,
        sequence: r.seq,
        bytes: r.bytes,
        ...r.route,
        attempts: r.attempt,
        queued_ms: r.queuedMs
      });
      if (event.type === "end") {
        tap?.end(r);
        try {
          r.controller.close();
        } catch {}
      } else {
        const error = event.type === "cancel_ack" ? new DOMException("Cancelled", "AbortError") : event.code === "policy_rejected" ? Object.assign(Error("policy_rejected"), { policy: true }) : /auth|lease/.test(event.code) ? new AuthFailure(event.code) : Error(event.code || "upstream_failed");
        r.reject(error);
        try {
          r.controller.error(error);
        } catch {}
      }
    }
  }
  async function open(input, signal) {
    if (!sameContext(input.authContext, owner.state().context))
      throw new AuthFailure("stale_auth_context");
    if (!owner.ready && owner.phase === "worker_unavailable")
      await owner.restoreWorker({ signal });
    owner.assert(input.authContext);
    return admission.run(input, signal, (admitted) => dispatch(input, signal, admitted));
  }
  async function dispatch(input, signal, { id, slot, route, attempt, queuedMs }) {
    const selected = slot.peer;
    let lease;
    try {
      if (selected !== peer)
        throw new AuthFailure("stale_auth_context");
      lease = await owner.acquire(input.authContext, { signal });
      owner.assert(input.authContext);
      if (selected !== peer)
        throw new AuthFailure("stale_auth_context");
      await selected.rpc("auth.install", { lease });
      owner.assert(input.authContext);
      if (selected !== peer || signal.aborted)
        throw new AuthFailure("caller_cancelled");
    } catch (error) {
      admission.release(slot);
      throw error;
    }
    let resolve, reject;
    const headers = new Promise((yes, no) => {
      resolve = yes;
      reject = no;
    });
    const r = {
      id,
      peer: selected,
      slot,
      route,
      attempt,
      queuedMs,
      context: { ...input.authContext },
      clientId: input.clientId,
      signal,
      seq: 0,
      bytes: 0,
      lastTrace: 0,
      outstanding: FRAME_BYTES,
      replenish: 0,
      resolve,
      reject,
      terminal: false,
      accepted: false
    };
    peakOutstanding = Math.max(peakOutstanding, r.outstanding);
    const abort = () => cancel(r);
    r.detach = () => signal.removeEventListener("abort", abort);
    const stream = new ReadableStream({
      start(controller) {
        r.controller = controller;
      },
      pull() {
        if (r.replenish && !r.terminal && !r.cancelSent) {
          const bytes = r.replenish;
          r.replenish = 0;
          r.outstanding += bytes;
          if (r.outstanding > WINDOW_BYTES)
            throw Error("credit_limit");
          peakOutstanding = Math.max(peakOutstanding, r.outstanding);
          try {
            r.peer.send({ type: "credit", id, bytes });
          } catch {
            failRequests(r.peer, "worker_disconnected");
          }
        }
      },
      cancel() {
        cancel(r);
      }
    }, { highWaterMark: 0 });
    requests.set(id, r);
    signal.addEventListener("abort", abort, { once: true });
    trace("split_sdk_request_open", { id, worker_id: selected.id, ...route, attempt });
    try {
      selected.send({
        type: "open",
        id,
        credit: FRAME_BYTES,
        body: input.body,
        source: input.source,
        operation: input.operation,
        http: input.http,
        authContext: r.context,
        leaseId: lease.id
      });
    } catch {
      failRequests(selected, "worker_disconnected");
    }
    if (signal.aborted)
      cancel(r);
    try {
      const event = await headers;
      const responseHeaders = new Headers(event.headers);
      responseHeaders.delete("transfer-encoding");
      responseHeaders.delete("connection");
      responseHeaders.delete("content-length");
      responseHeaders.delete("content-encoding");
      responseHeaders.set("x-candidate-request-id", id);
      return new Response(input.http?.method === "HEAD" || [204, 304].includes(event.status) ? null : stream, { status: event.status, headers: responseHeaders });
    } catch (error) {
      return error === capacityRefused ? capacityRefused : errorResponse(error);
    }
  }
  function errorResponse(error) {
    const admitted = admissionResponse(error);
    if (admitted)
      return admitted;
    if (error?.policy === true)
      return Response.json({ type: "error", error: { type: "permission_error", code: "policy_rejected" } }, { status: 403 });
    const auth = error instanceof AuthFailure;
    return Response.json({ type: "error", error: {
      type: auth ? "authentication_error" : "api_error",
      code: auth ? error.code : "candidate_request_failed"
    } }, { status: auth ? 401 : 502 });
  }
  const server = await serve({ hostname: "127.0.0.1", port: 0, idleTimeout: 60, maxRequestBodySize: Infinity, async fetch(request) {
    const path = new URL(request.url).pathname;
    if (path === "/auth/control") {
      if (!config.fixture || !config.controlSecret || request.headers.get("authorization") !== "Bearer " + config.controlSecret)
        return new Response("forbidden", { status: 403 });
      if (request.method !== "POST")
        return new Response("method not allowed", { status: 405 });
      try {
        const input = await request.json();
        if (input.expectedEpoch !== owner.epoch)
          return new Response("stale control intent", { status: 409 });
        if (input.action === "inspect") {
          const selected = peer;
          if (!selected)
            return Response.json({ observations: [], workerId: null });
          const report = await selected.rpc("probe");
          if (selected !== peer || input.expectedEpoch !== owner.epoch)
            return new Response("stale inspection", { status: 409 });
          return Response.json(report);
        }
        if (input.action === "logout")
          return Response.json(await owner.logout());
        if (input.action === "select") {
          source.select(input.accountId, input.orgId);
          source.configure(input.options || {});
          return Response.json(await owner.synchronize());
        }
        if (input.action === "configure") {
          source.configure(input.options || {});
          return Response.json(owner.state());
        }
        if (input.action === "synchronize")
          return Response.json(await owner.synchronize());
        return new Response("invalid auth action", { status: 400 });
      } catch {
        return Response.json({ error: "auth_control_failed" }, { status: 401 });
      }
    }
    const credential = request.headers.get("authorization");
    const grant = credential?.startsWith("Bearer ") ? clientGrants.get(credential.slice(7)) : null;
    if (credential !== "Bearer " + config.secret && (!grant || !sameContext(grant.context, owner.state().context)))
      return new Response("forbidden", { status: 403 });
    if (path === "/auth/session") {
      try {
        if (!owner.ready && owner.phase === "worker_unavailable")
          await owner.restoreWorker({ signal: request.signal });
        return Response.json(owner.state());
      } catch {
        return Response.json(owner.state(), { status: 503 });
      }
    }
    if (path === "/status")
      return Response.json({
        ready: owner.ready && !!peer,
        active: requests.size,
        ...admission.status(),
        peakOutstanding,
        receipts,
        auth: owner.state(),
        refresh: source.stats?.() || {},
        workerId: peer?.id || null,
        rotations,
        retiredWorkers
      });
    if (path === "/probe" && request.method === "POST") {
      trace("split_sdk_probe_delegated", { worker_id: peer?.id || null });
      try {
        if (!owner.ready && owner.phase === "worker_unavailable")
          await owner.restoreWorker({ signal: request.signal });
        if (!owner.ready || !peer)
          throw Error("unavailable");
        return Response.json(await peer.rpc("probe"));
      } catch {
        return new Response("probe unavailable", { status: 503 });
      }
    }
    if (path !== "/messages" || request.method !== "POST")
      return new Response("not found", { status: 404 });
    const body = await request.text();
    try {
      const input = JSON.parse(body);
      if (grant && !sameContext(grant.context, input.authContext))
        throw new AuthFailure("stale_auth_context");
      input.clientId = grant?.id;
      return await open(input, grant ? AbortSignal.any([request.signal, grant.controller.signal]) : request.signal);
    } catch (error) {
      return errorResponse(error);
    }
  } });
  owner.synchronize().catch(() => {});
  async function close() {
    if (closing)
      return;
    closing = true;
    shutdown.abort();
    try {
      await owner.logout();
    } finally {
      await server.stop(true);
    }
  }
  return {
    server,
    owner,
    close,
    capability(context) {
      owner.assert(context);
      return config.secret;
    },
    createClientGrant(context) {
      owner.assert(context);
      if (clientGrants.size >= 256)
        throw Error("candidate_client_capacity");
      const grant = Object.freeze({
        id: crypto.randomUUID(),
        secret: crypto.randomUUID() + crypto.randomUUID(),
        context: Object.freeze({ ...context }),
        controller: new AbortController
      });
      clientGrants.set(grant.secret, grant);
      return grant;
    },
    revokeClientGrant(grant) {
      grant.controller.abort();
      if (clientGrants.get(grant.secret) === grant)
        clientGrants.delete(grant.secret);
      for (const r of requests.values())
        if (r.clientId === grant.id && sameContext(r.context, grant.context))
          cancel(r);
    },
    restoreWorker: () => owner.restoreWorker(),
    synchronize: () => owner.synchronize(),
    logout: () => owner.logout()
  };
}

// tools/claude-split-candidate/node-http.mjs
var import_node_http = require("node:http");
var import_node_stream = require("node:stream");
var import_promises = require("node:stream/promises");
async function serveNode({ fetch: handler }) {
  const sockets = new Set;
  const server = import_node_http.createServer(async (incoming, outgoing) => {
    const abort = new AbortController;
    incoming.once("aborted", () => abort.abort());
    outgoing.once("close", () => {
      if (!outgoing.writableFinished)
        abort.abort();
    });
    try {
      const body = [];
      for await (const chunk of incoming) {
        body.push(chunk);
      }
      const request = new Request(`http://127.0.0.1${incoming.url}`, {
        method: incoming.method,
        headers: incoming.headers,
        signal: abort.signal,
        ...!["GET", "HEAD"].includes(incoming.method) && { body: Buffer.concat(body) }
      });
      const response = await handler(request);
      outgoing.writeHead(response.status, Object.fromEntries(response.headers));
      if (response.body)
        await import_promises.pipeline(import_node_stream.Readable.fromWeb(response.body), outgoing);
      else
        outgoing.end();
    } catch {
      if (!outgoing.headersSent) {
        outgoing.writeHead(502);
        outgoing.end();
      } else
        outgoing.destroy();
    }
  });
  server.on("connection", (socket) => {
    sockets.add(socket);
    socket.once("close", () => sockets.delete(socket));
  });
  server.requestTimeout = 30000;
  server.headersTimeout = 1e4;
  await new Promise((resolve, reject) => {
    server.once("error", reject);
    server.listen(0, "127.0.0.1", resolve);
  });
  return { port: server.address().port, stop: async () => {
    for (const socket of sockets)
      socket.destroy();
    await new Promise((resolve) => server.close(resolve));
  } };
}

// tools/claude-split-candidate/desktop-service.mjs
var import_desktop_auth_source = __toESM(require_desktop_auth_source(), 1);

// tools/claude-split-candidate/host-credential-guard.mjs
var import_node_string_decoder = require("node:string_decoder");
var CREDENTIAL_PREFIX = /^(ANTHROPIC|CLAUDE)_/;
var CREDENTIAL_PART = /(TOKEN|OAUTH|API_KEY|CREDS|CREDENTIAL|SECRET|AUTH)/;
var HANDLE_OR_REDIRECT = /^(CLAUDE_(BRIDGE|TRUSTED_DEVICE|REMOTE_TOOLS|SESSION_INGRESS)_|(CLAUDE_CODE_)?OTEL_|CLAUDE_CODE_CUSTOM_OAUTH_URL$|VOICE_STREAM_BASE_URL$)/;
function isCredentialEnvName(name) {
  const value = String(name || "").toUpperCase();
  return CREDENTIAL_PREFIX.test(value) && CREDENTIAL_PART.test(value) || HANDLE_OR_REDIRECT.test(value);
}
var HOST_FACADE_API_KEY = "split-sdk-local-facade";
function isHostFacade(name, value) {
  return name === "ANTHROPIC_API_KEY" && value === HOST_FACADE_API_KEY;
}
function scrubCredentialEnv(input) {
  const env = {};
  const removed = [];
  for (const [name, value] of Object.entries(input || {})) {
    if (isCredentialEnvName(name) && !isHostFacade(name, value))
      removed.push(name);
    else
      env[name] = value;
  }
  return { env, removed };
}
var REFUSED_FLAGS = new Set(["--attach-serve", "--sdk-url", "--remote", "--remote-control", "--rc", "--teleport", "--chrome"]);
var REFUSED_COMMANDS = new Set([
  "remote-control",
  "rc",
  "remote",
  "bridge",
  "daemon",
  "agent-proxy",
  "update",
  "upgrade",
  "install",
  "migrate-installer",
  "setup-token"
]);
var HOST_LAUNCH_VALUE_FLAGS = Object.freeze([
  "--add-dir",
  "--agent",
  "--allowedTools",
  "--betas",
  "--channels",
  "--debug-file",
  "--disallowedTools",
  "--effort",
  "--fallback-model",
  "--initialize-fields",
  "--input-format",
  "--instruction-dirs",
  "--json-schema",
  "--managed-settings",
  "--max-budget-usd",
  "--max-thinking-tokens",
  "--max-turns",
  "--mcp-config",
  "--model",
  "--output-format",
  "--permission-mode",
  "--permission-prompt-tool",
  "--permission-prompts",
  "--plugin-dir",
  "--plugin-dir-no-mcp",
  "--project-config-root",
  "--resume",
  "--resume-drops-turn",
  "--resume-session-at",
  "--session-began-as-copy",
  "--session-id",
  "--setting-sources",
  "--settings",
  "--task-budget",
  "--thinking",
  "--thinking-display",
  "--tools"
]);
var HOST_LAUNCH_BOOLEAN_FLAGS = Object.freeze([
  "--allow-dangerously-skip-permissions",
  "--await-claim",
  "--await-initialize",
  "--continue",
  "--debug",
  "--fork-session",
  "--hold-repository-while-parked",
  "--host-auth-is-org-sign-in",
  "--include-hook-events",
  "--include-partial-messages",
  "--managed-settings-in-initialize",
  "--no-session-persistence",
  "--replay-user-messages",
  "--session-mirror",
  "--strict-mcp-config",
  "--verbose"
]);
var VALUE_FLAGS = new Set(HOST_LAUNCH_VALUE_FLAGS);
var BOOLEAN_FLAGS = new Set(HOST_LAUNCH_BOOLEAN_FLAGS);
var SANDBOX_STATUS = ["--setting-sources", "user", "sandbox", "status"];
var sameList = (left, right) => left.length === right.length && left.every((value, index) => value === right[index]);
var flagReason = (name) => "flag:" + (/^--?[A-Za-z0-9][A-Za-z0-9-]{0,63}$/.test(name) ? name : "unknown");
function sandboxStatus(list) {
  let rest = list;
  if (rest[0] === "--managed-settings" && rest.length > 1)
    rest = rest.slice(2);
  else if (rest[0]?.startsWith("--managed-settings="))
    rest = rest.slice(1);
  return sameList(rest, SANDBOX_STATUS);
}
function positionalReason(list, index) {
  if (index === 0 && REFUSED_COMMANDS.has(list[0]))
    return "command:" + list[0];
  if (list[index] === "sandbox" && list[index + 1] === "install")
    return "command:sandbox install";
  return "argument:positional";
}
function sessionRefusal(list) {
  const formats = {};
  for (let index = 0;index < list.length; index++) {
    const arg = list[index];
    if (!arg.startsWith("-"))
      return positionalReason(list, index);
    const split = arg.indexOf("=");
    const name = split < 0 ? arg : arg.slice(0, split);
    if (BOOLEAN_FLAGS.has(name)) {
      if (split >= 0)
        return flagReason(name) + ":value";
      continue;
    }
    if (!VALUE_FLAGS.has(name))
      return flagReason(name);
    const value = split >= 0 ? arg.slice(split + 1) : list[++index];
    if (value === undefined || split < 0 && value.length > 1 && value.startsWith("-"))
      return flagReason(name) + ":value";
    if (name === "--input-format" || name === "--output-format")
      formats[name] = value;
  }
  return formats["--input-format"] === "stream-json" && formats["--output-format"] === "stream-json" ? "" : "mode:not-sdk-session";
}
function hostLaunchRefusal(args) {
  const list = Array.isArray(args) ? args.map(String) : [];
  if (sameList(list, ["--version"]) || sandboxStatus(list))
    return "";
  return sessionRefusal(list);
}
function updatedVariables(message) {
  if (message?.type === "update_environment_variables")
    return message;
  if (message?.type === "control_request" && message.request?.subtype === "update_environment_variables")
    return message.request;
  return null;
}
function scrubEnvironmentUpdate(line, onScrub = () => {}) {
  if (!line.includes("update_environment_variables"))
    return line;
  let message;
  try {
    message = JSON.parse(line);
  } catch {
    return line;
  }
  const holder = updatedVariables(message);
  if (!holder || !holder.variables || typeof holder.variables !== "object")
    return line;
  const { env, removed } = scrubCredentialEnv(holder.variables);
  if (removed.length === 0)
    return line;
  onScrub(removed);
  holder.variables = env;
  return JSON.stringify(message);
}
var INSPECTED_LINE_LIMIT = 64 * 1024;
function createLineScrubber(onScrub = () => {}) {
  let pending = "";
  let passing = false;
  function accept(text) {
    let out = "";
    let rest = text;
    while (rest.length > 0) {
      const newline = rest.indexOf(`
`);
      if (newline < 0) {
        if (passing)
          out += rest;
        else if (pending.length + rest.length > INSPECTED_LINE_LIMIT) {
          out += pending + rest;
          pending = "";
          passing = true;
        } else
          pending += rest;
        break;
      }
      const piece = rest.slice(0, newline);
      rest = rest.slice(newline + 1);
      if (passing) {
        out += piece + `
`;
        passing = false;
        continue;
      }
      const line = pending + piece;
      pending = "";
      out += (line.length > INSPECTED_LINE_LIMIT ? line : scrubEnvironmentUpdate(line, onScrub)) + `
`;
    }
    return out;
  }
  function flush() {
    const rest = pending;
    pending = "";
    passing = false;
    return rest;
  }
  return { accept, flush };
}
function guardHostStdin(stream, onScrub = () => {}) {
  if (!stream || typeof stream.write !== "function" || stream.codeSandboxCredentialGuard)
    return stream;
  const write = stream.write.bind(stream);
  const end = stream.end.bind(stream);
  const decoder = new import_node_string_decoder.StringDecoder("utf8");
  const scrubber = createLineScrubber(onScrub);
  const text = (chunk) => typeof chunk === "string" ? chunk : decoder.write(Buffer.from(chunk));
  Object.defineProperty(stream, "codeSandboxCredentialGuard", { value: true });
  stream.write = function(chunk, encoding, callback) {
    const done = typeof encoding === "function" ? encoding : callback;
    const out = scrubber.accept(text(chunk));
    if (out === "") {
      if (typeof done === "function")
        queueMicrotask(() => done());
      return true;
    }
    return write(out, done);
  };
  stream.end = function(chunk, encoding, callback) {
    const done = [chunk, encoding, callback].find((value) => typeof value === "function");
    const out = (chunk !== undefined && chunk !== null && typeof chunk !== "function" ? scrubber.accept(text(chunk)) : "") + scrubber.flush() + decoder.end();
    if (out !== "")
      write(out);
    return end(done);
  };
  return stream;
}

// tools/claude-split-candidate/host-env-policy.mjs
var DROPPED = [
  /^ANTHROPIC_/,
  /^CLAUDE_CODE_OAUTH_/,
  /^CLAUDE_CODE_SESSIONS?_/,
  /^CLAUDE_CODE_.*(TOKEN|_FILE_DESCRIPTOR|CREDS_FILE|HOST_AUTH|PROVIDER_MANAGED)/,
  /^CLAUDE_(SESSION_INGRESS|TRUSTED_DEVICE|BRIDGE|REMOTE_TOOLS|BG_)/,
  /^CLAUDE_LOCAL_OAUTH_/,
  /^USE_(LOCAL|STAGING)_OAUTH$/,
  /^CLAUDE_CODE_(CUSTOM_OAUTH_URL|OAUTH_CLIENT_ID|API_BASE_URL|RUNNER_MODEL_SOCKET|USE_)/,
  /^(CLAUDE_CODE_)?OTEL_/,
  /^(NODE_OPTIONS|BUN_OPTIONS|VOICE_STREAM_BASE_URL)$/,
  /^CS_(CANDIDATE|SPLIT)_/
];
var CERTIFICATE_ENV = ["NODE_EXTRA_CA_CERTS", "SSL_CERT_FILE", "SSL_CERT_DIR"];
var FORCED_HOST_ENV = Object.freeze({
  CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC: "1",
  DISABLE_ERROR_REPORTING: "1",
  DO_NOT_TRACK: "1",
  DISABLE_GROWTHBOOK: "1",
  CLAUDE_CODE_ENABLE_TELEMETRY: "0",
  BUN_ENABLE_CRASH_REPORTING: "0",
  BUN_CRASH_REPORT_URL: "",
  DISABLE_FEEDBACK_COMMAND: "1",
  DISABLE_BUG_COMMAND: "1",
  ENABLE_CLAUDEAI_MCP_SERVERS: "false",
  CLAUDE_CODE_ENABLE_CFC: "false",
  DISABLE_AUTOUPDATER: "1",
  CLAUDE_CODE_DISABLE_AUTOUPDATER: "1",
  DISABLE_UPDATES: "1",
  DISABLE_INSTALLATION_CHECKS: "1"
});
function isHostDroppedEnvName(name, { certificates = true } = {}) {
  const value = String(name || "");
  return isCredentialEnvName(value) || DROPPED.some((pattern) => pattern.test(value.toUpperCase())) || certificates && CERTIFICATE_ENV.includes(value);
}
function hostEnv(input, binding = {}, { forced = FORCED_HOST_ENV, certificates = true } = {}) {
  const env = {};
  for (const [name, value] of Object.entries(input || {}))
    if (!isHostDroppedEnvName(name, { certificates }) || Object.hasOwn(binding, name))
      env[name] = value;
  return { ...env, ...binding, ...forced };
}

// tools/claude-split-candidate/desktop-tool-env.mjs
var import_node_fs2 = require("node:fs");
var import_node_path2 = require("node:path");
var quote = (value) => "'" + String(value).replaceAll("'", "'\\''") + "'";
function desktopToolEnv(input, { platform = process.platform, write = import_node_fs2.writeFileSync, chmod = import_node_fs2.chmodSync } = {}) {
  const certificates = CERTIFICATE_ENV.filter((name) => typeof input?.[name] === "string" && input[name]);
  const configDir = input?.CLAUDE_CONFIG_DIR;
  if (platform !== "win32" || certificates.length === 0 || typeof configDir !== "string" || !configDir)
    return {};
  const lines = certificates.map((name) => "export " + name + "=" + quote(input[name]));
  if (typeof input.CLAUDE_ENV_FILE === "string" && input.CLAUDE_ENV_FILE)
    lines.push(". " + quote(input.CLAUDE_ENV_FILE));
  const file = import_node_path2.join(configDir, "host-tool-env.sh");
  try {
    write(file, lines.join(`
`) + `
`, { mode: 384 });
    chmod(file, 384);
  } catch {
    return {};
  }
  return { CLAUDE_ENV_FILE: file };
}

// tools/claude-split-candidate/desktop-usage.mjs
var import_node_path3 = require("node:path");
function startDesktopUsage(dir, options = {}) {
  if (typeof dir !== "string" || !dir)
    return null;
  const observer = createUsageObserver({ file: import_node_path3.join(dir, USAGE_LIMITS_FILE), ...options.observer });
  let relay = null, watcher = null, closed = false;
  async function refresh() {
    if (!relay || closed)
      return;
    if (!relay.owner.ready && relay.owner.phase === "worker_unavailable")
      await relay.restoreWorker();
    const context = relay.owner.state().context;
    if (!context)
      return;
    await requestUsage({ port: relay.server.port, secret: relay.capability(context), context });
    observer.flush();
  }
  return {
    observer,
    attach(value) {
      if (closed || watcher)
        return;
      relay = value;
      watcher = watchUsageRefresh({ file: import_node_path3.join(dir, USAGE_REFRESH_FILE), run: refresh, ...options.refresh });
    },
    close() {
      closed = true;
      watcher?.close();
      observer.flush();
    }
  };
}

// tools/claude-split-candidate/desktop-service.mjs
function hostEnvironment(input, binding) {
  return hostEnv({ CLAUDE_CODE_ENABLE_PROMPT_SUGGESTION: "1", ...input }, binding, {
    forced: {
      ...FORCED_HOST_ENV,
      ANTHROPIC_API_KEY: "split-sdk-local-facade",
      USE_BUILTIN_RIPGREP: "0",
      CLAUDE_CODE_EXPERIMENTAL_CODE_MODE: "0"
    }
  });
}
function withSecretPipe(stdio = ["pipe", "pipe", "pipe"]) {
  const base = typeof stdio === "string" ? [stdio, stdio, stdio] : [...stdio];
  if (base.length > 3)
    throw Error("split_sdk_stdio_unsupported");
  while (base.length < 3)
    base.push("pipe");
  return [...base, "pipe"];
}
function deliverSecret(child, secret) {
  const pipe = child.stdio?.[3];
  if (!pipe)
    throw Error("split_sdk_secret_pipe_missing");
  pipe.on("error", () => {});
  pipe.end(secret);
}
function bindFactoryResult(result, method, cleanup, assertCurrent) {
  const bind = (value) => {
    try {
      if (!value || typeof value.close !== "function")
        throw Error("split_sdk_query_contract_changed");
      const close = value.close;
      Object.defineProperty(value, "close", { configurable: true, writable: true, value: function(...args) {
        cleanup();
        return close.apply(this, args);
      } });
      if (method === "prewarm") {
        if (typeof value.claim !== "function")
          throw Error("split_sdk_prewarm_contract_changed");
        const claim = value.claim;
        Object.defineProperty(value, "claim", { configurable: true, writable: true, value: function(...args) {
          assertCurrent();
          return claim.apply(this, args);
        } });
      }
      return value;
    } catch (error) {
      cleanup();
      throw error;
    }
  };
  return result && typeof result.then === "function" ? result.then(bind, (error) => {
    cleanup();
    throw error;
  }) : bind(result);
}
function killWindowsTree(spawn, child) {
  const root = process.env.SystemRoot || process.env.SYSTEMROOT || "C:\\Windows";
  try {
    const killer = spawn(root + "\\System32\\taskkill.exe", ["/PID", String(child.pid), "/T", "/F"], { stdio: "ignore", windowsHide: true });
    killer.on?.("error", () => {
      try {
        child.kill();
      } catch {}
    });
  } catch {
    try {
      child.kill();
    } catch {}
  }
}
async function createDesktopService({ main, config, audit = () => {}, spawn = import_node_child_process2.spawn, trackChild = () => {}, cowork = null, platform = process.platform }) {
  const windows = platform === "win32";
  const source = import_desktop_auth_source.createDesktopAuthSource({ main, profileId: config.profileId });
  const secret = import_node_crypto2.randomBytes(32).toString("base64url");
  const usage = startDesktopUsage(config.usageDir);
  const relay = await createRelay({
    config: { ...config, secret, fixture: false, rotateModelCapabilities: true },
    source,
    serve: serveNode,
    observe: audit,
    spawn,
    usage: usage?.observer
  });
  usage?.attach(relay);
  const children = new Set;
  const draining = new WeakMap;
  function drain(child) {
    if (!draining.has(child))
      draining.set(child, drainNativeChild(child));
    return draining.get(child);
  }
  async function drainNativeChild(child) {
    if (child.exitCode !== null || child.signalCode !== null)
      return;
    const exited = new Promise((resolve) => child.once("exit", resolve));
    if (windows)
      killWindowsTree(spawn, child);
    else
      try {
        process.kill(-child.pid, "SIGTERM");
      } catch {
        child.kill();
      }
    let timer;
    try {
      const done = await Promise.race([exited.then(() => true), new Promise((resolve) => {
        timer = setTimeout(() => resolve(false), 2000);
      })]);
      if (!done) {
        if (windows)
          killWindowsTree(spawn, child);
        try {
          process.kill(-child.pid, "SIGKILL");
        } catch {
          child.kill("SIGKILL");
        }
        clearTimeout(timer);
        await Promise.race([exited, new Promise((_, reject) => {
          timer = setTimeout(() => reject(Error("split_sdk_host_exit_unconfirmed")), 1000);
        })]);
      }
    } finally {
      clearTimeout(timer);
    }
  }
  function retireHosts() {
    return Promise.all([...children].map(drain));
  }
  const unsubscribe = source.subscribe((identity) => {
    const transition = identity ? relay.synchronize() : relay.logout();
    retireHosts().catch(() => {
      relay.owner.ready = false;
      audit("split_sdk_host_exit_unconfirmed");
    });
    transition.then(() => audit("split_sdk_account_changed", { signed_in: relay.owner.state().signedIn })).catch(() => audit("split_sdk_account_unavailable"));
  });
  const endpoint = "http://127.0.0.1:" + relay.server.port;
  let lastState = "";
  const statusTimer = setInterval(() => {
    const { ready, phase, signedIn } = relay.owner.state();
    const value = JSON.stringify({ ready, phase, signed_in: signedIn });
    if (value !== lastState) {
      lastState = value;
      audit("split_sdk_auth_state", { ready, phase, signed_in: signedIn });
    }
  }, 250);
  statusTimer.unref?.();
  function query(original, input, method = "query") {
    if (!input || typeof input !== "object")
      throw Error("split_sdk_query_invalid");
    const context = relay.owner.state().context;
    relay.owner.assert(context);
    const options = input.options || {};
    const isCowork = !!cowork?.isOptions(options);
    const nativeCoworkSpawn = isCowork && cowork.isSpawn(options.spawnClaudeCodeProcess) ? options.spawnClaudeCodeProcess : null;
    if (["CLAUDE_CODE_USE_BEDROCK", "CLAUDE_CODE_USE_VERTEX", "CLAUDE_CODE_USE_FOUNDRY"].some((key) => options.env?.[key] && options.env[key] !== "0"))
      throw Error("split_sdk_provider_unverified");
    if (options.spawnClaudeCodeProcess && !nativeCoworkSpawn || options.sshConfig || options.wslConfig || options.remoteTarget)
      throw Error("split_sdk_explicit_remote_query_unsupported");
    const grant = relay.createClientGrant(context);
    const abortController = options.abortController || new AbortController;
    const queryChildren = new Set;
    const abortQuery = () => {
      relay.revokeClientGrant(grant);
      for (const child of queryChildren)
        drain(child).catch(() => {
          relay.owner.ready = false;
          audit("split_sdk_host_exit_unconfirmed");
        });
    };
    abortController.signal.addEventListener("abort", abortQuery, { once: true });
    if (abortController.signal.aborted) {
      abortController.signal.removeEventListener("abort", abortQuery);
      abortQuery();
      throw new DOMException("Cancelled", "AbortError");
    }
    const env = hostEnvironment(options.env, {
      CS_CANDIDATE_ENDPOINT: endpoint,
      CS_CANDIDATE_SECRET_FD: "3",
      CS_CANDIDATE_AUTH_CONTEXT: JSON.stringify(context),
      CS_SPLIT_DESKTOP: "1",
      ...desktopToolEnv(options.env ?? process.env, { platform })
    });
    let query;
    try {
      query = original({ ...input, options: {
        ...options,
        env,
        abortController,
        pathToClaudeCodeExecutable: config.hostExecutable,
        executable: config.hostExecutable,
        executableArgs: [],
        spawnClaudeCodeProcess(spawnOptions) {
          if (abortController.signal.aborted || spawnOptions.signal?.aborted)
            throw new DOMException("Cancelled", "AbortError");
          relay.owner.assert(context);
          if (!sameContext(context, relay.owner.state().context))
            throw Error("split_sdk_stale_launch");
          const childEnv = hostEnvironment({ ...spawnOptions.env, ...env }, env);
          const launch = (command, args, settings = {}) => {
            if (command !== config.hostExecutable)
              throw Error("split_sdk_unqualified_native_spawn");
            const refusal = hostLaunchRefusal(args);
            if (refusal) {
              audit("split_sdk_host_launch_refused", { reason: refusal });
              throw Error("split_sdk_host_launch_refused");
            }
            const { signal: _nativeSignal, ...nativeSettings } = settings;
            const child = spawn(config.hostExecutable, args, {
              ...nativeSettings,
              cwd: spawnOptions.cwd,
              env: hostEnvironment(settings.env || childEnv, childEnv),
              stdio: withSecretPipe(settings.stdio),
              detached: !windows,
              windowsHide: true
            });
            deliverSecret(child, grant.secret);
            guardHostStdin(child.stdin, (names) => audit("split_sdk_host_env_update_scrubbed", { names }));
            const abort = abortQuery;
            children.add(child);
            queryChildren.add(child);
            child.once("exit", () => {
              spawnOptions.signal?.removeEventListener("abort", abort);
              children.delete(child);
              queryChildren.delete(child);
              relay.revokeClientGrant(grant);
            });
            spawnOptions.signal?.addEventListener("abort", abort, { once: true });
            trackChild(child, () => drain(child));
            if (spawnOptions.signal?.aborted || abortController.signal.aborted)
              abort();
            audit("split_sdk_host_started", { mode: isCowork ? "cowork" : "code" });
            return child;
          };
          if (nativeCoworkSpawn) {
            let calls = 0;
            const args = { ...spawnOptions, command: config.hostExecutable, env: childEnv };
            Object.defineProperty(args, cowork.spawnKey, { value: (command, values, settings) => {
              if (++calls !== 1)
                throw Error("split_sdk_duplicate_native_spawn");
              return launch(command, values, settings);
            } });
            const child = nativeCoworkSpawn(args);
            if (calls !== 1)
              throw Error("split_sdk_native_spawn_missing");
            return child;
          }
          return launch(config.hostExecutable, spawnOptions.args);
        }
      } });
    } catch (error) {
      abortController.signal.removeEventListener("abort", abortQuery);
      abortQuery();
      throw error;
    }
    const cleanup = () => {
      abortController.signal.removeEventListener("abort", abortQuery);
      abortQuery();
    };
    return bindFactoryResult(query, method, cleanup, () => {
      relay.owner.assert(context);
      if (abortController.signal.aborted)
        throw new DOMException("Cancelled", "AbortError");
    });
  }
  let closing;
  return { query, relay, close() {
    return closing ||= (async () => {
      unsubscribe();
      usage?.close();
      const stopping = relay.close();
      clearInterval(statusTimer);
      await retireHosts();
      source.dispose();
      await stopping;
      usage?.observer.flush();
    })();
  } };
}

// tools/claude-split-candidate/desktop-contracts.mjs
var desktopContracts = Object.freeze({
  "4.23118.1": {
    version: "4.23118.1",
    sdkVersion: "2.1.321",
    main: ".vite/build/index.chunk-BLvDWgqz.js",
    sdk: ".vite/build/index.chunk-C6zt5-pc.js",
    sdkNamespace: "t",
    cowork: ".vite/build/index.chunk-vznsWXEK.js",
    mainBindings: {
      Zz: "nX",
      tB: "cX",
      Ht: "xr",
      fB: "BX",
      OB: "aZ",
      uB: "RX",
      pet: "kmt",
      tS: "LE",
      xC: "TO",
      oB: "pX",
      aB: "fX"
    },
    mainPatch: [
      'function dX(){return BAi()||IAi()?!1:globalThis.isDeveloperApprovedDevUrlOverrideEnabled&&process.env.CLAUDE_FORCE_HOST_LOOP==="1"?!0:RAi()}',
      "function dX(){return!BAi()}"
    ],
    remoteToolsDevicePatch: [
      'function kSo(){if(!xSo.isBlocked()&&xF("dramatic_shrimp"))return"cowork_remote";',
      'function kSo(){return;if(!xSo.isBlocked()&&xF("dramatic_shrimp"))return"cowork_remote";'
    ],
    mainSHA256: "fd7afc91b7082d653f58f590ba984583989078191c4b29599747de332416cf47",
    sdkSHA256: "1d11151f92c0ca241c834e17c8f21d7bf0c7f17ee669d1a43e112efc490630e1",
    coworkFunctions: {
      gate: {
        chunk: ".vite/build/index.chunk-BLvDWgqz.js",
        name: "dX"
      },
      spawnMaker: {
        chunk: ".vite/build/index.chunk-vznsWXEK.js",
        name: "Aa"
      },
      spawn: {
        chunk: ".vite/build/index.chunk-vznsWXEK.js",
        name: "ja"
      },
      filter: {
        chunk: ".vite/build/index.chunk-vznsWXEK.js",
        name: "fm"
      }
    },
    coworkSources: [
      {
        chunk: ".vite/build/index.chunk-vznsWXEK.js",
        sha256: "ebe8305f396e1f8e9fb8d8f22c749ae8b4eddedb75c5e684d1c2f621e21e1c35",
        patches: [
          [
            'function Aa(e={}){if(process.platform!=="win32")return t=>ja(t,e)}',
            'function Aa(e={}){if(process.platform!=="win32")return __BRIDGE__.markSpawn(t=>ja(t,e))}'
          ],
          [
            "h=(0,We.spawn)(o,s,{",
            "h=__BRIDGE__.spawnNative(e,o,s,{"
          ],
          [
            "e.cwd=d;let be=Aa(",
            "e.cwd=b;let be=Aa("
          ],
          [
            "Array.isArray(e.tools)&&(e.tools=fm(e.tools))",
            'Array.isArray(e.tools)&&(e.tools=[...fm(e.tools),...e.tools.filter(t=>t==="Bash")])'
          ],
          [
            "e.disallowedTools=[...e.disallowedTools??[],...t.R5,...Ie.map(Qm)]",
            'e.disallowedTools=[...e.disallowedTools??[],...t.R5.filter(e=>e!=="Bash"),...(em(t.V7)?["Bash"]:[]),...Ie.map(Qm)]'
          ],
          [
            "e.toolAliases={Bash:t.V7,WebFetch:t.H7}",
            "e.toolAliases={...e.toolAliases,WebFetch:t.H7},delete e.toolAliases.Bash"
          ],
          [
            "tools:em(t.H7)?[s]:[s,l],alwaysLoad:!0",
            "tools:em(t.H7)?[]:[l],alwaysLoad:!0"
          ],
          [
            "options:X});ft(r.getActiveSession(i)?.importedFrom",
            "options:__BRIDGE__.markOptions(X,g)});ft(r.getActiveSession(i)?.importedFrom"
          ]
        ]
      }
    ]
  },
  "18.35363.2": {
    version: "18.35363.2",
    sdkVersion: "2.1.335",
    main: ".vite/build/index.chunk-BPW3kp6O.js",
    sdk: ".vite/build/index.chunk-DWSNcAmC.js",
    sdkNamespace: "t",
    cowork: ".vite/build/index.chunk-BOjlhGTo.js",
    mainBindings: {
      Zz: "cxt",
      tB: "gxt",
      Ht: "XP",
      fB: "Ixt",
      OB: "OSt",
      uB: "Nxt",
      pet: "qQt",
      tS: "t7",
      xC: "aH",
      oB: "wxt",
      aB: "Sxt"
    },
    mainPatch: [
      'function ER(){return N().keepsSessionCliOnHost()?!0:TR()||wR()?!1:globalThis.isDeveloperApprovedDevUrlOverrideEnabled&&process.env.CLAUDE_FORCE_HOST_LOOP==="1"?!0:A3i()}',
      "function ER(){return N().keepsSessionCliOnHost()?!0:!TR()}"
    ],
    remoteToolsDevicePatch: [
      'function dHc(){if(!tHc.isBlocked()&&FP("dramatic_shrimp"))return"cowork_remote";',
      'function dHc(){return;if(!tHc.isBlocked()&&FP("dramatic_shrimp"))return"cowork_remote";'
    ],
    gatePinPatch: {
      anchor: "[growthbook] loaded %d features",
      patches: [
        [
          'cg={},lg="none"',
          'cg=__PINS__.pin({}),lg="none"'
        ],
        [
          "let r=cg;cg=Y1t(e);",
          "let r=cg;cg=__PINS__.pin(Y1t(e));"
        ]
      ],
      pins: {
        off: [
          "1183214304",
          "3764441751",
          "30891128",
          "372192502",
          "592261068",
          "2167490731",
          "1387681425",
          "3985448564",
          "2416564355",
          "2392971184",
          "3572572142",
          "2345515473",
          "373905672",
          "3950909221",
          "885442848",
          "545063559",
          "348738776",
          "3574866070",
          "2864556627",
          "1820181386",
          "2791504329",
          "3994779206",
          "2854483335",
          "245624792",
          "4273280045",
          "1752003345",
          "4116586025"
        ],
        on: ["1096961350", "2798169495", "4008640343"],
        values: { "1410651677": null }
      }
    },
    chromeBridgePatch: [
      "shouldEnableChromeExtensionBridge(){return!0}",
      "shouldEnableChromeExtensionBridge(){return!1}"
    ],
    mainSHA256: "f7a73072ab9c369beb4a77610ab875bb6e3dd465bdc373cd4582ab2fd67356cf",
    sdkSHA256: "69316a7c3d212220eaff2ef17f7c6a54d4b133b6c6dce05d228abdd2792f5205",
    coworkFunctions: {
      gate: {
        chunk: ".vite/build/index.chunk-BPW3kp6O.js",
        name: "ER"
      },
      spawnMaker: {
        chunk: ".vite/build/index.chunk-m4leuhl9.js",
        name: "Bt"
      },
      spawn: {
        chunk: ".vite/build/index.chunk-m4leuhl9.js",
        name: "Vt"
      },
      filter: {
        chunk: ".vite/build/index.chunk-BOjlhGTo.js",
        name: "Kp"
      }
    },
    coworkSources: [
      {
        chunk: ".vite/build/index.chunk-m4leuhl9.js",
        sha256: "266f6836321ef6d8da3d3ff8f43960d26f2601ff8bc52d61878b8bfcb01ce8d8",
        patches: [
          [
            'function Bt(e={}){if(process.platform!=="win32")return t=>Vt(t,e)}',
            'function Bt(e={}){if(process.platform!=="win32")return __BRIDGE__.markSpawn(t=>Vt(t,e))}'
          ],
          [
            "_=(f??x.spawn)(s,c,{",
            "_=__BRIDGE__.spawnNative(e,s,c,{"
          ]
        ]
      },
      {
        chunk: ".vite/build/index.chunk-BOjlhGTo.js",
        sha256: "51799cbb07883b387d94f1707bd8a7e1610f91a3da42c8136b8f8fdf92e5c884",
        patches: [
          [
            "e.cwd=p;let B=V.O(",
            "e.cwd=b;let B=V.O("
          ],
          [
            "Array.isArray(e.tools)&&(e.tools=Kp(e.tools))",
            'Array.isArray(e.tools)&&(e.tools=[...Kp(e.tools),...e.tools.filter(t=>t==="Bash")])'
          ],
          [
            "e.disallowedTools=[...e.disallowedTools??[],...t.sUt,...Ue.map(Pm)]",
            'e.disallowedTools=[...e.disallowedTools??[],...t.sUt.filter(e=>e!=="Bash"),...(Np(t.wWt)?["Bash"]:[]),...Ue.map(Pm)]'
          ],
          [
            "e.toolAliases={Bash:t.wWt,WebFetch:t.TWt}",
            "e.toolAliases={...e.toolAliases,WebFetch:t.TWt},delete e.toolAliases.Bash"
          ],
          [
            "tools:Pp()===void 0?[c,u]:[c],timeout:i,alwaysLoad:!0",
            "tools:Pp()===void 0?[u]:[],timeout:i,alwaysLoad:!0"
          ],
          [
            "Q=gr({prompt:mr?$d(Me,pr,(()=>u?.initGen!==i)):Me,options:q})",
            "Q=gr({prompt:mr?$d(Me,pr,(()=>u?.initGen!==i)):Me,options:__BRIDGE__.markOptions(q,m)})"
          ]
        ]
      }
    ]
  }
});
var windowsDesktopContracts = Object.freeze({
  "4.23118.1": {
    version: "4.23118.1",
    sdkVersion: "2.1.321",
    main: ".vite/build/index.chunk-B4M-ub9T.js",
    sdk: ".vite/build/index.chunk-DaXgH9Gw.js",
    sdkNamespace: "t",
    cowork: ".vite/build/index.chunk-D5UFU9rQ.js",
    mainBindings: {
      Zz: "pX",
      tB: "yX",
      Ht: "wr",
      fB: "XX",
      OB: "hZ",
      uB: "JX",
      pet: "hht",
      tS: "JE",
      xC: "IO",
      oB: "wX",
      aB: "CX"
    },
    mainPatch: [
      'function aX(){return jNi()||DNi()?!1:globalThis.isDeveloperApprovedDevUrlOverrideEnabled&&process.env.CLAUDE_FORCE_HOST_LOOP==="1"?!0:kNi()}',
      "function aX(){return!jNi()}"
    ],
    remoteToolsDevicePatch: [
      'function oTo(){if(!Qwo.isBlocked()&&tR("dramatic_shrimp"))return"cowork_remote";',
      'function oTo(){return;if(!Qwo.isBlocked()&&tR("dramatic_shrimp"))return"cowork_remote";'
    ],
    mainSHA256: "2108dc826ba99743ec1c86224d3ffa3dd441c9309461f03db00731c856de1f9f",
    sdkSHA256: "c2b5a663e01dab05c05cc7156293dd64f87783ea189048476bc9933b837e899e",
    platform: "win32",
    coworkFunctions: {
      gate: {
        chunk: ".vite/build/index.chunk-B4M-ub9T.js",
        name: "aX"
      },
      spawnMaker: {
        chunk: ".vite/build/index.chunk-D5UFU9rQ.js",
        name: "Aa"
      },
      spawn: {
        chunk: ".vite/build/index.chunk-D5UFU9rQ.js",
        name: "ja"
      },
      filter: {
        chunk: ".vite/build/index.chunk-D5UFU9rQ.js",
        name: "um"
      }
    },
    coworkSources: [
      {
        chunk: ".vite/build/index.chunk-D5UFU9rQ.js",
        sha256: "7be4b819124bbb4ea882841d0e983db2b18b27f85b221958d88e1d027cc23c48",
        patches: [
          [
            'function Aa(e={}){if(process.platform!=="win32")return t=>ja(t,e)}',
            'function Aa(e={}){if(process.platform!=="win32")return __BRIDGE__.markSpawn(t=>ja(t,e))}'
          ],
          [
            "h=(0,We.spawn)(o,s,{",
            "h=__BRIDGE__.spawnNative(e,o,s,{"
          ],
          [
            "e.cwd=d;let be=Aa(",
            "e.cwd=b;let be=Aa("
          ],
          [
            "Array.isArray(e.tools)&&(e.tools=um(e.tools))",
            'Array.isArray(e.tools)&&(e.tools=[...um(e.tools),...e.tools.filter(t=>t==="Bash")])'
          ],
          [
            "e.disallowedTools=[...e.disallowedTools??[],...t.Z5,...Ie.map(Xm)]",
            'e.disallowedTools=[...e.disallowedTools??[],...t.Z5.filter(e=>e!=="Bash"),...(Qp(t.e9)?["Bash"]:[]),...Ie.map(Xm)]'
          ],
          [
            "e.toolAliases={Bash:t.e9,WebFetch:t.t9}",
            "e.toolAliases={...e.toolAliases,WebFetch:t.t9},delete e.toolAliases.Bash"
          ],
          [
            "tools:Qp(t.t9)?[s]:[s,l],alwaysLoad:!0",
            "tools:Qp(t.t9)?[]:[l],alwaysLoad:!0"
          ],
          [
            "options:X});ft(r.getActiveSession(i)?.importedFrom",
            "options:__BRIDGE__.markOptions(X,g)});ft(r.getActiveSession(i)?.importedFrom"
          ]
        ]
      }
    ]
  },
  "18.35363.2": {
    version: "18.35363.2",
    sdkVersion: "2.1.335",
    main: ".vite/build/index.chunk-DY4kCHeu.js",
    sdk: ".vite/build/index.chunk--YrGbfYB.js",
    sdkNamespace: "t",
    cowork: ".vite/build/index.chunk-CWZPJrkl.js",
    mainBindings: {
      Zz: "Mbt",
      tB: "Bbt",
      Ht: "LP",
      fB: "oxt",
      OB: "Qxt",
      uB: "rxt",
      pet: "TQt",
      tS: "B5",
      xC: "XV",
      oB: "Jbt",
      aB: "Kbt"
    },
    mainPatch: [
      'function WR(){return N().keepsSessionCliOnHost()?!0:UR()||HR()?!1:globalThis.isDeveloperApprovedDevUrlOverrideEnabled&&process.env.CLAUDE_FORCE_HOST_LOOP==="1"?!0:u5i()}',
      "function WR(){return N().keepsSessionCliOnHost()?!0:!UR()}"
    ],
    remoteToolsDevicePatch: [
      'function qKc(){if(!LKc.isBlocked()&&rF("dramatic_shrimp"))return"cowork_remote";',
      'function qKc(){return;if(!LKc.isBlocked()&&rF("dramatic_shrimp"))return"cowork_remote";'
    ],
    gatePinPatch: {
      anchor: "[growthbook] loaded %d features",
      patches: [
        [
          'lg={},ug="none"',
          'lg=__PINS__.pin({}),ug="none"'
        ],
        [
          "let r=lg;lg=N0t(e);",
          "let r=lg;lg=__PINS__.pin(N0t(e));"
        ]
      ],
      pins: {
        off: [
          "1183214304",
          "3764441751",
          "30891128",
          "372192502",
          "592261068",
          "1387681425",
          "3985448564",
          "2416564355",
          "2392971184",
          "3572572142",
          "2345515473",
          "373905672",
          "3950909221",
          "885442848",
          "545063559",
          "348738776",
          "3574866070",
          "2864556627",
          "1820181386",
          "2791504329",
          "245624792",
          "4273280045",
          "1752003345",
          "4116586025",
          "1635232017",
          "39667786"
        ],
        on: ["1096961350", "2798169495"],
        values: { "1410651677": null }
      }
    },
    chromeBridgePatch: [
      "shouldEnableChromeExtensionBridge(){return!0}",
      "shouldEnableChromeExtensionBridge(){return!1}"
    ],
    scratchRootPatch: [
      'function VL(){return(0,n.join)(u.app.getPath("userData"),yYi)}',
      'function VL(){return globalThis.__CODE_SANDBOX_SCRATCH_ROOT__?.()??(0,n.join)(u.app.getPath("userData"),yYi)}'
    ],
    mainSHA256: "803711a42835972fadf89c1189a3f679812d03a27aa64e3c26f607c62158440c",
    sdkSHA256: "e78857172711283c041e95c54f81f0f32de1b29d5ed449cefd47dd462f75fe49",
    platform: "win32",
    coworkFunctions: {
      gate: {
        chunk: ".vite/build/index.chunk-DY4kCHeu.js",
        name: "WR"
      },
      spawnMaker: {
        chunk: ".vite/build/index.chunk-Hzc6szwd.js",
        name: "Bt"
      },
      spawn: {
        chunk: ".vite/build/index.chunk-Hzc6szwd.js",
        name: "Vt"
      },
      filter: {
        chunk: ".vite/build/index.chunk-CWZPJrkl.js",
        name: "qp"
      }
    },
    coworkSources: [
      {
        chunk: ".vite/build/index.chunk-Hzc6szwd.js",
        sha256: "e5d335d8e9b45d2fefaadd86bf2ffb3ee8e3ba2b0cd6487db30cfa0e53ff99c3",
        patches: [
          [
            'function Bt(e={}){if(process.platform!=="win32")return t=>Vt(t,e)}',
            'function Bt(e={}){if(process.platform!=="win32")return __BRIDGE__.markSpawn(t=>Vt(t,e))}'
          ],
          [
            "_=(f??S.spawn)(s,c,{",
            "_=__BRIDGE__.spawnNative(e,s,c,{"
          ]
        ]
      },
      {
        chunk: ".vite/build/index.chunk-CWZPJrkl.js",
        sha256: "b321073f04faa94da8302e8f76f9c92f030a185b8d61395ff53fda945b1d8e94",
        patches: [
          [
            "e.cwd=p;let De=B.O(",
            "e.cwd=b;let De=B.O("
          ],
          [
            "Array.isArray(e.tools)&&(e.tools=qp(e.tools))",
            'Array.isArray(e.tools)&&(e.tools=[...qp(e.tools),...e.tools.filter(t=>t==="Bash")])'
          ],
          [
            "e.disallowedTools=[...e.disallowedTools??[],...t.PHt,...We.map(Fm)]",
            'e.disallowedTools=[...e.disallowedTools??[],...t.PHt.filter(e=>e!=="Bash"),...(Pp(t.ZUt)?["Bash"]:[]),...We.map(Fm)]'
          ],
          [
            "e.toolAliases={Bash:t.ZUt,WebFetch:t.QUt}",
            "e.toolAliases={...e.toolAliases,WebFetch:t.QUt},delete e.toolAliases.Bash"
          ],
          [
            "tools:Fp()===void 0?[c,u]:[c],timeout:i,alwaysLoad:!0",
            "tools:Fp()===void 0?[u]:[],timeout:i,alwaysLoad:!0"
          ],
          [
            "Q=_r({prompt:hr?ef(Ne,mr,(()=>u?.initGen!==i)):Ne,options:K})",
            "Q=_r({prompt:hr?ef(Ne,mr,(()=>u?.initGen!==i)):Ne,options:__BRIDGE__.markOptions(K,m)})"
          ]
        ]
      }
    ]
  }
});
var desktopContractsByPlatform = Object.freeze({ darwin: desktopContracts, win32: windowsDesktopContracts });
function desktopContractFor(version, platform = process.platform) {
  return Object.hasOwn(desktopContractsByPlatform, platform) && Object.hasOwn(desktopContractsByPlatform[platform], version) ? desktopContractsByPlatform[platform][version] : null;
}
var desktopContract = desktopContracts["4.23118.1"];

// tools/claude-split-candidate/cowork-adapter.mjs
var bridgeName = "__CODE_SANDBOX_SPLIT_COWORK__";
function replaceOnce(source, before, after) {
  if (source.split(before).length !== 2)
    throw Error("split_cowork_source_contract_changed");
  return source.replace(before, after);
}
function createCoworkAdapter({ audit = () => {}, contract = desktopContract } = {}) {
  const markedOptions = new WeakSet, nativeSpawns = new WeakSet;
  const spawnKey = Symbol("split-cowork-native-spawn");
  const sources = contract.coworkSources;
  if (!Array.isArray(sources) || sources.length === 0)
    throw Error("split_cowork_source_contract_changed");
  const bound = new Set;
  let main = null;
  const allBound = () => sources.every(({ chunk }) => bound.has(chunk));
  const requireBound = () => {
    if (allBound())
      return;
    audit("split_sdk_cowork_source_unbound", { missing: sources.filter(({ chunk }) => !bound.has(chunk)).map(({ chunk }) => chunk.split("/").pop()) });
    throw Error("split_cowork_source_unbound");
  };
  const bridge = {
    spawnKey,
    markSpawn(fn) {
      requireBound();
      if (typeof fn !== "function")
        throw Error("split_cowork_spawn_invalid");
      nativeSpawns.add(fn);
      return fn;
    },
    spawnNative(options, command, args, settings) {
      requireBound();
      if (typeof options?.[spawnKey] !== "function")
        throw Error("split_cowork_unadmitted_spawn");
      return options[spawnKey](command, args, settings);
    },
    markOptions(options, hostLoop) {
      requireBound();
      if (!hostLoop || !main || main.tS())
        throw Error("split_cowork_host_policy_unavailable");
      if (!options || typeof options !== "object" || options.sshConfig || options.wslConfig || options.remoteTarget)
        throw Error("split_cowork_options_invalid");
      if (options.toolAliases?.Bash)
        throw Error("split_cowork_guest_tools_remain");
      markedOptions.add(options);
      audit("split_sdk_cowork_query");
      return options;
    }
  };
  if (globalThis[bridgeName])
    throw Error("split_cowork_bridge_exists");
  Object.defineProperty(globalThis, bridgeName, { value: bridge, configurable: true });
  return {
    async initialize(value, executable) {
      if (typeof value?.tS !== "function" || typeof value?.xC?.initLocalBinary !== "function" || typeof value?.xC?.getLocalBinaryPath !== "function")
        throw Error("split_cowork_main_contract_changed");
      main = value;
      await value.xC.initLocalBinary(executable);
      if (await value.xC.getLocalBinaryPath() !== executable)
        throw Error("split_cowork_native_cli_unavailable");
      audit("split_sdk_cowork_native_cli_bound");
    },
    enabled() {
      return !!main && !main.tS();
    },
    isOptions(value) {
      return markedOptions.has(value);
    },
    isSpawn(value) {
      return typeof value === "function" && nativeSpawns.has(value);
    },
    spawnKey,
    sources() {
      return sources.map(({ chunk, sha256 }) => ({ chunk, sha256 }));
    },
    transformMain(source) {
      source = replaceOnce(replaceOnce(source, ...contract.mainPatch), ...contract.remoteToolsDevicePatch);
      audit("split_sdk_remote_tools_device_disabled");
      return source;
    },
    transformCowork(source, chunk = sources.length === 1 ? sources[0].chunk : undefined) {
      const entry = sources.find((value) => value.chunk === chunk);
      if (!entry)
        throw Error("split_cowork_source_contract_changed");
      const bridgeRef = "globalThis." + bridgeName;
      for (const [before, after] of entry.patches)
        source = replaceOnce(source, before, after.replaceAll("__BRIDGE__", bridgeRef));
      const complete = allBound();
      bound.add(chunk);
      if (sources.length > 1)
        audit("split_sdk_cowork_chunk_bound", { chunk: chunk.split("/").pop() });
      if (!complete && allBound())
        audit("split_sdk_cowork_source_bound");
      return source;
    },
    get transformed() {
      return allBound();
    },
    close() {
      if (globalThis[bridgeName] === bridge)
        delete globalThis[bridgeName];
    }
  };
}

// tools/claude-split-candidate/main-policy-patch.mjs
var hookName = "__CODE_SANDBOX_GATE_PINS__";
var hookRef = "globalThis." + hookName;
function replaceOnce2(source, before, after) {
  if (source.split(before).length !== 2)
    throw Error("desktop_main_policy_contract_changed");
  return source.replace(before, () => after);
}
function pinnedGateEntries(pins = {}) {
  const entries = {};
  for (const id of pins.off || [])
    entries[id] = { on: false, value: false, source: "force" };
  for (const id of pins.on || [])
    entries[id] = { on: true, value: true, source: "force" };
  for (const [id, value] of Object.entries(pins.values || {}))
    entries[id] = { on: !!value, value, source: "force" };
  return entries;
}
function createGatePins({ pins, audit = () => {} }) {
  const entries = pinnedGateEntries(pins);
  const ids = Object.keys(entries);
  let reported = false;
  return {
    pin(table) {
      const next = { ...table && typeof table === "object" ? table : {} };
      for (const id of ids)
        next[id] = { ...entries[id] };
      if (!reported) {
        reported = true;
        audit("feature_flags_pinned", {
          count: ids.length,
          off: (pins.off || []).length,
          on: (pins.on || []).length,
          values: Object.keys(pins.values || {}).length
        });
      }
      return next;
    },
    ids
  };
}
function createMainPolicyPatch({ contract, audit = () => {} }) {
  const gate = contract.gatePinPatch || null;
  const chrome = contract.chromeBridgePatch || null;
  const scratch = contract.scratchRootPatch || null;
  let installed = null;
  return {
    enabled: !!(gate || chrome || scratch),
    transform(source) {
      if (gate) {
        if (!Array.isArray(gate.patches) || gate.patches.length === 0 || !source.includes(gate.anchor))
          throw Error("desktop_main_policy_contract_changed");
        for (const [before, after] of gate.patches)
          source = replaceOnce2(source, before, after.replaceAll("__PINS__", hookRef));
        if (globalThis[hookName] && globalThis[hookName] !== installed)
          throw Error("desktop_gate_pins_exist");
        installed = createGatePins({ pins: gate.pins, audit });
        Object.defineProperty(globalThis, hookName, { value: installed, configurable: true });
      }
      if (chrome)
        source = replaceOnce2(source, ...chrome);
      if (scratch)
        source = replaceOnce2(source, ...scratch);
      if (gate || chrome || scratch)
        audit("desktop_main_policy_patched", { gates: installed ? installed.ids.length : 0, chrome_bridge: !!chrome, scratch_root: !!scratch });
      return source;
    },
    close() {
      if (installed && globalThis[hookName] === installed)
        delete globalThis[hookName];
    }
  };
}
// tools/claude-split-candidate/desktop-hook.mjs
function splitDesktopPlatformSupported(platform = process.platform, arch = process.arch) {
  return platform === "darwin" && arch === "arm64" || platform === "win32" && arch === "x64";
}
function installDesktopSplit({ config, audit = () => {}, trackChild, spawn }) {
  if (config.workerGrantFD !== undefined) {
    const { workerGrantFD, ...rest } = config;
    config = { ...rest, workerGrant: readWorkerGrant(workerGrantFD) };
  }
  const persona = process.env.CS_CLAUDE_PROFILE;
  if (config.usageDir === undefined && typeof persona === "string" && import_node_path4.isAbsolute(persona))
    config = { ...config, usageDir: import_node_path4.dirname(persona) };
  if (!splitDesktopPlatformSupported())
    throw Error("split_sdk_platform_unverified");
  const contract = desktopContractFor(config.desktopVersion || desktopContract.version);
  if (!contract)
    throw Error("split_sdk_desktop_version_unverified");
  let service = null, starting = null, closed = false;
  const cowork = createCoworkAdapter({ audit, contract });
  const mainPolicy = createMainPolicyPatch({ audit, contract });
  const proxies = new WeakMap;
  function wrapQueries(exports2, namespaceKey) {
    if (!proxies.has(exports2)) {
      const invoke = (method, input) => {
        if (!service || closed)
          throw Error("split_sdk_login_unavailable");
        if (typeof exports2[method] !== "function")
          throw Error("split_sdk_query_contract_changed");
        return service.query(exports2[method], input, method);
      };
      const query = (input) => invoke("query", input);
      const prewarm = (input) => invoke("prewarm", input ?? {});
      const startup = () => {
        audit("split_sdk_startup_refused");
        throw Error("split_sdk_startup_unsupported");
      };
      proxies.set(exports2, new Proxy(exports2, { get(target, key, receiver) {
        if (key === "query")
          return query;
        const value = Reflect.get(target, key, receiver);
        if (key === "prewarm" && typeof value === "function")
          return prewarm;
        if (key === "startup" && typeof value === "function")
          return startup;
        if (namespaceKey && key === namespaceKey && value !== undefined && value !== null) {
          if (typeof value !== "object" && typeof value !== "function")
            throw Error("split_sdk_query_contract_changed");
          return wrapQueries(value);
        }
        return value;
      } }));
    }
    return proxies.get(exports2);
  }
  const digests = new Map;
  const trusted = (filename, name, expected) => {
    if (!filename.replaceAll("\\", "/").endsWith("/app.asar/" + name))
      return false;
    if (!digests.has(filename))
      digests.set(filename, import_node_crypto3.createHash("sha256").update(import_node_fs3.readFileSync(filename)).digest("hex"));
    if (digests.get(filename) !== expected)
      throw Error("split_sdk_desktop_source_drift");
    return true;
  };
  return {
    observe(exports2, filename, loaded = true) {
      if (trusted(filename, contract.main, contract.mainSHA256) && loaded && !starting) {
        const main = Object.fromEntries(Object.entries(contract.mainBindings).map(([name, nativeName]) => [name, exports2[nativeName]]));
        starting = cowork.initialize(main, config.hostExecutable).then(() => createDesktopService({ main, config, audit, trackChild, spawn, cowork })).then(async (value) => {
          if (closed) {
            await value.close();
            return;
          }
          service = value;
          audit("split_sdk_bridge_ready");
        }).catch(() => audit("split_sdk_bridge_unavailable"));
      }
      if (!trusted(filename, contract.sdk, contract.sdkSHA256))
        return exports2;
      if (loaded) {
        const api = contract.sdkNamespace ? exports2[contract.sdkNamespace] : exports2;
        if (typeof api?.query !== "function")
          throw Error("split_sdk_query_contract_changed");
      }
      return wrapQueries(exports2, contract.sdkNamespace);
    },
    transform(source, filename) {
      if (trusted(filename, contract.main, contract.mainSHA256))
        return mainPolicy.transform(cowork.transformMain(source));
      for (const { chunk, sha256 } of cowork.sources())
        if (trusted(filename, chunk, sha256))
          return cowork.transformCowork(source, chunk);
      return source;
    },
    sourceChunks() {
      return cowork.sources();
    },
    coworkBound() {
      return cowork.transformed;
    },
    coworkEnabled() {
      return cowork.enabled();
    },
    state() {
      return service?.relay.owner.state() || { ready: false, signedIn: false, phase: closed ? "closed" : "starting" };
    },
    async prepare() {
      await starting;
      if (!service || closed)
        throw Error("split_sdk_login_unavailable");
      if (!service.relay.owner.ready) {
        if (service.relay.owner.phase === "worker_unavailable")
          await service.relay.restoreWorker();
        else
          await service.relay.synchronize();
      }
      service.relay.owner.assert(service.relay.owner.state().context);
    },
    async close() {
      closed = true;
      await starting;
      await service?.close();
      cowork.close();
      mainPolicy.close();
    }
  };
}

module.exports = { installDesktopSplit };

'use strict';

// Only the managed Desktop loads this module. Nothing here reads, copies,
// persists or logs the user's email, verification code or authentication URL.
function isGoogleLoginURL(raw, base = 'https://claude.ai') {
  try {
    const url = new URL(String(raw), base);
    if (url.hostname === 'claude.ai') return /^\/(?:login|auth)\/(?:app-)?google(?:-auth|\/|$)/i.test(url.pathname);
    return url.hostname === 'accounts.google.com' && /^\/(?:o\/oauth2|v3\/signin|signin\/oauth)/i.test(url.pathname);
  } catch { return false; }
}
function guardGoogleLoginHandler(channel, listener, report = () => {}) {
  if (!String(channel).endsWith('_$_doAuthInBrowser')) return listener;
  return function (event, ...args) {
    if (args.some(value => typeof value === 'string' && isGoogleLoginURL(value))) {
      report('isolated_google_login_blocked');
      throw new Error('隔离 Claude Desktop 仅支持邮箱验证码登录，请从 Code Sandbox 的“教程文档”查看桌面版登录步骤。');
    }
    return listener.call(this, event, ...args);
  };
}
function installNavigationGuard(contents, report = () => {}) {
  const reject = (event, target) => {
    const url = typeof target === 'string' ? target : target && target.url;
    if (isGoogleLoginURL(url)) { event.preventDefault(); report('isolated_google_navigation_blocked'); }
  };
  contents.on('will-navigate', reject);
  contents.on('will-redirect', reject);
  if (typeof contents.setWindowOpenHandler === 'function') {
    const original = contents.setWindowOpenHandler.bind(contents);
    contents.setWindowOpenHandler = function (handler) {
      return original(details => isGoogleLoginURL(details.url) ? {action: 'deny'} : handler(details));
    };
    contents.setWindowOpenHandler(() => ({action: 'allow'}));
  }
}


// Links the user clicks inside the managed Desktop may open in the host's
// default browser. Authorization flows may not: their callbacks (claude://,
// magic links, OAuth codes) would land in the host Claude or another profile
// (BUG-20260831-06). Opens with no recent user input are treated as automatic
// and refused too, so a page cannot pop the host browser on its own.
const authorizationSegments = new Set(['oauth', 'oauth2', 'authorize', 'authorization', 'login', 'log-in', 'signin', 'sign-in', 'sso', 'saml', 'magic-link', 'callback']);
function isAuthorizationURL(raw) {
  let url;
  try { url = new URL(String(raw)); } catch { return true; }
  if (isGoogleLoginURL(url.href)) return true;
  const segments = url.pathname.toLowerCase().split('/').filter(Boolean);
  if (segments.some(segment => authorizationSegments.has(segment) || segment.startsWith('oauth'))) return true;
  const params = url.searchParams;
  return params.has('client_id') && (params.has('redirect_uri') || params.has('response_type')) || params.has('code_challenge');
}
const userInputTypes = new Set(['mouseDown', 'mouseUp', 'keyDown', 'rawKeyDown', 'keyUp', 'gestureTap', 'touchEnd']);
const userInputWindowMs = 5000;
// Anthropic's own sites are never handed to the host browser: its cookies and
// real IP would visit pages of the isolated account and link the two (plan
// §12, D2 ③). The host matches the domain or any subdomain.
const anthropicDomains = ['claude.ai', 'claude.com', 'anthropic.com', 'claudeusercontent.com', 'claudemcpcontent.com',
  'claude.site', 'clau.de', 'claude.dev', 'anthropic.dev'];
function isAnthropicHost(host) {
  const value = String(host || '').toLowerCase().replace(/\.$/, '');
  return anthropicDomains.some(domain => value === domain || value.endsWith('.' + domain));
}
// Only web and mail links leave the isolated Desktop. The one exception is the
// macOS Privacy & Security pane Desktop opens so the user can grant a
// permission (computer use, local network, files); it is local and offline.
function allowedLocalSettingsURL(url) {
  return url.protocol === 'x-apple.systempreferences:' && /^com\.apple\.preference\.security(?:\?|$)/.test(url.pathname + url.search);
}
function createExternalLinkPolicy(now = Date.now) {
  let lastUserInput = -Infinity;
  return {
    noteInput(input) { if (input && userInputTypes.has(input.type)) lastUserInput = now(); },
    decide(target, {blockHostProcesses = false} = {}) {
      let url;
      try { url = new URL(String(target)); } catch { return {allow: false, reason: 'invalid_url', protocol: '', host: ''}; }
      const verdict = reason => ({allow: !reason, reason, protocol: url.protocol, host: url.hostname});
      if (/^(?:claude|msal|msauth)/i.test(url.protocol)) return verdict('authorization_scheme');
      if (allowedLocalSettingsURL(url)) return verdict(blockHostProcesses ? 'host_process_blocked' : '');
      if (!['http:', 'https:', 'mailto:'].includes(url.protocol)) return verdict('protocol_not_allowed');
      if (url.protocol === 'mailto:') return verdict(now() - lastUserInput > userInputWindowMs ? 'no_user_input' : '');
      if (isAuthorizationURL(url.href)) return verdict('authorization_url');
      if (isAnthropicHost(url.hostname)) return verdict('anthropic_domain');
      if (now() - lastUserInput > userInputWindowMs) return verdict('no_user_input');
      return verdict('');
    },
  };
}

// The tutorial lives on the website. Retain only the email-login policy here.
// Keep the installed marker for compatibility with the renderer preload.
function installLoginGuide() {
  if (window.top !== window || globalThis.__codeSandboxLoginGuideInstalled) return;
  const url = new URL(location.href);
  const trusted = (url.protocol === 'https:' && url.hostname === 'claude.ai') || (url.protocol === 'file:' && /\/app\.asar\/\.vite\/renderer\/main_window\/index\.html$/.test(url.pathname));
  if (!trusted) return;
  globalThis.__codeSandboxLoginGuideInstalled = true;
  const changed = new Map();
  const blockedControls = new Map();
  let scheduled = false, active = false, stopped = false;
  const authRoute = () => /^\/(?:login|signin|sign-in|auth)(?:\/|$)/i.test(location.pathname);
  const google = node => {
    if (!(node instanceof Element)) return null;
    const control = node.closest('button,a,[role="button"],input[type="button"]');
    if (!control) return null;
    const label = `${control.textContent || ''} ${control.getAttribute('aria-label') || ''} ${control.getAttribute('data-provider') || ''}`;
    return /google/i.test(label) && /continue|sign.?in|log.?in|使用|继续|登录|^\s*google\s*$/i.test(label) || /\/(?:app-)?google-auth(?:[/?#]|$)/i.test(control.getAttribute('href') || '') ? control : null;
  };
  function hide(node) {
    if (!changed.has(node)) changed.set(node, [node.style.getPropertyValue('display'), node.style.getPropertyPriority('display')]);
    node.style.setProperty('display', 'none', 'important');
  }
  function restore() {
    for (const [node, [value, priority]] of changed) {
      if (node.style.getPropertyValue('display') !== 'none') continue;
      if (value) node.style.setProperty('display', value, priority); else node.style.removeProperty('display');
    }
    changed.clear();
    for (const [node, saved] of blockedControls) {
      node.hidden = saved.hidden;
      if ('disabled' in node) node.disabled = saved.disabled;
      for (const name of ['aria-disabled', 'tabindex']) {
        if (saved[name] === null) node.removeAttribute(name); else node.setAttribute(name, saved[name]);
      }
    }
    blockedControls.clear();
  }
  function apply() {
    scheduled = false;
    if (stopped || !document.body) return;
    const buttons = [...document.querySelectorAll('button,[role="button"],input[type="submit"]')];
    active = authRoute() || !!document.querySelector('input[type="email"],input[autocomplete="email"]') || buttons.some(button => /verify email address|验证邮箱|验证电子邮件/i.test(button.textContent || button.getAttribute('value') || ''));
    if (!active) { restore(); return; }
    for (const node of document.querySelectorAll('button,a,[role="button"],input[type="button"]')) {
      if (!google(node)) continue;
      if (!blockedControls.has(node)) blockedControls.set(node, {hidden: node.hidden, disabled: node.disabled, 'aria-disabled': node.getAttribute('aria-disabled'), tabindex: node.getAttribute('tabindex')});
      node.hidden = true; node.setAttribute('aria-disabled', 'true'); node.setAttribute('tabindex', '-1');
      if ('disabled' in node) node.disabled = true;
      hide(node);
    }
    if (blockedControls.size) for (const separator of document.querySelectorAll('p,span,div')) {
      if (/^(?:or|或)$/i.test((separator.textContent || '').trim())) hide(separator);
    }
  }
  function schedule() { if (!scheduled) { scheduled = true; queueMicrotask(apply); } }
  function block(event) {
    if ((!active && !authRoute()) || !google(event.target)) return;
    event.preventDefault(); event.stopImmediatePropagation();
  }
  const keyHandler = event => { if (event.key === 'Enter' || event.key === ' ') block(event); };
  document.addEventListener('click', block, true);
  document.addEventListener('auxclick', block, true);
  document.addEventListener('keydown', keyHandler, true);
  const observer = new MutationObserver(schedule);
  observer.observe(document, {childList: true, subtree: true, characterData: true, attributes: true, attributeFilter: ['href', 'aria-label', 'data-provider', 'type']});
  addEventListener('popstate', schedule);
  addEventListener('hashchange', schedule);
  addEventListener('pagehide', () => {
    stopped = true; observer.disconnect(); restore();
    document.removeEventListener('click', block, true); document.removeEventListener('auxclick', block, true); document.removeEventListener('keydown', keyHandler, true);
    removeEventListener('popstate', schedule); removeEventListener('hashchange', schedule);
    delete globalThis.__codeSandboxLoginGuideInstalled;
  }, {once: true});
  schedule();
}
function rendererSource() { return `(${installLoginGuide.toString()})();`; }
module.exports = {rendererSource, isGoogleLoginURL, isAuthorizationURL, isAnthropicHost, createExternalLinkPolicy, guardGoogleLoginHandler, installNavigationGuard};

// Package cage: the Claude callback guard script, ported 1:1 from Code Sandbox.
//
// Code Sandbox injects this script into the claude.ai login page over CDP. Its
// job is to block navigation to the claude:/claude-dev:/claude-nest:/... custom
// protocol schemes that Claude Code's OAuth flow uses as its callback target.
// By canceling those navigations in-page, the callback URL stays available to
// the host (via CDP) instead of being handed to an OS protocol handler.
package cage

// claudeCallbackGuardScript is the exact script Code Sandbox injects (extracted
// from its claude-sandbox.exe binary, symbol claudeCallbackGuardScript, embedded
// asset claude-callback-guard.js). Only the comment casing is preserved; the
// functional JavaScript is byte-for-byte identical.
const claudeCallbackGuardScript = `(() => {
  'use strict';
  const blocked = /^(?:claude|claude-dev|claude-nest|claude-nest-dev|claude-nest-prod):$/i;
  const isCallback = value => {
    try { return blocked.test(new URL(String(value), document.baseURI).protocol); }
    catch { return false; }
  };

  if (window.navigation) {
    window.navigation.addEventListener('navigate', event => {
      if (event.cancelable && isCallback(event.destination.url)) event.preventDefault();
    });
  }

  const open = window.open;
  window.open = function(url, ...rest) {
    if (url != null && isCallback(url)) return null;
    return Reflect.apply(open, this, [url, ...rest]);
  };
  const cancelLink = event => {
    const link = event.composedPath().find(node =>
      node instanceof Element && node.matches('a[href],area[href]'));
    if (link && isCallback(link.getAttribute('href'))) {
      event.preventDefault();
      event.stopImmediatePropagation();
    }
  };
  window.addEventListener('click', cancelLink, true);
  window.addEventListener('auxclick', cancelLink, true);
  window.addEventListener('submit', event => {
    const form = event.target;
    if (!(form instanceof HTMLFormElement)) return;
    const action = event.submitter?.getAttribute('formaction') ?? form.getAttribute('action');
    if (action != null && isCallback(action)) {
      event.preventDefault();
      event.stopImmediatePropagation();
    }
  }, true);
})();`

// claudeCallbackGuardSessionID is the CDP session a caller must attach to
// before injecting the guard into a specific page target. It is kept empty to
// signal "inject into the browser-level session"; callers may pass a page
// target session id when one is known.
const claudeCallbackGuardSessionID = ""

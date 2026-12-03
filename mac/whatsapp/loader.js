// Dispatch's "Load older messages" for WhatsApp Web. Runs in the WhatsApp window, in its own isolated script world, and
// ONLY when the person pressed that button for one chat (the Mac app calls these functions, one step at a time, with a
// pause between steps; nothing here runs on its own).
//
// This is the one place Dispatch acts on the page, and it does the least a person would do to read further back:
//   open(name)  opens that chat by pressing its name in the chat list, as a person would (mouse down, up, click).
//   up()        scrolls that chat's messages to the top, which makes WhatsApp Web load the next older batch. Only used when
//               the messages already drawn are fewer than the person asked for.
// It never types, never touches the message box, never sends, reacts, forwards, deletes or marks anything, and makes no
// network calls. A test (web/src/lib/whatsappLoader.test.ts) fails if this file contains anything beyond those two actions.
// Opening a chat marks its messages as read in WhatsApp, exactly as opening it yourself does: the button says so.
//
// WhatsApp Web has no #main and no <header> any more, so the open conversation is found the way the reader finds it: from the
// message box, which only exists while a chat is open, up to the first container that holds message rows outside the chat list.
(function () {
  'use strict';

  function side() { return document.querySelector('#pane-side'); }
  function inList(el) { return !!(el.closest && el.closest('#pane-side')); }
  function norm(s) { return String(s || '').replace(/\s+/g, ' ').trim(); }

  // Names compared the way a person reads them: case, spacing do not matter.
  function same(a, b) { return norm(a).toLowerCase() === norm(b).toLowerCase(); }

  function rowsOf(root) {
    return Array.prototype.filter.call(root.querySelectorAll('[role="row"], [data-id]'), function (r) { return !inList(r); });
  }

  // The open conversation's container, or null when no chat is open.
  function conversation() {
    var m = document.querySelector('#main');
    if (m) return m;
    var boxes = Array.prototype.filter.call(
      document.querySelectorAll('[contenteditable="true"][aria-label*="message" i], [contenteditable="true"][role="textbox"]'),
      function (b) { return !inList(b); });
    for (var i = 0; i < boxes.length; i++) {
      for (var el = boxes[i].parentElement; el && el !== document.body; el = el.parentElement) {
        if (rowsOf(el).length) return el;
      }
    }
    return null;
  }

  // The names the open conversation shows for itself. The header is OUTSIDE the container of the messages and the message box on
  // today's page, so it is looked for across the whole page except the chat list: "Group info <name>" / "Contact info <name>"
  // buttons, titled elements and name spans. Every plausible place, because WhatsApp changes this markup (it already did once).
  function headerNames() {
    if (!conversation()) return [];
    var out = [];
    Array.prototype.filter.call(document.querySelectorAll('[aria-label]'), function (e) { return !inList(e); }).slice(0, 400).forEach(function (e) {
      var m = (e.getAttribute('aria-label') || '').match(/^(?:group info|contact info|profile details|chat info|business info|community info)\s+(.+)$/i);
      if (m) out.push(m[1]);
    });
    Array.prototype.filter.call(document.querySelectorAll('[title], span[dir="auto"]'), function (e) { return !inList(e); }).slice(0, 60).forEach(function (e) {
      out.push(e.getAttribute('title') || e.textContent);
    });
    return out.map(norm).filter(Boolean);
  }

  function openName() {
    var n = headerNames();
    return n.length ? n[0] : '';
  }

  // The chat list row that holds a title span.
  function rowOf(el) {
    for (var p = el; p && p !== document.body; p = p.parentElement) {
      var role = p.getAttribute && p.getAttribute('role');
      if (role === 'row' || role === 'listitem') return p;
    }
    return el;
  }

  // Is the chat called `name` the one open now? Any of: a name the conversation shows is it, or its row in the list is the
  // selected one while a conversation is on screen. Several signs, because one wrong guess made a chat that had opened look
  // as though it had not.
  function isOpen(name, span) {
    if (!conversation()) return false;
    var names = headerNames();
    for (var i = 0; i < names.length; i++) if (same(names[i], name)) return true;
    if (span) {
      var row = rowOf(span);
      if (row.getAttribute('aria-selected') === 'true' || row.querySelector('[aria-selected="true"]')) return true;
    }
    return false;
  }

  // What a real press on a chat row sends. WhatsApp Web opens a chat on the press (mouse down), not only on the click, so a
  // bare click() can do nothing at all.
  function press(el) {
    var opts = { bubbles: true, cancelable: true, button: 0 };
    ['pointerdown', 'mousedown', 'pointerup', 'mouseup', 'click'].forEach(function (type) {
      var ev = type.indexOf('pointer') === 0 ? new PointerEvent(type, opts) : new MouseEvent(type, opts);
      el.dispatchEvent(ev);
    });
  }

  // Opens the chat called `name`. Returns 'open' (it is the open chat now), 'opening' (pressed, not there yet), 'nolist' (the
  // chat list is not on the page) or 'notfound' (that chat is not in the part of the list that is drawn).
  function open(name) {
    name = norm(name);
    if (!name) return 'notfound';
    var pane = side();
    if (!pane) return 'nolist';
    var spans = pane.querySelectorAll('span[title]');
    var span = null;
    for (var i = 0; i < spans.length; i++) {
      if (same(spans[i].getAttribute('title') || spans[i].textContent, name)) { span = spans[i]; break; }
    }
    if (isOpen(name, span)) return 'open';
    if (!span) return 'notfound';
    press(span);
    return 'opening';
  }

  // The element that scrolls the open chat's messages: from a message row, the nearest ancestor that can scroll.
  function scroller() {
    var root = conversation();
    if (!root) return null;
    var rows = rowsOf(root);
    if (!rows.length) return null;
    for (var el = rows[0].parentElement; el && el !== document.body; el = el.parentElement) {
      // A short chat fits in its box (scrollHeight equals clientHeight on the live page), so the box is the nearest ancestor that is
      // allowed to scroll, whether or not it overflows right now. Insisting on overflow made short chats look "unscrollable".
      if (el.clientHeight > 50) {
        var oy = window.getComputedStyle(el).overflowY;
        if (oy === 'auto' || oy === 'scroll' || oy === 'overlay') return el;
      }
    }
    return null;
  }

  // Scrolls the open chat to its top. Returns how many message rows are drawn and whether it was already at the top, so the
  // caller can tell "WhatsApp is loading more" from "that is the start of the chat". ok is false when nothing is drawn yet.
  function up() {
    var el = scroller();
    if (!el) return { ok: false, messages: 0, atTop: false };
    var before = rowsOf(el).length;
    var atTop = el.scrollTop <= 1;
    el.scrollTop = 0;
    // WhatsApp Web only holds what reached this window after it was linked. At the top it says so and offers to ask the phone for
    // more: scrolling can never bring that in, so the caller stops and says it plainly. Read only; nothing is pressed.
    var phone = /get older messages from your phone/i.test(String(document.body.innerText || document.body.textContent || '').slice(0, 200000));
    return { ok: true, messages: before, atTop: atTop, phone: phone };
  }

  // What the page looks like right now, in a few words, for a failure message (no message text, only structure).
  function why() {
    var root = conversation();
    var pane = side();
    return JSON.stringify({
      conversation: !!root,
      header: headerNames().slice(0, 4),
      selected: pane ? pane.querySelectorAll('[aria-selected="true"]').length : -1,
      rows: root ? rowsOf(root).length : 0,
      scroller: !!scroller(),
      listRows: pane ? pane.querySelectorAll('[role="row"], [role="listitem"]').length : -1,
    });
  }

  window.__dispatchWhatsAppLoader = { open: open, up: up, openName: openName, why: why };
})();

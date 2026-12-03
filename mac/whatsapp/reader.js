// Dispatch's WhatsApp reader. Runs inside the WhatsApp Web window of the Mac app, in its own isolated script world.
//
// It only LOOKS. It reads text that is already on the page and returns it. It never clicks, types, focuses, scrolls,
// opens a chat, marks anything read, sends anything, or talks to the network: the page cannot tell it is there, and
// WhatsApp sees exactly what it would see if the person were looking at the window. That is what keeps a personal
// number safe. A test (web/src/lib/whatsappReader.test.ts) fails if this file contains anything that acts.
(function () {
  'use strict';

  var text = function (el) { return el ? (el.innerText || el.textContent || '').trim() : ''; };
  var all = function (root, sel) { return Array.prototype.slice.call(root.querySelectorAll(sel)); };

  // The visible text pieces of an element, in order, one per innermost element that holds text. Walked by hand rather than
  // taken from innerText, so the line breaks do not depend on layout.
  // An icon is not words: WhatsApp draws its ticks, pins and mute marks as SVG whose own <title> text is the icon's
  // name ("wds-ic-read", "ic-push-pin"), and that text used to be read as part of the line.
  function isIcon(el) {
    var tag = (el.tagName || '').toLowerCase();
    return tag === 'svg' || tag === 'title' || tag === 'style' || tag === 'script';
  }

  function textLines(root) {
    var out = [];
    (function walk(el) {
      if (isIcon(el)) return;
      var kids = el.children;
      var own = '';
      for (var n = el.firstChild; n; n = n.nextSibling) {
        if (n.nodeType === 3) own += n.nodeValue;
      }
      own = own.replace(/\s+/g, ' ').trim();
      if (own && !(el.getAttribute && el.getAttribute('aria-hidden') === 'true' && /^\d+$/.test(own) && el.hasAttribute('aria-label'))) out.push(own);
      for (var i = 0; i < kids.length; i++) walk(kids[i]);
    })(root);
    return out;
  }

  // The words of a bubble WITHOUT a quoted message inside it and without the "Forwarded" / "Edited" labels, for when the
  // text is not in the usual .selectable-text element. A quote is marked by an element labelled "Quoted message", or by a
  // role="button" box that holds a copy of an earlier message. What is left is what the sender wrote.
  function ownText(el) {
    var parts = [];
    (function walk(node) {
      if (isIcon(node)) return;
      var role = node.getAttribute && node.getAttribute('role');
      var label = (node.getAttribute && node.getAttribute('aria-label')) || '';
      if (/quoted/i.test(label) || (role === 'button' && node !== el && /quote/i.test(label))) return;
      for (var n = node.firstChild; n; n = n.nextSibling) {
        if (n.nodeType === 3) {
          var t = n.nodeValue.replace(/\s+/g, ' ').trim();
          if (t) parts.push(t);
        } else if (n.nodeType === 1) walk(n);
      }
    })(el);
    while (parts.length && /^(forwarded|forwarded many times|edited|starred)$/i.test(parts[0])) parts.shift();
    while (parts.length && /^(edited)$/i.test(parts[parts.length - 1])) parts.pop();
    return parts.join(' ').trim();
  }

  // WhatsApp shows "Loading..." in a bubble while a photo or other media is still being drawn. It is not a message.
  function placeholder(t) { return /^\s*loading[\s.\u2026]*$/i.test(t || ''); }

  function pageState() {
    if (document.querySelector('#pane-side')) return 'ready';
    if (document.querySelector('[data-ref] canvas, canvas[aria-label*="QR" i], [data-testid="qrcode"]')) return 'qr';
    var body = text(document.body).toLowerCase();
    if (body.indexOf('works with safari') >= 0 || body.indexOf('update safari') >= 0 || body.indexOf('browser is not supported') >= 0) return 'unsupported';
    if (body.indexOf('scan to log in') >= 0 || body.indexOf('link with phone number') >= 0 || body.indexOf('use whatsapp on your phone') >= 0) return 'qr';
    return 'loading';
  }

  // The chat list rows, newest activity first as WhatsApp orders them. WhatsApp's own code finds them with
  // '[aria-label="Chat list"] > [role="row"]' (the list is role="grid"); older pages used role="listitem", so both are read.
  // Only rows that are drawn exist (the list is virtualised): a chat scrolled out of view is simply absent from this look.
  function listRows() {
    var side = document.querySelector('#pane-side');
    if (!side) return [];
    var rows = all(side, '[role="row"], [role="listitem"]');
    // A row has the chat's name in a span with a title. Keep the OUTERMOST of each nested pair, so a chat is read once.
    return rows.filter(function (r) {
      if (!r.querySelector('span[title]')) return false;
      for (var p = r.parentElement; p && p !== side; p = p.parentElement) {
        if (p.getAttribute && /^(listitem|row)$/.test(p.getAttribute('role') || '') && p.querySelector('span[title]')) return false;
      }
      return true;
    });
  }

  // The unread count. WhatsApp draws it inside an aria-hidden box, with the label "<n> unread messages" ("1 unread message"),
  // or just "Unread" for a chat marked unread by hand. From 1000 up the visible text is "999+" (WAWebCountRenderingUtils),
  // while the label may carry the real number.
  function unreadOf(row) {
    var labelled = row.querySelector('[aria-label*="unread" i]');
    if (labelled) {
      var m = (labelled.getAttribute('aria-label') || '').match(/(\d[\d,]*)\s*\+?\s+unread/i);
      if (m) return parseInt(m[1].replace(/,/g, ''), 10);
      // "Unread": marked unread by hand. Its visible text, if any, may be "999+".
      var shown = (text(labelled) || '').match(/^(\d[\d,]*)\+?$/);
      return shown ? parseInt(shown[1].replace(/,/g, ''), 10) : 1;
    }
    var badge = row.querySelector('[data-testid="icon-unread-indicator"]');
    if (badge) return 1;
    return 0;
  }

  // Your own last line: WhatsApp draws a tick (clock while sending, one tick sent, two delivered or read) before it, with
  // these test ids (read from its own code: WAWebChatMsgAck). In a group your line also starts "You:".
  var OWN_TICKS = '[data-testid="wds-ic-delivered"], [data-testid="wds-ic-read"], [data-testid="ic-schedule"], [data-testid="status-dblcheck"], [data-testid="status-check"], [data-icon="msg-check"], [data-icon="msg-dblcheck"], [data-icon="msg-time"], [data-icon="status-check"], [data-icon="status-dblcheck"]';

  // The preview is in one element, data-testid="chat_cell_secondary_text". Its pieces, in order: a tick (yours only), then
  // "Draft" ":" for an unsent draft, then "<sender>" ":" in a group, then the line. A colon is its own piece (":\u00a0").
  function readRow(row) {
    var titled = all(row, 'span[title]');
    var name = titled.length ? (titled[0].getAttribute('title') || text(titled[0])).trim() : '';
    if (!name) return null;

    var timeEl = row.querySelector('[data-testid="chat-list-timestamp"]');
    var shownAt = timeEl ? text(timeEl) : '';
    var unread = unreadOf(row);

    var secondary = row.querySelector('[data-testid="chat_cell_secondary_text"]');
    var fromMe;
    var pieces;
    if (secondary) {
      fromMe = !!secondary.querySelector(OWN_TICKS);
      pieces = textLines(secondary);
    } else {
      // WhatsApp renamed or dropped the preview's test id: fall back to every text piece of the row after the name,
      // which is what an older layout was (name, time, then the line). The ticks are looked for anywhere in the row.
      fromMe = !!row.querySelector(OWN_TICKS);
      var all_ = textLines(row);
      var at = all_.indexOf(name);
      var rest = at >= 0 ? all_.slice(at + 1) : all_.slice(1);
      if (!shownAt && rest.length) {
        shownAt = rest[0];
        rest = rest.slice(1);
      } else if (shownAt && rest.length && rest[0] === shownAt) {
        // The time is read from its own element, and the walk finds it again in the row: it is not the line.
        rest = rest.slice(1);
      }
      // The unread count's own text is not part of the line.
      if (unread && rest.length && /^\d[\d,]*\+?$/.test(rest[rest.length - 1])) rest = rest.slice(0, -1);
      pieces = rest;
    }
    // A lone ":" belongs to the piece before it ("Ravi" ":" -> "Ravi:").
    var joined = [];
    pieces.forEach(function (p) {
      if (/^:\s*$/.test(p) && joined.length) joined[joined.length - 1] += ':';
      else joined.push(p);
    });
    var sender = '';
    var draft = false;
    var typing = false;
    if (joined.length && /^draft:$/i.test(joined[0])) {
      // An unsent draft is not a message from anyone: not the line, and not yours.
      draft = true;
      joined = [];
    } else if (joined.length >= 2 && /:$/.test(joined[0]) && joined[0].length <= 80) {
      sender = joined[0].replace(/:$/, '').trim();
      joined = joined.slice(1);
    }
    var line = joined.join(' ').trim();
    // "typing…" and "recording audio…" replace the line while someone is writing: not a message.
    if (/\b(is typing|are typing|typing|is recording audio|recording audio)\b\s*(…|\.\.\.)?\s*$/i.test(line) && joined.length <= 1) {
      typing = true;
      line = '';
    }
    if (sender.toLowerCase() === 'you') {
      fromMe = true;
    }
    if (draft || typing) fromMe = false;
    return { name: name, preview: line, sender: sender === 'You' || sender === 'you' ? '' : sender, fromMe: fromMe, unread: unread, shownAt: shownAt };
  }

  // WhatsApp Web today has no #main and no <header>: the conversation is found from its message box (which only exists while a
  // chat is open) by climbing to the first container that holds message rows outside the chat list. Only its presence is
  // looked at; it is never focused, read or touched.
  function notInList(el) { return !(el.closest && el.closest('#pane-side')); }
  function conversationRoot() {
    var m = document.querySelector('#main');
    if (m) return m;
    var boxes = all(document, '[contenteditable="true"][aria-label*="message" i], [contenteditable="true"][role="textbox"]').filter(notInList);
    for (var b = 0; b < boxes.length; b++) {
      for (var el = boxes[b].parentElement; el && el !== document.body; el = el.parentElement) {
        if (all(el, '[role="row"], [data-id]').filter(notInList).length) return el;
      }
    }
    return null;
  }

  var CLOCK = /(\d{1,2}[:.]\d{2}\s?(?:[AaPp]\.?[Mm]\.?)?)\s*$/;
  var DATE_LABEL = /^(today|yesterday|sunday|monday|tuesday|wednesday|thursday|friday|saturday|\d{1,2}[\/.-]\d{1,2}[\/.-]\d{2,4}|\d{1,2}\s+[A-Za-z]{3,9}\s+\d{4})$/i;
  var norm = function (s) { return String(s || '').replace(/\s+/g, ' ').trim(); };

  // The open chat's name. The header sits OUTSIDE the container of the messages and the message box on today's page, so it is
  // looked for across the whole page except the chat list: the selected row of the list, a "Group info <name>" / "Contact info
  // <name>" button, or a title or name span that is one of the chat names the list shows. Never a guess from message text: no
  // name found means the chat is not read, which is better than keeping it under the wrong name.
  var INFO_LABEL = /^(?:group info|contact info|profile details|chat info|business info|community info)\s+(.+)$/i;
  function openChatName(root, names) {
    var known = (names || []).map(function (n) { return norm(n).toLowerCase(); });
    var isKnown = function (n) { return known.indexOf(norm(n).toLowerCase()) >= 0; };
    var sel = document.querySelector('#pane-side [aria-selected="true"] span[title], #pane-side [aria-selected="true"][title]');
    if (sel) { var s = norm(sel.getAttribute('title') || text(sel)); if (s && isKnown(s)) return s; }
    var labelled = all(document, '[aria-label]').filter(notInList);
    for (var i = 0; i < labelled.length; i++) {
      var m = (labelled[i].getAttribute('aria-label') || '').match(INFO_LABEL);
      if (m && norm(m[1])) return norm(m[1]);
    }
    var cands = all(document, '[title], span[dir="auto"]').filter(notInList);
    for (var j = 0; j < cands.length; j++) {
      var c = norm(cands[j].getAttribute('title') || text(cands[j]));
      if (c && isKnown(c)) return c;
    }
    return '';
  }

  // The messages of the conversation as rows, with the date separators and sender buttons that sit between them.
  function readRows(root) {
    var rows = all(root, '[role="row"]').filter(notInList);
    if (!rows.length) return [];
    var parent = rows[0].parentElement;
    var out = [];
    var date = '';
    var sender = '';
    var walk = function (kids) {
      Array.prototype.forEach.call(kids, function (k) {
        var role = k.getAttribute && k.getAttribute('role');
        var label = (k.getAttribute && k.getAttribute('aria-label')) || '';
        var lm = label.match(/^open chat details for\s+(.+)$/i);
        if (lm) { sender = norm(lm[1]); return; }
        if (role === 'row') {
          var fromMe = !!k.querySelector(OWN_TICKS) || /^true_/.test(k.getAttribute('data-id') || '');
          var body = ownText(k);
          var t = body.match(CLOCK);
          var when = t ? norm(t[1]) : '';
          if (t) body = body.slice(0, body.length - t[0].length).trim();
          if (!body || placeholder(body)) return;
          out.push({ who: fromMe ? '' : sender, when: when + (date ? ', ' + date : ''), text: body, fromMe: fromMe });
          return;
        }
        var own = norm(text(k));
        if (own.length <= 30 && DATE_LABEL.test(own)) { date = own; sender = ''; return; }
        if (k.children && k.children.length && !role) walk(k.children);
      });
    };
    walk(parent.children);
    return out;
  }

  function inQuote(el, within) {
    for (var n = el; n && n !== within; n = n.parentElement) {
      if (n.getAttribute && (n.getAttribute('data-testid') === 'quoted-message' || /quoted/i.test(n.getAttribute('aria-label') || ''))) return true;
    }
    return false;
  }

  // A file in a message ("document-thumb" box): "File: <name>" from its caption (the name of the file), else its details line.
  function fileOf(msg) {
    var thumb = msg.querySelector('[data-testid="document-thumb"], [data-testid="document-thumb-details"]');
    if (!thumb) return '';
    var box = thumb.closest('[data-testid="msg-container"]') || msg;
    var cap = box.querySelector('[data-testid="document-caption"]');
    var name = cap ? text(cap).replace(/\s+/g, ' ') : '';
    if (!name) {
      var det = box.querySelector('[data-testid="document-thumb-details"]');
      name = det ? textLines(det)[0] || '' : '';
    }
    return name ? 'File: ' + name : 'File';
  }

  // A photo in a message: an <img> of the picture itself (WhatsApp draws it from a blob: or data: address), not a contact's
  // avatar, an emoji, a link preview's icon or the picture inside a quoted message. Returns null for no photo, or { url } where url
  // is a small JPEG (long side at most 600px) drawn onto a canvas from the pixels already on the page, or '' when the picture is
  // there but its pixels cannot be read yet (the next look tries again). Nothing is fetched, and nothing on the page is changed.
  var PREVIEW_SIDE = 600;
  var PREVIEW_MAX = 150000;
  var previews = typeof WeakMap === 'function' ? new WeakMap() : null;
  function photoOf(msg) {
    var best = null;
    var area = 0;
    all(msg, 'img').forEach(function (im) {
      var src = im.getAttribute('src') || '';
      if (!/^(blob:|data:image)/i.test(src)) return;
      var w = im.naturalWidth || 0;
      var h = im.naturalHeight || 0;
      if (w < 80 || h < 80) return;
      if (im.closest && im.closest('[aria-label*="uoted" i], [data-testid*="emoji" i], [data-testid*="avatar" i], [data-testid*="link-preview" i]')) return;
      if (w * h > area) { best = im; area = w * h; }
    });
    if (!best) return null;
    var key = best.naturalWidth + 'x' + best.naturalHeight + ':' + (best.getAttribute('src') || '');
    var hit = previews && previews.get(best);
    if (hit && hit.key === key) return { url: hit.url };
    var url = '';
    try {
      var scale = Math.min(1, PREVIEW_SIDE / Math.max(best.naturalWidth, best.naturalHeight));
      var cv = document.createElement('canvas');
      cv.width = Math.max(1, Math.round(best.naturalWidth * scale));
      cv.height = Math.max(1, Math.round(best.naturalHeight * scale));
      var cx = cv.getContext('2d');
      cx.drawImage(best, 0, 0, cv.width, cv.height);
      url = cv.toDataURL('image/jpeg', 0.7);
      if (url.length > PREVIEW_MAX) url = cv.toDataURL('image/jpeg', 0.45);
      if (url.length > PREVIEW_MAX || url.indexOf('data:image/jpeg;base64,') !== 0) url = '';
    } catch (e) {
      url = '';
    }
    // A picture that could not be read is tried again on the next look; one that was read is not drawn twice.
    if (previews && url) previews.set(best, { key: key, url: url });
    return { url: url };
  }

  // The open conversation, only if the person has it open. Messages carry data-pre-plain-text: "[10:15 AM, 11/5/2026] Name: ".
  function readOpen(names) {
    var main = conversationRoot();
    if (!main) return null;
    // The header's name: a titled span (the usual), else any titled element, else the contact-name span. WhatsApp changes
    // this markup, and an open chat whose name was not found was silently never read.
    // On the live page the header's FIRST titled span is the member list of a group ("Ajay, Dhoorjati, ..."), not its name, so the
    // header is not trusted by position: the name is the first of these that is one of the chats in the list. The selected row of
    // the list, the header's name span (dir="auto"), a "Group info <name>" button, any titled element.
    var name = '';
    var hdr = document.querySelector('#main header') || main;
    var knownNames = (names || []).map(function (n) { return norm(n).toLowerCase(); });
    var cand = [];
    var selRow = document.querySelector('#pane-side [aria-selected="true"] span[title]');
    if (selRow) cand.push(selRow.getAttribute('title') || text(selRow));
    all(hdr, 'span[dir="auto"]').forEach(function (e) { cand.push(text(e)); });
    all(document, '[aria-label]').filter(notInList).forEach(function (e) {
      var m = (e.getAttribute('aria-label') || '').match(INFO_LABEL);
      if (m) cand.push(m[1]);
    });
    all(hdr, '[title]').forEach(function (e) { cand.push(e.getAttribute('title')); });
    cand = cand.map(norm).filter(Boolean);
    for (var ci = 0; ci < cand.length && !name; ci++) if (knownNames.indexOf(cand[ci].toLowerCase()) >= 0) name = cand[ci];
    if (!name) name = openChatName(main, names);
    // Not in the list (the chat is scrolled out of the drawn part of it): the header's own title, as it always was read, so a chat
    // that is open but not listed right now is still read under its own name.
    if (!name) { var own = main.querySelector('header span[title]'); if (own) name = norm(own.getAttribute('title') || text(own)); }
    if (!name) return null;
    var out = [];
    all(main, '[data-id]').forEach(function (m) {
      var id = m.getAttribute('data-id') || '';
      var meta = m.querySelector('[data-pre-plain-text]');
      var when = '', who = '';
      if (meta) {
        var p = (meta.getAttribute('data-pre-plain-text') || '').match(/^\[(.*?)\]\s*(.*?):\s*$/);
        if (p) { when = p[1]; who = p[2]; }
      }
      var body = '';
      // A reply holds two selectable texts: the quoted message first, then what the sender wrote. The sender's words are the first
      // one that is NOT inside the quote (the quote is data-testid="quoted-message" or labelled "Quoted message").
      var sels = all(m, 'span.selectable-text, .selectable-text').filter(function (e) { return !inQuote(e, m) && !(e.closest && e.closest('[data-testid="document-caption"]')) && e.getAttribute('data-testid') !== 'document-caption'; });
      var sel = sels[0];
      var doc = fileOf(m);
      if (sel) body = text(sel);
      else if (meta && !doc) body = ownText(meta);
      // A file: its name is the caption of its document box. A message that is only a file has no other words.
      if (doc && !body) body = doc;
      else if (doc && body.indexOf(doc) < 0) body = doc + '\n' + body;
      // A photo: a small preview made from the picture the page has already drawn (no request is made). A message that is only
      // a photo has no words, so it is kept as a photo with no text.
      if (placeholder(body)) body = '';
      var pic = photoOf(m);
      if (!body && !pic) return;
      var msg = { who: who, when: when, text: body, fromMe: id.indexOf('true_') === 0 };
      // A reply carries the message it quotes. It is not kept: the server uses it only to remove a row an earlier version stored,
      // which took the quote for something the sender said.
      var qEl = m.querySelector('[data-testid="quoted-message"] .selectable-text, [aria-label*="uoted" i] .selectable-text');
      if (qEl) msg.quote = text(qEl).slice(0, 500);
      if (pic) { msg.photo = true; if (pic.url) msg.image = pic.url; }
      out.push(msg);
    });
    // The server never needs more than a screenful of previews at once, and a snapshot stays small.
    var budget = 12;
    for (var oi = out.length - 1; oi >= 0; oi--) {
      if (out[oi].image && --budget < 0) delete out[oi].image;
    }
    // No message carried the older markup: today's rows.
    if (!out.length) out = readRows(main);
    return { name: name, messages: out };
  }

  window.__dispatchWhatsAppRead = function () {
    var state = pageState();
    var snap = { state: state, names: [], rows: 0, chats: [], open: null };
    if (state !== 'ready') return snap;
    var rows = listRows();
    snap.rows = rows.length;
    rows.forEach(function (r) {
      var c = readRow(r);
      if (!c) return;
      snap.names.push(c.name);
      snap.chats.push(c);
    });
    var open = readOpen(snap.names);
    if (open) snap.open = open;
    return snap;
  };
})();

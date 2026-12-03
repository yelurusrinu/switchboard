/**
 * @vitest-environment jsdom
 */
import { beforeEach, describe, expect, it } from 'vitest';
import SOURCE from '../../../mac/whatsapp/reader.js?raw';

/**
 * The reader that runs inside the WhatsApp Web window (mac/whatsapp/reader.js).
 *
 * Two kinds of test. The first kind is the safety rule: the reader may only LOOK. If this file ever gains something
 * that acts (a click, a key, a send, a network call), these fail, because that is what could put a personal number at
 * risk. The second kind runs the reader against a page built the way WhatsApp Web lays one out.
 */

type Snap = {
  state: string;
  names: string[];
  rows: number;
  chats: { name: string; preview: string; sender: string; fromMe: boolean; unread: number; shownAt: string }[];
  open: null | { name: string; messages: { who: string; when: string; text: string; fromMe: boolean; photo?: boolean; image?: string; quote?: string }[] };
};

function run(): Snap {
  // eslint-disable-next-line no-new-func
  new Function(SOURCE)();
  return (window as unknown as { __dispatchWhatsAppRead: () => Snap }).__dispatchWhatsAppRead();
}

describe('the reader only looks', () => {
  // Anything here would make the page do something. Comments are stripped first, so explaining the rule is allowed.
  const code = SOURCE.replace(/\/\/.*$/gm, '').replace(/\/\*[\s\S]*?\*\//g, '');
  const forbidden: [string, RegExp][] = [
    ['click', /\.click\s*\(/],
    ['dispatchEvent', /dispatchEvent/],
    ['focus', /\.focus\s*\(/],
    ['blur', /\.blur\s*\(/],
    ['scroll', /scroll(To|By|IntoView|Top|Into)/i],
    ['network fetch', /\bfetch\s*\(/],
    ['XMLHttpRequest', /XMLHttpRequest/],
    ['WebSocket', /WebSocket/],
    ['sendBeacon', /sendBeacon/],
    ['postMessage', /postMessage/],
    ['typing / editing', /execCommand|\.value\s*=|innerHTML\s*=|textContent\s*=|innerText\s*=|\.submit\s*\(/],
    ['writing storage', /localStorage|sessionStorage|indexedDB|document\.cookie/],
    ['Event constructors', /new\s+(Mouse|Keyboard|Input|Focus|Pointer|Custom)?Event/],
    ['timers that could drive the page', /setInterval|setTimeout|requestAnimationFrame/],
    ['MutationObserver (not needed, and it would run on the page\'s schedule)', /MutationObserver/],
    ['eval', /\beval\s*\(|new\s+Function/],
  ];
  for (const [name, re] of forbidden) {
    it(`has no ${name}`, () => {
      expect(re.test(code), `${name} found in reader.js`).toBe(false);
    });
  }
  it('adds one function to the window and nothing else', () => {
    expect([...code.matchAll(/window\.(\w+)\s*=/g)].map((m) => m[1])).toEqual(['__dispatchWhatsAppRead']);
  });
});

// A page laid out as WhatsApp Web does: the list in #pane-side, one row per chat with a titled name span, the time,
// then the line (a group's line is "Someone:" then the text), ticks only on your own lines, an unread badge.
function row(o: { name: string; time: string; preview: string; sender?: string; unread?: number; ticks?: boolean }) {
  return `
  <div role="listitem"><div role="row">
    <span title="${o.name}">${o.name}</span>
    <div>${o.time}</div>
    <div>${o.ticks ? '<span data-icon="msg-dblcheck"></span>' : ''}${o.sender ? `<span>${o.sender}:</span>` : ''}<span>${o.preview}</span></div>
    ${o.unread ? `<span aria-label="${o.unread} unread messages">${o.unread}</span>` : ''}
  </div></div>`;
}

function message(o: { id: string; who: string; when: string; text: string }) {
  return `<div data-id="${o.id}"><div data-pre-plain-text="[${o.when}] ${o.who}: "><span class="selectable-text">${o.text}</span></div></div>`;
}

describe('reading a page laid out like WhatsApp Web', () => {
  beforeEach(() => {
    document.body.innerHTML = '';
    delete (window as unknown as { __dispatchWhatsAppRead?: unknown }).__dispatchWhatsAppRead;
  });

  it('says loading before the app has drawn anything, and does not guess', () => {
    document.body.innerHTML = '<div>WhatsApp</div><div>End-to-end encrypted</div>';
    const s = run();
    expect(s.state).toBe('loading');
    expect(s.names).toEqual([]);
  });

  it('recognises the sign-in screen and the "update Safari" screen', () => {
    document.body.innerHTML = '<div data-ref="x"><canvas aria-label="Scan this QR code"></canvas></div>';
    expect(run().state).toBe('qr');
    document.body.innerHTML = '<div>WhatsApp works with Safari 15+. Update Safari</div>';
    expect(run().state).toBe('unsupported');
  });

  it('reads names, lines, who spoke, unread and your own lines from the chat list', () => {
    document.body.innerHTML = `<div id="pane-side">
      ${row({ name: 'Ops team', time: '10:15 AM', sender: 'Ravi', preview: 'KYC file is pending', unread: 3 })}
      ${row({ name: 'Mom', time: 'Yesterday', preview: 'ok see you', ticks: true })}
      ${row({ name: 'Priya Nair', time: '9:02 AM', preview: 'Can you review the deck?' })}
    </div>`;
    const s = run();
    expect(s.state).toBe('ready');
    expect(s.rows).toBe(3);
    expect(s.names).toEqual(['Ops team', 'Mom', 'Priya Nair']);
    const ops = s.chats[0];
    expect(ops).toMatchObject({ name: 'Ops team', sender: 'Ravi', preview: 'KYC file is pending', unread: 3, fromMe: false, shownAt: '10:15 AM' });
    expect(s.chats[1]).toMatchObject({ name: 'Mom', fromMe: true, unread: 0, preview: 'ok see you' });
    expect(s.chats[2]).toMatchObject({ name: 'Priya Nair', fromMe: false, sender: '', preview: 'Can you review the deck?' });
  });

  it('reports ready with no rows when it cannot read the list, so the app can say so instead of showing nothing', () => {
    document.body.innerHTML = '<div id="pane-side"><div>something we do not know</div></div>';
    const s = run();
    expect(s.state).toBe('ready');
    expect(s.rows).toBe(0);
    expect(s.names).toEqual([]);
  });

  it('reads the open conversation with who, when and your own messages', () => {
    document.body.innerHTML = `<div id="pane-side">${row({ name: 'Ops team', time: '10:15 AM', sender: 'Ravi', preview: 'KYC file is pending' })}</div>
    <div id="main"><header><span title="Ops team">Ops team</span></header>
      ${message({ id: 'false_123@g.us_A1', who: 'Ravi', when: '10:15 AM, 11/5/2026', text: 'KYC file is pending' })}
      ${message({ id: 'true_123@g.us_A2', who: 'You', when: '10:20 AM, 11/5/2026', text: 'On it' })}
    </div>`;
    const s = run();
    expect(s.open?.name).toBe('Ops team');
    expect(s.open?.messages).toEqual([
      { who: 'Ravi', when: '10:15 AM, 11/5/2026', text: 'KYC file is pending', fromMe: false },
      { who: 'You', when: '10:20 AM, 11/5/2026', text: 'On it', fromMe: true },
    ]);
  });

  it('has no open conversation when none is open, and never opens one', () => {
    document.body.innerHTML = `<div id="pane-side">${row({ name: 'A', time: '1:00 PM', preview: 'hi' })}</div>`;
    const before = document.body.innerHTML;
    const s = run();
    expect(s.open).toBeNull();
    expect(document.body.innerHTML).toBe(before); // the page is exactly as it was
  });

  it('leaves the page untouched while reading it', () => {
    document.body.innerHTML = `<div id="pane-side">${row({ name: 'Ops team', time: '10:15 AM', sender: 'Ravi', preview: 'x', unread: 2 })}</div>`;
    const before = document.body.innerHTML;
    run();
    run();
    expect(document.body.innerHTML).toBe(before);
  });
});

/**
 * Rows built from what WhatsApp Web's own shipped code renders (read from its source, 5 Nov 2026), not from how I
 * remembered it: the chat list is role="grid" with rows role="row", the unread count and the sender divider are separate
 * elements, and your own last message is marked by testids wds-ic-delivered / wds-ic-read / ic-schedule, not by the
 * data-icon names I first used.
 */
function real(o: { name: string; time: string; sender?: string; text: string; unread?: number | string; tick?: 'wds-ic-delivered' | 'wds-ic-read' | 'ic-schedule' | 'status-dblcheck'; draft?: boolean; typing?: string; extra?: string }) {
  const unread =
    o.unread === undefined || o.unread === 0
      ? ''
      : `<div aria-hidden="true"><span aria-label="${typeof o.unread === 'number' ? (o.unread === 1 ? '1 unread message' : `${o.unread} unread messages`) : 'Unread'}">${typeof o.unread === 'number' ? o.unread : ''}</span></div>`;
  const preview = o.typing
    ? `<div data-testid="chat_cell_secondary_text"><span>${o.typing}</span></div>`
    : `<div data-testid="chat_cell_secondary_text">${o.tick ? `<div><span data-testid="${o.tick}"></span></div>` : ''}${o.draft ? '<span>Draft</span><span>:&nbsp;</span>' : ''}${o.sender ? `<span><span>${o.sender}</span><span>:&nbsp;</span></span>` : ''}<span dir="auto">${o.text}</span></div>`;
  return `<div role="row" aria-label="${o.name}" title="${o.name}"><div><div><span title="${o.name}">${o.name}</span></div><span data-testid="chat-list-timestamp">${o.time}</span></div>${preview}${unread}${o.extra ?? ''}</div>`;
}
const list = (...rows: string[]) => `<div id="pane-side"><div role="grid" aria-label="Chat list">${rows.join('')}</div></div>`;

describe('against the markup WhatsApp Web really renders', () => {
  beforeEach(() => {
    document.body.innerHTML = '';
    delete (window as unknown as { __dispatchWhatsAppRead?: unknown }).__dispatchWhatsAppRead;
  });

  it('a group line is "Sender:" then the text, with the sender in its own element and the colon after it', () => {
    document.body.innerHTML = list(real({ name: 'Ops team', time: '10:15', sender: 'Ravi', text: 'KYC file is pending', unread: 3 }));
    expect(run().chats[0]).toMatchObject({ name: 'Ops team', sender: 'Ravi', preview: 'KYC file is pending', unread: 3, fromMe: false, shownAt: '10:15' });
  });

  it('your own last line is recognised by the real tick markers, in a 1:1 and in a group', () => {
    for (const tick of ['wds-ic-delivered', 'wds-ic-read', 'ic-schedule'] as const) {
      document.body.innerHTML = list(real({ name: 'Mom', time: 'Yesterday', text: 'ok see you', tick }));
      expect(run().chats[0], tick).toMatchObject({ fromMe: true, preview: 'ok see you', sender: '' });
    }
    document.body.innerHTML = list(real({ name: 'Ops team', time: '10:20', sender: 'You', text: 'On it', tick: 'wds-ic-read' }));
    expect(run().chats[0]).toMatchObject({ fromMe: true, preview: 'On it' });
  });

  it('"You:" in a group is yours even if the ticks are not drawn', () => {
    document.body.innerHTML = list(real({ name: 'Ops team', time: '10:20', sender: 'You', text: 'On it' }));
    expect(run().chats[0]).toMatchObject({ fromMe: true, preview: 'On it' });
  });

  it('a chat marked unread with no number counts as 1; 1000 or more is printed "999+" and the label has the number', () => {
    // WhatsApp's own code (WAWebCountRenderingUtils): from the limit up the text is "999+".
    const many = '<div aria-hidden="true"><span aria-label="1,204 unread messages">999+</span></div>';
    const many2 = '<div aria-hidden="true"><span aria-label="Unread">999+</span></div>';
    document.body.innerHTML = list(
      real({ name: 'A', time: '1', text: 'x', unread: 'Unread' }),
      real({ name: 'B', time: '2', text: 'y', extra: many }),
      real({ name: 'C', time: '3', text: 'z', extra: many2 }),
    );
    const s = run().chats;
    expect(s[0].unread).toBe(1);
    expect(s[1].unread).toBe(1204);
    expect(s[2].unread).toBe(999);
  });

  it('a draft is not a message from anyone: the line is not the draft, and it is not read as yours', () => {
    document.body.innerHTML = list(real({ name: 'Priya Nair', time: '9:02', text: 'half written reply', draft: true }));
    const c = run().chats[0];
    expect(c.preview).toBe('');
    expect(c.fromMe).toBe(false);
  });

  it('"typing…" is not stored as the latest line', () => {
    document.body.innerHTML = list(real({ name: 'Ops team', time: '10:15', text: '', typing: 'Ravi is typing…' }));
    expect(run().chats[0].preview).toBe('');
  });

  it('an icon\'s own title text (wds-ic-read, ic-push-pin) is not part of the line, in either layout of the row', () => {
    const tick = '<span data-testid="wds-ic-read"><svg><title>wds-ic-read</title></svg></span>';
    const pin = '<span><svg><title>ic-push-pin</title></svg></span>';
    // The usual layout: the line is in chat_cell_secondary_text.
    document.body.innerHTML = list(real({ name: 'HDFC war room', time: 'Yesterday', sender: 'Simon', text: 'Sure @ Nat', extra: pin }).replace('<span dir="auto">', `${tick}<span dir="auto">`));
    expect(run().chats[0]).toMatchObject({ sender: 'Simon', preview: 'Sure @ Nat', fromMe: true });
    // WhatsApp renamed the preview's test id: the whole row is read, and the icon text must still stay out of it.
    document.body.innerHTML = `<div id="pane-side"><div role="grid"><div role="row"><span title="Mom">Mom</span><div data-testid="chat-list-timestamp">Yesterday</div><div>${tick}<span>Sure ma'am</span>${pin}</div></div></div></div>`;
    const c = run().chats[0];
    expect(c.preview).toBe("Sure ma'am");
    expect(c.shownAt).toBe('Yesterday');
  });

  it('muted, pinned and starred icons do not leak into the line', () => {
    const icons = '<div aria-label="Pinned chat"><svg></svg></div><div aria-label="Muted chat"><svg></svg></div>';
    document.body.innerHTML = list(real({ name: 'Ops team', time: '10:15', sender: 'Ravi', text: 'KYC file is pending', extra: icons }));
    expect(run().chats[0]).toMatchObject({ sender: 'Ravi', preview: 'KYC file is pending' });
  });

  it('names with emoji, right-to-left text and a colon are kept whole', () => {
    document.body.innerHTML = list(
      real({ name: 'Ops 🚀 team: Q4', time: '10:15', sender: 'Ravi', text: 'ok' }),
      real({ name: 'مجموعة العمل', time: '10:16', text: 'مرحبا' }),
    );
    const c = run().chats;
    expect(c[0]).toMatchObject({ name: 'Ops 🚀 team: Q4', sender: 'Ravi', preview: 'ok' });
    expect(c[1]).toMatchObject({ name: 'مجموعة العمل', preview: 'مرحبا' });
  });

  it('a line that itself contains a colon is not split into a fake sender', () => {
    document.body.innerHTML = list(real({ name: 'Mom', time: '9:00', text: 'dinner at 8: bring the cake' }));
    expect(run().chats[0]).toMatchObject({ sender: '', preview: 'dinner at 8: bring the cake' });
  });

  it('only rows the list actually drew are read (a virtualised list), each exactly once', () => {
    document.body.innerHTML = list(real({ name: 'A', time: '1', text: 'x' }), real({ name: 'B', time: '2', text: 'y' }));
    const s = run();
    expect(s.rows).toBe(2);
    expect(s.names).toEqual(['A', 'B']);
  });
});

// A conversation as WhatsApp Web draws it: each message row has data-id "<fromMe>_<chat>_<id>" (WhatsApp's MsgKey), the
// bubble's copyable text carries data-pre-plain-text "[<time>] <name>: ", and the text itself is in .selectable-text.
function bubble(o: { key: string; who: string; when: string; text: string; quoted?: string; forwarded?: boolean; extra?: string }) {
  const quoted = o.quoted ? `<div role="button" aria-label="Quoted message"><span class="quoted-mention">${o.quoted}</span></div>` : '';
  return `<div data-id="${o.key}" data-testid="conv-msg-${o.key}"><div class="copyable-text" data-pre-plain-text="[${o.when}] ${o.who}: ">${o.forwarded ? '<span>Forwarded</span>' : ''}${quoted}<span class="selectable-text copyable-text"><span>${o.text}</span></span>${o.extra ?? ''}</div></div>`;
}
const convo = (name: string, ...rows: string[]) => `<div id="pane-side"><div role="grid" aria-label="Chat list">${real({ name, time: '10:15', text: 'x' })}</div></div><div id="main"><header><div><span title="${name}">${name}</span></div></header><div>${rows.join('')}</div></div>`;

describe('the open conversation, in the markup WhatsApp Web draws', () => {
  beforeEach(() => {
    document.body.innerHTML = '';
    delete (window as unknown as { __dispatchWhatsAppRead?: unknown }).__dispatchWhatsAppRead;
  });

  it('reads who, when, what, and which are yours from the message key', () => {
    document.body.innerHTML = convo(
      'Ops team',
      bubble({ key: 'false_120363@g.us_3EB0A1_447@c.us', who: 'Ravi', when: '10:15 AM, 11/5/2026', text: 'KYC file is pending' }),
      bubble({ key: 'true_120363@g.us_3EB0A2', who: 'Bhargava', when: '10:20 AM, 11/5/2026', text: 'On it' }),
    );
    const o = run().open!;
    expect(o.name).toBe('Ops team');
    expect(o.messages.map((m) => [m.who, m.fromMe, m.text])).toEqual([['Ravi', false, 'KYC file is pending'], ['Bhargava', true, 'On it']]);
  });

  it('a quoted reply keeps only the reply, not the text it quotes; a forwarded label is not the message', () => {
    document.body.innerHTML = convo(
      'Ops team',
      bubble({ key: 'false_c_1', who: 'Ravi', when: '1', text: 'Yes, today', quoted: 'Can you send the file?' }),
      bubble({ key: 'false_c_2', who: 'Ravi', when: '2', text: 'the invoice', forwarded: true }),
    );
    const m = run().open!.messages;
    expect(m[0].text).toBe('Yes, today');
    expect(m[1].text).toBe('the invoice');
  });

  it('a message with no copyable text (an image with no caption) is skipped, not turned into an empty line', () => {
    document.body.innerHTML = convo('Ops team', '<div data-id="false_c_9"><img alt="photo"></div>', bubble({ key: 'false_c_1', who: 'Ravi', when: '1', text: 'hi' }));
    expect(run().open!.messages).toHaveLength(1);
  });

  it('emoji and right-to-left text come through whole', () => {
    document.body.innerHTML = convo('Ops team', bubble({ key: 'false_c_1', who: 'Ravi', when: '1', text: 'done ✅ شكرا' }));
    expect(run().open!.messages[0].text).toBe('done ✅ شكرا');
  });

  it('no conversation open means no open chat, and a header with no name means none either', () => {
    document.body.innerHTML = list(real({ name: 'A', time: '1', text: 'x' }));
    expect(run().open).toBeNull();
    document.body.innerHTML = `<div id="pane-side"></div><div id="main"><header></header></div>`;
    expect(run().open).toBeNull();
  });
});

describe('harder conversations', () => {
  beforeEach(() => {
    document.body.innerHTML = '';
    delete (window as unknown as { __dispatchWhatsAppRead?: unknown }).__dispatchWhatsAppRead;
  });

  it('a quoted reply whose own text sits outside .selectable-text still does not take the quote as the message', () => {
    // If WhatsApp drops the class from the reply text, the fallback must not return the quote plus "Forwarded" labels.
    document.body.innerHTML = `<div id="pane-side"></div><div id="main"><header><span title="Ops team">Ops team</span></header>
      <div data-id="false_c_1"><div data-pre-plain-text="[1] Ravi: "><span>Forwarded</span><div aria-label="Quoted message"><span>Can you send the file?</span></div><span>Yes, today</span></div></div></div>`;
    const t = run().open!.messages[0]?.text ?? '';
    expect(t).not.toMatch(/Can you send the file/);
    expect(t).not.toMatch(/^Forwarded/);
  });

  it('a long conversation keeps every message and their order, with the same text twice kept twice', () => {
    const rows = [];
    for (let i = 0; i < 60; i++) rows.push(bubble({ key: `false_c_${i}`, who: 'Ravi', when: `${i}`, text: i % 2 ? 'ok' : 'ok' }));
    document.body.innerHTML = convo('Ops team', ...rows);
    const m = run().open!.messages;
    expect(m).toHaveLength(60);
    expect(m.map((x) => x.when)).toEqual(Array.from({ length: 60 }, (_, i) => `${i}`));
  });

  it('a system line (a member joined, the date divider) is not a message', () => {
    document.body.innerHTML = convo('Ops team', '<div role="status"><span>Today</span></div>', '<div><span>Ravi joined using this group\'s invite link</span></div>', bubble({ key: 'false_c_1', who: 'Ravi', when: '1', text: 'hi' }));
    expect(run().open!.messages.map((x) => x.text)).toEqual(['hi']);
  });

  it('the header of a different chat than the one listed still names the open one', () => {
    document.body.innerHTML = `<div id="pane-side"><div role="grid">${real({ name: 'Mom', time: '1', text: 'x' })}</div></div><div id="main"><header><span title="Ops team">Ops team</span></header>${bubble({ key: 'false_c_1', who: 'Ravi', when: '1', text: 'hi' })}</div>`;
    expect(run().open!.name).toBe('Ops team');
  });
});

describe('what must never look like "you spoke last"', () => {
  beforeEach(() => {
    document.body.innerHTML = '';
    delete (window as unknown as { __dispatchWhatsAppRead?: unknown }).__dispatchWhatsAppRead;
  });

  it('a draft you have not sent is not a line you wrote last, even with your own ticks showing', () => {
    // WhatsApp keeps the ticks of the last SENT message in the cell; the draft text replaces the line.
    document.body.innerHTML = list(real({ name: 'Priya Nair', time: '9:02', text: 'half written', draft: true, tick: 'wds-ic-read' }));
    expect(run().chats[0]).toMatchObject({ preview: '', fromMe: false });
  });

  it('someone typing is not you speaking last either', () => {
    document.body.innerHTML = list(real({ name: 'Ops team', time: '10:15', text: '', typing: 'Ravi is typing…', tick: 'wds-ic-delivered' }));
    expect(run().chats[0]).toMatchObject({ preview: '', fromMe: false });
  });

  it('a chat with only the unread dot (no count at all) still counts as unread', () => {
    const dot = '<div aria-hidden="true" data-testid="icon-unread-indicator"></div>';
    document.body.innerHTML = list(real({ name: 'A', time: '1', text: 'x', extra: dot }));
    expect(run().chats[0].unread).toBe(1);
  });

  it('with no preview test id at all (WhatsApp renamed it) the line is still found, ticks and unread count apart', () => {
    document.body.innerHTML = `<div id="pane-side"><div role="row"><div><span title="Ops team">Ops team</span></div><span>10:15</span><div><span><span>Ravi</span><span>:&nbsp;</span></span><span>KYC pending</span></div><div aria-hidden="true"><span aria-label="3 unread messages">3</span></div></div></div>`;
    expect(run().chats[0]).toMatchObject({ name: 'Ops team', sender: 'Ravi', preview: 'KYC pending', unread: 3, shownAt: '10:15' });
  });
});

// Today's WhatsApp Web, as read from the live page (no #main, no <header>, no data-id or data-pre-plain-text): the conversation
// is found from its message box; rows are role="row" with the time as their last text; a sender button and a date separator sit
// between rows.
describe('an open chat on today\'s WhatsApp Web', () => {
  // As on the live page: the header (title and "Group info" button) is a SIBLING of the messages and the message box, not
  // inside the container that holds them.
  const live = `
    <div id="pane-side"><div role="row"><span title="Equal <> HDFC - Hyper support">Equal <> HDFC - Hyper support</span><span data-testid="chat-list-timestamp">1:55 PM</span>
      <div data-testid="chat_cell_secondary_text"><span>Simon: ok</span></div></div></div>
    <div class="app">
      <div class="header"><button aria-label="Group info Equal <> HDFC - Hyper support"></button><span>Equal <> HDFC - Hyper support</span><span>Ajay, Dhoorjati</span></div>
      <div class="convo">
        <div id="msgs">
          <div><span>10/24/2026</span></div>
          <button aria-label="Open chat details for Simon Equal"></button>
          <div role="row"><div><span>@Simon Equal RH311717 please check</span><span>Onboarding cleared</span><span>9:21 AM</span></div></div>
          <div role="row"><div><span>@Simon Equal RH231741 pls update</span><span>9:23 AM</span></div></div>
          <div><span>Today</span></div>
          <div role="row"><div><span>RH483281 documents cleared</span><span>1:19 PM</span></div></div>
        </div>
        <div contenteditable="true" role="textbox" aria-label="Type a message"></div>
      </div>
    </div>`;
  it('finds the conversation without #main, names it from the chat list, and reads each message with who, when and what', () => {
    document.body.innerHTML = live;
    const snap = run();
    expect(snap.open?.name).toBe('Equal <> HDFC - Hyper support');
    expect(snap.open?.messages.length).toBe(3);
    expect(snap.open?.messages[0]).toMatchObject({ who: 'Simon Equal', when: '9:21 AM, 10/24/2026', fromMe: false });
    expect(snap.open?.messages[0].text).toContain('please check');
    expect(snap.open?.messages[2]).toMatchObject({ when: '1:19 PM, Today' });
  });
  it('names the chat from the selected row of the list when the header is not found', () => {
    document.body.innerHTML = live.replace('<button aria-label="Group info Equal <> HDFC - Hyper support"></button><span>Equal <> HDFC - Hyper support</span>', '').replace('<div role="row"><span title="Equal', '<div role="row" aria-selected="true"><span title="Equal');
    expect(run().open?.name).toBe('Equal <> HDFC - Hyper support');
  });
  it('does not guess a name from message text: no name found, nothing is kept', () => {
    document.body.innerHTML = live.replace('<button aria-label="Group info Equal <> HDFC - Hyper support"></button><span>Equal <> HDFC - Hyper support</span>', '<span>Someone else entirely</span>');
    expect(run().open).toBeNull();
  });
  it('names a group by its name, not by the member list that sits in the header above it', () => {
    // The live header: the FIRST titled span is the member list ("Ajay, Dhoorjati, ... You"), the name is a dir="auto" span.
    document.body.innerHTML = live.replace(
      '<button aria-label="Group info Equal <> HDFC - Hyper support"></button><span>Equal <> HDFC - Hyper support</span><span>Ajay, Dhoorjati</span>',
      '<span dir="auto">Equal <> HDFC - Hyper support</span><span title="Ajay, Dhoorjati, Geetha, You">Ajay, Dhoorjati, Geetha, You</span>',
    ).replace('<div class="header">', '<header class="header">').replace('</div>\n      <div class="convo">', '</header>\n      <div class="convo">');
    expect(run().open?.name).toBe('Equal <> HDFC - Hyper support');
  });
  it('reads nothing when no chat is open (no message box)', () => {
    document.body.innerHTML = '<div id="pane-side"><div role="row"><span title="Family">Family</span></div></div>';
    expect(run().open).toBeNull();
  });
  it('does not take the chat list for the conversation', () => {
    document.body.innerHTML = '<div id="pane-side"><div role="row"><span title="Family">Family</span></div></div><div contenteditable="true" role="textbox" aria-label="Type a message"></div>';
    expect(run().open).toBeNull();
  });

describe('photos: a small preview from pixels the page already drew', () => {
  const page = (body: string) => `<div id="pane-side">${row({ name: 'Ops team', time: '10:15 AM', sender: 'Ravi', preview: 'Photo' })}</div>
    <div id="main"><header><span title="Ops team">Ops team</span></header>${body}</div>`;
  const photoMsg = (id: string, src: string, text = '', size = [640, 480]) =>
    `<div data-id="${id}"><div data-pre-plain-text="[10:15 AM, 11/5/2026] Ravi: "><img src="${src}" data-w="${size[0]}" data-h="${size[1]}">${text ? `<span class="selectable-text">${text}</span>` : ''}</div></div>`;
  const draws: { w: number; h: number; q: number }[] = [];

  beforeEach(() => {
    draws.length = 0;
    // jsdom has no canvas and does not load images: give images a size and a canvas that records what was drawn.
    Object.defineProperty(HTMLImageElement.prototype, 'naturalWidth', { configurable: true, get() { return Number(this.getAttribute('data-w') || 0); } });
    Object.defineProperty(HTMLImageElement.prototype, 'naturalHeight', { configurable: true, get() { return Number(this.getAttribute('data-h') || 0); } });
    let cw = 0;
    let ch = 0;
    HTMLCanvasElement.prototype.getContext = (() => ({ drawImage: () => {} })) as never;
    HTMLCanvasElement.prototype.toDataURL = function (_t?: string, q?: number) {
      cw = this.width;
      ch = this.height;
      draws.push({ w: cw, h: ch, q: q ?? 1 });
      return 'data:image/jpeg;base64,/9j/AAAA';
    };
  });

  it('marks a photo message, with its words, and a preview no larger than 600px on the long side', () => {
    document.body.innerHTML = page(photoMsg('false_1@g.us_A1', 'blob:https://web.whatsapp.com/abc', 'look at this'));
    const m = run().open!.messages;
    expect(m).toHaveLength(1);
    expect(m[0]).toMatchObject({ who: 'Ravi', text: 'look at this', photo: true, image: 'data:image/jpeg;base64,/9j/AAAA' });
    expect(draws[0]).toMatchObject({ w: 600, h: 450 });
  });

  it('keeps a message that is only a photo (no words)', () => {
    document.body.innerHTML = page(photoMsg('false_1@g.us_A1', 'blob:https://web.whatsapp.com/abc'));
    expect(run().open!.messages).toEqual([expect.objectContaining({ text: '', photo: true })]);
  });

  it('says photo with no image when the pixels cannot be read, so a later look tries again', () => {
    document.body.innerHTML = page(photoMsg('false_1@g.us_A1', 'blob:https://web.whatsapp.com/abc', 'x'));
    HTMLCanvasElement.prototype.toDataURL = () => {
      throw new Error('tainted');
    };
    const m = run().open!.messages[0];
    expect(m.photo).toBe(true);
    expect(m.image).toBeUndefined();
  });

  it('ignores avatars, emoji and tiny pictures, and pictures that are not the page\'s own (https:)', () => {
    document.body.innerHTML = page(
      photoMsg('false_1@g.us_A1', 'blob:https://web.whatsapp.com/a', 'small', [40, 40]) +
        photoMsg('false_1@g.us_A2', 'https://pps.whatsapp.net/v/avatar.jpg', 'remote') +
        `<div data-id="false_1@g.us_A3"><div data-pre-plain-text="[10:16 AM, 11/5/2026] Ravi: "><span data-testid="avatar"><img src="blob:x" data-w="300" data-h="300"></span><span class="selectable-text">hello</span></div></div>`,
    );
    const m = run().open!.messages;
    expect(m).toHaveLength(3);
    expect(m.every((x) => !x.photo && !x.image)).toBe(true);
  });

  it('sends at most 12 previews in one look (the newest), so a snapshot stays small', () => {
    let body = '';
    for (let i = 0; i < 20; i++) body += photoMsg(`false_1@g.us_P${i}`, `blob:https://web.whatsapp.com/${i}`, `p${i}`);
    document.body.innerHTML = page(body);
    const m = run().open!.messages;
    expect(m).toHaveLength(20);
    expect(m.filter((x) => x.image)).toHaveLength(12);
    expect(m[19].image).toBeTruthy();
    expect(m[0].image).toBeUndefined();
    expect(m[0].photo).toBe(true);
  });

  it('leaves the page as it found it', () => {
    document.body.innerHTML = page(photoMsg('false_1@g.us_A1', 'blob:https://web.whatsapp.com/abc', 'x'));
    const before = document.body.innerHTML;
    run();
    expect(document.body.innerHTML).toBe(before);
    expect(document.querySelectorAll('canvas')).toHaveLength(0);
  });
});
});

describe('WhatsApp\'s "Loading..." placeholder is not a message', () => {
  const page = (body: string) => `<div id="pane-side">${row({ name: 'Ops team', time: '10:15 AM', sender: 'Ravi', preview: 'ok' })}</div>
    <div id="main"><header><span title="Ops team">Ops team</span></header>${body}</div>`;
  it('is skipped, and the real messages around it are kept', () => {
    document.body.innerHTML = page(
      message({ id: 'false_1@g.us_A1', who: 'Ravi', when: '10:15 AM, 11/5/2026', text: 'before' }) +
        message({ id: 'false_1@g.us_A2', who: 'Ravi', when: '10:16 AM, 11/5/2026', text: 'Loading...' }) +
        message({ id: 'false_1@g.us_A3', who: 'Ravi', when: '10:17 AM, 11/5/2026', text: 'Loading…' }) +
        message({ id: 'false_1@g.us_A4', who: 'Ravi', when: '10:18 AM, 11/5/2026', text: 'after' }),
    );
    expect(run().open!.messages.map((m) => m.text)).toEqual(['before', 'after']);
  });
  it('a message that merely starts with the word is still a message', () => {
    document.body.innerHTML = page(message({ id: 'false_1@g.us_A1', who: 'Ravi', when: '10:15 AM, 11/5/2026', text: 'Loading the file now' }));
    expect(run().open!.messages.map((m) => m.text)).toEqual(['Loading the file now']);
  });

describe('replies and files, built from the structure of the live page (19 Nov 2026)', () => {
  const page = (body: string) => `<div id="pane-side">${row({ name: 'Ops team', time: '10:15 AM', sender: 'Ravi', preview: 'ok' })}</div>
    <div id="main"><header><span title="Ops team">Ops team</span></header>${body}</div>`;
  // A reply: the author button, then the quoted message (its own selectable text FIRST), then the sender's words.
  const reply = (id: string, who: string, when: string, quoted: string, words: string) =>
    `<div data-id="${id}"><div data-testid="msg-container"><span role="button" data-testid="author">${who}</span>
      <div data-pre-plain-text="[${when}] ${who}: ">
        <div data-testid="quoted-message"><span class="selectable-text">${quoted}</span></div>
        <span data-testid="selectable-text" class="selectable-text">${words}</span>
      </div></div></div>`;
  const file = (id: string, who: string, when: string, name: string, caption = '') =>
    `<div data-id="${id}"><div data-testid="msg-container"><div data-pre-plain-text="[${when}] ${who}: ">
        <div role="button" data-testid="document-thumb"><div data-testid="document-thumb-details"><span>PDF</span></div></div>
        <span data-testid="document-caption" class="selectable-text"><span>${name}</span></span>
        ${caption ? `<span class="selectable-text">${caption}</span>` : ''}
      </div></div></div>`;

  it('a reply is what the sender wrote, not the message they quoted (it was posted as the sender saying the quote)', () => {
    document.body.innerHTML = page(reply('false_1@g.us_R1', 'Nat', '9:16 AM, 11/20/2026', 'https://neo.work/', 'Sure, will check this'));
    const m = run().open!.messages;
    expect(m).toHaveLength(1);
    expect(m[0]).toMatchObject({ who: 'Nat', text: 'Sure, will check this', quote: 'https://neo.work/' });
    expect(m[0].text).not.toContain('neo.work');
  });

  it('a reply that quotes a photo, and a reply whose quote is also a reply, still give only the sender\'s words', () => {
    document.body.innerHTML = page(
      `<div data-id="false_1@g.us_R2"><div data-pre-plain-text="[10:30 AM, 11/19/2026] Nat: ">
        <div aria-label="Quoted message"><span class="selectable-text">Photo</span></div>
        <span class="selectable-text">Itla responded</span></div></div>`,
    );
    expect(run().open!.messages.map((x) => x.text)).toEqual(['Itla responded']);
  });

  it('an ordinary message still reads as before', () => {
    document.body.innerHTML = page(message({ id: 'false_1@g.us_A1', who: 'Ravi', when: '10:15 AM, 11/5/2026', text: 'KYC pending' }));
    expect(run().open!.messages.map((x) => x.text)).toEqual(['KYC pending']);
  });

  it('a file is kept by its name, so a message that is only a file is not lost', () => {
    document.body.innerHTML = page(file('true_1@g.us_F1', 'You', '6:53 PM, 11/19/2026', 'PavanBandi_Resume_15Y_M1.pdf'));
    const m = run().open!.messages;
    expect(m).toHaveLength(1);
    expect(m[0]).toMatchObject({ fromMe: true, text: 'File: PavanBandi_Resume_15Y_M1.pdf' });
  });

  it('a file with words under it keeps both, the file first', () => {
    document.body.innerHTML = page(file('false_1@g.us_F2', 'Ravi', '6:54 PM, 11/19/2026', 'Plan.pdf', 'here is the plan'));
    expect(run().open!.messages[0].text).toBe('File: Plan.pdf\nhere is the plan');
  });

  it('a reply to a file is the sender\'s words, not the file\'s name', () => {
    document.body.innerHTML = page(reply('false_1@g.us_R3', 'Nat', '7:00 PM, 11/19/2026', 'Plan.pdf', 'Got it, thanks'));
    expect(run().open!.messages.map((x) => x.text)).toEqual(['Got it, thanks']);
  });
});
});

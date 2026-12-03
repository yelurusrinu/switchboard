/**
 * @vitest-environment jsdom
 */
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, cleanup, render, screen, waitFor, fireEvent, within } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import * as React from 'react';
import { InboxPage, InboxRail, SourceCard, parseConversation, snoozeOptions, type InboxFilter } from './Inbox';
import { handoverBrief, rankExperts } from './Handover';
import { setInboxSimple } from '../lib/inboxSimple';
import type { SessionSummary } from '../lib/api';
import type { InboxItem } from '../lib/api';

// The rich editor (TipTap/ProseMirror) cannot be typed into in jsdom; a box
// that holds HTML stands in for it, so these tests cover what the composer
// does with the HTML (its text part, what is sent). The editor itself is
// checked in the browser.
vi.mock('@equal-work/ui', async (orig) => {
  const mod = await orig<typeof import('@equal-work/ui')>();
  const toHtml = (t: string) => (t ? t.split(/\n{2,}/).map((p) => `<p>${p.replace(/\n/g, '<br>')}</p>`).join('') : '');
  const toText = (h: string) => h.replace(/<\/p><p>/g, '\n\n').replace(/<br>/g, '\n').replace(/<[^>]+>/g, '');
  return {
    ...mod,
    // Like the real one: a box, and the toolbar's right end (where the AI write button sits) beside it.
    RichTextEditor: ({ value, onChange, placeholder, toolbarEnd }: { value: string; onChange: (h: string) => void; placeholder?: string; toolbarEnd?: React.ReactNode }) =>
      React.createElement(
        React.Fragment,
        null,
        toolbarEnd ? React.createElement('div', { 'data-testid': 'editor-toolbar-end' }, toolbarEnd) : null,
        React.createElement('textarea', { 'data-rich': '', value: toText(value), placeholder, onChange: (e: React.ChangeEvent<HTMLTextAreaElement>) => onChange(toHtml(e.target.value)) }),
      ),
  };
});
const editorIn = (label: string) => screen.getByLabelText(label).querySelector('textarea[data-rich]') as HTMLTextAreaElement;
const findEditorIn = async (label: string) => {
  await screen.findByLabelText(label);
  return editorIn(label);
};

const now = new Date().toISOString();
const items: InboxItem[] = [
  {
    id: 'gmail-thread-a', source: 'gmail', title: 'Contract renewal', summary: 'Can you sign by Friday?', sender: 'Jane Doe',
    priority: 'medium', status: 'pending', read: false, sourceTime: now, externalUrl: 'https://mail.google.com/x',
    fullContent: '--- Mon, 28 Sep 2026 10:00:00 +0530 ---\nFrom: Jane Doe <jane@acme.com>\nTo: me@x.com\n\nCan you sign by Friday?',
  },
  {
    id: 'slack-dm-D1', source: 'slack', title: 'deploy ok?', summary: 'deploy ok?', sender: 'Jay', channel: 'Direct message',
    priority: 'medium', status: 'pending', read: true, sourceTime: now, fullContent: '[28 Sep 10:00] Jay: deploy ok?',
  },
];
afterEach(() => vi.unstubAllGlobals());
// These cover the reader; the day's brief (which opens in the reading pane
// once a day) is tested on its own in InboxBrief.test.tsx.
beforeEach(() => (localStorage.setItem('dispatch.inbox-simple', 'off'), localStorage.setItem('dispatch.digest.seen', new Date().toDateString()), sessionStorage.setItem('dispatch.brief-closed', '1')));

function mount(list = items) {
  const calls: { url: string; method: string; body?: string }[] = [];
  vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
    calls.push({ url, method: init?.method ?? 'GET', body: init?.body as string });
    if (url.endsWith('/inbox')) {
      return new Response(JSON.stringify({ available: true, durable: true, items: list, sources: [
        { source: 'gmail', connected: true, hasCredentials: true, syncing: false, account: 'me@x.com' },
        { source: 'slack', connected: true, hasCredentials: true, syncing: false, account: 'Acme' },
      ] }), { status: 200 });
    }
    if (url.includes('/task')) return new Response(JSON.stringify({ task: { id: 't1', title: 'Reply to Jane Doe: Contract renewal' }, item: { ...list[0], taskId: 't1' } }), { status: 201 });
    return new Response(JSON.stringify({ ...list[0] }), { status: 200 });
  }));
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(
    <QueryClientProvider client={client}>
      <InboxPage filter={{ view: 'waiting' }} onOpenSession={() => {}} onStartSession={async () => 's1'} />
    </QueryClientProvider>,
  );
  return calls;
}

describe('Inbox page', () => {
  it('lists what is waiting, shows the thread, and acts from the keyboard', async () => {
    const calls = mount();
    expect(await screen.findAllByTestId('inbox-row')).toHaveLength(2);
    // The first is open in the reader, split into messages.
    expect((await screen.findByTestId('inbox-reader')).textContent).toContain('Can you sign by Friday?');

    // t makes a task; e marks done (and moves on).
    fireEvent.keyDown(window, { key: 't' });
    await waitFor(() => expect(calls.some((c) => c.url.includes('/inbox/items/gmail-thread-a/task') && c.method === 'POST')).toBe(true));
    fireEvent.keyDown(window, { key: 'e' });
    await waitFor(() =>
      expect(calls.some((c) => c.method === 'PATCH' && c.url.includes('gmail-thread-a') && c.body?.includes('"status":"done"'))).toBe(true),
    );
  });

  it('shows a reply sent by the assistant in the open thread and reads it again', async () => {
    const calls = mount();
    const reader = await screen.findByTestId('inbox-reader');
    await waitFor(() => expect(reader.textContent).toContain('Can you sign by Friday?'));
    const { INBOX_SENT_EVENT } = await import('./Inbox');
    const before = calls.filter((c) => c.url.includes('/inbox/items/gmail-thread-a/full')).length;
    vi.useFakeTimers({ shouldAdvanceTime: true });
    window.dispatchEvent(new CustomEvent(INBOX_SENT_EVENT, { detail: { id: 'gmail-thread-a', text: 'Signed and sent back.' } }));
    await waitFor(() => expect(screen.getByTestId('inbox-reader').textContent).toContain('Signed and sent back.'));
    await vi.advanceTimersByTimeAsync(1600);
    vi.useRealTimers();
    await waitFor(() => expect(calls.filter((c) => c.url.includes('/inbox/items/gmail-thread-a/full')).length).toBeGreaterThan(before));
  });

  it('asks to connect when nothing is connected', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => new Response(JSON.stringify({ available: true, items: [], sources: [
      { source: 'gmail', connected: false, hasCredentials: false, syncing: false },
      { source: 'slack', connected: false, hasCredentials: true, syncing: false },
    ] }), { status: 200 })));
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(<QueryClientProvider client={client}><InboxPage filter={{ view: 'waiting' }} onOpenSession={() => {}} onStartSession={async () => ''} /></QueryClientProvider>);
    expect(await screen.findByTestId('inbox-connect')).toBeTruthy();
    expect(screen.getByRole('button', { name: 'Set up' })).toBeTruthy();
    expect(screen.getByRole('button', { name: 'Connect Slack' })).toBeTruthy();
  });
});

describe('Inbox logic', () => {
  it('parses the stored conversations back into messages', () => {
    expect(parseConversation(items[0])[0]).toMatchObject({ who: 'Jane Doe', body: 'Can you sign by Friday?' });
    expect(parseConversation(items[1])[0]).toMatchObject({ who: 'Jay', body: 'deploy ok?' });
  });
  it('puts the conversation and link in the hand-over brief', () => {
    const p = handoverBrief(items[0]);
    expect(p).toContain('handing you an email from Jane Doe');
    expect(p).toContain('https://mail.google.com/x');
    expect(p).toContain('Can you sign by Friday?');
    expect(p.trimEnd().endsWith('Please:')).toBe(true);
  });
  it('suggests the expert already on it, then one in a project the item mentions, then running ones', () => {
    const base = { state: 'IDLE', updatedAt: now } as unknown as SessionSummary;
    const sessions = [
      { ...base, sessionId: 'old', title: 'Old', project: 'misc' },
      { ...base, sessionId: 'run', title: 'Busy', project: 'other', state: 'RUNNING' },
      { ...base, sessionId: 'acme', title: 'Acme work', project: 'acme' },
      { ...base, sessionId: 'term', title: 'Shell', runtime: 'terminal' },
      { ...base, sessionId: 'arch', title: 'Gone', archived: true },
    ] as SessionSummary[];
    const ranked = rankExperts(sessions, items[0], '');
    expect(ranked.map((r) => r.session.sessionId)).toEqual(['acme', 'run', 'old']);
    expect(ranked[0].reason).toBe('Works in acme');
    expect(rankExperts(sessions, { ...items[0], sessionId: 'old' }, '')[0]).toMatchObject({ reason: 'Already on this' });
    expect(rankExperts(sessions, items[0], 'busy').map((r) => r.session.sessionId)).toEqual(['run']);
  });
  it('offers snooze times in the future, next week on a Monday', () => {
    const opts = snoozeOptions(new Date('2026-09-28T10:00:00'));
    expect(opts.every((o) => o.at.getTime() > new Date('2026-09-28T10:00:00').getTime())).toBe(true);
    expect(opts.find((o) => o.label === 'Next week')?.at.getDay()).toBe(1);
  });
});

describe('Inbox rail and folders', () => {
  it('lists only connected connectors, each with its folders', async () => {
    const { InboxRail } = await import('./Inbox');
    vi.stubGlobal('fetch', vi.fn(async () => new Response(JSON.stringify({ available: true, items: [
      { ...items[0], folder: 'Inbox' },
      { ...items[1], folder: 'Direct messages' },
      { ...items[1], id: 'slack-9-CW', folder: '#support', read: false },
    ], sources: [
      { source: 'gmail', connected: false, hasCredentials: true, syncing: false },
      { source: 'slack', connected: true, hasCredentials: true, syncing: false, settings: { channels: ['CW'], names: { CW: 'support' } } },
    ] }), { status: 200 })));
    const onFilter = vi.fn();
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(<QueryClientProvider client={client}><InboxRail filter={{ view: 'waiting' }} onFilter={onFilter} onManage={() => {}} /></QueryClientProvider>);
    const folders = await screen.findByTestId('folders-slack');
    expect(folders.textContent).toContain('Direct messages');
    expect(folders.textContent).toContain('Mentions');
    expect(folders.textContent).toContain('#support');
    expect(screen.queryByText('Gmail')).toBeNull();
    fireEvent.click(screen.getByText('#support'));
    expect(onFilter).toHaveBeenCalledWith(expect.objectContaining({ source: 'slack', folder: '#support' }));
    expect(screen.getByTestId('manage-connectors').textContent).toContain('Manage connectors');
  });

  it('falls back to sensible folders for items synced before folders existed', async () => {
    const { folderOf, senderAddress } = await import('./Inbox');
    expect(folderOf({ ...items[0], folder: undefined })).toBe('Inbox');
    expect(folderOf({ ...items[1], folder: undefined })).toBe('Direct messages');
    expect(senderAddress(items[0])).toBe('jane@acme.com');
  });

  it('shows starred labels beside Inbox, above More folders, and stars from More folders', async () => {
    const { InboxRail } = await import('./Inbox');
    const posted: { url: string; body: unknown }[] = [];
    vi.stubGlobal(
      'fetch',
      vi.fn(async (url: string, init?: RequestInit) => {
        if (url.includes('/pinned')) return (posted.push({ url, body: JSON.parse(String(init?.body)) }), new Response('{}', { status: 200 }));
        if (url.includes('/counts')) return new Response(JSON.stringify({ counts: { Label_7: { total: 40, unread: 3 } } }), { status: 200 });
        if (url.includes('/folders')) return new Response(JSON.stringify({ folders: [{ id: 'Label_7', name: '1. HDFC' }, { id: 'Label_9', name: 'Receipts' }] }), { status: 200 });
        return new Response(JSON.stringify({ available: true, items: [{ ...items[0], folder: 'Inbox' }], sources: [
          { source: 'gmail', connected: true, hasCredentials: true, syncing: false, account: 'me@x.in', settings: { labels: ['INBOX'], pinned: ['Label_7'], names: { Label_7: '1. HDFC' } } },
        ] }), { status: 200 });
      }),
    );
    const onFilter = vi.fn();
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(<QueryClientProvider client={client}><InboxRail filter={{ view: 'waiting' }} onFilter={onFilter} onManage={() => {}} /></QueryClientProvider>);
    const pinned = await screen.findByTestId('pinned-Label_7');
    // Its count, from the label (unread first).
    await waitFor(() => expect(pinned.textContent).toContain('3'));
    const inbox = screen.getByTestId('folders-gmail').textContent ?? '';
    expect(inbox.indexOf('Inbox')).toBeLessThan(inbox.indexOf('1. HDFC'));
    // Order in the rail: Inbox, the starred label, then More folders.
    const more = screen.getByTestId('more-folders-gmail');
    expect(pinned.compareDocumentPosition(more) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    fireEvent.click(pinned);
    expect(onFilter).toHaveBeenCalledWith(expect.objectContaining({ source: 'gmail', mailbox: { conn: 'gmail', id: 'Label_7', name: '1. HDFC' } }));
    // Star another one from More folders.
    fireEvent.click(screen.getByText('More folders'));
    fireEvent.click(await screen.findByTestId('star-folder-Label_9'));
    await waitFor(() => expect(posted[0]).toEqual({ url: expect.stringContaining('/inbox/sources/gmail/pinned'), body: { id: 'Label_9', name: 'Receipts', pin: true } }));
    expect(screen.getByTestId('star-folder-Label_7').getAttribute('aria-pressed')).toBe('true');
  });
});

describe('Reader', () => {
  it('a folded message previews its first line with words, not a rule of underscores', async () => {
    const long: InboxItem = {
      ...items[1],
      fullContent: ['[1] Jay: ________________________________\nPlease review the deck', '[2] You: two', '[3] Jay: three', '[4] Jay: four', '[5] Jay: five', '[6] Jay: six'].join('\n\n'),
    };
    mount([long]);
    await screen.findByTestId('inbox-thread');
    fireEvent.click(screen.getByRole('button', { name: 'Expand all' }));
    fireEvent.click(screen.getByRole('button', { name: 'Collapse all' }));
    const first = screen.getAllByTestId('thread-message')[0];
    expect(first.textContent).toContain('Please review the deck');
    expect(first.textContent).not.toContain('____');
  });

  it('collapses older messages and answers Slack from the pane', async () => {
    const long: InboxItem = {
      ...items[1],
      fullContent: ['[1] Jay: one', '[2] You: two', '[3] Jay: three', '[4] Jay: four', '[5] Jay: five', '[6] Jay: six'].join('\n\n'),
    };
    const calls = mount([long]);
    const thread = await screen.findByTestId('inbox-thread');
    // First and last three shown, the middle folded; only the newest open.
    expect(thread.textContent).toContain('2 earlier messages');
    const open = screen.getAllByTestId('thread-message').filter((el) => el.dataset.open === 'true');
    expect(open).toHaveLength(1);
    fireEvent.click(screen.getByRole('button', { name: 'Expand all' }));
    expect(screen.getAllByTestId('thread-message').filter((el) => el.dataset.open === 'true')).toHaveLength(6);

    fireEvent.change(screen.getByLabelText('Reply in Slack'), { target: { value: 'Shipping at 4' } });
    fireEvent.keyDown(screen.getByLabelText('Reply in Slack'), { key: 'Enter' });
    await waitFor(() => expect(calls.some((c) => c.url.endsWith('/inbox/items/slack-dm-D1/reply') && c.body?.includes('Shipping at 4'))).toBe(true));
    fireEvent.click(screen.getByRole('button', { name: 'React eyes' }));
    await waitFor(() => expect(calls.some((c) => c.url.endsWith('/react') && c.body?.includes('"eyes"'))).toBe(true));
  });
});

describe('HtmlMessage', () => {
  it('renders the sender HTML sandboxed, without scripts or remote images until asked', async () => {
    const { HtmlMessage, htmlToText } = await import('./Inbox');
    render(<HtmlMessage html={'<p>Hi</p><script>alert(1)</script><img src="https://t.example/pixel.gif"><table><tr><td>RH1</td></tr></table>'} />);
    const frame = screen.getByTitle('Message') as HTMLIFrameElement;
    const doc = frame.getAttribute('srcdoc') ?? '';
    expect(frame.getAttribute('sandbox')).not.toContain('allow-scripts');
    expect(doc).not.toContain('<script');
    expect(doc).toContain('data-blocked-src=');
    expect(doc).toContain('<table>');
    fireEvent.click(screen.getByRole('button', { name: /Load images/ }));
    expect((screen.getByTitle('Message') as HTMLIFrameElement).getAttribute('srcdoc')).toContain('src="https://t.example/pixel.gif"');
    expect(htmlToText('<p>One</p><p>Two</p>')).toContain('One\nTwo');
  });
});

describe('Slack reader', () => {
  it('reads the conversation live with images, and shows a sent reply at once', async () => {
    const calls: { url: string; method: string; body?: string }[] = [];
    vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
      calls.push({ url, method: init?.method ?? 'GET', body: init?.body as string });
      if (url.endsWith('/inbox')) {
        return new Response(JSON.stringify({ available: true, items: [items[1]], sources: [{ source: 'slack', connected: true, hasCredentials: true, syncing: false }] }), { status: 200 });
      }
      if (url.includes('/full')) {
        return new Response(JSON.stringify({ slack: [
          { ts: '1.0', user: 'UJ', who: 'Jay', mine: false, text: 'see this', time: now, files: [{ id: 'F1', name: 'shot.png', mimetype: 'image/png', url: 'https://files.slack.com/shot.png', thumb: 'https://files.slack.com/shot_720.png' }] },
        ] }), { status: 200 });
      }
      return new Response(JSON.stringify({ sent: true }), { status: 200 });
    }));
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(<QueryClientProvider client={client}><InboxPage filter={{ view: 'waiting' }} onOpenSession={() => {}} onStartSession={async () => ''} /></QueryClientProvider>);
    const img = (await screen.findByAltText('shot.png')) as HTMLImageElement;
    expect(img.src).toContain('/api/v1/inbox/slack-file?url=' + encodeURIComponent('https://files.slack.com/shot_720.png'));
    fireEvent.change(screen.getByLabelText('Reply in Slack'), { target: { value: 'On it' } });
    fireEvent.keyDown(screen.getByLabelText('Reply in Slack'), { key: 'Enter' });
    // In the history straight away, as yours, and the box is cleared.
    await waitFor(() => expect(screen.getByTestId('inbox-thread').textContent).toContain('On it'));
    expect((screen.getByLabelText('Reply in Slack') as HTMLTextAreaElement).value).toBe('');
  });
});

describe('Slack reader: Slack\'s own marks', () => {
  // The message that was reported: Slack's *bold* showed as stray asterisks, between plain lines and • bullets.
  const RCA = [
    '*@here ,* please find the Home Credit RCA below.',
    '*RCA: Home Credit FI notification delay (7 Nov 2026)*',
    '',
    '*Root cause*',
    '• Capacity was provisioned at ~550/min, about 1.5x the previous rate.',
    '• Run `ls *.txt` and see _this_ and ~that~.',
  ].join('\n');

  it('draws bold, italic, strike and code instead of showing the marks, and keeps lines, bullets and "~550"', async () => {
    vi.stubGlobal('fetch', vi.fn(async (url: string) => {
      if (url.endsWith('/inbox')) {
        return new Response(JSON.stringify({ available: true, items: [{ ...items[1], summary: RCA, title: '@here , please find the Home Credit RCA below.' }], sources: [{ source: 'slack', connected: true, hasCredentials: true, syncing: false }] }), { status: 200 });
      }
      if (url.includes('/full')) return new Response(JSON.stringify({ slack: [{ ts: '1.0', user: 'UI', who: 'Isha', mine: false, text: RCA, time: now }] }), { status: 200 });
      return new Response(JSON.stringify({}), { status: 200 });
    }));
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(<QueryClientProvider client={client}><InboxPage filter={{ view: 'waiting' }} onOpenSession={() => {}} onStartSession={async () => ''} /></QueryClientProvider>);
    const thread = await screen.findByTestId('inbox-thread');
    await waitFor(() => expect(within(thread).getAllByText('@here ,').length).toBeGreaterThan(0));
    const bold = [...thread.querySelectorAll('strong')].map((e) => e.textContent);
    expect(bold).toEqual(['@here ,', 'RCA: Home Credit FI notification delay (7 Nov 2026)', 'Root cause']);
    expect([...thread.querySelectorAll('em')].map((e) => e.textContent)).toEqual(['this']);
    expect([...thread.querySelectorAll('s')].map((e) => e.textContent)).toEqual(['that']);
    expect([...thread.querySelectorAll('code')].map((e) => e.textContent)).toEqual(['ls *.txt']);
    // What is left as written: the bullets, the line breaks, and the approximation.
    const text = thread.textContent ?? '';
    expect(text).toContain('• Capacity was provisioned at ~550/min, about 1.5x the previous rate.');
    expect(text).not.toContain('*@here');
    expect(text).not.toContain('RCA: Home Credit FI notification delay (7 Nov 2026)*');
    // The list row's one-line preview shows words, not marks.
    const row = screen.getAllByTestId('inbox-row').find((r) => r.textContent?.includes('Home Credit RCA'))!;
    expect(row.textContent).toContain('@here , please find the Home Credit RCA below.');
    // The bold marks are gone from the preview (the only * left is the one inside the `ls *.txt` code sample).
    expect(row.textContent).not.toContain('*@here');
    expect(row.textContent).not.toContain('*RCA');
    expect(row.textContent).not.toContain('*Root cause*');
  });
});

describe('Slack composer: format, emoji, files', () => {
  it('formats the selection, completes :emoji, and sends a file with the text', async () => {
    const calls: { url: string; method: string; body?: string }[] = [];
    vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
      calls.push({ url, method: init?.method ?? 'GET', body: init?.body as string });
      if (url.endsWith('/inbox')) return new Response(JSON.stringify({ available: true, items: [items[1]], sources: [{ source: 'slack', connected: true, hasCredentials: true, syncing: false }] }), { status: 200 });
      if (url.includes('/full')) return new Response(JSON.stringify({ slack: [{ ts: '1.0', user: 'UJ', who: 'Jay', mine: false, text: 'ship?', time: now }] }), { status: 200 });
      if (url.includes('/slack/people')) return new Response(JSON.stringify({ people: [], channels: [], emoji: {} }), { status: 200 });
      return new Response(JSON.stringify({ sent: true }), { status: 200 });
    }));
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(<QueryClientProvider client={client}><InboxPage filter={{ view: 'waiting' }} onOpenSession={() => {}} onStartSession={async () => ''} /></QueryClientProvider>);
    const box = (await screen.findByLabelText('Reply in Slack')) as HTMLTextAreaElement;
    fireEvent.change(box, { target: { value: 'ship it now' } });
    box.setSelectionRange(5, 7);
    fireEvent.click(within(screen.getByTestId('slack-format')).getByLabelText('Bold (⌘B)'));
    expect(box.value).toBe('ship *it* now');
    // :thu → suggestions; Enter picks the first.
    fireEvent.change(box, { target: { value: 'done :thumbsu', selectionStart: 13 } });
    box.setSelectionRange(13, 13);
    fireEvent.select(box);
    const list = await screen.findByTestId('emoji-options');
    expect(list.textContent).toContain(':thumbsup:');
    fireEvent.keyDown(box, { key: 'Enter' });
    expect(box.value).toBe('done :thumbsup: ');
    // A file, then send.
    const input = screen.getByLabelText('Choose files') as HTMLInputElement;
    fireEvent.change(input, { target: { files: [new File(['hello'], 'notes.txt', { type: 'text/plain' })] } });
    await screen.findByTestId('slack-file');
    fireEvent.keyDown(box, { key: 'Enter' });
    await waitFor(() => {
      const sent = calls.find((c) => c.url.endsWith('/reply'));
      expect(sent && JSON.parse(sent.body!)).toEqual({ text: 'done :thumbsup:', files: [{ name: 'notes.txt', mimetype: 'text/plain', data: btoa('hello') }], undo: true });
    });
  });
});

describe('Undo on a chat reply', () => {
  // Only email held its reply for Undo. A Slack reply went out at once; now it waits like an email does, and Undo brings the words back.
  it('holds a Slack reply, shows Undo, and puts the words back when undone', async () => {
    const { OutboxNoteBar } = await import('./OutboxNote');
    const { dismissOutbox } = await import('../lib/outbox');
    dismissOutbox();
    const calls: { url: string; method: string; body?: string }[] = [];
    vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
      calls.push({ url, method: init?.method ?? 'GET', body: init?.body as string });
      if (url.endsWith('/inbox')) return new Response(JSON.stringify({ available: true, items: [items[1]], sources: [{ source: 'slack', connected: true, hasCredentials: true, syncing: false }] }), { status: 200 });
      if (url.includes('/full')) return new Response(JSON.stringify({ slack: [{ ts: '1.0', user: 'UJ', who: 'Jay', mine: false, text: 'ship?', time: now }] }), { status: 200 });
      if (url.includes('/slack/people')) return new Response(JSON.stringify({ people: [], channels: [], emoji: {} }), { status: 200 });
      if (url.endsWith('/reply')) return new Response(JSON.stringify({ outbox: 'out_1', undoSeconds: 10 }), { status: 202 });
      return new Response(JSON.stringify({ status: 'cancelled' }), { status: 200 });
    }));
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(<QueryClientProvider client={client}><OutboxNoteBar /><InboxPage filter={{ view: 'waiting' }} onOpenSession={() => {}} onStartSession={async () => ''} /></QueryClientProvider>);
    const box = (await screen.findByLabelText('Reply in Slack')) as HTMLTextAreaElement;
    fireEvent.change(box, { target: { value: 'on it' } });
    fireEvent.keyDown(box, { key: 'Enter' });
    await waitFor(() => expect(JSON.parse(calls.find((c) => c.url.endsWith('/reply'))!.body!).undo).toBe(true));
    // The note with Undo is up, and the box is empty while it waits.
    const undo = await screen.findByTestId('outbox-undo');
    expect(box.value).toBe('');
    fireEvent.click(undo);
    await waitFor(() => expect(calls.some((c) => c.method === 'DELETE' && c.url.endsWith('/outbox/out_1'))).toBe(true));
    await waitFor(() => expect((screen.getByLabelText('Reply in Slack') as HTMLTextAreaElement).value).toBe('on it'));
  });
});

describe('Email composer: formatting and files', () => {
  it('sends the HTML when there is formatting, the text always, and attached files', async () => {
    const calls: { url: string; body?: string }[] = [];
    vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
      calls.push({ url, body: init?.body as string });
      if (url.endsWith('/inbox')) return new Response(JSON.stringify({ available: true, durable: true, items: [items[0]], sources: [{ source: 'gmail', connected: true, hasCredentials: true, syncing: false }] }), { status: 200 });
      if (url.includes('/reply-to')) return new Response(JSON.stringify({ to: ['Jane <jane@acme.com>'], cc: [] }), { status: 200 });
      if (url.includes('/full')) return new Response(JSON.stringify({ messages: [{ id: 'm1', from: 'Jane <jane@acme.com>', date: now, text: 'Sign?', sent: false }] }), { status: 200 });
      return new Response(JSON.stringify({ sent: true }), { status: 200 });
    }));
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(<QueryClientProvider client={client}><InboxPage filter={{ view: 'waiting' }} onOpenSession={() => {}} onStartSession={async () => ''} /></QueryClientProvider>);
    fireEvent.click(await screen.findByRole('button', { name: /^Reply/ }));
    const box = await findEditorIn('Reply');
    // The stand-in editor turns text into <p>; a **bold** needs real HTML, so set it directly.
    fireEvent.change(box, { target: { value: 'Signed' } });
    fireEvent.change(screen.getByLabelText('Attach files', { selector: 'input' }), { target: { files: [new File(['%PDF'], 'contract.pdf', { type: 'application/pdf' })] } });
    await screen.findByTestId('mail-file');
    fireEvent.click(screen.getByTestId('compose-send'));
    await waitFor(() => {
      const sent = calls.find((c) => c.url.endsWith('/reply'));
      const b = sent && JSON.parse(sent.body!);
      expect(b?.text).toBe('Signed');
      // Plain paragraphs: no HTML sent (the text says it all).
      expect(b?.html).toBeUndefined();
      expect(b?.files).toEqual([{ name: 'contract.pdf', mimetype: 'application/pdf', data: btoa('%PDF') }]);
    });
  });
});

describe('Hand over to an expert', () => {
  const session = { sessionId: 's-acme', title: 'Acme contracts', project: 'acme', state: 'RUNNING', updatedAt: now, workingDir: '/w/acme' };
  function mountHandover(list: InboxItem[]) {
    const calls: { url: string; method: string; body?: string }[] = [];
    vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
      calls.push({ url, method: init?.method ?? 'GET', body: init?.body as string });
      if (url.endsWith('/inbox')) return new Response(JSON.stringify({ available: true, durable: true, items: list, sources: [{ source: 'gmail', connected: true, hasCredentials: true, syncing: false }] }), { status: 200 });
      if (url.includes('/sessions?') || url.endsWith('/sessions')) return new Response(JSON.stringify({ items: [session], total: 1 }), { status: 200 });
      return new Response(JSON.stringify({ ...list[0] }), { status: 200 });
    }));
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(<QueryClientProvider client={client}><InboxPage filter={{ view: 'waiting' }} onOpenSession={() => {}} onStartSession={async () => 'new'} /></QueryClientProvider>);
    return calls;
  }

  it('hands to an existing session: suggests it, sends the brief, links the item', async () => {
    const calls = mountHandover([items[0]]);
    fireEvent.click(await screen.findByRole('button', { name: /^Agent/ }));
    // The item mentions acme, so the acme session is suggested and preselected.
    await waitFor(() => expect(screen.getByTestId('handover-existing').getAttribute('aria-checked')).toBe('true'));
    const option = await screen.findByRole('option', { name: /Acme contracts/ });
    expect(option.getAttribute('aria-selected')).toBe('true');
    expect(option.textContent).toContain('Works in acme');
    expect(screen.getByText(/is working; this waits in its queue/)).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: 'Hand over' }));
    await waitFor(() => expect(calls.some((c) => c.method === 'POST' && c.url.includes('/sessions/s-acme/message') && c.body?.includes('Can you sign by Friday?'))).toBe(true));
    await waitFor(() => expect(calls.some((c) => c.url.includes('/inbox/items/gmail-thread-a') && c.body?.includes('s-acme'))).toBe(true));
  });

  // The floating pet runs actions in the main window with no card form: it has to pick the target
  // itself (an agent it named, else a new one). This was "Pick who takes it first." and did nothing.
  it('the pet\'s hand over works without the picker: an agent it names, else a new one', async () => {
    const { activeAssistantProvider } = await import('../lib/assistant');
    const calls = mountHandover([items[0]]);
    await screen.findByTestId('inbox-list').catch(() => undefined);
    const handover = async () => (await waitFor(() => { const a = activeAssistantProvider()?.actions.find((x) => x.type === 'inbox.handover'); if (!a) throw new Error('no action'); return a; }));
    const act = await handover();
    await act.run({ id: items[0].id, instruction: 'Remove his AWS access, read-only first.', sessionId: 's-acme' });
    await waitFor(() => expect(calls.some((c) => c.method === 'POST' && c.url.includes('/sessions/s-acme/message') && c.body?.includes('Remove his AWS access'))).toBe(true));
    // And it is noted for the pet's Sent tab, against the session it went to.
    await waitFor(() => expect(calls.some((c) => c.method === 'POST' && c.url.endsWith('/pet/sent') && c.body?.includes('s-acme') && c.body?.includes('Remove his AWS access'))).toBe(true));
    expect(calls.some((c) => c.url.includes('/inbox/items/gmail-thread-a') && c.body?.includes('s-acme'))).toBe(true);
    await expect(act.run({ id: 'nope', instruction: 'x' })).rejects.toThrow(/are in the inbox/);
  });

  it('the pet\'s hand over with no agent named starts a new one and lets the server choose the folder', async () => {
    const { activeAssistantProvider } = await import('../lib/assistant');
    const started: unknown[] = [];
    vi.stubGlobal('fetch', vi.fn(async (url: string) => {
      if (url.endsWith('/inbox')) return new Response(JSON.stringify({ available: true, durable: true, items: [items[0]], sources: [{ source: 'gmail', connected: true, hasCredentials: true, syncing: false }] }), { status: 200 });
      if (url.includes('/browse')) return new Response(JSON.stringify({ root: '/w/me', items: [] }), { status: 200 });
      if (url.includes('/sessions?') || url.endsWith('/sessions')) return new Response(JSON.stringify({ items: [], total: 0 }), { status: 200 });
      return new Response(JSON.stringify({ ...items[0] }), { status: 200 });
    }));
    render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><InboxPage filter={{ view: 'waiting' }} onOpenSession={() => {}} onStartSession={async (i) => (started.push(i), 'new-1')} /></QueryClientProvider>);
    await screen.findAllByText(items[0].title);
    const act = await waitFor(() => { const a = activeAssistantProvider()?.actions.find((x) => x.type === 'inbox.handover'); if (!a) throw new Error('no action'); return a; });
    await act.run({ id: items[0].id, instruction: 'Remove his AWS access.' });
    expect(started).toHaveLength(1);
    // The page never guesses a folder (it used to use the picker's root, which became "/"): the server picks.
    expect(started[0]).toMatchObject({ workingDir: '', runtime: 'jcode' });
    expect(String((started[0] as { prompt: string }).prompt)).toContain('Remove his AWS access.');
  });

  it('shows the expert and its state instead of the button once handed over', async () => {
    mountHandover([{ ...items[0], sessionId: 's-acme' }]);
    const status = await screen.findByTestId('expert-status');
    await waitFor(() => expect(status.textContent).toContain('Acme contracts'));
    // State as an icon (words on hover), not text in the row.
    expect(status.textContent).not.toContain('Working on it');
    const chip = status.querySelector('[data-shown]')!;
    expect(chip.getAttribute('data-shown')).toBe('running');
    expect(chip.getAttribute('title')).toContain('Working on it');
    // In the action row, in place of the Agent button.
    expect(status.closest('[role="toolbar"]')).not.toBeNull();
    expect(screen.getByRole('button', { name: /Reassign/ })).toBeTruthy();
    expect(screen.queryByRole('button', { name: /^Agent/ })).toBeNull();
  });

  it('a long agent name wraps in a narrow chip (two lines at most), with the whole name on hover', async () => {
    const long = 'You are a worker clearing HDFC onboarding pending requests one by one and reporting back';
    const calls: string[] = [];
    vi.stubGlobal('fetch', vi.fn(async (url: string) => {
      calls.push(url);
      if (url.endsWith('/inbox')) return new Response(JSON.stringify({ available: true, durable: true, items: [{ ...items[0], sessionId: 's-long' }], sources: [{ source: 'gmail', connected: true, hasCredentials: true, syncing: false }] }), { status: 200 });
      if (url.includes('/sessions?') || url.endsWith('/sessions')) return new Response(JSON.stringify({ items: [{ ...session, sessionId: 's-long', title: long }], total: 1 }), { status: 200 });
      return new Response(JSON.stringify({ ...items[0] }), { status: 200 });
    }));
    render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><InboxPage filter={{ view: 'waiting' }} onOpenSession={() => {}} onStartSession={async () => 'new'} /></QueryClientProvider>);
    const chip = await screen.findByTestId('expert-chip');
    await waitFor(() => expect(screen.getByTestId('expert-name').textContent).toContain('You are a worker'));
    // The whole name is still there (not cut in the data), wrapping rather than one long line.
    expect(screen.getByTestId('expert-name').textContent).toBe(long);
    expect(screen.getByTestId('expert-name').className).toContain('line-clamp-2');
    expect(screen.getByTestId('expert-name').className).toContain('break-words');
    // A narrow button, not the old 22rem one that pushed the row onto a second line.
    expect(chip.className).toContain('max-w-[14rem]');
    expect(chip.className).not.toContain('max-w-[22rem]');
    // Tall enough for two lines.
    expect(chip.className).toContain('h-auto');
    // The full name is what hover shows.
    expect(chip.getAttribute('title')).toContain(long);
  });
});

describe('Inbox filters', () => {
  it('filters Gmail-style and saves the filter as a leave-out rule', async () => {
    const calls = mount();
    await screen.findAllByTestId('inbox-row');
    fireEvent.change(screen.getByLabelText('Search the inbox'), { target: { value: 'from:jane@acme.com' } });
    await waitFor(() => expect(screen.getAllByTestId('inbox-row')).toHaveLength(1));
    expect(screen.getByTestId('filter-bar').textContent).toContain('1 match');
    fireEvent.click(screen.getByTestId('leave-out'));
    await waitFor(() =>
      expect(calls.some((c) => c.method === 'POST' && c.url.includes('/inbox/sources/gmail/mute') && c.body?.includes('from:jane@acme.com'))).toBe(true),
    );
    // Only the matching connector gets the rule.
    expect(calls.some((c) => c.url.includes('/inbox/sources/slack/mute'))).toBe(false);
  });
});

describe('Inbox multi-select', () => {
  it('picks rows (checkbox, x, shift-click range) and acts on all of them', async () => {
    const three = [items[0], items[1], { ...items[1], id: 'slack-dm-D2', title: 'third', sender: 'Kim' }];
    const calls = mount(three);
    await screen.findAllByTestId('inbox-row');
    const picks = screen.getAllByTestId('row-pick');
    fireEvent.click(picks[0]);
    expect((await screen.findByTestId('bulk-bar')).textContent).toContain('1 selected');
    fireEvent.click(picks[2], { shiftKey: true });
    expect(screen.getByTestId('bulk-bar').textContent).toContain('3 selected');
    // x on the reading row toggles it off.
    fireEvent.keyDown(window, { key: 'x' });
    expect(screen.getByTestId('bulk-bar').textContent).toContain('2 selected');
    fireEvent.click(within(screen.getByTestId('bulk-bar')).getByRole('button', { name: /^Done/ }));
    await waitFor(() => {
      const done = calls.find((c) => c.url.endsWith('/inbox/done'));
      expect(JSON.parse(done!.body!).ids.sort()).toEqual(['slack-dm-D1', 'slack-dm-D2']);
    });
    expect(screen.queryByTestId('bulk-bar')).toBeNull();
  });

  it('has no select-all row by default; ⌘A selects all, the bar can clear, and Escape clears', async () => {
    mount();
    await screen.findAllByTestId('inbox-row');
    // Nothing picked: no row of its own for a checkbox.
    expect(screen.queryByTestId('pick-all')).toBeNull();
    expect(screen.queryByTestId('bulk-bar')).toBeNull();
    fireEvent.keyDown(window, { key: 'a', metaKey: true });
    expect(screen.getByTestId('bulk-bar').textContent).toContain('2 selected');
    // With everything picked, the bar's box clears it.
    fireEvent.click(screen.getByTestId('pick-all'));
    expect(screen.queryByTestId('bulk-bar')).toBeNull();
    fireEvent.keyDown(window, { key: 'a', ctrlKey: true });
    expect(screen.getByTestId('bulk-bar').textContent).toContain('2 selected');
    fireEvent.keyDown(window, { key: 'Escape' });
    expect(screen.queryByTestId('bulk-bar')).toBeNull();
  });

  it('⌘A in the search box selects the text, not the messages', async () => {
    mount();
    await screen.findAllByTestId('inbox-row');
    const box = screen.getByLabelText('Search the inbox');
    box.focus();
    fireEvent.keyDown(box, { key: 'a', metaKey: true });
    expect(screen.queryByTestId('bulk-bar')).toBeNull();
  });
});

describe('Agent status', () => {
  it('shows running while the agent works, even if it asked something earlier', async () => {
    const { ExpertStatus } = await import('./Handover');
    const make = (state: string, attention: string[]) =>
      vi.stubGlobal('fetch', vi.fn(async () => new Response(JSON.stringify({ items: [{ sessionId: 's1', title: 'Issue Debug', state, attention, updatedAt: now }] }), { status: 200 })));
    make('RUNNING', ['question']);
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const { unmount } = render(<QueryClientProvider client={client}><ExpertStatus compact sessionId="s1" onOpen={() => {}} onHandOverAgain={() => {}} /></QueryClientProvider>);
    await waitFor(() => expect(document.querySelector('[data-shown]')?.getAttribute('data-shown')).toBe('running'));
    unmount();
    make('IDLE', ['question']);
    const client2 = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(<QueryClientProvider client={client2}><ExpertStatus compact sessionId="s1" onOpen={() => {}} onHandOverAgain={() => {}} /></QueryClientProvider>);
    await waitFor(() => expect(document.querySelector('[data-shown]')?.getAttribute('data-shown')).toBe('attention'));
    expect(document.querySelector('[data-shown]')?.getAttribute('title')).toContain('Needs you: question');
  });
});

describe('Inbox: Mentions / Other, summary, reply with Generate, activity', () => {
  function mountWith(list: InboxItem[], extra: (url: string, init?: RequestInit) => Response | undefined = () => undefined) {
    const calls: { url: string; method: string; body?: string }[] = [];
    vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
      calls.push({ url, method: init?.method ?? 'GET', body: init?.body as string });
      const x = extra(url, init);
      if (x) return x;
      if (url.endsWith('/inbox')) return new Response(JSON.stringify({ available: true, durable: true, items: list, sources: [{ source: 'gmail', connected: true, hasCredentials: true, syncing: false }] }), { status: 200 });
      if (url.includes('/inbox/activity')) return new Response(JSON.stringify({ recorded: true, items: [] }), { status: 200 });
      return new Response(JSON.stringify({}), { status: 200 });
    }));
    window.localStorage.removeItem('jcode-manager.inbox-split');
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(<QueryClientProvider client={client}><InboxPage filter={{ view: 'waiting' }} onOpenSession={() => {}} onStartSession={async () => 's1'} /></QueryClientProvider>);
    return calls;
  }
  const mine = { ...items[0], mentioned: true, kind: 'client' };
  const copied = { ...items[0], id: 'gmail-thread-b', title: 'FYI deploy', mentioned: false, kind: 'team' };
  const bot = { ...items[0], id: 'gmail-thread-c', title: 'Build failed', mentioned: false, kind: 'automated' };

  it('splits waiting mail into Mentions and Other, with kinds', async () => {
    // The four-tab layout (Show everything); the simple layout's two tabs are in InboxSimpleList.test.tsx.
    setInboxSimple(false);
    mountWith([mine, copied, bot]);
    await screen.findAllByTestId('inbox-row');
    expect(screen.getByTestId('split-mentions').textContent).toContain('1');
    expect(screen.getByTestId('split-other').textContent).toContain('2');
    // A tab is asked of the server, so its rows arrive a moment after the click.
    fireEvent.click(screen.getByTestId('split-mentions'));
    await waitFor(() => expect(screen.getAllByTestId('inbox-row')).toHaveLength(1));
    fireEvent.click(screen.getByTestId('split-other'));
    await waitFor(() => expect(screen.getAllByTestId('inbox-row')).toHaveLength(2));
    fireEvent.click(within(screen.getByTestId('kind-chips')).getByRole('button', { name: /Automated/ }));
    await waitFor(() => expect(screen.getByTestId('inbox-row').textContent).toContain('Build failed'));
    expect(screen.getAllByTestId('inbox-row')).toHaveLength(1);
  });

  it('generates a reply, sends it, and records what was done', async () => {
    const calls = mountWith([mine], (url) =>
      url.includes('/compose') ? new Response(JSON.stringify({ text: 'Hi Jane,\n\nSigned today.\n\nB', tookMs: 5 }), { status: 200 }) : url.includes('/reply-to') ? new Response(JSON.stringify({ to: ['Jane Doe <jane@acme.com>'], cc: [] }), { status: 200 }) : url.includes('/reply') ? new Response(JSON.stringify({ sent: true, to: ['Jane'] }), { status: 200 }) : undefined,
    );
    await screen.findByTestId('inbox-reader');
    fireEvent.click(screen.getByTestId('tool-reply'));
    // The wand (top right of the message box) replaced the Generate button and its
    // "what to say" box: nothing typed, so it writes a reply from the thread.
    expect(screen.queryByLabelText('What the draft should say')).toBeNull();
    expect(screen.getByTestId('compose-generate').getAttribute('data-mode')).toBe('write');
    fireEvent.click(screen.getByTestId('compose-generate'));
    await waitFor(() => expect(editorIn('Reply').value).toContain('Signed today'));
    const asked = JSON.parse(calls.find((c) => c.url.includes('/compose'))!.body!);
    expect(asked).toMatchObject({ mode: 'reply' });
    expect(asked.current).toBeUndefined();
    expect(asked.selection).toBeUndefined();
    await waitFor(() => expect(screen.getByTestId('recipient-line').textContent).toContain('Jane Doe'));
    fireEvent.click(screen.getByTestId('compose-send'));
    await waitFor(() => expect(calls.some((c) => c.url.endsWith('/gmail-thread-a/reply') && c.body?.includes('Signed today'))).toBe(true));
    await waitFor(() => expect(calls.some((c) => c.url.endsWith('/inbox/activity') && c.method === 'POST' && c.body?.includes('"action":"reply"') && c.body.includes('"via":"generated"'))).toBe(true));
  });

  it('makes the summary once, shows it again without asking, and takes a correction', async () => {
    let kept: Record<string, unknown> | null = null;
    let made = 0;
    const calls = mountWith([mine], (url, init) => {
      if (!url.includes('/summary')) return undefined;
      const m = init?.method ?? 'GET';
      if (m === 'POST') {
        made++;
        kept = { itemId: 'gmail-thread-a', text: '- Jane needs a signature by Friday', edited: false, stale: false, createdAt: now, updatedAt: now };
      }
      if (m === 'PUT') kept = { ...kept!, text: JSON.parse(String(init!.body)).text, edited: true };
      return new Response(JSON.stringify({ summary: kept }), { status: 200 });
    });
    await screen.findByTestId('inbox-reader');
    fireEvent.click(screen.getByTestId('tool-summary'));
    await waitFor(() => expect(screen.getByTestId('thread-summary').textContent).toContain('signature by Friday'));
    expect(screen.getByTestId('summary-meta').textContent).toContain('by AI');
    // Hide and show again: no second model run.
    fireEvent.click(screen.getByTestId('tool-summary'));
    fireEvent.click(screen.getByTestId('tool-summary'));
    expect(screen.getByTestId('thread-summary').textContent).toContain('signature by Friday');
    expect(made).toBe(1);
    // Correct it.
    fireEvent.click(screen.getByTestId('summary-edit'));
    fireEvent.change(screen.getByLabelText('Correct the summary'), { target: { value: '- Jane (Acme) needs the MSA signed by Friday' } });
    fireEvent.click(screen.getByRole('button', { name: 'Save' }));
    await waitFor(() => expect(screen.getByTestId('summary-meta').textContent).toContain('corrected by you'));
    expect(screen.getByTestId('thread-summary').textContent).toContain('MSA signed by Friday');
    expect(calls.some((c) => c.method === 'PUT' && c.url.includes('/summary'))).toBe(true);
    expect(made).toBe(1);
  });

  it('shows the summary as formatted text, not raw Markdown characters', async () => {
    mountWith([mine], (url) => {
      if (!url.includes('/summary')) return undefined;
      const text = '**Ask:** Jane needs a signature by *Friday*\n\n- Contract sent 3 Oct\n- Awaiting [the PDF](https://example.com/a.pdf)';
      const kept = { itemId: 'gmail-thread-a', text, edited: false, stale: false, createdAt: now, updatedAt: now };
      return new Response(JSON.stringify({ summary: kept }), { status: 200 });
    });
    await screen.findByTestId('inbox-reader');
    fireEvent.click(screen.getByTestId('tool-summary'));
    const box = await screen.findByTestId('thread-summary');
    await waitFor(() => expect(box.querySelector('strong')?.textContent).toBe('Ask:'));
    expect(box.querySelectorAll('li').length).toBe(2);
    expect(box.querySelector('a')?.getAttribute('href')).toBe('https://example.com/a.pdf');
    expect(box.textContent).not.toContain('**');
  });

  it('with a suggestion card, the group and the thread summary sit on the card, once', async () => {
    const withCard = {
      ...mine,
      triage: { itemId: mine.id, covers: '', ask: 'Jane needs a signature', urgency: 'high', forMe: true, suggestion: 'reply', reason: 'client', updatedAt: now },
      space: { itemId: mine.id, space: 'Acme', issue: 'MSA renewal' },
    } as InboxItem;
    mountWith([withCard], (url, init) =>
      url.includes('/summary') && (init?.method ?? 'GET') === 'GET'
        ? new Response(JSON.stringify({ summary: { itemId: mine.id, text: '- Sign by Friday', edited: false, stale: false, createdAt: now, updatedAt: now } }), { status: 200 })
        : undefined,
    );
    const card = await screen.findByTestId('triage-card');
    expect(within(card).getByTestId('group-chip').textContent).toContain('Acme');
    expect(within(card).getByTestId('group-chip').textContent).toContain('MSA renewal');
    // One Summary control, on the card, not again in the thread toolbar.
    expect(screen.getAllByTestId('tool-summary')).toHaveLength(1);
    expect(within(card).getByTestId('tool-summary')).toBeTruthy();
    fireEvent.click(within(card).getByTestId('tool-summary'));
    expect((await screen.findByTestId('thread-summary')).textContent).toContain('Sign by Friday');
  });

  it('the suggestion card says which routine took the mail, that none did, or that nothing is decided yet', async () => {
    const tri = { itemId: mine.id, covers: '', ask: 'Jane needs a signature', urgency: 'normal', forMe: true, suggestion: 'reply', updatedAt: now };
    mountWith([{ ...mine, triage: tri, routine: { id: 'r1', name: 'Kit follow-up', reason: 'Jev, confidence 1.00' } } as InboxItem]);
    const line = await screen.findByTestId('triage-routine');
    expect(line.textContent).toContain('Routine: Kit follow-up');
    expect(line.getAttribute('title')).toBe('Jev, confidence 1.00');
    expect(screen.getByTestId('routine-change').textContent).toBe('Wrong?');
    cleanup();
    mountWith([{ ...mine, triage: tri, routine: { none: true, reason: 'none' } } as InboxItem]);
    expect((await screen.findByTestId('triage-routine')).textContent).toContain('No routine matched');
    cleanup();
    mountWith([{ ...mine, triage: tri } as InboxItem]);
    expect((await screen.findByTestId('triage-routine')).textContent).toContain('No routine decided yet');
    expect(screen.getByTestId('routine-change').textContent).toBe('Choose');
  });

  it('Wrong? offers the routines and None, and sends your choice for this mail only', async () => {
    const tri = { itemId: mine.id, covers: '', ask: 'Jane needs a signature', urgency: 'normal', forMe: true, suggestion: 'reply', updatedAt: now };
    const routines = [{ id: 'r1', name: 'Kit follow-up', enabled: true }, { id: 'r2', name: 'Invoices', enabled: true }, { id: 'r3', name: 'Paused one', enabled: false }];
    const calls = mountWith([{ ...mine, triage: tri, routine: { id: 'r1', name: 'Kit follow-up' } } as InboxItem], (url, init) =>
      url.endsWith('/routines') && (init?.method ?? 'GET') === 'GET' ? new Response(JSON.stringify({ routines }), { status: 200 }) : url.endsWith(`/inbox/items/${mine.id}/routine`) ? new Response(JSON.stringify({ routineId: 'r2', reason: 'You chose this routine' }), { status: 200 }) : undefined,
    );
    fireEvent.click(await screen.findByTestId('routine-change'));
    const choices = await screen.findAllByTestId('routine-choice');
    expect(choices.map((c) => c.textContent)).toEqual(['Kit follow-up', 'Invoices']); // a paused routine is not offered
    expect((choices[0] as HTMLButtonElement).disabled).toBe(true); // the current one
    expect(screen.getByTestId('routine-choice-none')).toBeTruthy();
    fireEvent.click(choices[1]);
    await waitFor(() => expect(calls.some((c) => c.method === 'PUT' && c.url.endsWith(`/inbox/items/${mine.id}/routine`) && c.body === JSON.stringify({ routineId: 'r2' }))).toBe(true));
    await waitFor(() => expect(screen.queryByTestId('routine-choices')).toBeNull());
    fireEvent.click(screen.getByTestId('routine-change'));
    fireEvent.click(await screen.findByTestId('routine-choice-none'));
    await waitFor(() => expect(calls.some((c) => c.method === 'PUT' && c.body === JSON.stringify({ routineId: '' }))).toBe(true));
  });

  it('Try shows which routine would take the mail, or none, and says nothing was started', async () => {
    const tri = { itemId: mine.id, covers: '', ask: 'Jane needs a signature', urgency: 'normal', forMe: true, suggestion: 'reply', updatedAt: now };
    let answer: unknown = { considered: [{ id: 'r1', name: 'Kit follow-up' }, { id: 'r2', name: 'Invoices' }], would: { id: 'r1', name: 'Kit follow-up', reason: 'Jev, confidence 1.00' }, matcher: 'model' };
    const calls = mountWith([{ ...mine, triage: tri } as InboxItem], (url, init) => (url.endsWith('/routine/try') && init?.method === 'POST' ? new Response(JSON.stringify(answer), { status: 200 }) : undefined));
    fireEvent.click(await screen.findByTestId('routine-try'));
    const box = await screen.findByTestId('routine-try-result');
    await waitFor(() => expect(box.textContent).toContain('Best match: Kit follow-up'));
    expect(box.textContent).toContain('Jev, confidence 1.00');
    expect(box.textContent).toContain('Trying started nothing and saved nothing.');
    expect(calls.filter((c) => c.method === 'PUT').length).toBe(0);
    fireEvent.click(screen.getByTestId('routine-try-close'));
    expect(screen.queryByTestId('routine-try-result')).toBeNull();
    answer = { considered: [{ id: 'r1', name: 'Kit follow-up' }], would: null, matcher: 'model', note: 'none' };
    fireEvent.click(screen.getByTestId('routine-try'));
    await waitFor(() => expect(screen.getByTestId('routine-try-result').textContent).toContain('Not sure which one fits'));
  });

  it('Try lists every routine that could take the message, each with its own Start; the best match is marked', async () => {
    const tri = { itemId: mine.id, covers: '', ask: 'Jane needs a signature', urgency: 'normal', forMe: true, suggestion: 'reply', updatedAt: now };
    let answer: unknown = { considered: [{ id: 'r1', name: 'Kit follow-up' }, { id: 'r2', name: 'Invoices' }, { id: 'r3', name: 'PAN checks' }], would: { id: 'r2', name: 'Invoices', reason: 'Jev, confidence 0.60' }, matcher: 'model' };
    const failing = new Set(['r1']);
    const calls = mountWith([{ ...mine, triage: tri } as InboxItem], (url, init) => {
      if (url.endsWith('/routine/try') && init?.method === 'POST') return new Response(JSON.stringify(answer), { status: 200 });
      if (url.endsWith('/routine/start') && init?.method === 'POST') {
        const id = JSON.parse(String(init.body)).routineId as string;
        return failing.has(id) ? new Response(JSON.stringify({ error: { message: 'Could not reach the agent (Kit).' } }), { status: 502 }) : new Response(JSON.stringify({ started: true, routine: id, agent: `Agent of ${id}` }), { status: 200 });
      }
      return undefined;
    });
    fireEvent.click(await screen.findByTestId('routine-try'));
    const rows = await screen.findAllByTestId('routine-try-row');
    // A list, one row per routine, in the order considered, with a Start beside each, not only beside the best.
    expect(rows.map((r) => within(r).getByText(/Kit follow-up|Invoices|PAN checks/).textContent)).toEqual(['Kit follow-up', 'Invoices', 'PAN checks']);
    expect(screen.getAllByTestId('routine-start')).toHaveLength(3);
    expect(rows.map((r) => r.getAttribute('data-best'))).toEqual(['0', '1', '0']);
    expect(within(rows[1]).getByText('Best match')).toBeTruthy();
    expect(calls.some((c) => c.url.endsWith('/routine/start'))).toBe(false); // Try alone starts nothing
    // Start a non-best one: it alone starts, with its own id.
    fireEvent.click(within(rows[2]).getByTestId('routine-start'));
    await waitFor(() => expect(within(screen.getAllByTestId('routine-try-row')[2]).getByTestId('routine-started').textContent).toContain('Agent of r3 has it'));
    expect(calls.filter((c) => c.url.endsWith('/routine/start')).map((c) => c.body)).toEqual([JSON.stringify({ routineId: 'r3' })]);
    expect(within(screen.getAllByTestId('routine-try-row')[2]).queryByTestId('routine-start')).toBeNull(); // not twice
    expect(screen.getAllByTestId('routine-start')).toHaveLength(2); // the others still offer it
    // A failure shows on its own row only, and that row can try again.
    fireEvent.click(within(screen.getAllByTestId('routine-try-row')[0]).getByTestId('routine-start'));
    await waitFor(() => expect(within(screen.getAllByTestId('routine-try-row')[0]).getByTestId('routine-start-error').textContent).toContain('Could not reach the agent'));
    expect(screen.getAllByTestId('routine-start-error')).toHaveLength(1);
    expect(within(screen.getAllByTestId('routine-try-row')[0]).getByTestId('routine-start')).toBeTruthy();
    failing.clear();
    fireEvent.click(within(screen.getAllByTestId('routine-try-row')[0]).getByTestId('routine-start'));
    await waitFor(() => expect(within(screen.getAllByTestId('routine-try-row')[0]).getByTestId('routine-started').textContent).toContain('Agent of r1 has it'));
    expect(screen.queryByTestId('routine-start-error')).toBeNull();
    // No match at all: still the list, so any one can be started by hand; with none considered, no list.
    fireEvent.click(screen.getByTestId('routine-try-close'));
    answer = { considered: [{ id: 'r1', name: 'Kit follow-up' }, { id: 'r2', name: 'Invoices' }], would: null, matcher: 'model', note: 'none' };
    fireEvent.click(screen.getByTestId('routine-try'));
    await waitFor(() => expect(screen.getByTestId('routine-try-summary').textContent).toContain('Not sure which one fits'));
    expect(screen.getByTestId('routine-try-summary').textContent).not.toContain('No routine looks like a match'); // a list is below: no contradiction
    expect(screen.getAllByTestId('routine-start')).toHaveLength(2); // started marks were cleared on close
    expect(screen.queryByText('Best match')).toBeNull();
    fireEvent.click(screen.getByTestId('routine-try-close'));
    answer = { considered: [], would: null, matcher: '', note: 'No routine passes its group filter for this message.' };
    fireEvent.click(screen.getByTestId('routine-try'));
    await waitFor(() => expect(screen.getByTestId('routine-try-summary').textContent).toContain('No routine passes its group filter'));
    expect(screen.queryByTestId('routine-start')).toBeNull();
    expect(screen.queryByTestId('routine-try-list')).toBeNull();
  });

  it('Wrong beside Start: asks why, proposes a rule, learns only when you save it, and can be edited or cancelled', async () => {
    const tri = { itemId: mine.id, covers: '', ask: 'Jane needs a signature', urgency: 'normal', forMe: true, suggestion: 'reply', updatedAt: now };
    const answer = { considered: [{ id: 'r1', name: 'Kit follow-up' }, { id: 'r2', name: 'Invoices' }], would: { id: 'r1', name: 'Kit follow-up', reason: 'Jev, confidence 0.60' }, matcher: 'model' };
    let suggestFails = false;
    const calls = mountWith([{ ...mine, triage: tri } as InboxItem], (url, init) => {
      if (url.endsWith('/routine/try') && init?.method === 'POST') return new Response(JSON.stringify(answer), { status: 200 });
      if (url.endsWith('/routine/wrong/suggest')) return suggestFails ? new Response(JSON.stringify({ error: { message: 'down' } }), { status: 502 }) : new Response(JSON.stringify({ note: 'Not for general vendor invoices', by: 'model' }), { status: 200 });
      if (url.endsWith('/routine/wrong') && init?.method === 'POST') return new Response(JSON.stringify({ notes: ['x'], learned: JSON.parse(String(init.body)).note.trim() !== '' }), { status: 200 });
      return undefined;
    });
    fireEvent.click(await screen.findByTestId('routine-try'));
    const rows = await screen.findAllByTestId('routine-try-row');
    expect(screen.getAllByTestId('routine-wrong')).toHaveLength(2); // beside each Start
    // Opening Wrong asks nothing of the server and saves nothing.
    fireEvent.click(within(rows[0]).getByTestId('routine-wrong'));
    expect(calls.some((c) => c.url.includes('/routine/wrong'))).toBe(false);
    // Cancel before asking for a suggestion: nothing asked, nothing saved.
    fireEvent.click(within(rows[0]).getByText('Cancel'));
    expect(screen.queryByTestId('routine-wrong-panel')).toBeNull();
    expect(calls.some((c) => c.url.includes('/routine/wrong'))).toBe(false);
    fireEvent.click(within(rows[0]).getByTestId('routine-wrong'));
    fireEvent.change(within(rows[0]).getByTestId('routine-wrong-reason'), { target: { value: 'that is a vendor bill' } });
    fireEvent.click(within(rows[0]).getByTestId('routine-wrong-go'));
    const note = (await within(rows[0]).findByTestId('routine-wrong-note')) as HTMLTextAreaElement;
    expect(note.value).toBe('Not for general vendor invoices');
    const sug = calls.find((c) => c.url.endsWith('/routine/wrong/suggest'))!;
    expect(JSON.parse(sug.body as string)).toEqual({ routineId: 'r1', reason: 'that is a vendor bill' });
    expect(calls.some((c) => c.url.endsWith('/routine/wrong') && c.method === 'POST')).toBe(false); // the suggestion alone is not learned
    // Cancel: nothing saved.
    fireEvent.click(within(rows[0]).getByText('Cancel'));
    expect(screen.queryByTestId('routine-wrong-panel')).toBeNull();
    expect(calls.some((c) => c.url.endsWith('/routine/wrong') && c.method === 'POST')).toBe(false);
    // Again, edit the rule, save: it sends YOUR wording for THIS routine.
    fireEvent.click(within(rows[0]).getByTestId('routine-wrong'));
    fireEvent.click(within(rows[0]).getByTestId('routine-wrong-go'));
    fireEvent.change(await within(rows[0]).findByTestId('routine-wrong-note'), { target: { value: 'Not for vendor bills of any kind' } });
    fireEvent.click(within(rows[0]).getByTestId('routine-wrong-save'));
    await waitFor(() => expect(within(screen.getAllByTestId('routine-try-row')[0]).getByTestId('routine-taught').textContent).toBe('Learned'));
    const saved = calls.filter((c) => c.url.endsWith('/routine/wrong') && c.method === 'POST');
    expect(saved.map((c) => c.body)).toEqual([JSON.stringify({ routineId: 'r1', note: 'Not for vendor bills of any kind' })]);
    expect(screen.getByTestId('routine-taught-note').textContent).toContain('Kit follow-up will now turn away: vendor bills of any kind');
    expect(within(screen.getAllByTestId('routine-try-row')[1]).queryByTestId('routine-taught')).toBeNull(); // the other row is untouched
    // The suggestion fails: the person can still write the rule themselves.
    suggestFails = true;
    fireEvent.click(within(screen.getAllByTestId('routine-try-row')[1]).getByTestId('routine-wrong'));
    fireEvent.change(screen.getByTestId('routine-wrong-reason'), { target: { value: 'kit mail only' } });
    fireEvent.click(screen.getByTestId('routine-wrong-go'));
    const mine2 = (await screen.findByTestId('routine-wrong-note')) as HTMLTextAreaElement;
    expect(mine2.value).toBe('Not for: kit mail only');
    expect(screen.getByTestId('routine-wrong-why').textContent).toContain('down');
    // Empty rule: says it takes it off without learning, and sends no learning.
    fireEvent.change(mine2, { target: { value: '   ' } });
    expect(screen.getByTestId('routine-wrong-save').textContent).toBe('Take it off without a rule');
    fireEvent.click(screen.getByTestId('routine-wrong-save'));
    await waitFor(() => expect(within(screen.getAllByTestId('routine-try-row')[1]).getByTestId('routine-taught').textContent).toBe('Marked wrong'));
    expect(screen.getAllByTestId('routine-taught-note')).toHaveLength(1); // no "will now turn away" for an empty rule
  });

  it('Create makes a routine from the message: suggested group, sub-group and topic, then chosen for this mail', async () => {
    const tri = { itemId: mine.id, covers: '', ask: 'Jane needs a signature', urgency: 'normal', forMe: true, suggestion: 'reply', updatedAt: now };
    const item = { ...mine, triage: tri, space: { itemId: mine.id, space: 'Acme', issue: 'MSA renewal' } } as InboxItem;
    const calls = mountWith([item], (url, init) =>
      url.endsWith('/inbox/spaces') ? new Response(JSON.stringify({ spaces: [{ name: 'Acme', issues: [{ name: 'MSA renewal' }] }] }), { status: 200 })
      : url.includes('/sessions') && (init?.method ?? 'GET') === 'GET' ? new Response(JSON.stringify({ items: [{ sessionId: 's1', title: 'Contracts agent' }], total: 1 }), { status: 200 })
      : url.endsWith('/routines') && init?.method === 'PUT' ? new Response(JSON.stringify({ routine: { id: 'rNew', name: 'Acme', enabled: true } }), { status: 200 })
      : url.endsWith(`/inbox/items/${mine.id}/routine`) ? new Response(JSON.stringify({ routineId: 'rNew', reason: 'You chose this routine' }), { status: 200 })
      : url.endsWith(`/inbox/items/${mine.id}/routine/start`) ? new Response(JSON.stringify({ started: true, routine: 'Acme', agent: 'Contracts agent' }), { status: 200 })
      : url.endsWith(`/inbox/items/${mine.id}/routine/draft`) ? new Response(JSON.stringify({ description: 'Acme: a contract that needs a signature', instruction: '1. Read the contract.\n2. Draft a reply for my review.', by: 'model' }), { status: 200 })
      : undefined,
    );
    // Highlighted on its own, not a grey line.
    expect((await screen.findByTestId('triage-routine-box')).className).toContain('border');
    fireEvent.click(screen.getByTestId('routine-create'));
    const form = await screen.findByTestId('routine-form');
    // Written for the KIND of message: not "Jane needs a signature", which names this one.
    expect((within(form).getByTestId('routine-description-input') as HTMLTextAreaElement).value).toBe('Acme: a contract that needs a signature');
    await waitFor(() => expect((within(form).getByTestId('routine-group') as HTMLSelectElement).value).toBe('Acme'));
    await waitFor(() => expect((within(form).getByTestId('routine-issue') as HTMLSelectElement).value).toBe('MSA renewal'));
    await waitFor(() => expect(within(form).getByRole('option', { name: /Contracts agent/ })).toBeTruthy());
    fireEvent.click(within(form).getByRole('option', { name: /Contracts agent/ }));
    fireEvent.click(within(form).getByTestId('routine-save'));
    await waitFor(() => expect(calls.some((c) => c.method === 'PUT' && c.url.endsWith('/routines') && JSON.parse(c.body as string).space === 'Acme' && JSON.parse(c.body as string).description === 'Acme: a contract that needs a signature')).toBe(true));
    // Saving a routine that hands work to an agent also starts it on this message (the server records it as chosen for
    // this mail in the same request), so the message does not wait for a second click.
    await waitFor(() => expect(calls.some((c) => c.method === 'POST' && c.url.endsWith(`/inbox/items/${mine.id}/routine/start`) && c.body === JSON.stringify({ routineId: 'rNew' }))).toBe(true));
    await waitFor(() => expect(screen.queryByTestId('routine-create-form')).toBeNull());
  });

  it('the Choose list also offers + New routine', async () => {
    const tri = { itemId: mine.id, covers: '', ask: 'Jane needs a signature', urgency: 'normal', forMe: true, suggestion: 'reply', updatedAt: now };
    mountWith([{ ...mine, triage: tri } as InboxItem], (url, init) => (url.endsWith('/routines') && (init?.method ?? 'GET') === 'GET' ? new Response(JSON.stringify({ routines: [] }), { status: 200 }) : undefined));
    fireEvent.click(await screen.findByTestId('routine-change'));
    fireEvent.click(await screen.findByTestId('routine-choice-create'));
    expect(await screen.findByTestId('routine-create-form')).toBeTruthy();
    expect(screen.queryByTestId('routine-choices')).toBeNull();
  });

  it('shows a kept summary at once and says when newer messages came in', async () => {
    mountWith([mine], (url, init) =>
      url.includes('/summary') && (init?.method ?? 'GET') === 'GET'
        ? new Response(JSON.stringify({ summary: { itemId: 'gmail-thread-a', text: '- Old take', edited: false, stale: true, createdAt: now, updatedAt: now } }), { status: 200 })
        : undefined,
    );
    await screen.findByTestId('inbox-reader');
    fireEvent.click(await screen.findByTestId('tool-summary'));
    expect((await screen.findByTestId('thread-summary')).textContent).toContain('Old take');
    expect(screen.getByTestId('summary-stale').textContent).toContain('New messages since');
  });

  it('records done with how long it was open', async () => {
    const calls = mountWith([mine]);
    await screen.findByTestId('inbox-reader');
    fireEvent.keyDown(window, { key: 'e' });
    await waitFor(() => {
      const a = calls.find((c) => c.url.endsWith('/inbox/activity') && c.method === 'POST');
      expect(a && JSON.parse(a.body!)).toMatchObject({ itemId: 'gmail-thread-a', action: 'done', via: 'button' });
    });
  });
});

describe('Slack reply mentions', () => {
  it('suggests people as you type @, and sends Slack markup', async () => {
    const calls: { url: string; body?: string }[] = [];
    vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
      calls.push({ url, body: init?.body as string });
      if (url.endsWith('/inbox')) return new Response(JSON.stringify({ available: true, durable: true, items: [items[1]], sources: [{ source: 'slack', connected: true, hasCredentials: true, syncing: false }] }), { status: 200 });
      if (url.includes('/slack/people')) return new Response(JSON.stringify({ people: [{ id: 'U7', name: 'Venkat', realName: 'Venkat R' }], channels: [{ id: 'C5', name: 'support' }] }), { status: 200 });
      return new Response(JSON.stringify({ sent: true, recorded: true }), { status: 200 });
    }));
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(<QueryClientProvider client={client}><InboxPage filter={{ view: 'waiting' }} onOpenSession={() => {}} onStartSession={async () => 's1'} /></QueryClientProvider>);
    const box = (await screen.findByLabelText('Reply in Slack')) as HTMLTextAreaElement;
    await waitFor(() => expect(calls.some((c) => c.url.includes('/slack/people'))).toBe(true));
    fireEvent.change(box, { target: { value: 'looping in @ven', selectionStart: 15 } });
    const opt = await screen.findByRole('option', { name: /@Venkat/ });
    fireEvent.mouseDown(opt);
    await waitFor(() => expect(box.value).toBe('looping in @Venkat '));
    // (Enter right after "@here" would pick the suggestion, as in Slack.)
    fireEvent.change(box, { target: { value: 'looping in @Venkat, see #support @here thanks' } });
    fireEvent.keyDown(box, { key: 'Enter' });
    await waitFor(() => {
      const sent = calls.find((c) => c.url.includes('/reply'));
      expect(sent && JSON.parse(sent.body!).text).toBe('looping in <@U7>, see <#C5> <!here> thanks');
    });
  });
});

describe('Reply recipients', () => {
  it('starts as reply-all and sends to the list as edited', async () => {
    const calls: { url: string; body?: string }[] = [];
    vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
      calls.push({ url, body: init?.body as string });
      if (url.endsWith('/inbox')) return new Response(JSON.stringify({ available: true, durable: true, items: [items[0]], sources: [{ source: 'gmail', connected: true, hasCredentials: true, syncing: false }] }), { status: 200 });
      if (url.includes('/reply-to')) return new Response(JSON.stringify({ to: ['Jane Doe <jane@acme.com>'], cc: ['Dan <dan@acme.com>', 'legal@acme.com'] }), { status: 200 });
      return new Response(JSON.stringify({ sent: true, recorded: true }), { status: 200 });
    }));
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(<QueryClientProvider client={client}><InboxPage filter={{ view: 'waiting' }} onOpenSession={() => {}} onStartSession={async () => 's1'} /></QueryClientProvider>);
    fireEvent.click(await screen.findByTestId('tool-reply'));
    // One line by default, with a count for the rest.
    await waitFor(() => expect(screen.getByTestId('recipient-line').textContent).toContain('To Jane Doe · Cc Dan +1'));
    fireEvent.click(screen.getByTestId('recipient-line'));
    await waitFor(() => expect(screen.getByTestId('field-cc').textContent).toContain('Dan'));
    // Take Dan off, add Venkat to To, and a typo is refused.
    fireEvent.click(screen.getByRole('button', { name: 'Remove dan@acme.com' }));
    const add = screen.getByLabelText('To recipients');
    fireEvent.change(add, { target: { value: 'venkat@equal.in' } });
    fireEvent.keyDown(add, { key: 'Enter' });
    fireEvent.change(add, { target: { value: 'not-an-email' } });
    fireEvent.keyDown(add, { key: 'Enter' });
    expect(add.getAttribute('aria-invalid')).toBe('true');
    fireEvent.change(add, { target: { value: '' } });
    const reply = editorIn('Reply');
    fireEvent.change(reply, { target: { value: 'Looping in Venkat.' } });
    // Enter is a new line; Shift+Enter sends.
    fireEvent.keyDown(reply, { key: 'Enter' });
    expect(calls.some((c) => c.url.endsWith('/gmail-thread-a/reply'))).toBe(false);
    fireEvent.keyDown(reply, { key: 'Enter', shiftKey: true });
    await waitFor(() => {
      const sent = calls.find((c) => c.url.endsWith('/gmail-thread-a/reply'));
      // Held for undo (Inbox v2, B7): the composer asks the server to wait.
      expect(sent && JSON.parse(sent.body!)).toEqual({ text: 'Looping in Venkat.', to: ['Jane Doe <jane@acme.com>', 'venkat@equal.in'], cc: ['legal@acme.com'], undo: true });
    });
  });
});

describe('Gmail drafts', () => {
  // An Outlook draft showed the word "Draft" and nothing else: no Edit, Send or Discard. It has all three, as Gmail's does.
  it('gives an Outlook draft Edit, Send and Discard, and sends through the draft routes', async () => {
    const outlook = { ...items[0], id: 'outlook-conv-C1~2', source: 'outlook', conn: 'outlook~2', hasDraft: true } as typeof items[0];
    const asked: string[] = [];
    vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
      asked.push((init?.method ?? 'GET') + ' ' + url);
      if (url.endsWith('/inbox')) return new Response(JSON.stringify({ available: true, durable: true, items: [outlook], sources: [{ source: 'outlook', conn: 'outlook~2', connected: true, hasCredentials: true, syncing: false }] }), { status: 200 });
      if (url.includes('/full'))
        return new Response(JSON.stringify({ messages: [
          { id: 'AAA1', from: 'Ravi <ravi@hdfc.bank.in>', date: now, text: 'Please confirm', sent: false },
          { id: 'AAA2=', from: 'Me <me@x.com>', to: 'Ravi <ravi@hdfc.bank.in>', date: now, text: 'Confirmed', sent: false, draft: true },
        ] }), { status: 200 });
      return new Response(JSON.stringify({}), { status: 200 });
    }));
    // The read-back timers after a send (1.2 s, 2.5 s) would fire into the next test's fetch: hold them back.
    const realTimeout = window.setTimeout.bind(window);
    const held = vi.spyOn(window, 'setTimeout').mockImplementation(((fn: TimerHandler, ms?: number, ...rest: unknown[]) => (ms === 1200 || ms === 2500 || ms === 1500 ? 0 : realTimeout(fn, ms, ...(rest as [])))) as typeof window.setTimeout);
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(<QueryClientProvider client={client}><InboxPage filter={{ view: 'waiting' }} onOpenSession={() => {}} onStartSession={async () => 's1'} /></QueryClientProvider>);
    await screen.findByTestId('inbox-row');
    await waitFor(() => expect(screen.getByTestId('edit-draft')).toBeTruthy());
    expect(screen.getByTestId('draft-send-now')).toBeTruthy();
    // Send asks first, and offers no "earlier emails" choice: they are already in an Outlook draft's own text.
    fireEvent.click(screen.getByTestId('draft-send-now'));
    await screen.findByTestId('draft-send-ask');
    expect(screen.queryByTestId('draft-send-trail')).toBeNull();
    fireEvent.click(screen.getByTestId('draft-send-confirm'));
    await waitFor(() => expect(asked.some((a) => a.startsWith('POST ') && a.includes('/drafts/AAA2%3D/send'))).toBe(true));
    held.mockRestore();
    cleanup();
  });

  it('marks a thread with a saved draft, and the draft message itself', async () => {
    const withDraft = { ...items[0], hasDraft: true };
    vi.stubGlobal('fetch', vi.fn(async (url: string) => {
      if (url.endsWith('/inbox')) return new Response(JSON.stringify({ available: true, durable: true, items: [withDraft], sources: [{ source: 'gmail', connected: true, hasCredentials: true, syncing: false }] }), { status: 200 });
      if (url.includes('/full'))
        return new Response(JSON.stringify({ messages: [
          { id: 'm1', from: 'Jane Doe <jane@acme.com>', date: now, text: 'Can you sign?', sent: false },
          { id: 'm2', from: 'Me <me@x.com>', date: now, text: 'Signed, see attached', sent: false, draft: true },
        ] }), { status: 200 });
      return new Response(JSON.stringify({}), { status: 200 });
    }));
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(<QueryClientProvider client={client}><InboxPage filter={{ view: 'waiting' }} onOpenSession={() => {}} onStartSession={async () => 's1'} /></QueryClientProvider>);
    expect((await screen.findByTestId('inbox-row')).textContent).toContain('Draft');
    await waitFor(() => expect(document.querySelector('[data-testid=thread-message][data-draft]')).not.toBeNull());
    const draft = document.querySelector('[data-testid=thread-message][data-draft]')!;
    expect(draft.textContent).toContain('Draft');
    expect(draft.textContent).toContain('You');
  });

  // A draft with a signature is HTML (a logo is a picture). The reader showed every message as plain text first, so the draft's
  // signature and logo were not visible until someone pressed "Load HTML" and "Load images". Your own draft shows as it is sent.
  const sigDraft = async (draft: boolean, view: 'html' | 'plain' = 'plain') => {
    // Someone who chose plain text (Preferences, or after switching to it a few times): the setting every message obeys.
    localStorage.setItem('dispatch.mail-view', view);
    const html = '<div dir="ltr">Thanks.</div><div class="gmail_signature"><b>Bhargava</b><br><img src="https://ci3.googleusercontent.com/mail-sig/AIorK4x" width="120"></div>';
    vi.stubGlobal('fetch', vi.fn(async (url: string) => {
      if (url.endsWith('/inbox')) return new Response(JSON.stringify({ available: true, durable: true, items: [{ ...items[0], hasDraft: true }], sources: [{ source: 'gmail', connected: true, hasCredentials: true, syncing: false }] }), { status: 200 });
      if (url.includes('/full'))
        return new Response(JSON.stringify({ messages: [
          { id: 'm1', from: 'Jane Doe <jane@acme.com>', date: now, text: 'Can you sign?', sent: false },
          { id: 'm2', from: draft ? 'Me <me@x.com>' : 'Asha <asha@acme.com>', date: now, text: 'Thanks.\n\n-- \nBhargava', html, sent: false, draft },
        ] }), { status: 200 });
      return new Response(JSON.stringify({}), { status: 200 });
    }));
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(<QueryClientProvider client={client}><InboxPage filter={{ view: 'waiting' }} onOpenSession={() => {}} onStartSession={async () => 's1'} /></QueryClientProvider>);
    await screen.findByTestId('inbox-row');
    await waitFor(() => expect(document.querySelectorAll('[data-testid=thread-message]').length).toBeGreaterThan(1));
    const msgs = document.querySelectorAll('[data-testid=thread-message]');
    return msgs[msgs.length - 1] as HTMLElement;
  };

  it('shows a draft as it will be sent: formatted, with its signature and logo, even when plain text is your choice', async () => {
    const msg = await sigDraft(true, 'plain');
    await waitFor(() => expect(within(msg).queryByTestId('html-message')).not.toBeNull());
    expect(within(msg).queryByTestId('plain-message')).toBeNull();
    const frame = msg.querySelector('iframe') as HTMLIFrameElement;
    expect(frame.getAttribute('srcdoc')).toContain('gmail_signature');
    // Its own picture is loaded, not blocked as a stranger's tracking pixel would be.
    expect(frame.getAttribute('srcdoc')).toContain('src="https://ci3.googleusercontent.com/mail-sig/AIorK4x"');
    expect(frame.getAttribute('srcdoc')).not.toContain('data-blocked-src');
  });

  it('a message from someone else still follows that choice: plain text, no pictures', async () => {
    const msg = await sigDraft(false, 'plain');
    await waitFor(() => expect(within(msg).queryByTestId('plain-message')).not.toBeNull());
    expect(msg.querySelector('iframe')).toBeNull();
  });

  // A thread already open (read before the draft existed) kept its old copy for 5 minutes, so the row said "Draft"
  // while the thread showed no draft at all and nothing to edit, send or discard.
  it('shows a draft that appears on a thread that was already open', async () => {
    let drafted = false;
    let fulls = 0;
    vi.stubGlobal('fetch', vi.fn(async (url: string) => {
      if (url.endsWith('/inbox')) return new Response(JSON.stringify({ available: true, durable: true, items: [{ ...items[0], hasDraft: drafted }], sources: [{ source: 'gmail', connected: true, hasCredentials: true, syncing: false }] }), { status: 200 });
      if (url.includes('/full')) {
        fulls++;
        return new Response(JSON.stringify({ messages: [
          { id: 'm1', from: 'Jane Doe <jane@acme.com>', date: now, text: 'Can you sign?', sent: false },
          ...(drafted ? [{ id: 'm2', from: 'Me <me@x.com>', date: now, text: 'Signed, see attached', sent: false, draft: true }] : []),
        ] }), { status: 200 });
      }
      return new Response(JSON.stringify({}), { status: 200 });
    }));
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(<QueryClientProvider client={client}><InboxPage filter={{ view: 'waiting' }} onOpenSession={() => {}} onStartSession={async () => 's1'} /></QueryClientProvider>);
    await screen.findByTestId('inbox-row');
    await waitFor(() => expect(document.querySelector('[data-testid=thread-message]')).not.toBeNull());
    expect(document.querySelector('[data-testid=thread-message][data-draft]')).toBeNull();
    const before = fulls;
    // The agent saves a draft in Gmail; the list catches up (as it does on its own refresh).
    drafted = true;
    await act(async () => { await client.invalidateQueries({ queryKey: ['inbox'] }); });
    await waitFor(() => expect(screen.getByTestId('inbox-row').textContent).toContain('Draft'));
    // The open thread reads again by itself and shows the draft, with its actions.
    await waitFor(() => expect(document.querySelector('[data-testid=thread-message][data-draft]')).not.toBeNull());
    expect(fulls).toBeGreaterThan(before);
    expect(screen.getByTestId('edit-draft')).toBeTruthy();
  });

  // If Gmail genuinely does not return the draft (deleted a moment ago), asking again and again would hammer it for
  // nothing: one extra read when the flag shows, then quiet. Every read here returns NEW data (a fresh message
  // object each time), the way a real refetch with changed content would, so a loop cannot hide behind the
  // library skipping an unchanged result.
  it('reads a thread once more when the list says Draft but Gmail returns none, then stops', async () => {
    let fulls = 0;
    vi.stubGlobal('fetch', vi.fn(async (url: string) => {
      if (url.endsWith('/inbox')) return new Response(JSON.stringify({ available: true, durable: true, items: [{ ...items[0], hasDraft: true }], sources: [{ source: 'gmail', connected: true, hasCredentials: true, syncing: false }] }), { status: 200 });
      if (url.includes('/full')) {
        fulls++;
        return new Response(JSON.stringify({ messages: [{ id: 'm1', from: 'Jane Doe <jane@acme.com>', date: now, text: `Can you sign? (read ${fulls})`, sent: false }] }), { status: 200 });
      }
      return new Response(JSON.stringify({}), { status: 200 });
    }));
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(<QueryClientProvider client={client}><InboxPage filter={{ view: 'waiting' }} onOpenSession={() => {}} onStartSession={async () => 's1'} /></QueryClientProvider>);
    await screen.findByTestId('inbox-row');
    // The first read, then the one extra the draft flag asks for.
    await waitFor(() => expect(fulls).toBeGreaterThanOrEqual(2));
    // What matters is that it stops, not the exact count. On a busy machine a lazily loaded part of the thread can mount
    // late and ask once more, so: wait until the count has not moved for a full second (up to ten), then it must be
    // small. A runaway loop never goes quiet, so it would fail the wait; a draft Gmail never returns costs a few reads.
    let settled = fulls;
    let quietSince = Date.now();
    const deadline = Date.now() + 10_000;
    while (Date.now() - quietSince < 1000 && Date.now() < deadline) {
      await new Promise((r) => setTimeout(r, 100));
      if (fulls !== settled) {
        settled = fulls;
        quietSince = Date.now();
      }
    }
    expect(Date.now() - quietSince).toBeGreaterThanOrEqual(1000);
    expect(settled).toBeLessThanOrEqual(5);
  });

  it('opens the draft to edit, saves it back as a draft, or sends it', async () => {
    const withDraft = { ...items[0], hasDraft: true };
    const puts: { text: string; to: string[]; cc: string[]; send: boolean }[] = [];
    vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
      if (url.endsWith('/inbox')) return new Response(JSON.stringify({ available: true, durable: true, items: [withDraft], sources: [{ source: 'gmail', connected: true, hasCredentials: true, syncing: false }] }), { status: 200 });
      if (url.includes('/full'))
        return new Response(JSON.stringify({ messages: [
          { id: 'm1', from: 'Jane Doe <jane@acme.com>', date: now, text: 'Can you sign?', sent: false },
          { id: 'm2', from: 'Me <me@x.com>', date: now, text: 'Signed, see attached', sent: false, draft: true },
        ] }), { status: 200 });
      if (url.includes('/drafts/m2') && init?.method === 'PUT') {
        puts.push(JSON.parse(String(init.body)));
        return new Response(JSON.stringify({ saved: true, sent: false, messageId: 'm3' }), { status: 200 });
      }
      if (url.includes('/drafts/m2'))
        return new Response(JSON.stringify({ draftId: 'r1', messageId: 'm2', to: ['Jane Doe <jane@acme.com>'], cc: [], subject: 'Re: Sign', text: 'Signed, see attached' }), { status: 200 });
      return new Response(JSON.stringify({}), { status: 200 });
    }));
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(<QueryClientProvider client={client}><InboxPage filter={{ view: 'waiting' }} onOpenSession={() => {}} onStartSession={async () => 's1'} /></QueryClientProvider>);
    fireEvent.click(await screen.findByTestId('edit-draft'));
    const box = await findEditorIn('Draft');
    await waitFor(() => expect(box.value).toBe('Signed, see attached'));
    fireEvent.change(box, { target: { value: 'Signed. Attached, thanks!' } });
    fireEvent.click(screen.getByTestId('draft-save'));
    await waitFor(() => expect(puts).toHaveLength(1));
    expect(puts[0]).toEqual({ text: 'Signed. Attached, thanks!', to: ['Jane Doe <jane@acme.com>'], cc: [], send: false });
    // Closed after saving; open again and send.
    await waitFor(() => expect(screen.queryByTestId('draft-editor')).toBeNull());
    fireEvent.click(await screen.findByTestId('edit-draft'));
    await screen.findByLabelText('Draft');
    await waitFor(() => expect((screen.getByTestId('draft-send') as HTMLButtonElement).disabled).toBe(false));
    fireEvent.click(screen.getByTestId('draft-send'));
    await waitFor(() => expect(puts[1]?.send).toBe(true));
  });
});

describe('Email: plain first, HTML on request', () => {
  it('shows the plain text with Load HTML and Load images; HTML when asked; back to plain', async () => {
    // Plain text as the preference (HTML is the default now): the toolbar for turning to HTML is then what shows.
    localStorage.setItem('dispatch.mail-view', 'plain');
    vi.stubGlobal('fetch', vi.fn(async (url: string) => {
      if (url.endsWith('/inbox')) return new Response(JSON.stringify({ available: true, durable: true, items: [items[0]], sources: [{ source: 'gmail', connected: true, hasCredentials: true, syncing: false }] }), { status: 200 });
      if (url.includes('/full'))
        return new Response(JSON.stringify({ messages: [{ id: 'm1', from: 'Jane Doe <jane@acme.com>', date: now, text: 'Please sign by Friday.', html: '<p style="color:red">Please <b>sign</b> by Friday.</p><img src="https://t.example/logo.png">', sent: false }] }), { status: 200 });
      return new Response(JSON.stringify({}), { status: 200 });
    }));
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(<QueryClientProvider client={client}><InboxPage filter={{ view: 'waiting' }} onOpenSession={() => {}} onStartSession={async () => 's1'} /></QueryClientProvider>);
    const plain = await screen.findByTestId('plain-message');
    expect(plain.textContent).toContain('Please sign by Friday.');
    expect(screen.queryByTitle('Message')).toBeNull();
    expect(screen.getByTestId('load-images')).toBeTruthy();
    fireEvent.click(screen.getByTestId('load-html'));
    const frame = (await screen.findByTitle('Message')) as HTMLIFrameElement;
    expect(frame.getAttribute('srcdoc')).toContain('<b>sign</b>');
    expect(frame.getAttribute('srcdoc')).toContain('data-blocked-src=');
    fireEvent.click(screen.getByTestId('show-plain'));
    expect(await screen.findByTestId('plain-message')).toBeTruthy();
    // Load images goes straight to HTML with pictures.
    fireEvent.click(screen.getByTestId('load-images'));
    expect(((await screen.findByTitle('Message')) as HTMLIFrameElement).getAttribute('srcdoc')).toContain('src="https://t.example/logo.png"');
  });
});

describe('An empty tab your rules emptied', () => {
  it('says how many your leave-out rules keep out, and links to them', async () => {
    window.localStorage.setItem('jcode-manager.inbox-split', JSON.stringify({ tab: 'other' }));
    const mentioned = { ...items[0], mentioned: true };
    vi.stubGlobal('fetch', vi.fn(async (url: string) => {
      if (url.endsWith('/inbox')) return new Response(JSON.stringify({ available: true, durable: true, items: [mentioned], hidden: { mentions: 0, other: 156 }, sources: [{ source: 'gmail', connected: true, hasCredentials: true, syncing: false }] }), { status: 200 });
      return new Response(JSON.stringify({}), { status: 200 });
    }));
    const onRules = vi.fn();
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(<QueryClientProvider client={client}><InboxPage filter={{ view: 'waiting' }} onOpenSession={() => {}} onStartSession={async () => 's1'} onManageRules={onRules} /></QueryClientProvider>);
    expect((await screen.findByTestId('empty-hidden')).textContent).toContain('keep 156 messages out');
    fireEvent.click(screen.getByTestId('empty-hidden-rules'));
    expect(onRules).toHaveBeenCalled();
    window.localStorage.removeItem('jcode-manager.inbox-split');
  });
});

describe('Triage (I2)', () => {
  it('asks for a read of what is waiting, shows the ask, and does the suggestion on one click', async () => {
    window.localStorage.removeItem('jcode-manager.inbox-triage');
    window.localStorage.removeItem('jcode-manager.inbox-split');
    let triaged = false;
    const posts: { url: string; body: unknown }[] = [];
    const read = { ask: 'Jane (Acme): needs the renewal signed today', urgency: 'high', forMe: true, suggestion: 'handover', sessionId: 'session_legal', reason: 'contracts go to Legal', updatedAt: now };
    vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
      if (init?.method === 'POST') posts.push({ url, body: init.body ? JSON.parse(String(init.body)) : null });
      if (url.endsWith('/inbox'))
        return new Response(JSON.stringify({ available: true, durable: true, items: [{ ...items[0], ...(triaged ? { triage: read } : {}) }], sources: [{ source: 'gmail', connected: true, hasCredentials: true, syncing: false }] }), { status: 200 });
      if (url.includes('/inbox/triage')) {
        triaged = true;
        return new Response(JSON.stringify({ triaged: 1 }), { status: 200 });
      }
      if (url.includes('/sessions?') || url.endsWith('/sessions'))
        return new Response(JSON.stringify({ items: [{ sessionId: 'session_legal', title: 'Legal review', state: 'IDLE', runtime: 'jcode', serverId: 'local' }], total: 1, hasMore: false, nextCursor: null }), { status: 200 });
      return new Response(JSON.stringify({}), { status: 200 });
    }));
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(<QueryClientProvider client={client}><InboxPage filter={{ view: 'waiting' }} onOpenSession={() => {}} onStartSession={async () => 's1'} /></QueryClientProvider>);
    const card = await screen.findByTestId('triage-card', {}, { timeout: 3000 });
    const ask = posts.find((p) => p.url.includes('/inbox/triage'))!.body as { ids: string[]; agents: { id: string }[] };
    expect(ask.ids).toEqual([items[0].id]);
    expect(ask.agents.map((a) => a.id)).toEqual(['session_legal']);
    expect(card.textContent).toContain('needs the renewal signed today');
    expect(card.textContent).toContain('Urgent');
    expect(screen.getByTestId('triage-accept').textContent).toContain('Hand to Legal review');
    expect(screen.getByTestId('inbox-row').textContent).toContain('Urgent');
    fireEvent.click(screen.getByTestId('triage-accept'));
    await waitFor(() => expect(posts.some((p) => p.url.includes('/sessions/session_legal/message'))).toBe(true));
    expect(posts.some((p) => p.url.includes(`/inbox/items/${items[0].id}/triage`) && (p.body as { decision: string }).decision === 'accepted')).toBe(true);
  });
});

describe('Triage edit: hand to a chosen agent', () => {
  it('shows icon buttons, and offers your agents (optional) for Hand to agent', async () => {
    const read = { ask: 'Acme renewal', urgency: 'normal', forMe: true, suggestion: 'task', reason: 'x', updatedAt: now };
    const puts: { sessionId?: string; suggestion: string }[] = [];
    vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
      if (url.endsWith('/inbox')) return new Response(JSON.stringify({ available: true, durable: true, items: [{ ...items[0], triage: read }], sources: [{ source: 'gmail', connected: true, hasCredentials: true, syncing: false }] }), { status: 200 });
      if (url.includes('/sessions?') || url.endsWith('/sessions'))
        return new Response(JSON.stringify({ items: [
          { sessionId: 'session_legal', title: 'Legal review', state: 'RUNNING', runtime: 'jcode', serverId: 'local', project: 'acme', updatedAt: now },
          { sessionId: 'session_ops', title: 'Ops', state: 'IDLE', runtime: 'jcode', serverId: 'local', updatedAt: now },
        ], total: 2, hasMore: false, nextCursor: null }), { status: 200 });
      if (init?.method === 'PUT' && url.endsWith('/triage')) {
        const b = JSON.parse(String(init.body));
        puts.push(b);
        return new Response(JSON.stringify({ triage: { ...read, ...b, decision: 'corrected' }, memory: '', learned: [] }), { status: 200 });
      }
      return new Response(JSON.stringify({}), { status: 200 });
    }));
    const client = new QueryClient({ defaultOptions: { queries: { retry: false, staleTime: Infinity } } });
    render(<QueryClientProvider client={client}><InboxPage filter={{ view: 'waiting' }} onOpenSession={() => {}} onStartSession={async () => 's1'} /></QueryClientProvider>);
    await screen.findByTestId('triage-card');
    // Edit and Dismiss are icons, named for screen readers.
    expect(screen.getByTestId('triage-edit').textContent).toBe('');
    expect(screen.getByLabelText('Hide the AI panel')).toBeTruthy();
    fireEvent.click(screen.getByTestId('triage-edit'));
    const form = screen.getByTestId('triage-edit-form');
    expect(within(form).queryByTestId('triage-agent')).toBeNull();
    fireEvent.click(within(within(form).getByRole('radiogroup', { name: 'Next step' })).getByRole('radio', { name: 'Hand to agent' }));
    const agents = await within(form).findByRole('listbox', { name: 'Agents' });
    // None chosen to begin with; the running one in this project comes first.
    expect(within(agents).getByRole('option', { name: /Choose when handing over/ }).getAttribute('aria-selected')).toBe('true');
    await waitFor(() => expect(within(agents).getAllByRole('option').length).toBeGreaterThan(1));
    fireEvent.click(within(agents).getByRole('option', { name: /Legal review/ }));
    fireEvent.click(screen.getByTestId('triage-save'));
    await waitFor(() => expect(puts).toHaveLength(1));
    expect(puts[0]).toMatchObject({ suggestion: 'handover', sessionId: 'session_legal' });
    expect((await screen.findByTestId('triage-accept')).textContent).toContain('Hand to Legal review');
  });
});

describe('Recipients: autocomplete and the thread\'s files', () => {
  it('suggests addresses from your mail, and offers the thread\'s files when someone new is added', async () => {
    const calls: { url: string; body?: string }[] = [];
    vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
      calls.push({ url, body: init?.body as string });
      if (url.endsWith('/inbox')) return new Response(JSON.stringify({ available: true, durable: true, items: [items[0]], sources: [{ source: 'gmail', connected: true, hasCredentials: true, syncing: false }] }), { status: 200 });
      if (url.includes('/reply-to')) return new Response(JSON.stringify({ to: ['Jane Doe <jane@acme.com>'], cc: [] }), { status: 200 });
      if (url.includes('/full'))
        return new Response(JSON.stringify({ messages: [
          { id: 'm1', from: 'Jane Doe <jane@acme.com>', date: now, text: 'See attached', html: '<p>See attached</p><img src="cid:logo1">', sent: false,
            attachments: [
              { id: 'A1', name: 'contract.pdf', mimetype: 'application/pdf', size: 2048 },
              { id: 'A2', name: 'logo.png', mimetype: 'image/png', size: 300, contentId: 'logo1' },
            ] },
        ] }), { status: 200 });
      if (url.includes('/contacts?q=ve'))
        return new Response(JSON.stringify({ items: [{ email: 'venkat@equal.in', name: 'Venkat Rao', seen: 9, sentTo: 4, lastSeen: now }, { email: 'jane@acme.com', name: 'Jane Doe', seen: 3, sentTo: 1, lastSeen: now }], known: 2 }), { status: 200 });
      if (url.includes('/contacts')) return new Response(JSON.stringify({ items: [], known: 2 }), { status: 200 });
      return new Response(JSON.stringify({ sent: true, recorded: true }), { status: 200 });
    }));
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(<QueryClientProvider client={client}><InboxPage filter={{ view: 'waiting' }} onOpenSession={() => {}} onStartSession={async () => 's1'} /></QueryClientProvider>);
    fireEvent.click(await screen.findByTestId('tool-reply'));
    await waitFor(() => expect(screen.getByTestId('recipient-line').textContent).toContain('Jane Doe'));
    // Same people as the thread: no offer.
    expect(screen.queryByTestId('thread-files-offer')).toBeNull();
    fireEvent.click(screen.getByTestId('recipient-line'));
    const add = await screen.findByLabelText('To recipients');
    fireEvent.focus(add);
    fireEvent.change(add, { target: { value: 've' } });
    const list = await screen.findByTestId('suggest-to');
    // Jane is already on it, so only Venkat is offered.
    expect(within(list).getAllByRole('option')).toHaveLength(1);
    expect(list.textContent).toContain('Venkat Rao');
    fireEvent.keyDown(add, { key: 'Enter' });
    expect(screen.getByTestId('field-to').textContent).toContain('Venkat Rao');
    // Someone new: the thread's file is offered (the inline logo is not), ticked.
    const offer = await screen.findByTestId('thread-files-offer');
    expect(offer.textContent).toContain('Venkat Rao was not on this thread');
    expect(offer.textContent).toContain('contract.pdf');
    expect(offer.textContent).not.toContain('logo.png');
    fireEvent.change(editorIn('Reply'), { target: { value: 'Adding Venkat.' } });
    fireEvent.click(screen.getByTestId('compose-send'));
    await waitFor(() => {
      const sent = calls.find((c) => c.url.endsWith('/reply'));
      const b = sent && JSON.parse(sent.body!);
      expect(b?.to).toEqual(['Jane Doe <jane@acme.com>', 'Venkat Rao <venkat@equal.in>']);
      expect(b?.thread).toEqual([{ messageId: 'm1', attachmentId: 'A1', name: 'contract.pdf', mimetype: 'application/pdf' }]);
    });
  });
  it('leaves the files out when unticked', async () => {
    const { threadFilesOf } = await import('./Inbox');
    const files = threadFilesOf([
      { id: 'm1', from: 'a', date: now, sent: false, attachments: [{ id: 'A1', name: 'x.pdf', mimetype: 'application/pdf', size: 9 }] },
      { id: 'm2', from: 'b', date: now, sent: false, attachments: [{ id: 'B1', name: 'x.pdf', mimetype: 'application/pdf', size: 9 }, { id: 'B2', name: 'photo.jpg', mimetype: 'image/jpeg', size: 5, contentId: 'p1' }] },
      { id: 'd', from: 'me', date: now, sent: false, draft: true, attachments: [{ id: 'D1', name: 'draft.pdf', mimetype: 'application/pdf', size: 1 }] },
    ]);
    // Newest copy once; a cid image the HTML does not show is a file; drafts are not the thread.
    expect(files.map((f) => `${f.messageId}/${f.name}`)).toEqual(['m2/x.pdf', 'm2/photo.jpg']);
  });
});

describe('Attachments in a message', () => {
  it('shows a message\'s attachments above its text', async () => {
    vi.stubGlobal('fetch', vi.fn(async (url: string) => {
      if (url.endsWith('/inbox')) return new Response(JSON.stringify({ available: true, durable: true, items: [items[0]], sources: [{ source: 'gmail', connected: true, hasCredentials: true, syncing: false }] }), { status: 200 });
      if (url.includes('/full'))
        return new Response(JSON.stringify({ messages: [
          { id: 'm1', from: 'Jane Doe <jane@acme.com>', date: now, text: 'Please sign the attached contract.', sent: false,
            attachments: [{ id: 'A1', name: 'contract.pdf', mimetype: 'application/pdf', size: 2048 }] },
        ] }), { status: 200 });
      return new Response('{}', { status: 200 });
    }));
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(<QueryClientProvider client={client}><InboxPage filter={{ view: 'waiting' }} onOpenSession={() => {}} onStartSession={async () => 's1'} /></QueryClientProvider>);
    const files = await screen.findByTestId('gmail-attachments');
    expect(files.textContent).toContain('contract.pdf');
    const text = screen.getByText('Please sign the attached contract.');
    expect(files.compareDocumentPosition(text) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
  });
});

describe('Attachments in an Outlook message', () => {
  const outlook = { ...items[0], id: 'outlook-conv-C1~2', source: 'outlook', conn: 'outlook~2' } as typeof items[0];
  function mountOutlook() {
    vi.stubGlobal('fetch', vi.fn(async (url: string) => {
      if (url.endsWith('/inbox')) return new Response(JSON.stringify({ available: true, durable: true, items: [outlook], sources: [{ source: 'outlook', conn: 'outlook~2', connected: true, hasCredentials: true, syncing: false }] }), { status: 200 });
      if (url.includes('/full'))
        return new Response(JSON.stringify({ messages: [
          { id: 'mm1', from: 'Charan <c@moneyone.in>', date: now, text: 'Please see the assessment.', sent: false,
            attachments: [
              { id: 'f1', name: 'Assessment.pdf', mimetype: 'application/pdf', size: 90347 },
              { id: 'f2', name: 'findings.xlsx', mimetype: 'application/vnd.ms-excel', size: 920496 },
              { id: 'f3', name: 'logo.png', mimetype: 'image/png', size: 900, contentId: 'logo@x', inline: true },
            ] },
        ] }), { status: 200 });
      return new Response('{}', { status: 200 });
    }));
    render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><InboxPage filter={{ view: 'waiting' }} onOpenSession={() => {}} onStartSession={async () => 's1'} /></QueryClientProvider>);
  }
  it('shows the files of an Outlook message, with links that name the account they came from', async () => {
    mountOutlook();
    const files = await screen.findByTestId('gmail-attachments');
    expect(files.textContent).toContain('Assessment.pdf');
    expect(files.textContent).toContain('findings.xlsx');
    const pdf = [...files.querySelectorAll('a')].find((a) => a.textContent?.includes('Assessment.pdf'))!;
    const url = new URL(pdf.getAttribute('href')!, 'http://x');
    // Outlook's own download (with the account), not a Gmail lookup that would fail.
    expect(url.searchParams.get('conn')).toBe('outlook~2');
    expect(url.searchParams.get('message')).toBe('mm1');
    expect(url.searchParams.get('id')).toBe('f1');
  });
  it('lists them in the paperclip panel too, from the same account', async () => {
    mountOutlook();
    await screen.findByTestId('gmail-attachments');
    const trigger = await screen.findByRole('button', { name: /files? in this conversation|attachments/i });
    fireEvent.click(trigger);
    const list = await screen.findByTestId('attachments-list');
    expect(list.textContent).toContain('Assessment.pdf');
    // The per-file links (not "Download all", whose zip route reads the account from the item id).
    const hrefs = [...list.querySelectorAll('a')].map((a) => a.getAttribute('href') ?? '').filter((h) => h.includes('gmail-attachment'));
    expect(hrefs.length).toBeGreaterThan(0);
    expect(hrefs.every((h) => new URL(h, 'http://x').searchParams.get('conn') === 'outlook~2')).toBe(true);
  });
});

describe('Recipients under a message', () => {
  it('shows a cut line with "more", which lists every To and Cc', async () => {
    const cc = Array.from({ length: 6 }, (_, i) => `"Person ${i}, Team" <p${i}@acme.com>`).join(', ');
    vi.stubGlobal('fetch', vi.fn(async (url: string) => {
      if (url.endsWith('/inbox')) return new Response(JSON.stringify({ available: true, durable: true, items: [items[0]], sources: [{ source: 'gmail', connected: true, hasCredentials: true, syncing: false }] }), { status: 200 });
      if (url.includes('/full')) return new Response(JSON.stringify({ messages: [{ id: 'm1', from: 'Jane <jane@acme.com>', to: 'Me <me@x.com>', cc, date: now, text: 'hello', sent: false }] }), { status: 200 });
      return new Response(JSON.stringify({}), { status: 200 });
    }));
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(<QueryClientProvider client={client}><InboxPage filter={{ view: 'waiting' }} onOpenSession={() => {}} onStartSession={async () => 's1'} /></QueryClientProvider>);
    fireEvent.click(await screen.findByTestId('recipients-more'));
    const all = screen.getByTestId('recipients-all');
    // A comma inside a quoted name does not split it.
    expect(all.textContent).toContain('Person 5, Team');
    expect(all.textContent).toContain('p5@acme.com');
    // From (the sender, with their address), To and every Cc.
    expect(all.querySelectorAll('[title]').length).toBe(8);
    expect(all.textContent).toContain('jane@acme.com');
    // The open message shows the sender's address beside the name too.
    expect(screen.getByTestId('msg-from-email').textContent).toBe('<jane@acme.com>');
    fireEvent.click(within(all).getByText('less'));
    expect(screen.queryByTestId('recipients-all')).toBeNull();
  });

  it('puts "less" where "more" was: at the end of the first line, beside the list', async () => {
    const cc = Array.from({ length: 6 }, (_, i) => `p${i}@acme.com`).join(', ');
    vi.stubGlobal('fetch', vi.fn(async (url: string) => {
      if (url.endsWith('/inbox')) return new Response(JSON.stringify({ available: true, durable: true, items: [items[0]], sources: [{ source: 'gmail', connected: true, hasCredentials: true, syncing: false }] }), { status: 200 });
      if (url.includes('/full')) return new Response(JSON.stringify({ messages: [{ id: 'm1', from: 'Jane <jane@acme.com>', to: 'Me <me@x.com>', cc, date: now, text: 'hello', sent: false }] }), { status: 200 });
      return new Response(JSON.stringify({}), { status: 200 });
    }));
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(<QueryClientProvider client={client}><InboxPage filter={{ view: 'waiting' }} onOpenSession={() => {}} onStartSession={async () => 's1'} /></QueryClientProvider>);
    const more = await screen.findByTestId('recipients-more');
    const moreClass = more.className;
    fireEvent.click(more);
    const all = screen.getByTestId('recipients-all');
    const less = screen.getByTestId('recipients-less');
    // A direct child of the row (right of the list), styled as "more" was.
    expect(less.parentElement).toBe(all);
    expect(all.lastElementChild).toBe(less);
    expect(less.className).toBe(moreClass);
  });
});

describe('Long plain-text messages', () => {
  it('folds a long message with "more", and "less" folds it again', async () => {
    const body = Array.from({ length: 60 }, (_, i) => `Line ${i + 1} of a long plain email.`).join('\n');
    vi.stubGlobal('fetch', vi.fn(async (url: string) => {
      if (url.endsWith('/inbox')) return new Response(JSON.stringify({ available: true, durable: true, items: [items[0]], sources: [{ source: 'gmail', connected: true, hasCredentials: true, syncing: false }] }), { status: 200 });
      if (url.includes('/full')) return new Response(JSON.stringify({ messages: [{ id: 'm1', from: 'Jane <jane@acme.com>', date: now, text: body, sent: false }] }), { status: 200 });
      return new Response(JSON.stringify({}), { status: 200 });
    }));
    // jsdom has no layout: give the text a height, as a browser would.
    const spy = vi.spyOn(HTMLElement.prototype, 'scrollHeight', 'get').mockImplementation(function (this: HTMLElement) {
      return this.textContent?.includes('Line 60') ? 1400 : 20;
    });
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(<QueryClientProvider client={client}><InboxPage filter={{ view: 'waiting' }} onOpenSession={() => {}} onStartSession={async () => 's1'} /></QueryClientProvider>);
    const toggle = await screen.findByTestId('long-text-toggle');
    const box = screen.getAllByTestId('long-text').find((b) => b.textContent?.includes('Line 60'))!;
    expect(box.getAttribute('data-folded')).toBe('true');
    expect(toggle.textContent).toBe('more');
    fireEvent.click(toggle);
    expect(box.getAttribute('data-folded')).toBe('false');
    expect(toggle.textContent).toBe('less');
    fireEvent.click(toggle);
    expect(box.getAttribute('data-folded')).toBe('true');
    spy.mockRestore();
  });
});

describe('Draft: send or discard as it is', () => {
  const thread = [
    { id: 'm1', from: 'Jane <jane@acme.com>', date: now, text: 'Can you sign?', sent: false },
    { id: 'm2', from: 'Me <me@x.com>', to: 'ram.kishore@hdfc.bank.in, shruthi.darira@hdfc.bank.in', date: now, text: 'Signed, attached', sent: false, draft: true },
  ];
  const rig = (calls: { m: string; url: string; body?: string }[]) =>
    vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
      if (init?.method) calls.push({ m: init.method, url, body: init.body as string | undefined });
      if (url.endsWith('/inbox')) return new Response(JSON.stringify({ available: true, durable: true, items: [{ ...items[0], hasDraft: true }], sources: [{ source: 'gmail', connected: true, hasCredentials: true, syncing: false }] }), { status: 200 });
      if (url.includes('/full')) return new Response(JSON.stringify({ messages: thread }), { status: 200 });
      if (url.endsWith('/trail')) return new Response(JSON.stringify({ supported: true, messages: [{ lead: 'On Mon, Jane wrote:', text: 'Can you sign?' }] }), { status: 200 });
      return new Response(JSON.stringify({ sent: true, discarded: true }), { status: 200 });
    }));
  const mount = () => {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(<QueryClientProvider client={client}><InboxPage filter={{ view: 'waiting' }} onOpenSession={() => {}} onStartSession={async () => 's1'} /></QueryClientProvider>);
  };

  it('sends the draft without opening it, after naming who it goes to; discard asks too', async () => {
    const calls: { m: string; url: string; body?: string }[] = [];
    rig(calls);
    const confirm = vi.fn(() => false);
    vi.stubGlobal('confirm', confirm);
    mount();
    fireEvent.click(await screen.findByTestId('draft-send-now'));
    // Asked in the page, naming who it goes to, with the earlier emails going under it unless you say otherwise.
    const ask = await screen.findByTestId('draft-send-ask');
    expect(ask.textContent).toContain('Send this draft as it is to ram.kishore@hdfc.bank.in, shruthi.darira@hdfc.bank.in?');
    expect(((await within(ask).findByTestId('draft-send-trail-include')) as HTMLInputElement).checked).toBe(true);
    expect(calls.some((c) => c.url.includes('/send'))).toBe(false);
    fireEvent.click(screen.getByTestId('draft-discard-now'));
    expect(calls.some((c) => c.m === 'DELETE')).toBe(false); // discard asks too (the browser confirm)
    fireEvent.click(within(ask).getByTestId('draft-send-confirm'));
    await waitFor(() => expect(calls.some((c) => c.m === 'POST' && c.url.endsWith(`/inbox/items/${encodeURIComponent(items[0].id)}/drafts/m2/send`))).toBe(true));
    // The default sends nothing special: the earlier emails go under it.
    expect(calls.find((c) => c.url.endsWith('/drafts/m2/send'))!.body).toBeUndefined();
    expect(await screen.findByTestId('draft-sent')).toBeTruthy();
    // No edit happened: nothing was saved over the draft.
    expect(calls.some((c) => c.m === 'PUT')).toBe(false);
  });

  it('can be sent without the earlier emails, and says so', async () => {
    const calls: { m: string; url: string; body?: string }[] = [];
    rig(calls);
    mount();
    fireEvent.click(await screen.findByTestId('draft-send-now'));
    const ask = await screen.findByTestId('draft-send-ask');
    fireEvent.click(await within(ask).findByTestId('draft-send-trail-include'));
    expect(within(ask).getByTestId('draft-send-trail-off').textContent).toContain('Not included');
    fireEvent.click(within(ask).getByTestId('draft-send-confirm'));
    await waitFor(() => expect(calls.some((c) => c.url.endsWith('/drafts/m2/send'))).toBe(true));
    expect(JSON.parse(calls.find((c) => c.url.endsWith('/drafts/m2/send'))!.body!)).toEqual({ noTrail: true });
  });
});

describe('Outlook and Teams replies', () => {
  const ms = (source: 'outlook' | 'teams', id: string, channel?: string) => ({ ...items[0], id, source, conn: source, channel, sender: 'Ravi' });
  it('replies to an Outlook conversation with the mail composer (reply-all from Outlook)', async () => {
    const calls: { url: string; body?: string }[] = [];
    vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
      calls.push({ url, body: init?.body as string });
      if (url.endsWith('/inbox')) return new Response(JSON.stringify({ available: true, durable: true, items: [ms('outlook', 'outlook-conv-C1')], sources: [{ source: 'outlook', conn: 'outlook', connected: true, hasCredentials: true, syncing: false }] }), { status: 200 });
      if (url.includes('/reply-to')) return new Response(JSON.stringify({ to: ['Ravi <ravi@hdfc.bank.in>'], cc: [] }), { status: 200 });
      return new Response(JSON.stringify({ sent: true }), { status: 200 });
    }));
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(<QueryClientProvider client={client}><InboxPage filter={{ view: 'waiting' }} onOpenSession={() => {}} onStartSession={async () => 's1'} /></QueryClientProvider>);
    fireEvent.click(await screen.findByTestId('tool-reply'));
    expect(screen.getByTestId('tool-forward')).toBeTruthy();
    await waitFor(() => expect(screen.getByTestId('recipient-line').textContent).toContain('Ravi'));
    fireEvent.change(editorIn('Reply'), { target: { value: 'Done, KYC attached.' } });
    fireEvent.click(screen.getByTestId('compose-send'));
    await waitFor(() => {
      const sent = calls.find((c) => c.url.endsWith('/outlook-conv-C1/reply'));
      expect(sent && JSON.parse(sent.body!)).toMatchObject({ text: 'Done, KYC attached.', to: ['Ravi <ravi@hdfc.bank.in>'] });
    });
    expect(screen.queryByTestId('thread-files-offer')).toBeNull();
  });
  it('messages a Teams chat from its own box', async () => {
    const calls: { url: string; body?: string }[] = [];
    vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
      calls.push({ url, body: init?.body as string });
      if (url.endsWith('/inbox')) return new Response(JSON.stringify({ available: true, durable: true, items: [ms('teams', 'teams-19:abc@thread.v2', 'Direct message')], sources: [{ source: 'teams', conn: 'teams', connected: true, hasCredentials: true, syncing: false }] }), { status: 200 });
      return new Response(JSON.stringify({ sent: true }), { status: 200 });
    }));
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(<QueryClientProvider client={client}><InboxPage filter={{ view: 'waiting' }} onOpenSession={() => {}} onStartSession={async () => 's1'} /></QueryClientProvider>);
    const box = await screen.findByLabelText('Reply in Teams');
    expect(screen.queryByTestId('tool-reply')).toBeNull();
    fireEvent.change(box, { target: { value: 'on it' } });
    fireEvent.keyDown(box, { key: 'Enter' });
    await waitFor(() => expect(calls.some((c) => c.url.includes(`/items/${encodeURIComponent('teams-19:abc@thread.v2')}/reply`) && JSON.parse(c.body!).text === 'on it')).toBe(true));
  });
});

describe('Sent, awaiting reply', () => {
  it('lists threads where you wrote last, oldest wait first, with how long', async () => {
    const day = 86_400_000;
    const list = [
      { ...items[0], id: 'gmail-thread-a', status: 'done', awaitingSince: new Date(Date.now() - 1 * day - 1000).toISOString(), title: 'Recent ask' },
      { ...items[0], id: 'gmail-thread-b', status: 'done', awaitingSince: new Date(Date.now() - 5 * day).toISOString(), title: 'Old ask' },
      { ...items[0], id: 'gmail-thread-c', status: 'done', title: 'Just done' },
      { ...items[0], id: 'gmail-thread-d', status: 'pending', title: 'Waiting on me' },
    ];
    vi.stubGlobal('fetch', vi.fn(async (url: string) => {
      if (url.endsWith('/inbox')) return new Response(JSON.stringify({ available: true, durable: true, items: list, sources: [{ source: 'gmail', connected: true, hasCredentials: true, syncing: false }] }), { status: 200 });
      return new Response(JSON.stringify({}), { status: 200 });
    }));
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(<QueryClientProvider client={client}><InboxPage filter={{ view: 'awaiting' }} onOpenSession={() => {}} onStartSession={async () => 's1'} /></QueryClientProvider>);
    const rows = await screen.findAllByTestId('inbox-row');
    expect(rows.map((r) => r.textContent?.includes('Old ask') ? 'old' : r.textContent?.includes('Recent ask') ? 'recent' : '?')).toEqual(['old', 'recent']);
    expect(rows[0].textContent).toContain('No reply · 5 days');
    expect(rows[1].textContent).toContain('No reply · 1 day');
    expect(screen.getByText('Sent, awaiting reply')).toBeTruthy();
  });
});

describe('Undo / redo', () => {
  it('marks done, undoes it (from the note or ⌘Z), and redoes it', async () => {
    const { resetUndo } = await import('../lib/undo');
    resetUndo();
    const patches: { id: string; body: unknown }[] = [];
    let status = 'pending';
    vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
      if (url.endsWith('/inbox')) return new Response(JSON.stringify({ available: true, durable: true, items: [{ ...items[0], status }], sources: [{ source: 'gmail', connected: true, hasCredentials: true, syncing: false }] }), { status: 200 });
      if (init?.method === 'PATCH') {
        const b = JSON.parse(String(init.body));
        patches.push({ id: decodeURIComponent(url.split('/items/')[1]), body: b });
        if (b.status) status = b.status;
        return new Response(JSON.stringify({ ...items[0], status }), { status: 200 });
      }
      return new Response(JSON.stringify({}), { status: 200 });
    }));
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(<QueryClientProvider client={client}><InboxPage filter={{ view: 'waiting' }} onOpenSession={() => {}} onStartSession={async () => 's1'} /></QueryClientProvider>);
    await screen.findByTestId('inbox-row');
    expect((screen.getByTestId('undo') as HTMLButtonElement).disabled).toBe(true);
    fireEvent.keyDown(window, { key: 'e' });
    await waitFor(() => expect(patches.at(-1)?.body).toEqual({ status: 'done' }));
    expect(screen.getByTestId('inbox-notice').textContent).toContain('Marked done');
    expect(screen.getByTestId('undo').getAttribute('title')).toBe('Undo: Marked done (⌘Z)');
    // Undo from the note.
    fireEvent.click(screen.getByTestId('notice-undo'));
    await waitFor(() => expect(patches.at(-1)?.body).toEqual({ status: 'pending' }));
    await waitFor(() => expect(screen.getByTestId('inbox-notice').textContent).toContain('Undone: Marked done'));
    // Redo with ⇧⌘Z, then undo again with ⌘Z.
    fireEvent.keyDown(window, { key: 'z', metaKey: true, shiftKey: true });
    await waitFor(() => expect(patches.at(-1)?.body).toEqual({ status: 'done' }));
    fireEvent.keyDown(window, { key: 'z', metaKey: true });
    await waitFor(() => expect(patches.at(-1)?.body).toEqual({ status: 'pending' }));
    expect(patches.every((p) => p.id === items[0].id)).toBe(true);
  });
});

describe('Triage: correct a suggestion', () => {
  it('edits the read, sends it to be learned, and shows yours with what it learned', async () => {
    const read = { ask: 'HDFC lists 9 ageing tickets; join the call', urgency: 'high', forMe: true, suggestion: 'task', reason: 'call today', updatedAt: now };
    const puts: unknown[] = [];
    vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
      if (url.endsWith('/inbox')) return new Response(JSON.stringify({ available: true, durable: true, items: [{ ...items[0], triage: read }], sources: [{ source: 'gmail', connected: true, hasCredentials: true, syncing: false }] }), { status: 200 });
      if (init?.method === 'PUT' && url.endsWith('/triage')) {
        const b = JSON.parse(String(init.body));
        puts.push(b);
        return new Response(JSON.stringify({ triage: { ...read, ...b, decision: 'corrected', correction: b.note }, memory: 'mem_1', learned: ['suggest reply (not task)', 'urgency normal (not high)'] }), { status: 200 });
      }
      return new Response(JSON.stringify({}), { status: 200 });
    }));
    const client = new QueryClient({ defaultOptions: { queries: { retry: false, staleTime: Infinity } } });
    render(<QueryClientProvider client={client}><InboxPage filter={{ view: 'waiting' }} onOpenSession={() => {}} onStartSession={async () => 's1'} /></QueryClientProvider>);
    await screen.findByTestId('triage-card');
    fireEvent.click(screen.getByTestId('triage-edit'));
    const form = screen.getByTestId('triage-edit-form');
    fireEvent.change(within(form).getByLabelText('What is asked'), { target: { value: 'HDFC: only RH21415 is ours' } });
    fireEvent.click(within(within(form).getByRole('radiogroup', { name: 'Next step' })).getByRole('radio', { name: 'Reply' }));
    fireEvent.click(within(within(form).getByRole('radiogroup', { name: 'Urgency' })).getByRole('radio', { name: 'Normal' }));
    fireEvent.change(within(form).getByLabelText('Why'), { target: { value: 'only the Equal items matter' } });
    fireEvent.click(screen.getByTestId('triage-save'));
    await waitFor(() => expect(puts).toHaveLength(1));
    expect(puts[0]).toMatchObject({ ask: 'HDFC: only RH21415 is ours', urgency: 'normal', forMe: true, suggestion: 'reply', note: 'only the Equal items matter' });
    const card = await screen.findByTestId('triage-card');
    expect(card.textContent).toContain('Your correction');
    expect(card.textContent).toContain('only RH21415 is ours');
    expect(screen.getByTestId('triage-learned').textContent).toContain('suggest reply (not task)');
    expect(card.getAttribute('data-suggestion')).toBe('reply');
  });
});

describe('Triage rules', () => {
  it('offers a rule for a pattern you keep accepting, and shows what a rule did with Undo', async () => {
    window.localStorage.removeItem('jcode-manager.inbox-split');
    const done = { ...items[0], status: 'pending' as const, fullContent: '--- d ---\nFrom: Jane <jane@acme.com>\n\nhi', triage: { ask: 'Acme: renewal', urgency: 'normal', forMe: true, suggestion: 'done', updatedAt: now, auto: 'Marked done by your rule: from:acme.com', decision: 'accepted' } };
    let added: unknown = null;
    vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
      if (url.endsWith('/inbox')) return new Response(JSON.stringify({ available: true, durable: true, items: [done], sources: [{ source: 'gmail', connected: true, hasCredentials: true, syncing: false }] }), { status: 200 });
      if (url.endsWith('/inbox/triage/rules') && init?.method === 'POST') {
        added = JSON.parse(String(init.body));
        return new Response(JSON.stringify({ id: 'r1', ...(added as object), applied: 0, createdAt: now }), { status: 200 });
      }
      if (url.endsWith('/inbox/triage/rules')) return new Response(JSON.stringify({ enabled: true, rules: [], offers: [{ match: 'from:acme.com', action: 'task', count: 3, example: 'x' }] }), { status: 200 });
      return new Response(JSON.stringify({ items: [] }), { status: 200 });
    }));
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(<QueryClientProvider client={client}><InboxPage filter={{ view: 'waiting' }} onOpenSession={() => {}} onStartSession={async () => 's1'} /></QueryClientProvider>);
    expect((await screen.findByTestId('rule-note')).textContent).toContain('by your rule: from:acme.com');
    const offer = await screen.findByTestId('rule-offer');
    expect(offer.textContent).toContain('3 times');
    expect(offer.textContent).toContain('make them tasks');
    // It makes a routine now, and says where to manage it.
    expect(offer.textContent).toContain('This makes a routine');
    expect(offer.textContent).toContain('Toolkit → Routines');
    expect(offer.textContent).not.toContain('Preferences');
    expect(screen.getByTestId('rule-offer-accept').textContent).toBe('Make it a routine');
    fireEvent.click(screen.getByTestId('rule-offer-accept'));
    await waitFor(() => expect(added).toMatchObject({ match: 'from:acme.com', action: 'task' }));
  });
});

describe('Several accounts of one kind', () => {
  it('lists each account in the rail, filters by it, says which one a message came to, and can add another', async () => {
    window.localStorage.removeItem('jcode-manager.inbox-split');
    const mine = { ...items[0], id: 'gmail-thread-a', conn: 'gmail', title: 'For me' };
    const support = { ...items[0], id: 'gmail-thread-b~2', conn: 'gmail~2', title: 'For support' };
    const posts: string[] = [];
    vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
      if (init?.method === 'POST') posts.push(url);
      if (url.endsWith('/inbox'))
        return new Response(JSON.stringify({ available: true, durable: true, items: [mine, support], sources: [
          { source: 'gmail', conn: 'gmail', connected: true, hasCredentials: true, syncing: false, account: 'me@acme.com' },
          { source: 'gmail', conn: 'gmail~2', connected: true, hasCredentials: true, syncing: false, account: 'support@acme.com' },
        ] }), { status: 200 });
      if (url.includes('/connect')) return new Response(JSON.stringify({ url: 'https://accounts.google.com/x' }), { status: 200 });
      return new Response(JSON.stringify({ items: [] }), { status: 200 });
    }));
    vi.stubGlobal('open', vi.fn());
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    function Harness() {
      const [filter, setFilter] = React.useState<InboxFilter>({ view: 'waiting' });
      return (
        <>
          <InboxRail filter={filter} onFilter={setFilter} />
          <InboxPage filter={filter} onOpenSession={() => {}} onStartSession={async () => 's1'} />
          <SourceCard state={{ source: 'gmail', conn: 'gmail~2', connected: true, hasCredentials: true, syncing: false, account: 'support@acme.com' }} addAnother />
        </>
      );
    }
    render(<QueryClientProvider client={client}><Harness /></QueryClientProvider>);
    const rail = await screen.findByTestId('inbox-rail');
    // Named by account only, not "Gmail · …".
    const supportEntry = await within(rail).findByText('support@acme.com');
    expect(within(rail).getByText('me@acme.com')).toBeTruthy();
    expect(rail.textContent).not.toContain('Gmail ·');
    fireEvent.click(supportEntry);
    await waitFor(() => expect(screen.getAllByTestId('inbox-row')).toHaveLength(1));
    expect(screen.getByTestId('inbox-row').textContent).toContain('For support');
    expect((await screen.findByTestId('item-account')).textContent).toBe('support@acme.com');
    fireEvent.click(screen.getByTestId('add-account-gmail'));
    await waitFor(() => expect(posts.some((u) => u.includes('/inbox/sources/gmail~2/connect?another=1'))).toBe(true));
  });
});

describe('Adding a Microsoft account', () => {
  it('picks the organisation (no form); a ready one signs in at once, a new one asks its secret once', async () => {
    const bodies: unknown[] = [];
    let saved: unknown = null;
    let ready = { moneyone: true, onemoney: false };
    vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
      if (url.includes('/microsoft/orgs')) {
        if (init?.method === 'PUT') {
          saved = JSON.parse(String(init.body));
          ready = { ...ready, onemoney: true };
        }
        return new Response(JSON.stringify({ items: [{ domain: 'moneyone.in', label: 'MoneyOne', ready: ready.moneyone }, { domain: 'onemoney.in', label: 'OneMoney', ready: ready.onemoney }] }), { status: 200 });
      }
      if (url.includes('/connect')) {
        bodies.push(init?.body ? JSON.parse(String(init.body)) : null);
        return new Response(JSON.stringify({ url: 'https://login.microsoftonline.com/x' }), { status: 200 });
      }
      return new Response(JSON.stringify({ available: true, items: [], sources: [] }), { status: 200 });
    }));
    vi.stubGlobal('open', vi.fn());
    render(<QueryClientProvider client={new QueryClient()}><SourceCard state={{ source: 'outlook', conn: 'outlook', connected: true, hasCredentials: true, syncing: false, account: 'me@moneyone.in' }} addAnother /></QueryClientProvider>);
    fireEvent.click(screen.getByTestId('add-account-outlook'));
    // No client id / tenant fields any more.
    await screen.findByTestId('ms-org-moneyone.in');
    expect(screen.queryByLabelText('Application (client) ID')).toBeNull();
    fireEvent.click(screen.getByTestId('ms-org-onemoney.in'));
    expect(screen.getByTestId('ms-org-onemoney.in').textContent).toContain('first time');
    fireEvent.change(screen.getByLabelText('Client secret'), { target: { value: 'abc~secret' } });
    fireEvent.click(screen.getByTestId('ms-add-connect'));
    await waitFor(() => expect(bodies).toEqual([{ org: 'onemoney.in' }]));
    expect(saved).toEqual({ domain: 'onemoney.in', clientSecret: 'abc~secret' });
  });
});

describe('Assistant: forward', () => {
  it('the Inbox offers inbox.forward, which sends the thread to the addresses given and needs a confirm', async () => {
    const { useActiveAssistantProvider } = await import('../lib/assistant');
    let forwarded: unknown = null;
    vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
      if (url.endsWith('/inbox')) return new Response(JSON.stringify({ available: true, durable: true, items: [items[0]], sources: [{ source: 'gmail', conn: 'gmail', connected: true, hasCredentials: true, syncing: false }] }), { status: 200 });
      // The assistant runs the server's inbox_forward tool (MCP Phase 0).
      if (url.includes('/tools/inbox_forward')) {
        const { args } = JSON.parse(String(init?.body));
        forwarded = { to: args.to, text: args.text };
        return new Response(JSON.stringify({ text: `Forwarded to ${args.to.join(', ')}` }), { status: 200 });
      }
      return new Response(JSON.stringify({}), { status: 200 });
    }));
    let provider: ReturnType<typeof useActiveAssistantProvider> = null;
    function Probe() {
      provider = useActiveAssistantProvider();
      return null;
    }
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(<QueryClientProvider client={client}><InboxPage filter={{ view: 'waiting' }} onOpenSession={() => {}} onStartSession={async () => 's1'} /><Probe /></QueryClientProvider>);
    await screen.findAllByTestId('inbox-row');
    const spec = provider!.actions.find((a) => a.type === 'inbox.forward')!;
    expect(spec).toBeTruthy();
    expect(spec.confirm).not.toBe(false);
    await expect(spec.run({ id: items[0].id, to: 'nobody', text: '' })).rejects.toThrow('email address');
    expect(await spec.run({ id: items[0].id, to: 'legal@acme.com, ops@acme.com', text: 'FYI, see below.' })).toBe('Forwarded to legal@acme.com, ops@acme.com');
    expect(forwarded).toEqual({ to: ['legal@acme.com', 'ops@acme.com'], text: 'FYI, see below.' });
  });
});

describe('Load HTML on every email', () => {
  it('shows Load HTML for HTML mail, and a disabled one (with why) for plain-text mail', async () => {
    window.localStorage.setItem('dispatch.mail-view', 'plain');
    window.localStorage.removeItem('jcode-manager.inbox-split');
    vi.stubGlobal('fetch', vi.fn(async (url: string) => {
      if (url.endsWith('/inbox')) return new Response(JSON.stringify({ available: true, durable: true, items: [items[0]], sources: [{ source: 'gmail', conn: 'gmail', connected: true, hasCredentials: true, syncing: false }] }), { status: 200 });
      if (url.includes('/full'))
        return new Response(JSON.stringify({ messages: [
          { id: 'm1', from: 'Jane <jane@acme.com>', date: now, text: 'Plain only', sent: false },
          { id: 'm2', from: 'Jane <jane@acme.com>', date: now, text: 'Rich one', html: '<p>Rich one</p>', sent: false },
        ] }), { status: 200 });
      return new Response(JSON.stringify({}), { status: 200 });
    }));
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(<QueryClientProvider client={client}><InboxPage filter={{ view: 'waiting' }} onOpenSession={() => {}} onStartSession={async () => 's1'} /></QueryClientProvider>);
    // Both open (a short thread opens every message): one Load HTML
    // works, the plain one's is disabled.
    await waitFor(() => expect(screen.getByTestId('load-html')).toBeTruthy());
    await waitFor(() => expect(screen.getByTestId('load-html-none')).toBeTruthy());
    const none = screen.getByTestId('load-html-none') as HTMLButtonElement;
    expect(none.disabled).toBe(true);
    expect(none.title).toContain('plain text');
  });
});

describe('Assistant: Slack message to anyone', () => {
  it('offers slack.message, which DMs the person (by email or name) after a confirm', async () => {
    const { useActiveAssistantProvider } = await import('../lib/assistant');
    let sent: unknown = null;
    vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
      if (url.endsWith('/inbox')) return new Response(JSON.stringify({ available: true, durable: true, items: [items[0]], sources: [{ source: 'gmail', conn: 'gmail', connected: true, hasCredentials: true, syncing: false }] }), { status: 200 });
      if (url.includes('/tools/slack_message')) {
        sent = JSON.parse(String(init?.body)).args;
        return new Response(JSON.stringify({ text: 'Sent to Saahil Sinha on Slack' }), { status: 200 });
      }
      return new Response(JSON.stringify({}), { status: 200 });
    }));
    let provider: ReturnType<typeof useActiveAssistantProvider> = null;
    function Probe() {
      provider = useActiveAssistantProvider();
      return null;
    }
    render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><InboxPage filter={{ view: 'waiting' }} onOpenSession={() => {}} onStartSession={async () => 's1'} /><Probe /></QueryClientProvider>);
    await screen.findAllByTestId('inbox-row');
    const spec = provider!.actions.find((a) => a.type === 'slack.message')!;
    expect(spec.confirm).not.toBe(false);
    expect(await spec.run({ to: 'saahil@moneyone.in', text: 'Anything needed from our side for the RBI audit?' })).toBe('Sent to Saahil Sinha on Slack');
    expect(sent).toEqual({ to: 'saahil@moneyone.in', text: 'Anything needed from our side for the RBI audit?' });
  });
});

describe('sameText', () => {
  it('matches a sent reply to Gmail’s copy despite spacing and the quote under it', async () => {
    const { sameText } = await import('./Inbox');
    expect(sameText('Thank you for the IPs.\r\n\r\n\r\nWe’ll configure them over the weekend.\n\nOn Tue, Rahul wrote:\n> hi', 'Thank you for the IPs.\n\nWe’ll configure them over the weekend.')).toBe(true);
    expect(sameText('Something else', 'Thank you')).toBe(false);
  });
});

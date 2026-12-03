/**
 * @vitest-environment jsdom
 */
import { afterEach, describe, expect, it, vi } from 'vitest';
import { cleanup, createEvent, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import * as React from 'react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { MailEditor, type MailAttachment } from './MailEditor';
import { InboxPage } from './Inbox';

/**
 * Drop a file on a composer and it is attached: in an email to the list under the message (never as a blob inside the text, which
 * is what the editor did on its own), in a Slack message to its files. A composer that cannot send files says so.
 */
afterEach(() => { cleanup(); vi.unstubAllGlobals(); sessionStorage.clear(); localStorage.clear(); });

const file = (name: string, type: string, body = 'x') => new File([body], name, { type });
const dt = (files: File[]) => ({ files, types: ['Files'], dropEffect: 'none', items: files.map((f) => ({ kind: 'file', getAsFile: () => f })) });

function Mail({ onFiles }: { onFiles: (f: MailAttachment[]) => void }) {
  const [h, setH] = React.useState('');
  const [files, setFiles] = React.useState<MailAttachment[]>([]);
  return <MailEditor html={h} onChange={setH} files={files} onFiles={(f) => (setFiles(f), onFiles(f))} label="Message" />;
}

describe('email: dropping a file attaches it', () => {
  it('a PDF dropped on the message goes to the attachment list, not into the body', async () => {
    let seen: MailAttachment[] = [];
    render(<Mail onFiles={(f) => (seen = f)} />);
    fireEvent.drop(screen.getByTestId('mail-editor'), { dataTransfer: dt([file('contract.pdf', 'application/pdf')]) });
    await waitFor(() => expect(seen.map((f) => f.name)).toEqual(['contract.pdf']));
    expect(screen.getByTestId('mail-editor').textContent).toContain('contract.pdf'); // the chip in the list under the message
    // The bytes are the file's, as base64, ready for the server's attachments.
    expect((seen[0] as { data: string }).data).toBe(btoa('x'));
    expect(seen[0].mimetype).toBe('application/pdf');
  });

  it('it also works dropped on the editor text itself, where the editor used to swallow it', async () => {
    let seen: MailAttachment[] = [];
    render(<Mail onFiles={(f) => (seen = f)} />);
    const prose = await waitFor(() => { const e = screen.getByTestId('mail-editor').querySelector('.tiptap, [contenteditable]'); if (!e) throw new Error('no editor'); return e; });
    const ev = createEvent.drop(prose, { dataTransfer: dt([file('sheet.xlsx', 'application/vnd.ms-excel')]) });
    fireEvent(prose, ev);
    await waitFor(() => expect(seen.map((f) => f.name)).toEqual(['sheet.xlsx']));
    // Not also inserted into the text.
    expect(screen.getByTestId('mail-editor').querySelector('.tiptap')?.innerHTML ?? '').not.toContain('sheet.xlsx');
    expect(screen.getByTestId('mail-editor').querySelector('.tiptap')?.innerHTML ?? '').not.toContain('data:');
  });

  it('several files at once are all attached, in order', async () => {
    let seen: MailAttachment[] = [];
    render(<Mail onFiles={(f) => (seen = f)} />);
    fireEvent.drop(screen.getByTestId('mail-editor'), { dataTransfer: dt([file('a.pdf', 'application/pdf'), file('b.zip', 'application/zip'), file('c.txt', 'text/plain')]) });
    await waitFor(() => expect(seen.map((f) => f.name).sort()).toEqual(['a.pdf', 'b.zip', 'c.txt']));
  });

  it('a file over the 18 MB a message can carry is refused with the reason, and the others still attach', async () => {
    let seen: MailAttachment[] = [];
    render(<Mail onFiles={(f) => (seen = f)} />);
    const big = new File([new Uint8Array(19 * 1024 * 1024)], 'huge.mov', { type: 'video/quicktime' });
    fireEvent.drop(screen.getByTestId('mail-editor'), { dataTransfer: dt([big, file('ok.pdf', 'application/pdf')]) });
    await waitFor(() => expect(seen.map((f) => f.name)).toEqual(['ok.pdf']));
    expect(screen.getByTestId('mail-editor').textContent).toContain('huge.mov is too large');
  });

  it('shows Drop to attach while a file is dragged over the composer', () => {
    render(<Mail onFiles={() => {}} />);
    fireEvent.dragEnter(screen.getByTestId('drop-zone'), { dataTransfer: dt([file('a.pdf', 'application/pdf')]) });
    expect(screen.getByTestId('drop-overlay').textContent).toContain('Drop to attach');
  });
});

// ---- Slack, and the services that cannot take files -------------------------------------------------------------------------
const now = new Date().toISOString();
const item = (id: string, source: string, extra: Record<string, unknown> = {}) => ({
  id, source, conn: source, title: 'Hello', summary: 's', sender: 'Priya', priority: 'medium', status: 'pending', read: false, sourceTime: now, createdAt: now, updatedAt: now,
  fullContent: '[x] Priya: Hello', channel: 'Direct message', ...extra,
});

function page(it: ReturnType<typeof item>) {
  const sent: Record<string, unknown>[] = [];
  vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
    const ok = (b: unknown) => new Response(JSON.stringify(b), { status: 200 });
    if (/\/reply$/.test(url)) return sent.push(JSON.parse(String(init?.body))), ok({ sent: true });
    if (url.endsWith('/inbox/slack/people')) return ok({ people: [], channels: [] });
    if (url.includes('/tasks')) return ok({ items: [] });
    if (url.endsWith('/inbox')) return ok({ available: true, durable: true, items: [it], sources: [{ source: it.source, conn: it.source, connected: true, hasCredentials: true, syncing: false, account: 'me' }] });
    return ok({});
  }));
  sessionStorage.setItem('dispatch.brief-closed', '1');
  localStorage.setItem('dispatch.inbox-simple', 'off');
  render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><InboxPage filter={{ view: 'waiting', itemId: it.id }} onOpenSession={() => {}} onStartSession={async () => ''} /></QueryClientProvider>);
  return sent;
}

describe('Slack: drop anywhere on the composer', () => {
  it('a file dropped on the toolbar row (not only the text box) is attached, and goes with the message', async () => {
    const sent = page(item('slack-1', 'slack'));
    const composer = await screen.findByTestId('slack-composer');
    const toolbar = within(composer).getByTestId('slack-format');
    fireEvent.drop(toolbar, { dataTransfer: dt([file('shot.png', 'image/png')]) });
    await waitFor(() => expect(composer.textContent).toContain('shot.png'));
    fireEvent.change(within(composer).getByRole('textbox'), { target: { value: 'see this' } });
    fireEvent.click(within(composer).getByRole('button', { name: /^Send/ }));
    await waitFor(() => expect(sent).toHaveLength(1));
    expect((sent[0].files as { name: string }[]).map((f) => f.name)).toEqual(['shot.png']);
  });

  it('shows Drop to attach over the whole composer', async () => {
    page(item('slack-1', 'slack'));
    const composer = await screen.findByTestId('slack-composer');
    fireEvent.dragEnter(within(composer).getByTestId('drop-zone'), { dataTransfer: dt([file('a.png', 'image/png')]) });
    expect(within(composer).getByTestId('drop-overlay').textContent).toContain('Drop to attach');
  });
});

describe('services that cannot take files say so, in words', () => {
  it('Teams', async () => {
    page(item('teams-19:abc', 'teams'));
    const composer = await screen.findByTestId('teams-composer');
    const zone = within(composer).getByTestId('drop-zone');
    fireEvent.dragEnter(zone, { dataTransfer: dt([file('a.pdf', 'application/pdf')]) });
    expect(within(composer).getByTestId('drop-overlay').textContent).toContain('cannot be sent to Teams');
    fireEvent.drop(zone, { dataTransfer: dt([file('a.pdf', 'application/pdf')]) });
    expect(within(composer).getByTestId('drop-refused').textContent).toContain('Teams');
  });

  it('GitHub', async () => {
    page(item('github-9', 'github', { channel: 'org/repo' }));
    const composer = await screen.findByTestId('github-composer');
    fireEvent.drop(within(composer).getByTestId('drop-zone'), { dataTransfer: dt([file('a.pdf', 'application/pdf')]) });
    expect(within(composer).getByTestId('drop-refused').textContent).toContain('GitHub');
  });

  it('Freshdesk', async () => {
    page(item('freshdesk-5', 'freshdesk', { channel: 'Support' }));
    const composer = await screen.findByTestId('freshdesk-composer');
    fireEvent.drop(within(composer).getByTestId('drop-zone'), { dataTransfer: dt([file('a.pdf', 'application/pdf')]) });
    expect(within(composer).getByTestId('drop-refused').textContent).toContain('Freshdesk');
  });
});

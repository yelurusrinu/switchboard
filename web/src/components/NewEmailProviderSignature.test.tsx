/**
 * @vitest-environment jsdom
 */
import { afterEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { InboxPage } from './Inbox';
import { editorIn } from '../lib/mailSelection';

/** A new email starts with the signature the mail provider (Gmail) has for the account, as a reply does. */

afterEach(() => (vi.unstubAllGlobals(), sessionStorage.clear(), localStorage.clear()));

const GMAIL_SIG =
  '<div dir="ltr" class="gmail_signature"><div dir="ltr"><div>Bhargava Chinthoju<br></div><div>Architect, Equal</div><div><img src="https://ci3.googleusercontent.com/mail-sig/AIorK4x" width="200" height="100"><br></div></div></div>';
const sources = [{ source: 'gmail', conn: 'gmail', connected: true, hasCredentials: true, syncing: false, account: 'me@x.in', settings: { signature: 'Thanks, own' } }];

let calls: { url: string; body?: string }[] = [];
function page() {
  calls = [];
  sessionStorage.setItem('dispatch.brief-closed', '1');
  vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
    calls.push({ url, body: init?.body ? String(init.body) : undefined });
    const ok = (b: unknown) => new Response(JSON.stringify(b), { status: 200 });
    if (url.includes('/inbox/signature')) return ok({ html: GMAIL_SIG, source: 'gmail' });
    if (url.endsWith('/inbox/compose')) return ok({ sent: true });
    if (url.endsWith('/inbox/slack/people')) return ok({ people: [], channels: [] });
    if (url.includes('/tasks')) return ok({ items: [] });
    if (url.endsWith('/inbox')) return ok({ available: true, durable: true, items: [], sources });
    return ok({});
  }));
  render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><InboxPage filter={{ view: 'waiting' }} onFilter={() => {}} onOpenSession={() => {}} onStartSession={async () => ''} /></QueryClientProvider>);
}
const editor = () => editorIn(screen.getByLabelText('Message')) as unknown as { getHTML(): string; state: { doc: { textContent: string } } };
const shown = () => screen.queryByTestId('provider-signature');

describe('a new email shows the mail provider\'s signature as the provider has it', () => {
  it('shows Gmail\'s signature under the editor, with the logo at 200 by 100, and not the app\'s own text one', async () => {
    page();
    fireEvent.click(await screen.findByTestId('compose-new'));
    await screen.findByTestId('new-email');
    await waitFor(() => expect(shown()).not.toBeNull());
    expect(shown()!.textContent).toContain('Bhargava Chinthoju');
    const img = shown()!.querySelector('img')!;
    expect(img.getAttribute('width')).toBe('200');
    expect(img.getAttribute('height')).toBe('100');
    // The starting own text signature leaves the editor once Gmail's has arrived (a moment later, not the same instant).
    await waitFor(() => expect(editor().state.doc.textContent).not.toContain('Thanks, own'));
    expect(editor().getHTML()).not.toContain('mail-sig');
  });

  it('sends the signature block as the provider has it, and the words without it', async () => {
    page();
    await screen.findByTestId('compose-new');
    window.dispatchEvent(new CustomEvent('inbox:reopen-new', { detail: { toList: ['a@b.com'], subject: 'Hello' } }));
    await screen.findByTestId('new-email');
    await waitFor(() => expect(shown()).not.toBeNull());
    await waitFor(() => expect((screen.getByTestId('new-email-send') as HTMLButtonElement).disabled).toBe(false));
    fireEvent.click(screen.getByTestId('new-email-send'));
    const anyway = await screen.findByTestId('send-anyway').catch(() => null);
    if (anyway) fireEvent.click(anyway);
    await waitFor(() => expect(calls.some((c) => c.url.endsWith('/inbox/compose'))).toBe(true));
    const sent = JSON.parse(calls.find((c) => c.url.endsWith('/inbox/compose'))!.body!) as { html?: string; signature?: string };
    expect(sent.signature).toContain('mail-sig/AIorK4x');
    expect(sent.signature).toContain('width="200"');
    expect(sent.html ?? '').not.toContain('Bhargava Chinthoju');
  });

  it('with the signature removed from this message, none is sent', async () => {
    page();
    await screen.findByTestId('compose-new');
    window.dispatchEvent(new CustomEvent('inbox:reopen-new', { detail: { toList: ['a@b.com'], subject: 'Hello' } }));
    await screen.findByTestId('new-email');
    await waitFor(() => expect(shown()).not.toBeNull());
    fireEvent.click(screen.getByLabelText('Remove the signature from this message'));
    fireEvent.click(screen.getByTestId('new-email-send'));
    const anyway = await screen.findByTestId('send-anyway').catch(() => null);
    if (anyway) fireEvent.click(anyway);
    await waitFor(() => expect(calls.some((c) => c.url.endsWith('/inbox/compose'))).toBe(true));
    const sent = JSON.parse(calls.find((c) => c.url.endsWith('/inbox/compose'))!.body!) as { html?: string; signature?: string };
    expect(sent.signature).toBeUndefined();
  });
});

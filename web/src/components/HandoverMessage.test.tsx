/**
 * @vitest-environment jsdom
 */
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { ExpertPicker, SendPreview, composeHandover, handoverBrief, handoverContext, sizeOf, type HandoverTarget } from './Handover';
import type { InboxItem } from '../lib/api';

// Handing over: a short optional ask in front, the conversation behind it, all of it readable and
// editable before it goes. The ask used to be a "Please:" at the very end of a long email.

const LONG = 'Line of the email. '.repeat(400);
const item: InboxItem = {
  id: 'gmail-thread-p', source: 'gmail', title: 'Access revocation', summary: 'short', sender: 'Bala', priority: 'medium', status: 'pending', read: false,
  sourceTime: new Date().toISOString(), externalUrl: 'https://mail.example/x', fullContent: `From: Bala\n\n${LONG}`,
};
const ROOT = '/Users/me/workspaces/me';

afterEach(() => (vi.unstubAllGlobals(), localStorage.clear()));
beforeEach(() => localStorage.clear());

function stub(sessions: unknown[] = []) {
  vi.stubGlobal('fetch', vi.fn(async (url: string) => {
    if (url.includes('/browse')) return new Response(JSON.stringify({ path: ROOT, parent: '', root: ROOT, items: [] }), { status: 200 });
    if (url.includes('/sessions')) return new Response(JSON.stringify({ items: sessions }), { status: 200 });
    return new Response(JSON.stringify({ items: [] }), { status: 200 });
  }));
}
const mount = (props: Partial<React.ComponentProps<typeof ExpertPicker>>, onPick: (t: HandoverTarget) => void) =>
  render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><ExpertPicker item={item} context={handoverContext(item)} onPick={onPick} {...props} /></QueryClientProvider>);

describe('the message an expert gets', () => {
  it('leads with what you want, then the conversation, and never ends on a dangling "Please:"', () => {
    const m = composeHandover(item, 'Remove his AWS access, read only first.');
    expect(m.startsWith('Remove his AWS access, read only first.\n\nI\'m handing you an email from Bala')).toBe(true);
    expect(m).toContain('Link: https://mail.example/x');
    expect(m).toContain('--- Conversation ---');
    expect(m.trimEnd().endsWith('--- End ---')).toBe(true);
    expect(m).not.toMatch(/Please:\s*$/);
  });
  it('with no ask it is just the conversation, as a heads-up', () => {
    expect(composeHandover(item, '   ')).toBe(handoverContext(item));
    expect(composeHandover(item, '').startsWith("I'm handing you an email")).toBe(true);
  });
  it('keeps the old brief (a trailing "Please:") for the pet\'s shortcuts', () => {
    expect(handoverBrief(item).trimEnd().endsWith('Please:')).toBe(true);
  });
  it('cuts a very long conversation to a size, and says how big what is sent is', () => {
    expect(handoverContext({ ...item, fullContent: 'x'.repeat(50000) }).length).toBeLessThan(12300);
    expect(sizeOf('abc')).toBe('3 bytes');
    expect(sizeOf('x'.repeat(2500))).toBe('3 KB');
    expect(sizeOf('x'.repeat(1_500_000))).toBe('1.5 MB');
  });
});

describe('the hand-over picker with a short ask', () => {
  it('to an existing expert: sends the ask in front of the conversation, and the box holds only the ask', async () => {
    stub([{ sessionId: 's-aws', title: 'EPFO Debug', project: 'epfo', workingDir: '/w/epfo', state: 'IDLE', updatedAt: new Date().toISOString() }]);
    const onPick = vi.fn<(t: HandoverTarget) => void>();
    mount({ item: { ...item, sessionId: 's-aws' } }, onPick);
    const box = (await screen.findByLabelText('What should the expert do with this? (optional)')) as HTMLTextAreaElement;
    expect(box.value).toBe('');
    fireEvent.change(box, { target: { value: 'Look at the IAM user first.' } });
    fireEvent.click(await screen.findByRole('button', { name: 'Hand over' }));
    const t = onPick.mock.calls[0][0];
    expect(t).toMatchObject({ kind: 'existing', sessionId: 's-aws' });
    expect((t as { prompt: string }).prompt.startsWith('Look at the IAM user first.\n\n')).toBe(true);
    expect((t as { prompt: string }).prompt).toContain('Line of the email.');
  });

  it('to an existing expert with no ask: still sends (the conversation is a heads-up)', async () => {
    stub([{ sessionId: 's-aws', title: 'EPFO Debug', project: 'epfo', workingDir: '/w/epfo', state: 'IDLE', updatedAt: new Date().toISOString() }]);
    const onPick = vi.fn<(t: HandoverTarget) => void>();
    mount({ item: { ...item, sessionId: 's-aws' } }, onPick);
    await screen.findByLabelText('What should the expert do with this? (optional)');
    const send = await screen.findByRole('button', { name: 'Hand over' });
    expect((send as HTMLButtonElement).disabled).toBe(false);
    fireEvent.click(send);
    expect((onPick.mock.calls[0][0] as { prompt: string }).prompt).toBe(handoverContext(item));
  });

  it('to a new expert: the ask box is the session\'s first line, and what is sent has the conversation behind it', async () => {
    stub();
    const onPick = vi.fn<(t: HandoverTarget) => void>();
    mount({}, onPick);
    const box = await screen.findByPlaceholderText('What should the expert do with this? (optional)');
    fireEvent.change(box, { target: { value: 'Find the root cause.' } });
    fireEvent.click(await screen.findByLabelText('Start this session'));
    await waitFor(() => expect(onPick).toHaveBeenCalled());
    const t = onPick.mock.calls[0][0] as { kind: string; prompt: string; workingDir: string };
    expect(t.kind).toBe('new');
    // No folder was chosen, so the SERVER chooses (default agent location, else the Switchboard home). The page no longer
    // sends the folder picker's root, which is the whole Mac in the desktop app.
    expect(t.workingDir).toBe('');
    expect(t.prompt.startsWith('Find the root cause.\n\n')).toBe(true);
    expect(t.prompt).toContain('Access revocation');
  });

  it('to a new expert with an empty ask: starts anyway, with the conversation', async () => {
    stub();
    const onPick = vi.fn<(t: HandoverTarget) => void>();
    mount({}, onPick);
    const go = await screen.findByLabelText('Start this session');
    await waitFor(() => expect((go as HTMLButtonElement).disabled).toBe(false));
    fireEvent.click(go);
    await waitFor(() => expect(onPick).toHaveBeenCalled());
    expect((onPick.mock.calls[0][0] as { prompt: string }).prompt).toBe(handoverContext(item));
  });

  it('starts the ask box with the pet\'s wording when it gave some', async () => {
    stub();
    mount({ initialInstruction: 'Remove his AWS access, read only first.' }, vi.fn());
    const box = (await screen.findByPlaceholderText('What should the expert do with this? (optional)')) as HTMLTextAreaElement;
    await waitFor(() => expect(box.value).toBe('Remove his AWS access, read only first.'));
  });
});

describe('what will be sent', () => {
  it('is closed by default with its size, opens to show the whole message, ask first', async () => {
    stub();
    mount({ initialInstruction: 'Do the thing.' }, vi.fn());
    const preview = await screen.findByTestId('send-preview');
    expect(within(preview).queryByTestId('send-preview-text')).toBeNull();
    expect(within(preview).getByTestId('send-preview-size').textContent).toMatch(/KB/);
    fireEvent.click(within(preview).getByTestId('send-preview-toggle'));
    const shown = within(preview).getByTestId('send-preview-text').textContent!;
    expect(shown.startsWith('Do the thing.\n\nI\'m handing you an email')).toBe(true);
    expect(shown).toContain('--- Conversation ---');
  });

  it('follows the ask box as you type', async () => {
    stub([{ sessionId: 's-1', title: 'A', project: 'p', workingDir: '/w/p', state: 'IDLE', updatedAt: new Date().toISOString() }]);
    mount({ item: { ...item, sessionId: 's-1' } }, vi.fn());
    const box = await screen.findByLabelText('What should the expert do with this? (optional)');
    fireEvent.click(await screen.findByTestId('send-preview-toggle'));
    fireEvent.change(box, { target: { value: 'First this.' } });
    await waitFor(() => expect(screen.getByTestId('send-preview-text').textContent!.startsWith('First this.')).toBe(true));
  });

  it('can be edited, and what is sent is exactly the edit, marked Edited, until you start again from the box', async () => {
    stub([{ sessionId: 's-1', title: 'A', project: 'p', workingDir: '/w/p', state: 'IDLE', updatedAt: new Date().toISOString() }]);
    const onPick = vi.fn<(t: HandoverTarget) => void>();
    mount({ item: { ...item, sessionId: 's-1' } }, onPick);
    const box = await screen.findByLabelText('What should the expert do with this? (optional)');
    fireEvent.change(box, { target: { value: 'Box ask.' } });
    fireEvent.click(await screen.findByTestId('send-preview-toggle'));
    fireEvent.click(screen.getByTestId('send-preview-edit'));
    fireEvent.change(screen.getByTestId('send-preview-editor'), { target: { value: 'My own full message, no email at all.' } });
    expect(screen.getByTestId('send-preview-edited')).toBeTruthy();
    // Typing in the box afterwards does not overwrite the edit.
    fireEvent.change(box, { target: { value: 'Box ask, changed.' } });
    expect((screen.getByTestId('send-preview-editor') as HTMLTextAreaElement).value).toBe('My own full message, no email at all.');
    fireEvent.click(await screen.findByRole('button', { name: 'Hand over' }));
    expect((onPick.mock.calls[0][0] as { prompt: string }).prompt).toBe('My own full message, no email at all.');
  });

  it('starts again from the box above when you reset an edit', async () => {
    stub([{ sessionId: 's-1', title: 'A', project: 'p', workingDir: '/w/p', state: 'IDLE', updatedAt: new Date().toISOString() }]);
    const onPick = vi.fn<(t: HandoverTarget) => void>();
    mount({ item: { ...item, sessionId: 's-1' } }, onPick);
    const box = await screen.findByLabelText('What should the expert do with this? (optional)');
    fireEvent.change(box, { target: { value: 'Box ask.' } });
    fireEvent.click(await screen.findByTestId('send-preview-toggle'));
    fireEvent.click(screen.getByTestId('send-preview-edit'));
    fireEvent.change(screen.getByTestId('send-preview-editor'), { target: { value: 'edited' } });
    fireEvent.click(screen.getByTestId('send-preview-reset'));
    expect(screen.queryByTestId('send-preview-edited')).toBeNull();
    fireEvent.click(await screen.findByRole('button', { name: 'Hand over' }));
    expect((onPick.mock.calls[0][0] as { prompt: string }).prompt.startsWith('Box ask.\n\n')).toBe(true);
  });
});

describe('the preview on its own', () => {
  it('opens and closes again from its header', () => {
    render(<SendPreview text="hello" edited={false} onEdit={() => {}} onReset={() => {}} />);
    expect(screen.queryByTestId('send-preview-text')).toBeNull();
    fireEvent.click(screen.getByTestId('send-preview-toggle'));
    expect(screen.getByTestId('send-preview-text').textContent).toBe('hello');
    expect(screen.getByTestId('send-preview-toggle').getAttribute('aria-expanded')).toBe('true');
    fireEvent.click(screen.getByTestId('send-preview-toggle'));
    expect(screen.queryByTestId('send-preview-text')).toBeNull();
  });

  it('shows the Edited tag only when edited, and Reset only then', () => {
    const { rerender } = render(<SendPreview text="hello" edited={false} onEdit={() => {}} onReset={() => {}} />);
    fireEvent.click(screen.getByTestId('send-preview-toggle'));
    expect(screen.queryByTestId('send-preview-edited')).toBeNull();
    expect(screen.queryByTestId('send-preview-reset')).toBeNull();
    rerender(<SendPreview text="hello" edited onEdit={() => {}} onReset={() => {}} />);
    expect(screen.getByTestId('send-preview-edited')).toBeTruthy();
    expect(screen.getByTestId('send-preview-reset')).toBeTruthy();
  });
});

/**
 * @vitest-environment jsdom
 */
import { afterEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { ExpertPicker, type HandoverTarget } from './Handover';
import type { InboxItem } from '../lib/api';

afterEach(() => (vi.unstubAllGlobals(), localStorage.clear()));

const item: InboxItem = { id: 'gmail-thread-p', source: 'gmail', title: 'Document pendency', summary: 'check', sender: 'HDFC', priority: 'medium', status: 'pending', read: false, sourceTime: new Date().toISOString() };

function stub(location: (() => Response) | null) {
  vi.stubGlobal('fetch', vi.fn(async (url: string) => {
    if (url.includes('/agents/location') && location) return location();
    if (url.includes('/sessions')) return new Response(JSON.stringify({ items: [] }), { status: 200 });
    if (url.includes('/projects')) return new Response(JSON.stringify({ items: [] }), { status: 200 });
    if (url.includes('/groups')) return new Response(JSON.stringify({ items: [] }), { status: 200 });
    return new Response('{}', { status: 200 });
  }));
}
const wrap = (ui: React.ReactNode) => <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>{ui}</QueryClientProvider>;

describe('handing over to a new expert', () => {
  // THE bug: the picker used to pre-fill the folder picker's root. In the desktop app that root became "/", and
  // agents started at the root of the disk. Nothing chosen now means "the server decides", sent as an empty folder.
  it('asks the server to choose when no folder was picked, and never sends a folder it guessed', async () => {
    stub(() => new Response(JSON.stringify({ editable: true, chosen: '', home: '/Users/me/.dispatch', fallback: '/Users/me/.dispatch/local-trust' }), { status: 200 }));
    const onPick = vi.fn<(t: HandoverTarget) => void>();
    render(wrap(<ExpertPicker item={item} initialPrompt="Please check" onPick={onPick} />));
    await screen.findByLabelText('Choose a folder to run in');
    fireEvent.click(screen.getByLabelText('Start this session'));
    await waitFor(() => expect(onPick).toHaveBeenCalled());
    const target = onPick.mock.calls[0][0] as { kind: string; workingDir: string };
    expect(target.kind).toBe('new');
    expect(target.workingDir).toBe('');
    // Not the old scratch folder, and not any root.
    expect(['/', '/tmp']).not.toContain(target.workingDir);
    // The page never asks the folder picker where "the workspace" is.
    const calls = (globalThis.fetch as unknown as { mock: { calls: [string][] } }).mock.calls.map((c) => c[0]);
    expect(calls.some((u) => /\/browse(\?|$)/.test(u))).toBe(false);
  });

  it('starts in the default agent location you chose in Preferences', async () => {
    stub(() => new Response(JSON.stringify({ editable: true, chosen: '/Users/me/Data/Agents', home: '/Users/me/.dispatch' }), { status: 200 }));
    const onPick = vi.fn<(t: HandoverTarget) => void>();
    render(wrap(<ExpertPicker item={item} initialPrompt="Please check" onPick={onPick} />));
    expect(await screen.findByLabelText('Running in /Users/me/Data/Agents. Change it.')).toBeTruthy();
    fireEvent.click(screen.getByLabelText('Start this session'));
    await waitFor(() => expect(onPick).toHaveBeenCalled());
    expect(onPick.mock.calls[0][0]).toMatchObject({ kind: 'new', workingDir: '/Users/me/Data/Agents' });
  });

  it('still lets you start when the location cannot be read (the server then chooses)', async () => {
    stub(() => new Response(JSON.stringify({ error: { message: 'no' } }), { status: 500 }));
    const onPick = vi.fn<(t: HandoverTarget) => void>();
    render(wrap(<ExpertPicker item={item} initialPrompt="Please check" onPick={onPick} />));
    await screen.findByLabelText('Choose a folder to run in', undefined, { timeout: 5000 });
    fireEvent.click(screen.getByLabelText('Start this session'));
    await waitFor(() => expect(onPick).toHaveBeenCalled());
    expect((onPick.mock.calls[0][0] as { workingDir: string }).workingDir).toBe('');
  });
});

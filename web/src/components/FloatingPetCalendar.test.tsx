import { afterEach, describe, expect, it, vi } from 'vitest';
import { act, fireEvent, render, screen } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { FloatingPet } from './FloatingPet';

afterEach(() => vi.unstubAllGlobals());

describe('FloatingPet and the calendar', () => {
  it('offers notes for the meeting starting now, once, and starts them already named', async () => {
    const posted: unknown[] = [];
    vi.stubGlobal('webkit', { messageHandlers: { pet: { postMessage: (m: unknown) => posted.push(m) } } });
    const event = { id: 'outlook:a', account: 'me@x.in', title: 'HDFC weekly sync', start: new Date().toISOString(), end: new Date(Date.now() + 1800_000).toISOString(), attendees: ['Priya', 'Ravi'], online: true };
    let calls = 0;
    vi.stubGlobal('fetch', vi.fn(async (url: string) => {
      if (url.endsWith('/calendar/now')) return (calls++, new Response(JSON.stringify({ event }), { status: 200 }));
      return new Response('{}', { status: 200 });
    }));
    render(<QueryClientProvider client={new QueryClient()}><FloatingPet /></QueryClientProvider>);
    const card = await screen.findByTestId('pet-meeting');
    expect(card.textContent).toContain('HDFC weekly sync');
    expect(card.textContent).toContain('With Priya, Ravi');
    fireEvent.click(screen.getByTestId('pet-meeting-start'));
    expect(posted).toContainEqual({ action: 'meeting', event: { title: 'HDFC weekly sync', attendees: ['Priya', 'Ravi'] } });
    expect(screen.queryByTestId('pet-meeting')).toBeNull();
    // The same meeting is not offered again.
    vi.useFakeTimers();
    await act(async () => void vi.advanceTimersByTime(61_000));
    vi.useRealTimers();
    expect(screen.queryByTestId('pet-meeting')).toBeNull();
    expect(calls).toBeGreaterThanOrEqual(1);
  });

  it('with a call link: Join + take notes opens the call and records in the background; Ignore ends it', async () => {
    const posted: { action: string; url?: string; event?: unknown }[] = [];
    vi.stubGlobal('webkit', { messageHandlers: { pet: { postMessage: (m: { action: string }) => posted.push(m) } } });
    const event = { id: 'outlook:b', account: 'me@x.in', title: 'Infosec review', start: new Date(Date.now() + 4 * 60_000).toISOString(), end: new Date(Date.now() + 3600_000).toISOString(), attendees: ['Saradha'], online: true, joinUrl: 'https://teams.microsoft.com/l/meetup-join/abc' };
    vi.stubGlobal('fetch', vi.fn(async (url: string) => (url.endsWith('/calendar/now') ? new Response(JSON.stringify({ event }), { status: 200 }) : new Response('{}', { status: 200 }))));
    render(<QueryClientProvider client={new QueryClient()}><FloatingPet /></QueryClientProvider>);
    const card = await screen.findByTestId('pet-meeting');
    expect(card.textContent).toContain('Starts in 4 min');
    expect(screen.getByTestId('pet-meeting-join')).toBeTruthy();
    expect(screen.getByTestId('pet-meeting-ignore')).toBeTruthy();
    fireEvent.click(screen.getByTestId('pet-meeting-start'));
    expect(posted).toContainEqual({ action: 'join', url: event.joinUrl });
    expect(posted).toContainEqual({ action: 'record', event: { title: 'Infosec review', attendees: ['Saradha'] } });
    expect(screen.queryByTestId('pet-meeting')).toBeNull();
  });

  it('while recording: says you have a meeting with Join only (no second recording), and no "In a call?" offer', async () => {
    const posted: { action: string; url?: string; event?: unknown }[] = [];
    vi.stubGlobal('webkit', { messageHandlers: { pet: { postMessage: (m: { action: string }) => posted.push(m) } } });
    const event = { id: 'outlook:c', account: 'me@x.in', title: 'Board prep', start: new Date(Date.now() + 3 * 60_000).toISOString(), end: new Date(Date.now() + 3600_000).toISOString(), attendees: ['Nat'], online: true, joinUrl: 'https://teams.microsoft.com/l/meetup-join/xyz' };
    vi.stubGlobal('fetch', vi.fn(async (url: string) => (url.endsWith('/calendar/now') ? new Response(JSON.stringify({ event }), { status: 200 }) : new Response('{}', { status: 200 }))));
    render(<QueryClientProvider client={new QueryClient()}><FloatingPet /></QueryClientProvider>);
    const w = window as unknown as { __petState: (s: { recording?: boolean; offer?: boolean }) => void };
    // The meeting before is being recorded.
    await act(async () => w.__petState({ recording: true }));
    const card = await screen.findByTestId('pet-meeting');
    expect(card.textContent).toContain('You have a meeting');
    expect(card.textContent).toContain('Board prep');
    expect(screen.getByTestId('pet-meeting-recording-note')).toBeTruthy();
    expect(screen.queryByTestId('pet-meeting-start')).toBeNull();
    expect(screen.getByTestId('pet-meeting-join').textContent).toBe('Join?');
    // The mic noticing a call does not offer notes while recording.
    act(() => w.__petState({ offer: true }));
    expect(screen.queryByTestId('pet-offer')).toBeNull();
    fireEvent.click(screen.getByTestId('pet-meeting-join'));
    expect(posted).toContainEqual({ action: 'join', url: event.joinUrl });
    expect(posted.some((p) => p.action === 'record' || p.action === 'meeting')).toBe(false);
    expect(screen.queryByTestId('pet-meeting')).toBeNull();
  });
});

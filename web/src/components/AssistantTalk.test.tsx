/**
 * @vitest-environment jsdom
 */
import { afterEach, describe, expect, it, vi } from 'vitest';
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { Assistant } from './Assistant';
import { PhoneTabBar } from './PhoneTabBar';

afterEach(() => vi.unstubAllGlobals());

const stubSpeech = (available: boolean) =>
  vi.stubGlobal('fetch', vi.fn(async (url: string) => (String(url).endsWith('/speech/status') ? new Response(JSON.stringify({ available, url: 'x' }), { status: 200 }) : new Response('{}', { status: 200 }))));

const areas = [
  { area: 'sessions', label: 'Sessions', icon: 'x' },
  { area: 'inbox', label: 'Inbox', icon: 'x' },
  { area: 'tasks', label: 'Tasks', icon: 'x' },
];

describe('Talking to the assistant on the phone', () => {
  it('keeps the centre button for the assistant only, with no separate mic floating above the bar', async () => {
    const events: { voice?: boolean }[] = [];
    window.addEventListener('assistant:open', (e) => events.push((e as CustomEvent).detail));
    render(<PhoneTabBar areas={areas} active="sessions" onArea={() => {}} />);
    expect(screen.queryByTestId('tab-talk')).toBeNull();
    fireEvent.click(screen.getByTestId('tab-assistant'));
    expect(events.at(-1)).toEqual({ voice: false });
  });

  it('shows a big Talk button in the phone assistant when the Mac can listen, and it starts listening', async () => {
    stubSpeech(true);
    const client = new QueryClient();
    render(<QueryClientProvider client={client}><Assistant fullScreen /></QueryClientProvider>);
    act(() => void window.dispatchEvent(new CustomEvent('assistant:open', { detail: { voice: false } })));
    const big = await screen.findByTestId('talk-big');
    expect(big.textContent).toContain('Talk to the assistant');
    // Starting a conversation hides the big button and shows the live strip.
    const gum = vi.fn(async () => new Promise(() => {}));
    vi.stubGlobal('navigator', { ...navigator, mediaDevices: { getUserMedia: gum } });
    fireEvent.click(big);
    await waitFor(() => expect(screen.getByTestId('voice-strip')).toBeTruthy());
    expect(screen.queryByTestId('talk-big')).toBeNull();
  });

  it('does not show the big button on the desktop panel', async () => {
    stubSpeech(true);
    render(<QueryClientProvider client={new QueryClient()}><Assistant /></QueryClientProvider>);
    fireEvent.click(screen.getByTestId('assistant-launcher'));
    await screen.findByLabelText('Ask the assistant');
    expect(screen.queryByTestId('talk-big')).toBeNull();
  });
});

/**
 * @vitest-environment jsdom
 */
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { InboxPage } from './Inbox';
import { requestMeeting } from './Meetings';
import { liveRecording, RecordingHost, resetLiveRecording, startRecording } from '../lib/liveRecording';
import type { InboxFilter } from './Inbox';
import type { Meeting } from '../lib/api';

// Recording ran inside the meeting's page: opening another message (or
// another folder or area) took the page away and the microphone with it,
// "Paused" with a gap in the transcript. Now it runs until Stop, and only
// one runs at a time.

class FakeRecognition {
  static live: FakeRecognition[] = [];
  static aborted = 0;
  lang = '';
  interimResults = false;
  continuous = false;
  onresult: ((e: unknown) => void) | null = null;
  onerror: ((e: unknown) => void) | null = null;
  onend: (() => void) | null = null;
  start() {
    FakeRecognition.live.push(this);
  }
  stop() {
    FakeRecognition.live = FakeRecognition.live.filter((r) => r !== this);
    this.onend?.();
  }
  abort() {
    FakeRecognition.aborted++;
    FakeRecognition.live = FakeRecognition.live.filter((r) => r !== this);
  }
  say(text: string) {
    const res = Object.assign([{ transcript: text }], { isFinal: true });
    this.onresult?.({ resultIndex: 0, results: [res] });
  }
}
const mic = () => FakeRecognition.live.at(-1)!;

const now = new Date().toISOString();
let meetings: Meeting[];
let starts = 0;
const sent: string[] = [];

const mail = (id: string, title: string) => ({ id, source: 'gmail', title, summary: 'about ' + title.toLowerCase(), sender: 'Priya', priority: 'medium', status: 'pending', read: false, sourceTime: now });

beforeEach(() => {
  localStorage.setItem('dispatch.inbox-simple', 'off'), localStorage.setItem('dispatch.digest.seen', new Date().toDateString());
  sessionStorage.setItem('dispatch.brief-closed', '1');
  FakeRecognition.live = [];
  FakeRecognition.aborted = 0;
  meetings = [];
  starts = 0;
  sent.length = 0;
  vi.stubGlobal('webkitSpeechRecognition', FakeRecognition);
  vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
    const method = init?.method ?? 'GET';
    const json = (b: unknown, status = 200) => new Response(JSON.stringify(b), { status });
    if (url.endsWith('/inbox'))
      return json({
        available: true, durable: true, sources: [{ source: 'gmail', conn: 'gmail', connected: true, hasCredentials: true, syncing: false }],
        items: [mail('gmail-a', 'Quarterly numbers'), mail('gmail-b', 'Offsite plan'), ...meetings.map((m) => ({ id: m.itemId, source: 'meetings', conn: 'meetings', title: m.title, summary: 'Recording now', sender: 'You', priority: 'medium', status: 'done', read: true, sourceTime: now }))],
      });
    if (url.endsWith('/meetings') && method === 'POST') {
      starts++;
      if (meetings.some((m) => m.state === 'live')) return json({ error: { code: 'SESSION_BUSY', message: 'Already recording' } }, 409);
      const id = `m${starts}`;
      const m: Meeting = { id, itemId: `meeting-${id}`, title: `Recording ${starts}`, kind: 'meeting', template: 'auto', attendees: [], state: 'live', startedAt: now, seconds: 0, notes: '', transcript: [], updatedAt: now };
      meetings.push(m);
      return json(m, 201);
    }
    if (url.endsWith('/meetings')) return json({ items: meetings, templates: [] });
    const lines = url.match(/\/meetings\/(m\d+)\/lines$/);
    if (lines) {
      const m = meetings.find((x) => x.id === lines[1])!;
      const got = JSON.parse(init!.body as string).lines as { text: string }[];
      got.forEach((l) => sent.push(l.text));
      m.transcript = [...m.transcript, ...(got as Meeting['transcript'])];
      return json({ lines: m.transcript.length, state: m.state });
    }
    const one = url.match(/\/meetings\/(m\d+)$/);
    if (one) {
      const m = meetings.find((x) => x.id === one[1])!;
      if (method === 'PATCH') Object.assign(m, JSON.parse(init!.body as string));
      return json(m);
    }
    if (url.includes('/speech/status')) return json({ available: false });
    return json({});
  }));
});
afterEach(() => (vi.unstubAllGlobals(), localStorage.clear(), resetLiveRecording()));

function App({ inbox }: { inbox: boolean }) {
  // As in App.tsx: the host stays put; the Inbox comes and goes with the area.
  return (
    <>
      {inbox ? <InboxPage filter={{ view: 'waiting' } as InboxFilter} onOpenSession={() => {}} onStartSession={async () => ''} onFilter={() => {}} /> : <div data-testid="other-area" />}
      <RecordingHost />
    </>
  );
}

function mount() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const view = render(<QueryClientProvider client={client}><App inbox /></QueryClientProvider>);
  return {
    // Another area (Sessions, Tasks): the Inbox is not on screen at all.
    leaveInbox: () => view.rerender(<QueryClientProvider client={client}><App inbox={false} /></QueryClientProvider>),
    backToInbox: () => view.rerender(<QueryClientProvider client={client}><App inbox /></QueryClientProvider>),
  };
}

const openRow = async (title: string) => {
  const row = await waitFor(() => {
    const r = screen.getAllByTestId('inbox-row').find((x) => x.textContent?.includes(title));
    if (!r) throw new Error(`no row ${title}`);
    return r;
  });
  fireEvent.click(within(row).getAllByText(title)[0]);
};

describe('recording keeps going until Stop, one at a time', () => {
  it('opening other messages and leaving the Inbox does not pause it; lines keep being saved', async () => {
    const app = mount();
    await screen.findByTestId('inbox-page');
    act(() => requestMeeting('meeting'));
    expect(await screen.findByTestId('meeting-recorder')).toBeTruthy();
    await waitFor(() => expect(FakeRecognition.live).toHaveLength(1));
    act(() => mic().say('First thing said'));

    // Another message: the recorder page goes, the microphone stays on.
    await openRow('Offsite plan');
    await waitFor(() => expect(screen.queryByTestId('meeting-recorder')).toBeNull());
    expect(FakeRecognition.live).toHaveLength(1);
    expect(FakeRecognition.aborted).toBe(0);
    expect(liveRecording().running).toBe(true);
    act(() => mic().say('Said while reading another email'));

    // Another area entirely.
    app.leaveInbox();
    expect(FakeRecognition.live).toHaveLength(1);
    act(() => mic().say('Said from another area'));

    // Every line reached the server.
    await waitFor(() => expect(sent).toEqual(['First thing said', 'Said while reading another email', 'Said from another area']), { timeout: 5000 });

    // Back: "Show notes" (menu bar, pet) opens it, all of it, still listening.
    app.backToInbox();
    await screen.findByTestId('inbox-page');
    act(() => void window.dispatchEvent(new CustomEvent('dispatch:inbox-show', { detail: 'show' })));
    const rec = await screen.findByTestId('meeting-recorder');
    expect(within(rec).getByTestId('meeting-clock').textContent).toContain('Listening');
    expect(within(rec).getByTestId('meeting-transcript').textContent).toContain('Said from another area');
    // One microphone throughout.
    expect(FakeRecognition.live).toHaveLength(1);
  }, 15_000);

  it('starting again while recording shows the running one; no second recording', async () => {
    mount();
    await screen.findByTestId('inbox-page');
    act(() => requestMeeting('meeting'));
    await screen.findByTestId('meeting-recorder');
    await waitFor(() => expect(FakeRecognition.live).toHaveLength(1));
    await openRow('Quarterly numbers');
    await waitFor(() => expect(screen.queryByTestId('meeting-recorder')).toBeNull());

    // Take notes again (menu bar, ⌘J, calendar): the running one opens.
    act(() => requestMeeting('note'));
    const rec = await screen.findByTestId('meeting-recorder');
    expect(within(rec).getByRole('heading').textContent).toBe('Recording 1');
    // The pet's Record / Join + take notes path.
    const again = await startRecording({ template: 'auto' });
    expect(again).toEqual({ meeting: expect.objectContaining({ id: 'm1' }), already: true });
    expect(starts).toBe(1);
    expect(FakeRecognition.live).toHaveLength(1);
  });

  it('a recording running elsewhere (409) is shown, without opening a second microphone here', async () => {
    meetings.push({ id: 'm9', itemId: 'meeting-m9', title: 'On the phone', kind: 'meeting', template: 'auto', attendees: [], state: 'live', startedAt: now, seconds: 30, notes: '', transcript: [], updatedAt: now });
    mount();
    await screen.findByTestId('inbox-page');
    const r = await startRecording({ template: 'auto' });
    expect(r).toEqual({ meeting: expect.objectContaining({ id: 'm9' }), already: true });
    expect(FakeRecognition.live).toHaveLength(0);
    expect(liveRecording().meeting).toBeNull();
  });

  it('a live recording opened after a reload is shown paused: the mic waits for Resume', async () => {
    meetings.push({ id: 'm7', itemId: 'meeting-m7', title: 'Left running', kind: 'meeting', template: 'auto', attendees: [], state: 'live', startedAt: now, seconds: 60, notes: '', transcript: [{ who: 'Me', text: 'Earlier line', at: 5 }], updatedAt: now });
    mount();
    await screen.findByTestId('inbox-page');
    // Its page, opened from the Meetings list (this window is not running it).
    const { MeetingPage } = await import('./Meetings');
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(<QueryClientProvider client={client}><MeetingPage id="meeting-m7" /></QueryClientProvider>);
    const rec = await screen.findByTestId('meeting-recorder');
    expect(within(rec).getByTestId('meeting-clock').textContent).toContain('Paused');
    expect(within(rec).getByTestId('meeting-transcript').textContent).toContain('Earlier line');
    expect(FakeRecognition.live).toHaveLength(0);
    fireEvent.click(within(rec).getByTestId('meeting-resume'));
    await waitFor(() => expect(FakeRecognition.live).toHaveLength(1));
    expect(within(rec).getByTestId('meeting-clock').textContent).toContain('Listening');
  });

  it('Stop ends it; then a new one can start', async () => {
    mount();
    await screen.findByTestId('inbox-page');
    act(() => requestMeeting('meeting'));
    await screen.findByTestId('meeting-recorder');
    await waitFor(() => expect(FakeRecognition.live).toHaveLength(1));
    fireEvent.click(screen.getByTestId('meeting-stop'));
    await waitFor(() => expect(meetings[0].state).toBe('ended'), { timeout: 3000 });
    await waitFor(() => expect(liveRecording().meeting).toBeNull());
    expect(FakeRecognition.live).toHaveLength(0);
    const next = await startRecording({ template: 'auto' });
    expect(next.already).toBe(false);
    expect(next.meeting.id).toBe('m2');
  });
});

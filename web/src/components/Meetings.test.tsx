import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { InboxPage } from './Inbox';
import { recapText, requestMeeting } from './Meetings';
import { RecordingHost, resetLiveRecording } from '../lib/liveRecording';
import type { Meeting } from '../lib/api';

// A fake browser speech recognizer: tests "say" sentences through it.
class FakeRecognition {
  static last: FakeRecognition | null = null;
  lang = '';
  interimResults = false;
  continuous = false;
  onresult: ((e: unknown) => void) | null = null;
  onerror: ((e: unknown) => void) | null = null;
  onend: (() => void) | null = null;
  start() {
    FakeRecognition.last = this;
  }
  stop() {
    this.onend?.();
  }
  abort() {}
  say(text: string) {
    const res = Object.assign([{ transcript: text }], { isFinal: true });
    this.onresult?.({ resultIndex: 0, results: [res] });
  }
}

const now = new Date().toISOString();
let meeting: Meeting;
const calls: { method: string; url: string; body?: string }[] = [];

beforeEach(() => {
  localStorage.setItem('dispatch.digest.seen', new Date().toDateString());
  sessionStorage.setItem('dispatch.brief-closed', '1');
  calls.length = 0;
  vi.stubGlobal('webkitSpeechRecognition', FakeRecognition);
  meeting = { id: 'm1', itemId: 'meeting-m1', title: 'Meeting · 3 Oct', kind: 'meeting', template: 'client', attendees: [], state: 'live', startedAt: now, seconds: 0, notes: '', transcript: [], updatedAt: now };
  vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
    const method = init?.method ?? 'GET';
    calls.push({ method, url, body: init?.body as string | undefined });
    const json = (b: unknown, status = 200) => new Response(JSON.stringify(b), { status });
    if (url.endsWith('/inbox'))
      return json({ available: true, durable: true, sources: [], items: [{ id: 'meeting-m1', source: 'meetings', conn: 'meetings', title: meeting.title, summary: 'Recording…', sender: 'You', priority: 'medium', status: 'done', read: true, sourceTime: now, createdAt: now, updatedAt: now }] });
    if (url.endsWith('/meetings') && method === 'POST') return json(meeting, 201);
    if (url.endsWith('/meetings')) return json({ items: [meeting], templates: [{ id: 'general', label: 'General', hint: '' }, { id: 'client', label: 'Client call', hint: '' }] });
    if (url.endsWith('/meetings/m1/lines')) {
      const lines = JSON.parse(init!.body as string).lines;
      meeting = { ...meeting, transcript: [...meeting.transcript, ...lines] };
      return json({ lines: meeting.transcript.length, state: 'live' });
    }
    if (url.endsWith('/meetings/m1') && method === 'PATCH') {
      meeting = { ...meeting, ...JSON.parse(init!.body as string) };
      return json(meeting);
    }
    if (url.endsWith('/meetings/m1/summarise')) {
      meeting = { ...meeting, state: 'ended', title: 'RTO / RPO with Acme', result: { notes: '## Recovery\n- RTO 4h', summary: 'Acme asked for recovery targets.', decisions: ['Share the DR policy'], questions: [], actions: [{ text: 'Send the DR policy', mine: true, due: '2026-10-10' }, { text: 'Confirm RPO', owner: 'Asha', mine: false }] } };
      return json(meeting);
    }
    if (url.endsWith('/meetings/m1/tasks')) {
      meeting = { ...meeting, result: { ...meeting.result!, actions: meeting.result!.actions.map((a, i) => ({ ...a, taskId: `t${i}` })) } };
      return json({ made: 2, meeting });
    }
    if (url.endsWith('/meetings/m1')) return json(meeting);
    if (url.includes('/tasks')) return json({ items: [] });
    return json({});
  }));
});
afterEach(() => (vi.unstubAllGlobals(), localStorage.clear(), vi.useRealTimers(), resetLiveRecording()));

describe('Meetings', () => {
  it('starts from the Inbox header, transcribes, keeps notes, writes up, and makes tasks', async () => {
    render(
      <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
        <InboxPage filter={{ view: 'waiting' }} onOpenSession={() => {}} onStartSession={async () => ''} onFilter={() => {}} />
        <RecordingHost />
      </QueryClientProvider>,
    );
    await screen.findByTestId('inbox-page'); act(() => requestMeeting('meeting'));
    // No questions: the recording starts at once (the recorder opens and listens).
    expect(await screen.findByTestId('meeting-recorder')).toBeTruthy();
    await waitFor(() => expect(FakeRecognition.last).toBeTruthy());
    // Mark the next line as an action, then speech arrives.
    fireEvent.click(screen.getByTestId('flag-action'));
    act(() => FakeRecognition.last!.say('Send them our DR policy by Friday'));
    act(() => FakeRecognition.last!.say('Our RTO is four hours'));
    const tr = screen.getByTestId('meeting-transcript');
    expect(tr.textContent).toContain('Send them our DR policy by Friday');
    expect(tr.textContent).toContain('action');
    fireEvent.change(screen.getByTestId('meeting-notes'), { target: { value: '- DR policy' } });
    // Stop & write up: the lines and notes are saved first, then the write-up.
    fireEvent.click(screen.getByTestId('meeting-stop'));
    const page = await screen.findByTestId('meeting-page', {}, { timeout: 3000 });
    const sentLines = calls.filter((c) => c.url.endsWith('/meetings/m1/lines')).flatMap((c) => JSON.parse(c.body!).lines);
    expect(sentLines).toEqual([
      expect.objectContaining({ who: 'Me', text: 'Send them our DR policy by Friday', flag: 'action' }),
      expect.objectContaining({ text: 'Our RTO is four hours' }),
    ]);
    expect(calls.some((c) => c.method === 'PATCH' && c.body?.includes('- DR policy'))).toBe(true);
    expect(page.textContent).toContain('RTO / RPO with Acme');
    expect(within(page).getAllByTestId('meeting-action')).toHaveLength(2);
    fireEvent.click(within(page).getByTestId('meeting-make-tasks'));
    await waitFor(() => expect(within(screen.getByTestId('meeting-page')).getByTestId('meeting-make-tasks').textContent).toContain('Tasks made'));
  });

  it('writes a plain-text recap for an email or chat', () => {
    const m = { title: 'Weekly', result: { summary: 'All good.', decisions: ['Ship Friday'], questions: ['Budget?'], actions: [{ text: 'Write notes', mine: true }, { text: 'Book room', owner: 'Ravi', mine: false, due: '2026-10-09' }], notes: '' } } as unknown as Meeting;
    expect(recapText(m)).toBe('Weekly\n\nAll good.\n\nDecisions:\n- Ship Friday\n\nAction items:\n- Write notes\n- Book room (Ravi), by 2026-10-09\n\nOpen questions:\n- Budget?');
  });
});

describe('Meeting copilot', () => {
  it('answers a question heard, from the server, beside the transcript', async () => {
    const { looksLikeQuestion } = await import('./Meetings');
    expect(looksLikeQuestion('What are your RTO and RPO')).toBe(true);
    expect(looksLikeQuestion('Our RTO is four hours')).toBe(false);
    const fetchMock = globalThis.fetch as unknown as ReturnType<typeof vi.fn>;
    const base = fetchMock.getMockImplementation() as unknown as (url: string, init?: RequestInit) => Promise<Response>;
    fetchMock.mockImplementation(async (url: string, init?: RequestInit) => {
      if (url.endsWith('/meetings/m1/suggest')) calls.push({ method: 'POST', url });
      if (url.endsWith('/meetings/m1/suggest')) return new Response(JSON.stringify({ question: 'What are your RTO and RPO', answer: 'RTO 4 hours, RPO 15 minutes.', sources: [{ kind: 'doc', title: 'DR policy', text: '' }] }), { status: 200 });
      return base(url, init);
    });
    render(
      <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
        <InboxPage filter={{ view: 'waiting' }} onOpenSession={() => {}} onStartSession={async () => ''} onFilter={() => {}} />
        <RecordingHost />
      </QueryClientProvider>,
    );
    await screen.findByTestId('inbox-page'); act(() => requestMeeting('meeting'));
    await screen.findByTestId('meeting-recorder');
    await waitFor(() => expect(FakeRecognition.last).toBeTruthy());
    act(() => FakeRecognition.last!.say('What are your RTO and RPO'));
    const answer = await screen.findByTestId('copilot-answer');
    expect(answer.textContent).toContain('RTO 4 hours, RPO 15 minutes.');
    expect(answer.textContent).toContain('DR policy');
    // A statement is not looked up.
    act(() => FakeRecognition.last!.say('Our RTO is four hours'));
    expect(calls.filter((c) => c.url.endsWith('/suggest'))).toHaveLength(1);
  });
});

describe('Recap email', () => {
  it('opens a new email with the recap, to attendees with addresses only', async () => {
    const { openRecapEmail } = await import('./Meetings');
    let detail: { toList: string[]; subject: string; html: string } | null = null;
    const on = (e: Event) => (detail = (e as CustomEvent).detail);
    window.addEventListener('inbox:reopen-new', on);
    openRecapEmail({ title: 'Weekly <sync>', attendees: ['Asha', 'ravi@acme.in'], result: { summary: 'Done.', decisions: [], questions: [], actions: [{ text: 'Ship', mine: true }], notes: '' } } as unknown as Meeting);
    window.removeEventListener('inbox:reopen-new', on);
    expect(detail!.toList).toEqual(['ravi@acme.in']);
    expect(detail!.subject).toBe('Recap: Weekly <sync>');
    expect(detail!.html).toBe('<p>Weekly &lt;sync&gt;</p><p>Done.</p><p>Action items:<br>- Ship</p>');
  });
});

describe('Stopping a note with nothing in it', () => {
  it('ends it (no write-up, no "Recording…" left behind)', async () => {
    render(
      <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
        <InboxPage filter={{ view: 'waiting' }} onOpenSession={() => {}} onStartSession={async () => ''} onFilter={() => {}} />
        <RecordingHost />
      </QueryClientProvider>,
    );
    await screen.findByTestId('inbox-page'); act(() => requestMeeting('meeting'));
    const stop = await screen.findByTestId('meeting-stop');
    expect(stop.textContent).toBe('Stop');
    fireEvent.click(stop);
    await screen.findByTestId('meeting-page', {}, { timeout: 3000 });
    expect(calls.some((c) => c.method === 'PATCH' && c.body?.includes('"state":"ended"'))).toBe(true);
    expect(calls.some((c) => c.url.endsWith('/summarise'))).toBe(false);
  });
});

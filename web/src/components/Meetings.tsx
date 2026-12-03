import { useEffect, useMemo, useRef, useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { Button, Dropdown, MarkdownView, Spinner, UIcon } from '@equal-work/ui';
import { api, type Meeting, type MeetingContextCard, type MeetingLine } from '../lib/api';
import { clock } from '../lib/useTranscriber';
import {
  adoptRecording,
  askCopilot,
  copilotOn,
  flagNextLine,
  looksLikeQuestion,
  lookUpContext,
  pauseRecording,
  RECORDING_STOPPED,
  resumeRecording,
  startRecording,
  stopRecording,
  useLiveRecording,
  type Suggestion,
} from '../lib/liveRecording';

/**
 * Meetings and voice notes (docs/MEETINGS_PLAN.md, M1).
 *
 * One page for a meeting at every stage, in the Inbox's reading pane (and
 * full screen on a phone):
 *   live    transcript as it is heard, your notes beside it, ⚑ marks, Stop
 *   ended   "Write it up" → notes, summary, decisions, open questions,
 *           action items → tasks
 * Lines are sent to the server as they finish (every few seconds), so a
 * closed tab or a crash loses at most the last sentence.
 */

export const MEETING_EVENT = 'dispatch:meeting';

/**
 * Start a recording from anywhere (⌘J, the pet, the menu bar, the phone, a
 * calendar prompt). No questions: it starts at once; what it was (a call, a
 * note to self) and its title are worked out from what is said. A calendar
 * meeting passes its title and attendees.
 */
export function requestMeeting(kind: 'meeting' | 'note' = 'meeting', template?: string, extra?: { title?: string; attendees?: string[] }) {
  window.dispatchEvent(new CustomEvent(MEETING_EVENT, { detail: { kind, template, ...extra } }));
}

export interface RecordingRequest {
  kind?: 'meeting' | 'note';
  template?: string;
  title?: string;
  attendees?: string[];
}

/**
 * Starts a recording straight away (the old start sheet asked kind, title,
 * type and who: all worked out afterwards now). Shows a moment of
 * "Starting…" and hands over to the recorder. While one is running, no
 * second one starts: the running one is shown instead.
 */
export function StartRecording({ request, onStarted, onCancel }: { request: RecordingRequest; onStarted: (m: Meeting) => void; onCancel: () => void }) {
  const start = useMutation({
    mutationFn: async () =>
      (
        await startRecording({
          kind: request.kind ?? 'meeting',
          title: request.title?.trim() || undefined,
          // A calendar meeting is a meeting; anything else is worked out later.
          template: request.template ?? (request.title ? 'general' : 'auto'),
          attendees: request.attendees ?? [],
        })
      ).meeting,
    onSuccess: onStarted,
  });
  const begun = useRef(false);
  useEffect(() => {
    if (begun.current) return;
    begun.current = true;
    start.mutate();
  }, [start]);
  return (
    <div className="grid h-full place-items-center p-8" data-testid="meeting-start">
      {start.error ? (
        <div className="max-w-sm text-center">
          <p className="text-[13px] text-danger">{(start.error as Error).message}</p>
          <div className="mt-3 flex justify-center gap-2">
            <Button size="sm" variant="ghost" onClick={onCancel}>Close</Button>
            <Button size="sm" variant="primary" onClick={() => start.mutate()}>Try again</Button>
          </div>
        </div>
      ) : (
        <Spinner size="sm" label="Starting the recording" />
      )}
    </div>
  );
}

export { looksLikeQuestion };

/** Tell the Mac app (menu-bar dot and timer) whether a meeting is recording. */
export function reportMeetingState(recording: boolean, title = '') {
  const bridge = (
    window as unknown as {
      webkit?: {
        messageHandlers?: {
          meetingState?: { postMessage: (m: unknown) => void };
        };
      };
    }
  ).webkit?.messageHandlers?.meetingState;
  try {
    bridge?.postMessage({ recording, title });
  } catch {
    /* not in the Mac app */
  }
}

export function useMeeting(id: string | null) {
  return useQuery({
    queryKey: ['meeting', id],
    queryFn: () => api.meeting(id!),
    enabled: !!id,
    // While written up on the server, look every few seconds for the result.
    refetchInterval: (q) => (q.state.data?.writing ? 3000 : q.state.data?.state === 'live' ? 15_000 : false),
  });
}

/** The start sheet: what kind, which template, who is there. */
export function StartMeeting({ kind: initialKind = 'meeting', onStarted, onCancel }: { kind?: 'meeting' | 'note'; onStarted: (m: Meeting) => void; onCancel: () => void }) {
  const templates = useQuery({
    queryKey: ['meeting-templates'],
    queryFn: api.meetings,
    staleTime: 10 * 60_000,
    select: (d) => d.templates,
  });
  const [kind, setKind] = useState(initialKind);
  const [title, setTitle] = useState('');
  const [template, setTemplate] = useState(initialKind === 'note' ? 'note' : 'general');
  const [attendees, setAttendees] = useState('');
  const start = useMutation({
    mutationFn: async () =>
      (
        await startRecording({
          kind,
          title: title.trim() || undefined,
          template,
          attendees: attendees.split(',').map((a) => a.trim()).filter(Boolean),
        })
      ).meeting,
    onSuccess: onStarted,
  });
  return (
    <div className="mx-auto w-full max-w-lg px-6 py-10" data-testid="meeting-start">
      <div className="flex items-center gap-2.5">
        <span className="grid h-10 w-10 place-items-center rounded-full bg-danger/15 text-danger">
          <UIcon name="solar:microphone-3-bold-duotone" size={20} aria-hidden />
        </span>
        <div>
          <h2 className="text-[18px] font-semibold text-fg">{kind === 'note' ? 'Voice note' : 'Take meeting notes'}</h2>
          <p className="text-[12.5px] text-fg-muted">Only the text is kept, never the audio.</p>
        </div>
      </div>
      <div className="mt-6 flex gap-1.5 rounded-lg bg-bg-muted/50 p-1" role="radiogroup" aria-label="Kind">
        {(['meeting', 'note'] as const).map((k) => (
          <button
            key={k}
            type="button"
            role="radio"
            aria-checked={kind === k}
            onClick={() => (setKind(k), setTemplate(k === 'note' ? 'note' : template === 'note' ? 'general' : template))}
            className={`flex-1 rounded-md px-3 py-1.5 text-[13px] ${kind === k ? 'bg-bg-elevated text-fg shadow-sm' : 'text-fg-muted hover:text-fg'}`}
          >
            {k === 'meeting' ? 'Meeting' : 'Voice note'}
          </button>
        ))}
      </div>
      <label className="mt-4 block text-[12px] font-medium text-fg-muted">
        Title <span className="font-normal text-fg-subtle">(optional: named from what is said)</span>
        <input value={title} onChange={(e) => setTitle(e.target.value)} placeholder={kind === 'note' ? 'Idea for…' : 'Weekly sync with…'} className="mt-1 h-9 w-full rounded-lg border border-border bg-bg-subtle/60 px-3 text-[13.5px] text-fg" data-testid="meeting-title" />
      </label>
      {kind === 'meeting' && (
        <>
          <div className="mt-4 text-[12px] font-medium text-fg-muted">
            Type
            <Dropdown
              className="mt-1"
              value={template}
              onChange={(v) => setTemplate(v)}
              options={(templates.data ?? [{ id: 'general', label: 'General', hint: '' }])
                .filter((t) => t.id !== 'note')
                .map((t) => ({
                  value: t.id,
                  label: t.label,
                  description: t.hint,
                }))}
            />
          </div>
          <label className="mt-4 block text-[12px] font-medium text-fg-muted">
            Who is there <span className="font-normal text-fg-subtle">(optional, comma separated)</span>
            <input value={attendees} onChange={(e) => setAttendees(e.target.value)} placeholder="Asha, Ravi" className="mt-1 h-9 w-full rounded-lg border border-border bg-bg-subtle/60 px-3 text-[13.5px] text-fg" />
          </label>
          <p className="mt-4 flex items-start gap-2 rounded-lg bg-bg-muted/50 px-3 py-2 text-[12px] text-fg-muted">
            <UIcon name="solar:info-circle-linear" size={14} className="mt-0.5 shrink-0" aria-hidden />
            Let people know you are taking notes. In the Mac app the call itself is heard too, headphones or not; elsewhere use speakers, or the mic hears only you.
          </p>
        </>
      )}
      {start.error && <p className="mt-3 text-[12.5px] text-danger">{(start.error as Error).message}</p>}
      <div className="mt-6 flex justify-end gap-2">
        <Button variant="ghost" onClick={onCancel}>
          Cancel
        </Button>
        <Button variant="primary" onClick={() => start.mutate()} disabled={start.isPending} data-testid="meeting-go">
          <UIcon name="solar:record-circle-bold" size={16} aria-hidden />
          Start
        </Button>
      </div>
    </div>
  );
}

/** A meeting's page: the recorder while live, the write-up after. */
export function MeetingPage({ id: rawId, onClose }: { id: string; onClose?: () => void; autoStart?: boolean }) {
  // Takes the meeting id or its Inbox item id ("meeting-…").
  const meeting = useMeeting(rawId.replace(/^meeting-/, ''));
  if (!meeting.data) return <p className="p-8 text-[13px] text-fg-muted">{meeting.error ? (meeting.error as Error).message : 'Opening…'}</p>;
  return meeting.data.state === 'ended' ? <MeetingWriteUp m={meeting.data} onClose={onClose} /> : <Recorder m={meeting.data} />;
}

function Recorder({ m }: { m: Meeting }) {
  const live = useLiveRecording();
  // This page shows the recording this window is running. A live meeting it
  // is not running (the app was reloaded mid-recording): carry it on here.
  const mine = live.meeting?.id === m.id;
  const other = live.meeting && !mine ? live.meeting : null;
  const lines = mine ? live.lines : (m.transcript ?? []);
  const [flag, setFlag] = useState<'action' | 'decision' | null>(null);
  const [notes, setNotes] = useState(m.notes);
  const notesRef = useRef(notes);
  notesRef.current = notes;
  const [now, setNow] = useState(Date.now());
  const startedAt = useMemo(() => Date.now() - m.seconds * 1000, [m.id]); // eslint-disable-line react-hooks/exhaustive-deps
  const [copilot, setCopilot] = useState(copilotOn);
  const [finishing, setFinishing] = useState(false);
  const [finishError, setFinishError] = useState<Error | null>(null);
  const queryClient = useQueryClient();
  useEffect(() => {
    const tick = window.setInterval(() => setNow(Date.now()), 1000);
    return () => window.clearInterval(tick);
  }, []);
  // Notes save as you type (a second after you stop).
  useEffect(() => {
    if (notes === m.notes) return;
    const tm = window.setTimeout(() => void api.meetingPatch(m.id, { notes }), 1000);
    return () => window.clearTimeout(tm);
  }, [notes, m.id, m.notes]);
  useEffect(() => {
    if (!live.meeting && !live.starting) adoptRecording(m);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [m.id]);
  // The flag marks the next line heard.
  useEffect(() => flagNextLine(flag), [flag]);
  useEffect(() => {
    if (mine && flag && live.lines.at(-1)?.flag === flag) setFlag(null);
  }, [live.lines, flag, mine]);
  useEffect(() => {
    const on = (e: Event) => {
      const d = (
        e as CustomEvent<{
          id: string;
          meeting: Meeting | null;
          error: Error | null;
        }>
      ).detail;
      if (d.id !== m.id) return;
      setFinishing(false);
      if (d.error) setFinishError(d.error);
      if (d.meeting) queryClient.setQueryData(['meeting', m.id], d.meeting);
    };
    window.addEventListener(RECORDING_STOPPED, on);
    return () => window.removeEventListener(RECORDING_STOPPED, on);
  }, [m.id, queryClient]);
  const finish = (writeUp: boolean) => {
    setFinishError(null);
    setFinishing(true);
    stopRecording(writeUp, notesRef.current);
  };
  const seconds = (now - startedAt) / 1000;
  const running = mine && live.running;
  const t = {
    running,
    interim: mine ? live.interim : '',
    engine: live.engine,
    supported: live.supported,
    error: mine ? live.error : null,
  };
  const call = live.call;

  if (other) {
    return (
      <div className="grid h-full place-items-center p-8 text-center" data-testid="meeting-recorder-other">
        <p className="max-w-sm text-[13px] text-fg-muted">
          “{other.title}” is recording now. One at a time: stop it before carrying on this one.
        </p>
      </div>
    );
  }

  return (
    <div className="flex min-h-0 flex-1 flex-col" data-testid="meeting-recorder">
      <header className="flex items-center gap-3 border-b border-border/60 px-6 py-4">
        <span className={`h-2.5 w-2.5 shrink-0 rounded-full ${t.running ? 'animate-pulse bg-danger' : 'bg-fg-subtle'}`} aria-hidden />
        <div className="min-w-0 flex-1">
          <h2 className="truncate text-[16px] font-semibold text-fg">{m.title}</h2>
          <p className="text-[12px] tabular-nums text-fg-muted" data-testid="meeting-clock">
            {t.running ? 'Listening' : 'Paused'} · {clock(seconds)} · {lines.length} line{lines.length === 1 ? '' : 's'}
            <span
              className="ml-2"
              title={t.engine === 'local' ? 'Speech is turned into text by the speech server on this Mac; the audio never leaves it.' : "Speech is turned into text by your browser's or Apple's speech service, which receives the audio. Start the local speech server to keep it on this Mac."}
              data-testid="meeting-engine"
            >
              · {t.engine === 'local' ? 'Private: on this Mac' : 'Apple/Google speech service'}
            </span>
            {call.available && m.kind !== 'note' && t.running && (
              <span
                className={`ml-2 ${call.state === 'quiet' || call.state === 'error' ? 'text-warning' : ''}`}
                title={
                  call.state === 'quiet'
                    ? 'Nothing heard from the call yet. If a call is playing, allow Switchboard in System Settings → Privacy & Security → Screen & System Audio Recording.'
                    : "What this Mac plays (the call's other side) is transcribed as Them by the speech server on this Mac. Only the text is kept."
                }
                data-testid="meeting-call-audio"
              >
                · {call.state === 'on' ? 'Hearing the call' : call.state === 'quiet' ? 'Call: nothing heard' : call.state === 'error' ? 'Call: not heard' : 'Call: starting'}
              </span>
            )}
          </p>
        </div>
        {t.running ? (
          <Button size="sm" variant="ghost" onClick={pauseRecording} data-testid="meeting-pause">
            <UIcon name="solar:pause-bold" size={14} aria-hidden />
            Pause
          </Button>
        ) : (
          <Button size="sm" variant="outline" onClick={resumeRecording} disabled={!t.supported || !mine} data-testid="meeting-resume">
            <UIcon name="solar:microphone-3-bold" size={14} aria-hidden />
            {lines.length ? 'Resume' : 'Listen'}
          </Button>
        )}
        <Button size="sm" variant="primary" onClick={() => finish(true)} disabled={finishing || !mine} data-testid="meeting-stop">
          <UIcon name="solar:stop-bold" size={14} aria-hidden />
          {finishing ? (lines.length || notes.trim() ? 'Writing up…' : 'Stopping…') : lines.length || notes.trim() ? 'Stop & write up' : 'Stop'}
        </Button>
      </header>
      {(t.error || (mine && call.error) || (mine && live.sendError) || finishError) && (
        <p className="border-b border-border/60 bg-warning/10 px-6 py-2 text-[12.5px] text-warning" role="alert">
          {finishError?.message ?? t.error ?? call.error ?? `Not saved yet, retrying: ${live.sendError}`}
          {finishError && (
            <button type="button" className="ml-2 underline" onClick={() => finish(false)}>
              End without a write-up
            </button>
          )}
        </p>
      )}
      <div className="grid min-h-0 flex-1 grid-rows-[1fr_auto] md:grid-cols-[1fr_24rem] md:grid-rows-1">
        <Transcript lines={lines} interim={t.interim} running={t.running} />
        <aside className="flex min-h-0 flex-col border-t border-border/60 md:border-l md:border-t-0">
          <Copilot
            on={copilot}
            onToggle={() => setCopilot((v) => (localStorage.setItem('dispatch.copilot', v ? 'off' : 'on'), !v))}
            asking={mine ? live.asking : null}
            suggestions={mine ? live.suggestions : []}
            onAsk={(q) => askCopilot(q)}
          />
          <MeetingContext cards={mine ? live.context : []} onTry={(text) => void lookUpContext(m.id, text, 'Typed')} />
          <div className="flex items-center gap-1.5 px-3 pt-3">
            <span className="flex-1 text-[11px] font-medium uppercase tracking-wider text-fg-subtle">Your notes</span>
            {(['action', 'decision'] as const).map((f) => (
              <button
                key={f}
                type="button"
                onClick={() => setFlag((cur) => (cur === f ? null : f))}
                aria-pressed={flag === f}
                title={`Mark the next thing said as ${f === 'action' ? 'an action item' : 'a decision'}`}
                className={`rounded-md px-2 py-1 text-[11.5px] ${flag === f ? 'bg-brand-500/20 text-brand-300' : 'text-fg-muted hover:bg-bg-muted hover:text-fg'}`}
                data-testid={`flag-${f}`}
              >
                ⚑ {f === 'action' ? 'Action' : 'Decision'}
              </button>
            ))}
          </div>
          <textarea
            value={notes}
            onChange={(e) => setNotes(e.target.value)}
            placeholder={'- a few words is plenty\n- they are expanded with what was said'}
            aria-label="Your notes"
            className="min-h-[7rem] flex-1 resize-none bg-transparent px-3 py-2 text-[13px] leading-relaxed text-fg outline-none placeholder:text-fg-subtle"
            data-testid="meeting-notes"
          />
        </aside>
      </div>
    </div>
  );
}

function Transcript({ lines, interim, running }: { lines: MeetingLine[]; interim: string; running: boolean }) {
  const scroller = useRef<HTMLDivElement>(null);
  useEffect(() => {
    if (scroller.current) scroller.current.scrollTop = scroller.current.scrollHeight;
  }, [lines.length, interim]);
  return (
    <div ref={scroller} className="min-h-0 overflow-y-auto px-6 py-4" aria-live="polite" data-testid="meeting-transcript">
      {lines.length === 0 && !interim && (
        <p className="mt-10 text-center text-[13px] text-fg-subtle">{running ? 'Listening… what is said shows here.' : 'Press Listen to start.'}</p>
      )}
      {lines.map((l, i) => (
        <p key={i} className="mb-2 text-[13.5px] leading-relaxed text-fg">
          <span className="mr-2 text-[11px] tabular-nums text-fg-subtle">{clock(l.at)}</span>
          {l.who !== 'Me' && <span className="mr-1 font-medium">{l.who}:</span>}
          {l.text}
          {l.flag && <span className="ml-2 rounded bg-brand-500/15 px-1.5 py-0.5 text-[10.5px] font-medium uppercase text-brand-300">{l.flag}</span>}
        </p>
      ))}
      {interim && <p className="text-[13.5px] italic text-fg-muted">{interim}</p>}
    </div>
  );
}

/** The copilot's corner of the recorder: answers to questions heard, and a box to ask one. */
function Copilot({ on, onToggle, asking, suggestions, onAsk }: { on: boolean; onToggle: () => void; asking: string | null; suggestions: Suggestion[]; onAsk: (q: string) => void }) {
  const [q, setQ] = useState('');
  return (
    <div className="border-b border-border/60 px-3 py-3" data-testid="copilot">
      <div className="flex items-center gap-1.5">
        <UIcon name="solar:stars-minimalistic-bold-duotone" size={14} className="text-brand-400" aria-hidden />
        <span className="flex-1 text-[11px] font-medium uppercase tracking-wider text-fg-subtle">Answers</span>
        <button type="button" onClick={onToggle} className="text-[11px] text-fg-muted hover:text-fg" title="Suggest answers when someone asks a question" data-testid="copilot-toggle">
          {on ? 'On' : 'Off'}
        </button>
      </div>
      <form
        className="mt-2 flex items-center gap-1.5"
        onSubmit={(e) => {
          e.preventDefault();
          if (q.trim()) (onAsk(q.trim()), setQ(''));
        }}
      >
        <input value={q} onChange={(e) => setQ(e.target.value)} placeholder="Ask, e.g. what is our RPO?" aria-label="Ask about this meeting or your documents" className="h-7 min-w-0 flex-1 rounded-md border border-border bg-bg-subtle/60 px-2 text-[12px] text-fg" data-testid="copilot-ask" />
      </form>
      {asking && <p className="mt-2 text-[12px] italic text-fg-muted">Looking up “{asking.slice(0, 60)}”…</p>}
      {suggestions.map((sg) => (
        <div key={sg.at} className="mt-2 rounded-lg bg-brand-500/10 px-2.5 py-2" data-testid="copilot-answer">
          <p className="text-[11px] text-fg-subtle">{sg.question}</p>
          <p className="mt-0.5 text-[13px] leading-snug text-fg">{sg.answer}</p>
          <div className="mt-1 flex items-center gap-2 text-[11px] text-fg-subtle">
            <span className="min-w-0 flex-1 truncate">{sg.sources.map((x) => x.title).join(' · ')}</span>
            <button type="button" onClick={() => void navigator.clipboard?.writeText(sg.answer)} className="hover:text-fg">
              Copy
            </button>
          </div>
        </div>
      ))}
      {!asking && suggestions.length === 0 && on && <p className="mt-2 text-[11.5px] text-fg-subtle">When someone asks something, the answer from your documents shows here.</p>}
    </div>
  );
}

const CTX_ICON: Record<MeetingContextCard['kind'], string> = {
  asset: 'solar:cpu-bolt-linear',
  item: 'solar:box-linear',
  customer: 'solar:user-id-linear',
  person: 'solar:user-linear',
  topic: 'solar:hashtag-linear',
  question: 'solar:question-circle-linear',
};
const LANG_SHORT: Record<string, string> = {
  en: 'EN',
  hi: 'Hindi',
  ta: 'Tamil',
  'hi-en': 'Hinglish',
  'ta-en': 'Tanglish',
};

/** What Switchboard knows about what is being said: one card per thing mentioned, with live state, sources and who to ask. */
function MeetingContext({ cards, onTry }: { cards: MeetingContextCard[]; onTry: (text: string) => void }) {
  const [q, setQ] = useState('');
  return (
    <div className="max-h-[55%] min-h-0 overflow-y-auto border-b border-border/60 px-3 py-3" data-testid="meeting-context">
      <div className="flex items-center gap-1.5">
        <UIcon name="solar:lightbulb-bolt-linear" size={14} className="text-warning" aria-hidden />
        <span className="flex-1 text-[11px] font-medium uppercase tracking-wider text-fg-subtle">Context from Switchboard</span>
      </div>
      <form
        className="mt-2"
        onSubmit={(e) => {
          e.preventDefault();
          if (q.trim()) (onTry(q.trim()), setQ(''));
        }}
      >
        <input
          value={q}
          onChange={(e) => setQ(e.target.value)}
          placeholder="Or type what was said, e.g. P-3 bearing is hot again"
          aria-label="Type what was said"
          className="h-7 w-full rounded-md border border-border bg-bg-subtle/60 px-2 text-[12px] text-fg"
          data-testid="context-try"
        />
      </form>
      {cards.length === 0 && <p className="mt-2 text-[11.5px] text-fg-subtle">When a machine, part, customer, person or problem is mentioned, what Switchboard knows about it pops up here.</p>}
      {cards.map((c) => (
        <div key={c.topic + c.heard} className="mt-2 rounded-xl border border-border/60 bg-bg-subtle/60 p-2.5" data-testid="context-card">
          <div className="flex items-center gap-1.5">
            <UIcon name={CTX_ICON[c.kind] ?? 'solar:hashtag-linear'} size={14} className="text-brand-400" aria-hidden />
            <span className="min-w-0 flex-1 truncate text-[13px] font-semibold">{c.topic}</span>
            {c.who && <span className="text-[10.5px] text-fg-subtle">{c.who === 'Typed' ? 'typed' : `heard from ${c.who}`}</span>}
          </div>
          <p className="mt-1 line-clamp-2 text-[11.5px] italic text-fg-muted">“{c.heard}”</p>
          {(c.live ?? []).length > 0 && (
            <ul className="mt-1.5 space-y-0.5">
              {(c.live ?? []).map((l) => (
                <li key={l} className={`text-[12px] leading-snug ${/degraded|down|\(low\)|Repeat problem/.test(l) ? 'text-danger' : 'text-fg'}`}>
                  {l}
                </li>
              ))}
            </ul>
          )}
          {(c.knowledge ?? []).length > 0 && (
            <div className="mt-1.5 space-y-1">
              {(c.knowledge ?? []).map((k, i) => (
                <div key={k.id} className="rounded-md bg-bg px-2 py-1">
                  <p className="flex items-center gap-1.5 text-[11.5px]">
                    <span className="font-semibold text-fg-subtle">[{i + 1}]</span>
                    <span className="min-w-0 flex-1 truncate font-medium text-fg">{k.title}</span>
                    {k.lang && <span className="shrink-0 rounded bg-bg-muted px-1 text-[10px] text-fg-muted">{LANG_SHORT[k.lang] ?? k.lang}</span>}
                  </p>
                  <p className="line-clamp-2 text-[11px] text-fg-muted">{k.snippet}</p>
                </div>
              ))}
            </div>
          )}
          {(c.people ?? []).length > 0 && (
            <p className="mt-1.5 text-[11.5px] text-fg-muted">
              Ask:{' '}
              {(c.people ?? []).map((p, i) => (
                <span key={p.name}>
                  {i > 0 && ', '}
                  <span className="font-medium text-fg">{p.name}</span>
                  {p.style && <span className="text-fg-subtle"> ({p.style.replace(/\.$/, '').toLowerCase()})</span>}
                </span>
              ))}
            </p>
          )}
        </div>
      ))}
    </div>
  );
}

function MeetingWriteUp({ m, onClose }: { m: Meeting; onClose?: () => void }) {
  const queryClient = useQueryClient();
  const [tab, setTab] = useState<'notes' | 'transcript'>('notes');
  const set = (next: Meeting) => {
    queryClient.setQueryData(['meeting', m.id], next);
    void queryClient.invalidateQueries({ queryKey: ['inbox'] });
  };
  const writeUp = useMutation({
    mutationFn: () => api.meetingSummarise(m.id),
    onSuccess: set,
  });
  const writing = writeUp.isPending || !!m.writing;
  const tasks = useMutation({
    mutationFn: (indexes?: number[]) => api.meetingTasks(m.id, indexes),
    onSuccess: (r) => (set(r.meeting), void queryClient.invalidateQueries({ queryKey: ['tasks'] })),
  });
  const del = useMutation({
    mutationFn: () => api.meetingDelete(m.id),
    onSuccess: () => (void queryClient.invalidateQueries({ queryKey: ['inbox'] }), onClose?.()),
  });
  const r = m.result;
  const open = r?.actions.filter((a) => !a.taskId).length ?? 0;
  const when = new Date(m.startedAt);
  return (
    <div className="flex min-h-0 flex-1 flex-col" data-testid="meeting-page">
      <header className="border-b border-border/60 px-8 pb-4 pt-5">
        <div className="flex items-center gap-2 text-[12px] text-fg-subtle">
          <UIcon name={m.kind === 'note' ? 'solar:notes-bold-duotone' : 'solar:microphone-3-bold-duotone'} size={14} aria-hidden />
          {when.toLocaleString(undefined, {
            weekday: 'short',
            day: 'numeric',
            month: 'short',
            hour: 'numeric',
            minute: '2-digit',
          })}{' '}
          · {clock(m.seconds)}
          {m.attendees.length > 0 && <span className="truncate">· {m.attendees.join(', ')}</span>}
          <span className="flex-1" />
          <button type="button" className="hover:text-danger" onClick={() => window.confirm(`Delete "${m.title}"? Its notes and transcript leave this Mac.`) && del.mutate()} data-testid="meeting-delete">
            Delete
          </button>
        </div>
        <h2 className="mt-1 text-[20px] font-semibold text-fg">{m.title}</h2>
        <div className="mt-3 flex flex-wrap items-center gap-2">
          {r ? (
            <Button size="sm" variant={open ? 'primary' : 'outline'} disabled={!open || tasks.isPending} onClick={() => tasks.mutate(undefined)} data-testid="meeting-make-tasks">
              <UIcon name="solar:clipboard-add-linear" size={15} aria-hidden />
              {open ? `Make ${open} task${open === 1 ? '' : 's'}` : 'Tasks made'}
            </Button>
          ) : null}
          <Button size="sm" variant={r ? 'ghost' : 'primary'} onClick={() => writeUp.mutate()} disabled={writing} data-testid="meeting-write-up">
            <UIcon name="solar:magic-stick-3-linear" size={15} aria-hidden />
            {writing ? 'Writing up…' : r ? 'Write up again' : 'Write it up'}
          </Button>
          {r && (
            <Button size="sm" variant="ghost" onClick={() => openRecapEmail(m)} title="A new email with the recap, to the attendees with email addresses. You check it and send it." data-testid="meeting-recap-email">
              <UIcon name="solar:letter-linear" size={15} aria-hidden />
              Recap email
            </Button>
          )}
          {r && (
            <Button size="sm" variant="ghost" onClick={() => void navigator.clipboard?.writeText(recapText(m))} title="Copy a recap to paste into an email or chat">
              <UIcon name="solar:copy-linear" size={15} aria-hidden />
              Copy recap
            </Button>
          )}
        </div>
        {(writeUp.error || tasks.error) && <p className="mt-2 text-[12.5px] text-danger">{((writeUp.error ?? tasks.error) as Error).message}</p>}
      </header>
      <div className="flex gap-4 border-b border-border/60 px-8 text-[13px]" role="tablist">
        {(['notes', 'transcript'] as const).map((k) => (
          <button key={k} type="button" role="tab" aria-selected={tab === k} onClick={() => setTab(k)} className={`-mb-px border-b-2 py-2 ${tab === k ? 'border-brand-400 text-fg' : 'border-transparent text-fg-muted hover:text-fg'}`}>
            {k === 'notes' ? 'Notes' : `Transcript (${m.transcript.length})`}
          </button>
        ))}
      </div>
      <div className="min-h-0 flex-1 overflow-y-auto px-8 py-5">
        {tab === 'transcript' ? (
          m.transcript.length ? (
            m.transcript.map((l, i) => (
              <p key={i} className="mb-2 text-[13.5px] leading-relaxed text-fg">
                <span className="mr-2 text-[11px] tabular-nums text-fg-subtle">{clock(l.at)}</span>
                <span className="mr-1 font-medium">{l.who}:</span>
                {l.text}
              </p>
            ))
          ) : (
            <p className="text-[13px] text-fg-muted">Nothing was transcribed.</p>
          )
        ) : r ? (
          <div className="max-w-3xl space-y-6" data-testid="meeting-result">
            <p className="text-[14px] leading-relaxed text-fg">{r.summary}</p>
            {r.actions.length > 0 && (
              <section>
                <h3 className="mb-2 text-[11px] font-medium uppercase tracking-wider text-fg-subtle">Action items</h3>
                <ul className="space-y-1.5">
                  {r.actions.map((a, i) => (
                    <li key={i} className="flex items-start gap-2.5 text-[13.5px]" data-testid="meeting-action">
                      <UIcon name={a.taskId ? 'solar:check-square-bold' : 'solar:record-linear'} size={16} className={`mt-0.5 shrink-0 ${a.taskId ? 'text-success' : 'text-fg-subtle'}`} aria-hidden />
                      <span className="min-w-0 flex-1 text-fg">
                        {a.text}
                        <span className="ml-2 text-[12px] text-fg-muted">
                          {a.mine ? 'You' : a.owner}
                          {a.due && ` · by ${new Date(a.due + 'T12:00').toLocaleDateString(undefined, { day: 'numeric', month: 'short' })}`}
                        </span>
                      </span>
                      {!a.taskId && (
                        <button type="button" className="shrink-0 text-[12px] text-fg-muted hover:text-fg" onClick={() => tasks.mutate([i])}>
                          Make task
                        </button>
                      )}
                    </li>
                  ))}
                </ul>
              </section>
            )}
            {r.decisions.length > 0 && <Bullets title="Decisions" items={r.decisions} />}
            {r.questions.length > 0 && <Bullets title="Open questions" items={r.questions} />}
            {r.notes && (
              <section>
                <h3 className="mb-2 text-[11px] font-medium uppercase tracking-wider text-fg-subtle">Notes</h3>
                <div className="text-[13.5px]">
                  <MarkdownView source={r.notes} className="md-transcript" />
                </div>
              </section>
            )}
          </div>
        ) : (
          <div className="max-w-3xl">
            {writing ? <p className="text-[13px] text-fg-muted">Writing up: notes, summary and action items in a moment…</p> : m.notes.trim() ? <MarkdownView source={m.notes} className="md-transcript" /> : <p className="text-[13px] text-fg-muted">Not written up yet. Press Write it up for notes, a summary and action items.</p>}
          </div>
        )}
      </div>
    </div>
  );
}

function Bullets({ title, items }: { title: string; items: string[] }) {
  return (
    <section>
      <h3 className="mb-2 text-[11px] font-medium uppercase tracking-wider text-fg-subtle">{title}</h3>
      <ul className="list-disc space-y-1 pl-5 text-[13.5px] text-fg">
        {items.map((d, i) => (
          <li key={i}>{d}</li>
        ))}
      </ul>
    </section>
  );
}

/** Open the new-email composer with the recap, to attendees who are email addresses. */
export function openRecapEmail(m: Meeting) {
  const esc = (s: string) => s.replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;');
  const html = recapText(m)
    .split('\n\n')
    .map((block) => `<p>${block.split('\n').map(esc).join('<br>')}</p>`)
    .join('');
  window.dispatchEvent(
    new CustomEvent('inbox:reopen-new', {
      detail: {
        toList: m.attendees.filter((a) => /\S+@\S+\.\S+/.test(a)),
        subject: `Recap: ${m.title}`,
        html,
      },
    }),
  );
}

/** Plain text for an email or chat. */
export function recapText(m: Meeting): string {
  const r = m.result;
  if (!r) return m.title;
  const parts = [m.title, '', r.summary];
  if (r.decisions.length) parts.push('', 'Decisions:', ...r.decisions.map((d) => `- ${d}`));
  if (r.actions.length) parts.push('', 'Action items:', ...r.actions.map((a) => `- ${a.text}${a.mine ? '' : a.owner ? ` (${a.owner})` : ''}${a.due ? `, by ${a.due}` : ''}`));
  if (r.questions.length) parts.push('', 'Open questions:', ...r.questions.map((q) => `- ${q}`));
  return parts.join('\n');
}

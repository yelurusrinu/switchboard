import { useEffect, useRef, useState } from 'react';
import { useMutation, useQuery } from '@tanstack/react-query';
import { MarkdownView, UIcon } from '@equal-work/ui';
import { api, type Meeting } from '../lib/api';
import { clock } from '../lib/useTranscriber';

/**
 * The pet's Recording tab: the live transcript of the recording started
 * from the chat (who said what, by voice), and a box to ask about it ("what
 * did Priya promise?", "draft the follow-up"). Answers come from the same
 * assistant as the Chat tab, with the transcript as what it is looking at.
 * After Stop it shows the write-up's summary and links to the full notes.
 */
export function RecordingTab({ meetingId, recording, onOpenNotes }: { meetingId: string | null; recording: boolean; onOpenNotes: () => void }) {
  const m = useQuery({
    queryKey: ['meeting', meetingId],
    queryFn: () => api.meeting(meetingId!),
    enabled: !!meetingId,
    // Live while recording; then until the write-up arrives.
    refetchInterval: (q) => (recording ? 2000 : q.state.data?.writing || (q.state.data && !q.state.data.result && q.state.data.state !== 'ended') ? 3000 : false),
  });
  const [q, setQ] = useState('');
  const [answers, setAnswers] = useState<{ q: string; a: string }[]>([]);
  const ask = useMutation({
    mutationFn: (question: string) =>
      api.assistant({
        question,
        page: `Recording · ${m.data?.title ?? ''}`,
        context: { recording: transcriptText(m.data) },
        actions: [],
        history: [],
      }),
    onSuccess: (r, question) => setAnswers((all) => [...all, { q: question, a: r.reply }]),
  });
  const end = useRef<HTMLDivElement>(null);
  const lines = m.data?.transcript ?? [];
  useEffect(() => end.current?.scrollIntoView?.({ block: 'end' }), [lines.length, answers.length]);

  if (!meetingId) {
    return (
      <div className="grid flex-1 place-items-center p-6 text-center" data-testid="recording-empty">
        <div>
          <div className="flex items-center justify-center gap-2">
            <span className="grid h-7 w-7 shrink-0 place-items-center rounded-full bg-danger/15 text-danger">
              <UIcon name="solar:record-circle-bold" size={16} aria-hidden />
            </span>
            <p className="text-[13.5px] font-medium text-fg">Nothing recording</p>
          </div>
          <p className="mt-1 text-[12.5px] text-fg-muted">Press record at the top. What is said shows here, and you can ask about it as it goes.</p>
        </div>
      </div>
    );
  }
  const r = m.data?.result;
  const send = () => {
    const question = q.trim();
    if (!question || ask.isPending) return;
    setQ('');
    ask.mutate(question);
  };
  return (
    <div className="flex min-h-0 flex-1 flex-col" data-testid="recording-tab">
      <div className="min-h-0 flex-1 space-y-1.5 overflow-y-auto px-4 py-3 text-[13px]" aria-live="polite" data-testid="recording-transcript">
        {lines.length === 0 && <p className="mt-6 text-center text-fg-subtle">{recording ? 'Listening… what is said shows here.' : 'Nothing was heard.'}</p>}
        {lines.map((l, i) => (
          <p key={i} className="leading-relaxed text-fg">
            <span className="mr-1.5 text-[11px] tabular-nums text-fg-subtle">{clock(l.at)}</span>
            <span className={`mr-1 font-medium ${l.who === 'Me' ? 'text-brand-600 dark:text-brand-400' : 'text-fg'}`}>{l.who}:</span>
            {l.text}
          </p>
        ))}
        {!recording && m.data?.writing && <p className="pt-2 text-[12.5px] text-fg-muted">Writing it up…</p>}
        {!recording && r && (
          <div className="mt-3 rounded-xl bg-bg-muted/50 p-3" data-testid="recording-summary">
            <p className="text-[12.5px] font-medium text-fg">{m.data?.title}</p>
            <p className="mt-1 text-[12.5px] leading-snug text-fg-muted">{r.summary}</p>
            <button type="button" onClick={onOpenNotes} className="mt-2 text-[12px] font-medium text-brand-600 hover:underline dark:text-brand-400">
              Open the notes{r.actions.length ? ` · ${r.actions.length} action${r.actions.length === 1 ? '' : 's'}` : ''}
            </button>
          </div>
        )}
        {answers.map((x, i) => (
          <div key={i} className="mt-2 space-y-1">
            <p className="ml-auto w-fit max-w-[85%] rounded-2xl rounded-br-md bg-brand-500 px-3 py-1.5 text-[12.5px] text-white">{x.q}</p>
            <div className="max-w-[92%] text-[12.5px] text-fg"><MarkdownView source={x.a} /></div>
          </div>
        ))}
        {ask.isPending && <p className="text-[12px] text-fg-muted">Thinking…</p>}
        <div ref={end} />
      </div>
      <div className="border-t border-border/60 p-2.5">
        <div className="flex items-end gap-2 rounded-xl border border-border bg-bg px-3 py-2">
          <textarea
            value={q}
            onChange={(e) => setQ(e.target.value)}
            onKeyDown={(e) => e.key === 'Enter' && !e.shiftKey && (e.preventDefault(), send())}
            rows={2}
            placeholder={lines.length ? 'Ask about this recording…' : 'Ask about it once something is said…'}
            aria-label="Ask about this recording"
            className="min-h-[2.5rem] flex-1 resize-none bg-transparent text-[13px] text-fg placeholder:text-fg-subtle focus:outline-none"
            data-testid="recording-ask"
          />
          <button type="button" onClick={send} disabled={!q.trim() || ask.isPending} aria-label="Ask" className="grid h-8 w-8 place-items-center rounded-lg bg-brand-500 text-white disabled:opacity-40">
            <UIcon name="solar:arrow-up-linear" size={16} aria-hidden />
          </button>
        </div>
      </div>
    </div>
  );
}

function transcriptText(m?: Meeting): string {
  if (!m) return '';
  const t = m.transcript.map((l) => `[${clock(l.at)}] ${l.who}: ${l.text}`).join('\n');
  return t.length > 40_000 ? t.slice(-40_000) : t;
}

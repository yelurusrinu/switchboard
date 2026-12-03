import { useState } from 'react';
import { Spinner, UIcon } from '@equal-work/ui';
import { useQuery } from '@tanstack/react-query';
import { call } from './TalkPage';

export interface HistorySession {
  session: string;
  startedAt: string;
  lastAt: string;
  preview: string;
  turns: number;
}
export interface HistoryTurn {
  role: 'user' | 'agent';
  text: string;
  at: string;
}

const RECENT_MS = 30 * 60 * 1000;

export function useHistoryList() {
  const q = useQuery({
    queryKey: ['voice-history'],
    queryFn: () => call<{ sessions: HistorySession[] | null }>('/api/v1/voice/history?limit=20'),
    retry: false,
    staleTime: 30_000,
    refetchOnWindowFocus: false,
  });
  const missing = q.error instanceof Error && q.error.message.startsWith('404');
  return { ...q, sessions: q.data?.sessions ?? [], missing };
}

export function recentSession(sessions: HistorySession[], now = Date.now()) {
  const s = sessions[0];
  return s && now - new Date(s.lastAt).getTime() < RECENT_MS ? s : null;
}

export function ago(iso: string, now = Date.now()) {
  const m = Math.max(0, Math.round((now - new Date(iso).getTime()) / 60000));
  if (m < 1) return 'just now';
  if (m < 60) return `${m} min ago`;
  if (m < 1440) return `${Math.round(m / 60)} h ago`;
  return `${Math.round(m / 1440)} d ago`;
}

export function Turns({ turns }: { turns: HistoryTurn[] }) {
  return (
    <div className="space-y-3" data-testid="history-turns">
      {turns.map((t, i) =>
        t.role === 'user' ? (
          <div key={i} className="flex justify-end">
            <div className="max-w-[85%] rounded-2xl rounded-br-md bg-brand-500 px-3.5 py-2 text-[14px] leading-relaxed text-white shadow-sm">{t.text}</div>
          </div>
        ) : (
          <div key={i} className="flex items-start gap-2.5">
            <div className="mt-0.5 grid h-7 w-7 shrink-0 place-items-center rounded-full bg-gradient-to-br from-brand-400 to-brand-600 text-white">
              <UIcon name="solar:soundwave-bold" size={14} aria-hidden />
            </div>
            <div className="min-w-0 max-w-[85%] rounded-2xl rounded-tl-md border border-border/60 bg-bg px-3.5 py-2 text-[14px] leading-relaxed">{t.text}</div>
          </div>
        ),
      )}
    </div>
  );
}

export function useTranscript(session: string | null) {
  return useQuery({
    queryKey: ['voice-history', session],
    queryFn: () => call<{ turns: HistoryTurn[] | null }>(`/api/v1/voice/history/${encodeURIComponent(session!)}`),
    enabled: !!session,
    retry: false,
    staleTime: 60_000,
  });
}

export function RecentTranscript({ session, onStart }: { session: HistorySession; onStart: () => void }) {
  const t = useTranscript(session.session);
  return (
    <div className="space-y-3" data-testid="recent-transcript">
      <p className="text-center text-[11.5px] text-fg-subtle">Earlier conversation · {ago(session.lastAt)}</p>
      {t.isLoading ? <Spinner label="Loading conversation" /> : <Turns turns={t.data?.turns ?? []} />}
      <div className="flex justify-center pt-1">
        <button type="button" onClick={onStart} className="rounded-full bg-brand-500 px-5 py-2 text-sm font-medium text-white hover:bg-brand-600 focus-visible:outline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-brand-500">
          Start
        </button>
      </div>
    </div>
  );
}

export function HistoryDrawer({ onClose }: { onClose: () => void }) {
  const list = useHistoryList();
  const [open, setOpen] = useState<HistorySession | null>(null);
  const t = useTranscript(open?.session ?? null);
  return (
    <div className="fixed inset-0 z-40 flex justify-end bg-black/40" onClick={onClose}>
      <aside
        role="dialog"
        aria-modal="true"
        aria-label="Conversation history"
        className="flex h-full w-full max-w-md flex-col bg-bg text-fg shadow-xl"
        onClick={(e) => e.stopPropagation()}
        data-testid="history-drawer"
      >
        <header className="flex items-center gap-2 border-b border-border/60 px-4 py-3">
          {open && (
            <button type="button" aria-label="Back to history" onClick={() => setOpen(null)} className="rounded-md p-1 hover:bg-bg-muted focus-visible:outline focus-visible:outline-2 focus-visible:outline-brand-500">
              <UIcon name="solar:alt-arrow-left-linear" size={18} aria-hidden />
            </button>
          )}
          <h2 className="flex-1 truncate text-[15px] font-semibold">{open ? ago(open.startedAt) : 'History'}</h2>
          <button type="button" aria-label="Close history" onClick={onClose} className="rounded-md p-1 hover:bg-bg-muted focus-visible:outline focus-visible:outline-2 focus-visible:outline-brand-500">
            <UIcon name="solar:close-circle-linear" size={20} aria-hidden />
          </button>
        </header>
        <div className="min-h-0 flex-1 overflow-y-auto p-4">
          {open ? (
            t.isLoading ? (
              <Spinner label="Loading conversation" />
            ) : t.isError ? (
              <p className="text-sm text-danger" role="alert">Could not load this conversation.</p>
            ) : (
              <Turns turns={t.data?.turns ?? []} />
            )
          ) : list.isLoading ? (
            <Spinner label="Loading history" />
          ) : list.isError ? (
            <p className="text-sm text-danger" role="alert">Could not load history.</p>
          ) : list.sessions.length === 0 ? (
            <p className="text-sm text-fg-muted">No conversations yet. They appear here once you have talked.</p>
          ) : (
            <ul className="space-y-2">
              {list.sessions.map((s) => (
                <li key={s.session}>
                  <button type="button" onClick={() => setOpen(s)} className="w-full rounded-xl border border-border/70 bg-bg-subtle/60 p-3 text-left hover:border-brand-500/60 focus-visible:outline focus-visible:outline-2 focus-visible:outline-brand-500">
                    <p className="line-clamp-2 text-sm font-medium">{s.preview || 'Conversation'}</p>
                    <p className="mt-1 text-xs text-fg-muted">{ago(s.lastAt)} · {s.turns} {s.turns === 1 ? 'turn' : 'turns'}</p>
                  </button>
                </li>
              ))}
            </ul>
          )}
        </div>
      </aside>
    </div>
  );
}

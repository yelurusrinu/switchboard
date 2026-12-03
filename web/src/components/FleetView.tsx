import { useEffect, useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { Modal, UIcon } from '@equal-work/ui';
import { api, type SessionSummary } from '../lib/api';
import { ago } from '../lib/fleet';
import { gist } from '../lib/notifications';
import { sessionLabel } from './StateBadge';
import { StateIndicator } from './StateIndicator';

/**
 * Fleet (ROADMAP A2): every working agent side by side. Each card says what
 * it was asked, its last few steps (the tool, a few words, how long ago, a
 * failed one marked) and the last thing it said. Read from each session's
 * transcript every 10 seconds, so agents running in a terminal show too,
 * without the Manager attaching to them. Click a card to open the session.
 */
export function FleetView({ sessions, onOpenSession, onClose }: { sessions: SessionSummary[]; onOpenSession: (id: string) => void; onClose: () => void }) {
  const ids = sessions.map((s) => s.sessionId);
  const fleet = useQuery({
    queryKey: ['fleet', ids.join(',')],
    queryFn: () => api.fleet(ids),
    enabled: ids.length > 0,
    refetchInterval: 10_000,
  });
  const [, tick] = useState(0);
  useEffect(() => {
    const t = window.setInterval(() => tick((n) => n + 1), 5_000);
    return () => window.clearInterval(t);
  }, []);
  const now = Date.now();
  return (
    <Modal open onClose={onClose} title={`Working now · ${sessions.length}`} size="xl">
      {sessions.length === 0 ? (
        <p className="py-8 text-center text-[13px] text-fg-muted">No agent is working.</p>
      ) : (
        <div className="grid max-h-[72vh] gap-3 overflow-y-auto pr-1 md:grid-cols-2 xl:grid-cols-3" data-testid="fleet-view">
          {sessions.map((s) => {
            const r = fleet.data?.sessions[s.sessionId];
            const quiet = r?.lastAt ? (now - new Date(r.lastAt).getTime()) / 60000 : null;
            return (
              <button
                key={s.sessionId}
                type="button"
                onClick={() => (onOpenSession(s.sessionId), onClose())}
                className="card flex min-h-[12rem] flex-col gap-2 p-3 text-left transition-colors hover:border-brand-500/40"
                data-testid="fleet-card"
              >
                <span className="flex items-center gap-2">
                  <StateIndicator kind="running" size={13} />
                  <span className="min-w-0 flex-1 truncate text-[13px] font-medium text-fg">{sessionLabel(s)}</span>
                  {r?.lastAt && (
                    <span className={`shrink-0 text-[11px] ${quiet !== null && quiet > 10 ? 'text-warning' : 'text-fg-subtle'}`} title={quiet !== null && quiet > 10 ? 'Nothing written for a while: it may be stuck or waiting' : 'Last activity'}>
                      {ago(r.lastAt, now)} ago
                    </span>
                  )}
                </span>
                {s.project && <span className="-mt-1.5 truncate text-[11px] text-fg-subtle">{s.project}</span>}
                {r?.asked && (
                  <span className="line-clamp-2 rounded-md bg-bg-muted/50 px-2 py-1 text-[11.5px] text-fg-muted" title={r.asked}>
                    <span className="text-fg-subtle">Asked: </span>
                    {r.asked}
                  </span>
                )}
                <ol className="min-w-0 space-y-0.5 text-[11.5px]">
                  {(r?.steps ?? []).map((st, i) => (
                    <li key={i} className="flex min-w-0 items-baseline gap-1.5">
                      <UIcon
                        name={st.failed ? 'solar:close-circle-linear' : 'solar:check-circle-linear'}
                        size={11}
                        className={`shrink-0 translate-y-0.5 ${st.failed ? 'text-danger' : 'text-fg-subtle'}`}
                        aria-label={st.failed ? 'failed' : 'done'}
                      />
                      <span className="shrink-0 font-mono text-fg">{st.tool}</span>
                      <span className="min-w-0 flex-1 truncate text-fg-muted" title={st.what}>
                        {st.what}
                      </span>
                      {st.at && <span className="shrink-0 text-[10.5px] text-fg-subtle">{ago(st.at, now)}</span>}
                    </li>
                  ))}
                  {fleet.isLoading && <li className="text-fg-subtle">Reading…</li>}
                  {!fleet.isLoading && !r && <li className="text-fg-subtle">Nothing recorded yet.</li>}
                </ol>
                {r?.lastText && (
                  <span className="mt-auto line-clamp-3 border-t border-border/50 pt-2 text-[12px] text-fg" title={r.lastText}>
                    {gist(r.lastText, 220)}
                  </span>
                )}
              </button>
            );
          })}
        </div>
      )}
    </Modal>
  );
}

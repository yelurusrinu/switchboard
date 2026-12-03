import { useEffect, useRef, useState } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { api, type InboxItem, type InboxTriage } from './api';
import { sessionLabel } from '../components/StateBadge';

/**
 * Inbox triage (ROADMAP I2), client side: while the Inbox is open, the
 * waiting items it shows that have no current read are sent to be triaged,
 * a few at a time, with the agents you could hand them to and your habits.
 * Off with the Preferences switch; nothing is ever done without a click.
 */

export const TRIAGE_KEY = 'jcode-manager.inbox-triage';

export function triageEnabled(): boolean {
  try {
    return window.localStorage.getItem(TRIAGE_KEY) !== 'off';
  } catch {
    return true;
  }
}

export function setTriageEnabled(on: boolean) {
  try {
    window.localStorage.setItem(TRIAGE_KEY, on ? 'on' : 'off');
  } catch {
    /* private mode: the default (on) stands */
  }
}

/** Items still needing a read: waiting, and no read of their latest message. */
export function needsTriage(items: InboxItem[]): InboxItem[] {
  return items.filter((i) => i.status === 'pending' && (!i.triage || i.triage.stale));
}

/** A habit line for the prompt, from summariseHabits' rows. */
export function habitLines(habits: { from: string; kind: string; n: number; actions: Record<string, number>; sessions: Record<string, number>; reasons: string[] }[], labelOf: (id: string) => string | undefined): string[] {
  return habits
    .filter((h) => h.n >= 2)
    .slice(0, 25)
    .map((h) => {
      const acts = Object.entries(h.actions)
        .sort((a, b) => b[1] - a[1])
        .map(([a, n]) => `${a} ${n}`)
        .join(', ');
      const to = Object.entries(h.sessions)
        .sort((a, b) => b[1] - a[1])
        .slice(0, 2)
        .map(([id]) => `${labelOf(id) ?? id} (${id})`)
        .join(', ');
      return `${h.from}${h.kind ? ` ${h.kind}` : ''}: ${acts}${to ? `; handed to ${to}` : ''}${h.reasons.length ? `; because "${h.reasons[0]}"` : ''}`;
    });
}

/**
 * Runs triage for what is on screen. Returns whether a pass is running now,
 * and how many are waiting for one.
 */
export function useTriage(items: InboxItem[], habits: Parameters<typeof habitLines>[0] | undefined, enabled: boolean) {
  const queryClient = useQueryClient();
  const sessions = useQuery({ queryKey: ['sessions', 'handover'], queryFn: () => api.sessions({ limit: 200 }), staleTime: 15_000, enabled });
  const [running, setRunning] = useState(false);
  const [error, setError] = useState<string | null>(null);
  // Items a pass already tried (success or not), so a failing model is not
  // asked again on every refetch; reset when the item gets a new message.
  const tried = useRef(new Map<string, string>());
  const todo = needsTriage(items).filter((i) => tried.current.get(i.id) !== (i.triage?.updatedAt ?? 'none'));
  const key = todo.map((i) => i.id).join(',');
  useEffect(() => {
    if (!enabled || running || !todo.length || !sessions.data) return;
    const batch = todo.slice(0, 20);
    for (const i of batch) tried.current.set(i.id, i.triage?.updatedAt ?? 'none');
    const list = (Array.isArray(sessions.data.items) ? sessions.data.items : []).filter((s) => !s.archived && s.runtime !== 'terminal').slice(0, 50);
    const labels = new Map(list.map((s) => [s.sessionId, sessionLabel(s)]));
    setRunning(true);
    setError(null);
    api
      .inboxTriage({
        ids: batch.map((i) => i.id),
        agents: list.map((s) => ({ id: s.sessionId, label: sessionLabel(s), project: s.project ?? undefined })),
        habits: habitLines(habits ?? [], (id) => labels.get(id)),
      })
      .then((r) => {
        if (r.triaged) void queryClient.invalidateQueries({ queryKey: ['inbox'] });
      })
      .catch((e: Error) => setError(e.message))
      .finally(() => setRunning(false));
    // Keyed on the ids needing a read, not the array identity.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [enabled, key, sessions.data, running]);
  return { running, waiting: todo.length, error };
}

export const SUGGESTION_META: Record<InboxTriage['suggestion'], { label: string; icon: string }> = {
  done: { label: 'Mark done', icon: 'solar:check-circle-linear' },
  reply: { label: 'Reply', icon: 'solar:reply-linear' },
  handover: { label: 'Hand to agent', icon: 'solar:user-hand-up-bold-duotone' },
  task: { label: 'Make it a task', icon: 'solar:clipboard-add-linear' },
  wait: { label: 'Snooze', icon: 'solar:alarm-sleep-linear' },
};

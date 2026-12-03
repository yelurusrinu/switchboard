import { api } from './api';

/**
 * Undo send (Inbox v2, B7): the server holds an email for a few seconds;
 * this shows a note with Undo while it waits, and says what happened.
 * One note at a time, at the bottom of the window.
 */

type Listener = (n: OutboxNote | null) => void;
export interface OutboxNote {
  id: string;
  label: string;
  secondsLeft: number;
  state: 'waiting' | 'sent' | 'cancelled' | 'failed';
  error?: string;
  onUndone?: () => void;
}

let current: OutboxNote | null = null;
const listeners = new Set<Listener>();
const emit = () => listeners.forEach((l) => l(current));

export function onOutbox(l: Listener) {
  listeners.add(l);
  l(current);
  return () => void listeners.delete(l);
}

/** Watch a held send: count down, then report sent or failed. */
export function trackOutbox(id: string, label: string, seconds: number, onUndone?: () => void) {
  current = { id, label, secondsLeft: seconds, state: 'waiting', onUndone };
  emit();
  const tick = window.setInterval(async () => {
    if (!current || current.id !== id) return window.clearInterval(tick);
    if (current.state !== 'waiting') return window.clearInterval(tick);
    current = { ...current, secondsLeft: Math.max(0, current.secondsLeft - 1) };
    emit();
    if (current.secondsLeft <= 0) {
      // The server sends now; ask how it went (a few times, it takes a moment).
      for (let i = 0; i < 10; i++) {
        await new Promise((r) => setTimeout(r, 800));
        try {
          const st = await api.outbox(id);
          if (st.status === 'sent' || st.status === 'failed' || st.status === 'cancelled') {
            if (current?.id !== id) return;
            current = { ...current, state: st.status, error: st.error };
            emit();
            break;
          }
        } catch {
          break;
        }
      }
      window.clearInterval(tick);
      window.setTimeout(() => {
        if (current?.id === id && current.state !== 'failed') {
          current = null;
          emit();
        }
      }, 3500);
    }
  }, 1000);
}

/** Undo the waiting send. */
export async function undoOutbox() {
  if (!current || current.state !== 'waiting') return false;
  const { id, onUndone } = current;
  try {
    await api.outboxUndo(id);
    current = { ...current, state: 'cancelled' };
    emit();
    onUndone?.();
    window.setTimeout(() => {
      if (current?.id === id) {
        current = null;
        emit();
      }
    }, 2500);
    return true;
  } catch {
    return false;
  }
}

export function dismissOutbox() {
  current = null;
  emit();
}

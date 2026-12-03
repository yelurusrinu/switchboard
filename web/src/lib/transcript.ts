import type { HistoryMessage } from './api';
import type { ManagerEvent } from './useEventSocket';

/**
 * A renderable transcript entry.
 *
 * Live streaming and persisted history are deliberately the same shape, so the
 * view does not need two code paths and a reconnect can replace live entries
 * with authoritative history without the UI changing form.
 */
export interface Entry {
  id: string;
  kind: 'user' | 'assistant' | 'reasoning' | 'tool' | 'system' | 'error' | 'notice';
  text: string;
  /** Tool metadata, present when kind is 'tool'. */
  tool?: {
    callId: string;
    name: string;
    status: 'RUNNING' | 'SUCCESS' | 'FAILED';
    output?: string;
    error?: string;
  };
  /** True while this entry is still receiving deltas. */
  streaming?: boolean;
  /**
   * The provider's raw error text, present when kind is 'error' and the
   * friendly message was too generic to stand alone.
   *
   * The backend already sent this and the UI dropped it, so a message that
   * literally reads "See details for the raw message" was shown with no
   * details anywhere on the page.
   */
  detail?: string;
}

/** Convert persisted history into entries. History is the authoritative source. */
export function entriesFromHistory(messages: HistoryMessage[] | null | undefined): Entry[] {
  // A session with no turns can come back without the array at all, and throwing
  // here would take down the whole transcript pane rather than show it empty.
  if (!Array.isArray(messages)) return [];
  return messages.map((message, index) => {
    const id = `hist-${index}`;
    switch (message.role) {
      case 'user':
        return { id, kind: 'user', text: message.content };
      case 'assistant':
        return { id, kind: 'assistant', text: message.content };
      case 'tool':
        // Persisted tool entries carry output only: no call id and no tool name
        // (verified with backend/cmd/inspect-history). The name is left empty
        // rather than filled with a placeholder, because labelling every
        // historical call "tool" invents information jcode never supplied.
        return {
          id,
          kind: 'tool',
          text: '',
          tool: { callId: id, name: '', status: 'SUCCESS', output: message.content },
        };
      default:
        return { id, kind: 'system', text: message.content };
    }
  });
}

export function str(payload: Record<string, unknown> | undefined, key: string): string {
  const value = payload?.[key];
  return typeof value === 'string' ? value : '';
}

/**
 * Apply one live event to a transcript.
 *
 * Returns the same array when an event does not change the transcript, which
 * keeps React from re-rendering on the many events that only affect status.
 */
export function applyEvent(entries: Entry[], event: ManagerEvent): Entry[] {
  const payload = event.payload;

  switch (event.type) {
    case 'session.turn_started': {
      // No entry is opened here. The prompt is already shown optimistically, and
      // creating an empty assistant entry would render an empty bubble whenever
      // the turn begins with reasoning or a tool call rather than text. Entries
      // are created lazily by the first delta that actually has content.
      return settleStreaming(entries);
    }

    case 'session.text_delta': {
      const text = str(payload, 'text');
      if (!text) return entries;
      return appendToLast(entries, 'assistant', text, event.seq);
    }

    case 'session.reasoning_delta': {
      const text = str(payload, 'text');
      if (!text) return entries;
      return appendToLast(entries, 'reasoning', text, event.seq);
    }

    case 'session.reasoning_done': {
      return entries.map((entry) =>
        entry.kind === 'reasoning' && entry.streaming ? { ...entry, streaming: false } : entry,
      );
    }

    case 'tool.started':
    case 'tool.execution': {
      const callId = str(payload, 'callId');
      const name = str(payload, 'name') || 'tool';
      const existing = entries.findIndex((entry) => entry.tool?.callId === callId);
      if (existing >= 0) {
        const next = [...entries];
        next[existing] = { ...next[existing], tool: { ...next[existing].tool!, name, status: 'RUNNING' } };
        return next;
      }
      // Close any open assistant text: the model has stopped talking to run a
      // tool, and leaving it "streaming" would show a caret that never resolves.
      const settled = settleStreaming(entries);
      return [
        ...settled,
        { id: `tool-${callId || event.seq}`, kind: 'tool', text: '', tool: { callId, name, status: 'RUNNING' } },
      ];
    }

    case 'tool.completed':
    case 'tool.failed': {
      const callId = str(payload, 'callId');
      const failed = event.type === 'tool.failed';
      const index = entries.findIndex((entry) => entry.tool?.callId === callId);
      if (index < 0) return entries;
      const next = [...entries];
      next[index] = {
        ...next[index],
        tool: {
          ...next[index].tool!,
          status: failed ? 'FAILED' : 'SUCCESS',
          output: str(payload, 'output'),
          error: failed ? str(payload, 'error') : undefined,
        },
      };
      return next;
    }

    case 'session.turn_completed': {
      return settleStreaming(entries);
    }

    case 'session.error': {
      const message = str(payload, 'message') || 'The agent reported an error.';
      // The raw provider text is kept and shown behind a disclosure. Without it
      // the friendly fallback promised details that did not exist.
      const detail = str(payload, 'detail');
      /**
       * Claude Code says it twice.
       *
       * A failed turn streams its explanation as ordinary assistant text and
       * then repeats it in the final frame flagged as an error. Rendering both
       * put the same sentence in the transcript as plain prose and again as an
       * error card, with the prose first, so a wrong model read as a normal
       * reply. The backend marks the echo; the plain copy is dropped so the
       * styled card is the only thing shown.
       */
      const settled = settleStreaming(entries);
      const withoutEcho =
        payload?.duplicate === true &&
        settled.length > 0 &&
        settled[settled.length - 1].kind === 'assistant' &&
        settled[settled.length - 1].text.trim() === message.trim()
          ? settled.slice(0, -1)
          : settled;
      return [
        ...withoutEcho,
        {
          id: `error-${event.seq}`,
          kind: 'error',
          text: message,
          ...(detail && detail !== message ? { detail } : {}),
        },
      ];
    }

    case 'session.message_queued': {
      // Sent while a turn was running. jcode refuses such a prompt and drops
      // it, so the Manager holds it and sends it again once the session goes
      // quiet. A quiet notice, because nothing is lost and nothing is wrong;
      // the message is simply waiting its turn.
      const message = str(payload, 'message') || 'Queued until the current turn finishes.';
      return [...entries, { id: `queued-${event.seq}`, kind: 'notice', text: message }];
    }

    case 'session.compacted': {
      const message = str(payload, 'message') || 'Context compacted.';
      return [...entries, { id: `notice-${event.seq}`, kind: 'notice', text: message }];
    }

    default:
      // Unknown types are ignored here on purpose: forward compatibility is a
      // runtime property, and the harness may add events at any time.
      return entries;
  }
}

/** Optimistically show what the user just sent, before jcode confirms. */
export function appendUserMessage(entries: Entry[], text: string): Entry[] {
  return [...entries, { id: `user-${Date.now()}`, kind: 'user', text }];
}

function appendToLast(entries: Entry[], kind: Entry['kind'], text: string, seq: number): Entry[] {
  const last = entries[entries.length - 1];
  if (last && last.kind === kind && last.streaming) {
    const next = [...entries];
    next[next.length - 1] = { ...last, text: last.text + text };
    return next;
  }
  return [...entries, { id: `${kind}-${seq}`, kind, text, streaming: true }];
}

function settleStreaming(entries: Entry[]): Entry[] {
  if (!entries.some((entry) => entry.streaming)) return entries;
  return entries.map((entry) => (entry.streaming ? { ...entry, streaming: false } : entry));
}

/**
 * Desktop notifications for agents that finished or need a human.
 *
 * The whole point of the Manager is not having to watch every agent, which only
 * works if it tells you when one wants you. Rules, chosen so it is useful rather
 * than noisy:
 *
 *  - Only `turn_completed`, `error`, and `attention` notify. Streaming deltas and
 *    tool events are the agent working, not the agent waiting.
 *  - The session you are currently looking at, in a focused tab, never notifies:
 *    you can already see it.
 *  - One notification per session at a time, replaced by tag, so a burst of
 *    events cannot stack up twenty banners.
 *  - Permission is never requested on load. Browsers penalise that, and a prompt
 *    with no context is refused. The user asks for it from the header toggle.
 */

import type { ManagerEvent } from './useEventSocket';
import { interruptOn, type InterruptKind } from './interrupts';

export type NotifyPermission = 'default' | 'granted' | 'denied' | 'unsupported';

const STORAGE_KEY = 'jcode-manager.notifications';

/** Events worth interrupting a human for. */
const NOTIFIABLE = new Set(['session.turn_completed', 'session.error', 'session.attention', 'terminal.exited']);

export function notificationsSupported(): boolean {
  return typeof window !== 'undefined' && 'Notification' in window;
}

export function currentPermission(): NotifyPermission {
  if (!notificationsSupported()) return 'unsupported';
  return window.Notification.permission as NotifyPermission;
}

/** Whether the user switched notifications on. Off until explicitly enabled. */
export function notificationsEnabled(): boolean {
  try {
    const v = window.localStorage.getItem(STORAGE_KEY);
    if (v) return v === 'on';
    // Not chosen yet. In the Mac app they are on (macOS asks, and you can
    // turn them off there or here); in a browser, off until you allow them.
    return desktopShell();
  } catch {
    return false;
  }
}

/** Running inside the native Mac app (its notification bridge is present). */
function desktopShell(): boolean {
  return typeof window !== 'undefined' && !!(window as unknown as { webkit?: { messageHandlers?: { notify?: unknown } } }).webkit?.messageHandlers?.notify;
}

export function setNotificationsEnabled(on: boolean): void {
  try {
    window.localStorage.setItem(STORAGE_KEY, on ? 'on' : 'off');
  } catch {
    /* private browsing: the preference simply will not persist */
  }
}

/**
 * Ask the browser for permission, returning the outcome.
 *
 * Called from a click, never on mount, because Chrome and Firefox both suppress
 * permission prompts that are not tied to a user gesture.
 */
export async function requestPermission(): Promise<NotifyPermission> {
  if (!notificationsSupported()) return 'unsupported';
  try {
    return (await window.Notification.requestPermission()) as NotifyPermission;
  } catch {
    return currentPermission();
  }
}

export interface NotifyContext {
  /** Human name for a session id, so a banner never shows an opaque id. */
  labelFor: (sessionId: string) => string;
  /** The session open in the detail pane, if any. */
  selectedId: string | null;
  /** Whether the Manager tab is the one the user is looking at. */
  documentVisible: boolean;
  /** Called when a banner is clicked, to focus that session. */
  onActivate: (sessionId: string) => void;
}

/**
 * The agent's own last words, cut to a banner's two lines: its final
 * paragraph, without markdown, ending on a whole sentence when one fits.
 * That is usually the conclusion ("Fixed: the callback now retries") or a
 * question for you, which is what the banner is for.
 */
export function gist(text: string, max = 150): string {
  const clean = text
    .replace(/```[\s\S]*?```/g, ' ')
    .replace(/`([^`]*)`/g, '$1')
    .replace(/!?\[([^\]]*)\]\([^)]*\)/g, '$1')
    .replace(/[*_#>]+/g, '')
    .replace(/^\s*[-•]\s+/gm, '')
    .trim();
  const paras = clean.split(/\n\s*\n/).map((p) => p.replace(/\s+/g, ' ').trim()).filter((p) => p.length > 3);
  // A closing question or ask beats a summary line: it is what needs you.
  const last = paras.at(-1) ?? '';
  let pick = last;
  if (pick.length < 25 && paras.length > 1) pick = `${paras.at(-2)} ${pick}`;
  if (pick.length <= max) return pick;
  const cut = pick.slice(0, max);
  const stop = Math.max(cut.lastIndexOf('. '), cut.lastIndexOf('? '), cut.lastIndexOf('! '));
  // A whole sentence reads better than a cut one, if it is not too short to say anything.
  return stop >= 30 ? cut.slice(0, stop + 1) : `${cut.slice(0, cut.lastIndexOf(' ') > 0 ? cut.lastIndexOf(' ') : max).trimEnd()}…`;
}

const asksYou = (t: string) => /\?\s*$|\b(should i|shall i|do you want|would you like|let me know|can you|could you|please (confirm|approve|check|review)|waiting (for|on) you|your call|which (one|option)|approve)\b/i.test(t);

function took(seconds?: number): string {
  if (!seconds || seconds < 20) return '';
  if (seconds < 90) return `${seconds}s`;
  const m = Math.round(seconds / 60);
  return m < 60 ? `${m} min` : `${Math.floor(m / 60)}h ${m % 60}m`;
}

/** The banner an event should produce, or null when it should stay silent. */
export function describeNotification(
  event: ManagerEvent,
  context: Pick<NotifyContext, 'labelFor' | 'selectedId' | 'documentVisible'>,
): { title: string; body: string; tag: string } | null {
  const made = describeAny(event, context);
  // The person's own switch for this kind (Preferences, Notifications): a kind switched off makes no banner at all.
  return made && interruptOn(made.kind) ? { title: made.title, body: made.body, tag: made.tag } : null;
}

type Described = { title: string; body: string; tag: string; kind: InterruptKind };

function describeAny(
  event: ManagerEvent,
  context: Pick<NotifyContext, 'labelFor' | 'selectedId' | 'documentVisible'>,
): Described | null {
  if (!event.sessionId || !NOTIFIABLE.has(event.type)) return null;
  // Watching it happen is better than being told it happened.
  if (context.documentVisible && event.sessionId === context.selectedId) return null;

  const label = context.labelFor(event.sessionId);
  const tag = `jcode-manager:${event.sessionId}`;

  if (event.type === 'session.error') {
    const message = (event.payload as { message?: string } | undefined)?.message ?? '';
    // Name the kind of failure in words, then the detail.
    const kind = /rate.?limit|429|overloaded|529/i.test(message)
      ? 'is rate-limited by the model provider'
      : /auth|401|403|credential|login|expired/i.test(message)
        ? 'cannot sign in to the model provider'
        : /context|too long|token limit/i.test(message)
          ? 'ran out of context'
          : /timeout|timed out|connection|network|ECONN/i.test(message)
            ? 'lost its connection'
            : 'stopped with an error';
    return { title: `${label} ${kind}`, body: gist(message, 140) || 'Open it to see what went wrong.', tag, kind: 'failed' };
  }
  if (event.type === 'terminal.exited') {
    // A shell that ended on its own (ROADMAP T5); closing it yourself is not
    // news and the server does not report it.
    const code = (event.payload as { exitCode?: number } | undefined)?.exitCode;
    return {
      title: code === 0 ? `${label}: the command finished` : `${label}: the command failed`,
      body: code === 0 ? 'The terminal exited cleanly.' : code !== undefined && code > 0 ? `It exited with code ${code}.` : 'The terminal closed.',
      tag,
      kind: code === 0 ? 'done' : 'failed',
    };
  }
  if (event.type === 'session.attention') {
    const reason = (event.payload as { reason?: string } | undefined)?.reason;
    // "completed" comes with every finished turn: the turn's own banner says it.
    if (reason === 'completed') return null;
    const why: Record<string, string> = {
      waiting: 'is waiting for your answer',
      tool_failure: 'had a step fail',
      no_reply: 'ended without replying',
      error: 'stopped with an error',
      tasks: 'has tasks for you',
    };
    return {
      title: `${label} ${why[reason ?? ''] ?? 'needs you'}`,
      body:
        reason === 'tool_failure'
          ? 'A command or tool it ran failed. It may have carried on; open it to check.'
          : reason === 'no_reply'
            ? 'The model returned nothing for your last message (it can be a refusal). Try again, rephrase, switch model, or start a fresh session.'
            : 'Open it to reply.',
      tag,
      // Waiting on you is a question; everything else that needs you here is a problem.
      kind: reason === 'waiting' ? 'asks' : reason === 'tasks' ? 'asks' : 'failed',
    };
  }
  // A finished turn: what the agent said last, which is the answer or its question.
  const p = (event.payload ?? {}) as { lastText?: string; tools?: number; toolsFailed?: number; seconds?: number; asked?: string; noReply?: boolean };
  const text = (p.lastText ?? '').trim();
  const said = text ? gist(text) : '';
  const question = text ? asksYou(gist(text, 400)) : false;
  const extras = [took(p.seconds), p.tools ? `${p.tools} step${p.tools === 1 ? '' : 's'}` : '', p.toolsFailed ? `${p.toolsFailed} failed` : ''].filter(Boolean).join(' · ');
  if (p.noReply) {
    return {
      title: `${label} ended without replying`,
      body: 'The model returned nothing for your last message (it can be a refusal). Try again, rephrase, switch model, or start a fresh session.',
      tag,
      kind: 'failed',
    };
  }
  if (question) return { title: `${label} has a question for you`, body: said, tag, kind: 'asks' };
  return {
    title: p.toolsFailed ? `${label} finished, with ${p.toolsFailed} failed step${p.toolsFailed === 1 ? '' : 's'}` : `${label} is done`,
    body: said ? said : extras ? `Finished (${extras}). Open it to see the result.` : 'Finished. Open it to see the result.',
    tag,
    // A turn that finished with failed steps is a problem to hear about; a clean one is "done".
    kind: p.toolsFailed ? 'failed' : 'done',
  };
}

/**
 * Show banners for a batch of events.
 *
 * Returns how many were shown, which is what makes this testable without a real
 * Notification implementation.
 */
export function notifyForEvents(events: ManagerEvent[], context: NotifyContext): number {
  if (!notificationsSupported() || currentPermission() !== 'granted') return 0;
  if (!notificationsEnabled()) return 0;

  // Collapse per session first: a completed turn that also raised attention is
  // one interruption, not two.
  const byTag = new Map<string, { title: string; body: string; tag: string; sessionId: string }>();
  for (const event of events) {
    const described = describeNotification(event, context);
    if (described) byTag.set(described.tag, { ...described, sessionId: event.sessionId! });
  }

  for (const item of byTag.values()) {
    try {
      const banner = new window.Notification(item.title, { body: item.body, tag: item.tag });
      banner.onclick = () => {
        window.focus();
        context.onActivate(item.sessionId);
        banner.close();
      };
    } catch {
      // A browser can refuse to construct one (permission revoked mid-session);
      // dropping the banner is better than breaking the event pipeline.
    }
  }
  return byTag.size;
}

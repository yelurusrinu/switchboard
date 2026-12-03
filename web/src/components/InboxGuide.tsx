import { useCallback, useEffect, useLayoutEffect, useState } from 'react';
import { Button, UIcon } from '@equal-work/ui';
import { useInboxSimple } from '../lib/inboxSimple';

/**
 * A four-card guide to the simple Inbox, for someone who has not seen it. Each card points at the real control it is
 * about (a ring around it), so the words and the thing are on screen together. Shown once, after the Inbox has something in it,
 * and never again unless asked for: Preferences, Appearance, "Show the Inbox guide". It sits beside the control, not over
 * the page, so the Inbox stays usable while it is up, and Escape or Skip closes it for good.
 */
const KEY = 'dispatch.inbox-guide';
export const INBOX_GUIDE_EVENT = 'inbox:guide';

type Step = { id: string; title: string; text: string; target: string; icon: string };

export const GUIDE_STEPS: Step[] = [
  {
    id: 'tabs',
    icon: 'solar:inbox-in-bold-duotone',
    title: 'For you comes first',
    text: 'For you is what was written to you or names you: a direct message, an @mention, mail with you in To. Other is everything else. Nothing is hidden or lost.',
    target: '[role=tablist][aria-label=Split]',
  },
  {
    id: 'actions',
    icon: 'solar:reply-linear',
    title: 'What to do with a message',
    text: 'Reply, mark it Done, snooze it, or hand it to an agent. Pick a message to see them.',
    target: '[role=toolbar][aria-label=Actions]',
  },
  {
    id: 'more',
    icon: 'solar:menu-dots-bold',
    title: 'Everything else is under More',
    text: 'Make a task, archive, delete, mute and show or hide the AI panel are under the three dots on a message. Sync and Focus are under the three dots on the list, with undo and redo beside them. Nothing was removed: Preferences, Appearance, "Show everything" brings the full layout back.',
    target: '[data-testid=list-more]',
  },
  {
    id: 'bar',
    icon: 'solar:sidebar-minimalistic-linear',
    title: 'Your left bar, your order',
    text: 'Waiting on you, Later, Waiting on others and Done are at the top. Drag any row to reorder it, or into the Conversations group. Your own views, and Today\'s brief, are under My views.',
    target: '[data-testid=rail-top-list]',
  },
];

/** Whether the guide was shown (or skipped) already. */
export function inboxGuideSeen(): boolean {
  try {
    return localStorage.getItem(KEY) === 'seen';
  } catch {
    return true;
  }
}

function markSeen() {
  try {
    localStorage.setItem(KEY, 'seen');
  } catch {
    /* not kept: it may show again, which is harmless */
  }
}

const ASK = 'dispatch.inbox-guide-ask';

/**
 * Ask for the guide again (Preferences). The request is kept until the Inbox page is on screen to answer it, because
 * Preferences is not the Inbox: the app goes there on the event, and the guide opens when it arrives.
 */
export function showInboxGuide() {
  try {
    sessionStorage.setItem(ASK, '1');
  } catch {
    /* the event below still works when the Inbox is already up */
  }
  window.dispatchEvent(new Event(INBOX_GUIDE_EVENT));
}

function takeAsk(): boolean {
  try {
    const asked = sessionStorage.getItem(ASK) === '1';
    sessionStorage.removeItem(ASK);
    return asked;
  } catch {
    return false;
  }
}

type Box = { top: number; left: number; width: number; height: number };

/** The target, if it is on screen: a card for something that is not there (a phone with no left bar) just has no ring. */
function findTarget(selector: string): Box | null {
  const el = document.querySelector<HTMLElement>(selector);
  if (!el) return null;
  const r = el.getBoundingClientRect();
  // Not drawn (hidden, or a screen too small for it): no ring, and the card says what it says without one.
  if (r.width === 0 && r.height === 0) return null;
  return { top: r.top, left: r.left, width: r.width, height: r.height };
}

export function InboxGuide({ ready }: { ready: boolean }) {
  const simple = useInboxSimple();
  const [step, setStep] = useState<number | null>(null);
  const [box, setBox] = useState<Box | null>(null);

  // First time, once the Inbox has something in it: after a moment, so the page is drawn before the card arrives.
  useEffect(() => {
    if (!ready || !simple || inboxGuideSeen() || step !== null) return;
    const t = window.setTimeout(() => setStep(0), 900);
    return () => window.clearTimeout(t);
  }, [ready, simple, step]);

  // Asked for again: now if the Inbox is up, or as it opens.
  useEffect(() => {
    if (takeAsk()) setStep(0);
    const on = () => takeAsk() && setStep(0);
    window.addEventListener(INBOX_GUIDE_EVENT, on);
    return () => window.removeEventListener(INBOX_GUIDE_EVENT, on);
  }, []);

  const close = useCallback(() => {
    markSeen();
    setStep(null);
  }, []);

  const current = step === null ? null : GUIDE_STEPS[step];
  useLayoutEffect(() => {
    if (!current) return;
    const measure = () => setBox(findTarget(current.target));
    measure();
    window.addEventListener('resize', measure);
    const poll = window.setInterval(measure, 500);
    return () => {
      window.removeEventListener('resize', measure);
      window.clearInterval(poll);
    };
  }, [current]);

  useEffect(() => {
    if (step === null) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') close();
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [step, close]);

  if (!current || step === null) return null;
  const last = step === GUIDE_STEPS.length - 1;
  const W = 320;
  // Beside the control when there is room (to its right, else below it), kept inside the window. With no target: bottom right.
  const vw = typeof window === 'undefined' ? 1200 : window.innerWidth;
  const vh = typeof window === 'undefined' ? 800 : window.innerHeight;
  const pos = box
    ? {
        left: Math.max(12, Math.min(vw - W - 12, box.left + box.width + 16 + W <= vw ? box.left + box.width + 16 : box.left)),
        top: Math.max(12, Math.min(vh - 220, box.left + box.width + 16 + W <= vw ? box.top : box.top + box.height + 12)),
      }
    : { left: Math.max(12, vw - W - 16), top: Math.max(12, vh - 240) };

  return (
    <>
      {box && (
        <div
          aria-hidden
          data-testid="guide-ring"
          className="pointer-events-none fixed z-[60] rounded-lg ring-2 ring-brand-400 ring-offset-2 ring-offset-transparent transition-all"
          style={{ top: box.top - 3, left: box.left - 3, width: box.width + 6, height: box.height + 6, boxShadow: '0 0 0 4px rgba(20,184,166,0.18)' }}
        />
      )}
      <div
        role="dialog"
        aria-label="Inbox guide"
        data-testid="inbox-guide"
        data-step={current.id}
        className="fixed z-[61] rounded-xl border border-border bg-bg-elevated p-4 shadow-elevated max-md:!left-3 max-md:!right-3 max-md:!top-auto max-md:bottom-[calc(4.5rem+var(--inset-bottom,0px))] max-md:!w-auto"
        style={{ width: W, left: pos.left, top: pos.top }}
      >
        <div className="flex items-center gap-2">
          <UIcon name={current.icon} size={18} className="shrink-0 text-brand-400" aria-hidden />
          <h2 className="min-w-0 flex-1 text-[14px] font-semibold text-fg" data-testid="guide-title">{current.title}</h2>
          <span className="text-[11px] tabular-nums text-fg-subtle" data-testid="guide-count">{step + 1} of {GUIDE_STEPS.length}</span>
        </div>
        <p className="mt-2 text-[13px] leading-relaxed text-fg-muted">{current.text}</p>
        <div className="mt-3 flex items-center gap-2">
          <button type="button" onClick={close} className="rounded px-1.5 py-1 text-[12.5px] text-fg-subtle hover:text-fg" data-testid="guide-skip">
            {last ? 'Close' : 'Skip'}
          </button>
          <span className="flex-1" />
          {step > 0 && (
            <Button size="sm" variant="ghost" onClick={() => setStep(step - 1)} data-testid="guide-back">
              Back
            </Button>
          )}
          <Button size="sm" variant="primary" onClick={() => (last ? close() : setStep(step + 1))} data-testid="guide-next">
            {last ? 'Got it' : 'Next'}
          </Button>
        </div>
      </div>
    </>
  );
}

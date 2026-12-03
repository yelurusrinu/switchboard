import { useSyncExternalStore } from 'react';

/**
 * How an email opens: as its designed HTML, or as the plain text that came with it.
 *
 * HTML is the default. The choice is a preference (Preferences, Inbox and mail), and it also learns a little: if you keep
 * switching a message to plain text, the app asks once whether plain text should be the default. Declining is
 * remembered, so it does not ask again. Kept on this Mac and shared by every window.
 */
export type MailView = 'html' | 'plain';

const KEY = 'dispatch.mail-view';
const SWITCHES_KEY = 'dispatch.mail-plain-switches';
const ASKED_KEY = 'dispatch.mail-view-asked';
export const MAIL_VIEW_EVENT = 'mail-view:changed';
/** How many times in a row someone turns to plain text before the app asks. */
export const PLAIN_SWITCHES_BEFORE_ASK = 3;

export function mailView(): MailView {
  try {
    return localStorage.getItem(KEY) === 'plain' ? 'plain' : 'html';
  } catch {
    return 'html';
  }
}

export function setMailView(view: MailView) {
  try {
    localStorage.setItem(KEY, view);
    // Choosing it yourself ends the guessing: the count starts over and the question is settled.
    localStorage.removeItem(SWITCHES_KEY);
    localStorage.setItem(ASKED_KEY, '1');
  } catch {
    /* not kept */
  }
  window.dispatchEvent(new Event(MAIL_VIEW_EVENT));
}

function subscribe(cb: () => void) {
  window.addEventListener(MAIL_VIEW_EVENT, cb);
  window.addEventListener('storage', cb);
  return () => {
    window.removeEventListener(MAIL_VIEW_EVENT, cb);
    window.removeEventListener('storage', cb);
  };
}

/** The current choice; re-renders when it changes. */
export function useMailView(): MailView {
  return useSyncExternalStore(subscribe, mailView, () => 'html' as MailView);
}

function num(key: string): number {
  try {
    return Number(localStorage.getItem(key)) || 0;
  } catch {
    return 0;
  }
}

/** Whether the question has already been asked (and answered either way). */
export function plainQuestionSettled(): boolean {
  try {
    return localStorage.getItem(ASKED_KEY) === '1';
  } catch {
    return true;
  }
}

/**
 * Someone turned a message to plain text by hand. Returns true when this is the moment to ask whether plain text should be
 * the default: HTML is the current default, they have done it several times, and the question was never answered.
 */
export function notePlainSwitch(): boolean {
  if (mailView() === 'plain' || plainQuestionSettled()) return false;
  const n = num(SWITCHES_KEY) + 1;
  try {
    localStorage.setItem(SWITCHES_KEY, String(n));
  } catch {
    /* not kept */
  }
  return n >= PLAIN_SWITCHES_BEFORE_ASK;
}

/** Someone turned a message back to HTML by hand: they are not a plain-text person after all, so the count starts over. */
export function noteHtmlSwitch() {
  try {
    localStorage.removeItem(SWITCHES_KEY);
  } catch {
    /* nothing kept */
  }
}

/** Answer the question: yes makes plain text the default; no keeps HTML and stops asking. */
export function answerPlainQuestion(makePlainDefault: boolean) {
  if (makePlainDefault) return setMailView('plain');
  try {
    localStorage.setItem(ASKED_KEY, '1');
    localStorage.removeItem(SWITCHES_KEY);
  } catch {
    /* not kept */
  }
}

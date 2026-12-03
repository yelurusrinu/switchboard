import { useSyncExternalStore } from 'react';

/**
 * Simple mode: the Inbox shows only what a new person needs ("what needs me?") and keeps everything else one tap away.
 *
 * On by default, for everyone. "Show everything" in Preferences brings back the full layout: every view in the left bar, all
 * four tabs, every action in the reader's header. Nothing is removed in Simple mode, only moved under a More fold, so this is
 * a layout choice and never a feature switch.
 *
 * Kept on this Mac, and shared by every window of the app (the pet's window and the main one), so changing it in one shows in
 * the other.
 */

const KEY = 'dispatch.inbox-simple';
export const INBOX_SIMPLE_EVENT = 'inbox-simple:changed';

/** Whether the simple layout is on. On unless the person switched it off. */
export function inboxSimple(): boolean {
  try {
    return localStorage.getItem(KEY) !== 'off';
  } catch {
    return true;
  }
}

export function setInboxSimple(on: boolean) {
  try {
    localStorage.setItem(KEY, on ? 'on' : 'off');
  } catch {
    /* not kept */
  }
  window.dispatchEvent(new Event(INBOX_SIMPLE_EVENT));
}

function subscribe(cb: () => void) {
  window.addEventListener(INBOX_SIMPLE_EVENT, cb);
  window.addEventListener('storage', cb);
  return () => {
    window.removeEventListener(INBOX_SIMPLE_EVENT, cb);
    window.removeEventListener('storage', cb);
  };
}

/** True while the simple layout is on; re-renders when it changes. */
export function useInboxSimple(): boolean {
  return useSyncExternalStore(subscribe, inboxSimple, () => true);
}

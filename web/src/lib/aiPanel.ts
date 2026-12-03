import { useSyncExternalStore } from 'react';

/**
 * Whether the AI panel on an open message (its read, what it suggests, and the buttons for it) shows. Hide it from the panel,
 * bring it back from the message's More menu. One choice for every message, kept on this Mac and shared by every window.
 * Hiding is only about what is on screen: nothing is deleted and nothing is taught.
 */
const KEY = 'dispatch.ai-panel';
export const AI_PANEL_EVENT = 'ai-panel:changed';

export function aiPanelShown(): boolean {
  try {
    return localStorage.getItem(KEY) !== 'hidden';
  } catch {
    return true;
  }
}

export function setAiPanelShown(show: boolean) {
  try {
    localStorage.setItem(KEY, show ? 'shown' : 'hidden');
  } catch {
    /* not kept */
  }
  window.dispatchEvent(new Event(AI_PANEL_EVENT));
}

function subscribe(cb: () => void) {
  window.addEventListener(AI_PANEL_EVENT, cb);
  window.addEventListener('storage', cb);
  return () => {
    window.removeEventListener(AI_PANEL_EVENT, cb);
    window.removeEventListener('storage', cb);
  };
}

export function useAiPanelShown(): boolean {
  return useSyncExternalStore(subscribe, aiPanelShown, () => true);
}

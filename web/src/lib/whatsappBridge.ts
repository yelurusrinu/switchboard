/**
 * The Mac app's WhatsApp window (mac/Sources/JcodeManagerApp/WhatsAppWindow.swift).
 *
 * The page can ask for the window to be shown, started in the background, stopped or forgotten, to load older messages of one
 * chat (slowly, only when a person pressed the button) or to stop that, and nothing else: it cannot make the window type or send. Only the desktop app has it; in a browser these do nothing and
 * `canUseWhatsApp()` is false, so the connector says to use the Mac app.
 */
type Handler = { postMessage: (body: unknown) => void };

function handler(): Handler | undefined {
  return (window as unknown as { webkit?: { messageHandlers?: { whatsapp?: Handler } } }).webkit?.messageHandlers?.whatsapp;
}

export function canUseWhatsApp(): boolean {
  return Boolean(handler());
}

export type WhatsAppAction = 'show' | 'start' | 'stop' | 'forget';

export function whatsappWindow(action: WhatsAppAction): boolean {
  const h = handler();
  if (!h) return false;
  h.postMessage({ action });
  return true;
}

/** Opens one chat in the WhatsApp window (in the background) and loads its last `count` messages, scrolling slowly if it must. Only from a button. */
export function loadOlderMessages(chat: string, count: number): boolean {
  const h = handler();
  if (!h) return false;
  h.postMessage({ action: 'loadOlder', chat, count });
  return true;
}

export function cancelOlderMessages(): boolean {
  const h = handler();
  if (!h) return false;
  h.postMessage({ action: 'cancelOlder' });
  return true;
}

export type HistoryProgress = { state: 'running' | 'done' | 'stopped'; reason: string; chat?: string; steps?: number; detail?: string; kept?: number; asked?: number };

/** Progress of "load older messages": running (with steps), then done (reason: reached, start, limit, missing) or stopped. */
export function onWhatsAppHistory(fn: (p: HistoryProgress) => void): () => void {
  const on = (e: Event) => fn((e as CustomEvent<HistoryProgress>).detail);
  window.addEventListener('whatsapp-history', on);
  return () => window.removeEventListener('whatsapp-history', on);
}

/** Calls back when the window has wiped its sign-in (after "forget"). */
export function onWhatsAppForgotten(fn: () => void): () => void {
  window.addEventListener('whatsapp-forgotten', fn);
  return () => window.removeEventListener('whatsapp-forgotten', fn);
}

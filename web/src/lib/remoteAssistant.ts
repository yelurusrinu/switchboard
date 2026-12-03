import { useEffect, useState } from 'react';
import type { AssistantProvider } from './assistant';
import type { AssistantSnapshot } from './petBridge';

/**
 * The pet window's view of the main window's page (lib/petBridge.ts on the
 * other side). The shell answers `petAsk` messages with a reply:
 *   { op: 'snapshot' }                 → AssistantSnapshot
 *   { op: 'run', type, params }        → result text, or an error
 * A provider built from the snapshot looks like a local one to the Assistant:
 * its actions run in the main window, through that page's own handlers.
 */

type ReplyHandler = { postMessage: (m: unknown) => Promise<unknown> };

function shell(): ReplyHandler | undefined {
  return (window as unknown as { webkit?: { messageHandlers?: { petAsk?: ReplyHandler } } }).webkit?.messageHandlers?.petAsk;
}

export async function mainSnapshot(): Promise<AssistantSnapshot | null> {
  const h = shell();
  if (!h) return null;
  try {
    const raw = await h.postMessage({ op: 'snapshot' });
    return (typeof raw === 'string' ? JSON.parse(raw) : raw) as AssistantSnapshot;
  } catch {
    return null;
  }
}

async function runInMain(type: string, params: Record<string, unknown>): Promise<string> {
  const h = shell();
  if (!h) throw new Error('Switchboard is not open.');
  const raw = await h.postMessage({ op: 'run', type, params });
  return String(raw ?? 'Done');
}

export function providerFrom(s: AssistantSnapshot): AssistantProvider {
  return {
    id: `main:${s.page}`,
    page: s.page,
    suggestions: s.suggestions,
    focus: () => s.focus,
    context: () => s.context,
    actions: s.actions.map((a) => ({
      type: a.type,
      description: a.description,
      params: a.params,
      confirm: a.confirm,
      run: (params) => runInMain(a.type, params),
    })),
  };
}

/** The main window's page, refreshed while the chat is open. */
export function useRemoteProvider(active: boolean): AssistantProvider | null {
  const [provider, setProvider] = useState<AssistantProvider | null>(null);
  useEffect(() => {
    if (!active) return;
    let live = true;
    const read = () => void mainSnapshot().then((s) => live && s && setProvider(providerFrom(s)));
    read();
    // Follows the main window closely: switching email updates "Looking at"
    // and the box within a second or so, and at once when the pet is focused.
    const t = window.setInterval(read, 1200);
    window.addEventListener('focus', read);
    return () => {
      live = false;
      window.clearInterval(t);
      window.removeEventListener('focus', read);
    };
  }, [active]);
  return provider;
}

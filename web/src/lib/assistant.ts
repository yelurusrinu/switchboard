import { useEffect, useRef, useSyncExternalStore, type ReactNode } from 'react';

/**
 * What the assistant can see and do on the page you are on.
 *
 * Each area registers a provider while it is mounted: a label, a snapshot of
 * what is on screen (kept small: ids, names, titles, not whole transcripts),
 * and the actions it can run. The assistant sends the snapshot and the action
 * list with a question, and runs the actions the model picks through the
 * page's own handlers, after you confirm. The model never gets a way to do
 * anything the page's buttons cannot.
 */

export interface AssistantActionSpec {
  type: string;
  description: string;
  /** Param name → what it is, for the model. */
  params?: Record<string, string>;
  /** Run it. Returns a short result line for the chat. */
  run: (params: Record<string, unknown>) => Promise<string>;
  /** Changes or sends something: ask before running. Default true. */
  confirm?: boolean;
  /**
   * A choice the user makes in the chat before it runs (who to hand over to,
   * say), in place of the plain "Do it" button. Call submit with the params to
   * run with.
   */
  form?: (props: { params: Record<string, unknown>; busy: boolean; submit: (params: Record<string, unknown>) => void }) => ReactNode;
}

export interface AssistantProvider {
  id: string;
  page: string;
  /**
   * Which provider wins when several are mounted: the page you are on over
   * the app-wide fallback. Registration order cannot decide it, because a
   * parent's effects run after its children's, so the App-level fallback
   * would always register last. Default 1; the fallback uses 0.
   */
  priority?: number;
  /** Suggestions shown before the first question. */
  suggestions?: string[];
  /**
   * What exactly you are looking at, in a few words ("Priya Nair: Acme SSO
   * for 400 seats"): tagged on each question so its answer stays tied to it
   * after you move on. Falls back to the page.
   */
  focus?: () => string | undefined;
  context: () => unknown;
  actions: AssistantActionSpec[];
}

let providers: AssistantProvider[] = [];
const listeners = new Set<() => void>();
const emit = () => listeners.forEach((l) => l());

function subscribe(l: () => void) {
  listeners.add(l);
  return () => listeners.delete(l);
}

let active: AssistantProvider | null = null;
function pick() {
  // Highest priority, and among equals the most recently registered.
  active = providers.reduce<AssistantProvider | null>((best, p) => (!best || (p.priority ?? 1) >= (best.priority ?? 1) ? p : best), null);
}

/** The provider for what is on screen, outside React (the pet bridge). */
export function activeAssistantProvider(): AssistantProvider | null {
  return active;
}

/**
 * Actions that work from anywhere (going to another area): those of the
 * app-wide, priority-0 provider, added to whatever page is open so "open
 * Sessions" works from the Inbox too.
 */
export function assistantActions(p: AssistantProvider | null): AssistantActionSpec[] {
  const own = p?.actions ?? [];
  const global = providers.filter((x) => (x.priority ?? 1) === 0 && x !== p).flatMap((x) => x.actions.filter((a) => a.type === 'app.go'));
  return [...own, ...global.filter((g) => !own.some((a) => a.type === g.type))];
}

/** The provider for what is on screen. */
export function useActiveAssistantProvider(): AssistantProvider | null {
  return useSyncExternalStore(subscribe, () => active);
}

/**
 * Register what this page offers the assistant, while it is mounted. The
 * provider object is read through a ref, so context and handlers are always
 * current without re-registering on every render.
 */
export function useAssistantProvider(provider: AssistantProvider | null) {
  const ref = useRef(provider);
  ref.current = provider;
  const id = provider?.id ?? null;
  useEffect(() => {
    if (!id) return;
    const live: AssistantProvider = {
      id,
      priority: provider?.priority,
      get page() {
        return ref.current?.page ?? '';
      },
      get suggestions() {
        return ref.current?.suggestions;
      },
      focus: () => ref.current?.focus?.(),
      context: () => ref.current?.context() ?? null,
      get actions() {
        return ref.current?.actions ?? [];
      },
    };
    providers = [...providers.filter((p) => p.id !== id), live];
    pick();
    emit();
    return () => {
      providers = providers.filter((p) => p !== live);
      pick();
      emit();
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [id]);
}

import { createContext, useContext, type ReactNode } from 'react';
import type { ManagerEvent } from './useEventSocket';

/**
 * The live events of every session and the "refetch history" counter, for screens that show several sessions at once
 * (a loop's split view) and are rendered far from where the socket lives. Without a provider (tests) a session simply
 * gets no live events and loads what is stored.
 */
interface Value {
  eventsBySession: Record<string, ManagerEvent[]>;
  rehydrateKey: number;
}

const Ctx = createContext<Value>({ eventsBySession: {}, rehydrateKey: 0 });

export function SessionEventsProvider({ eventsBySession, rehydrateKey, children }: Value & { children: ReactNode }) {
  return <Ctx.Provider value={{ eventsBySession, rehydrateKey }}>{children}</Ctx.Provider>;
}

export function useSessionEvents(sessionId: string): { events: ManagerEvent[]; rehydrateKey: number } {
  const v = useContext(Ctx);
  return { events: v.eventsBySession[sessionId] ?? [], rehydrateKey: v.rehydrateKey };
}

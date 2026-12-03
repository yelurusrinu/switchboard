import type { ManagerEvent } from './useEventSocket';

/**
 * What an agent is doing right now, from its live events (ROADMAP A2): the
 * tool it is in (if any), when its turn started, the last tool it finished
 * and how many it has run this turn. Only for sessions whose events reach
 * this window (open once, or created here); others show what the list says.
 */
export interface Doing {
  tool?: string;
  toolSince?: string;
  turnSince?: string;
  lastTool?: string;
  lastFailed?: boolean;
  tools: number;
  writing?: boolean;
}

export function doingFrom(events: ManagerEvent[]): Doing | null {
  let d: Doing | null = null;
  for (const e of events) {
    const name = typeof e.payload?.name === 'string' ? (e.payload.name as string) : undefined;
    switch (e.type) {
      case 'session.turn_started':
        d = { tools: 0, turnSince: e.timestamp };
        break;
      case 'tool.started':
      case 'tool.execution':
        d = d ?? { tools: 0 };
        if (d.tool !== name) d.toolSince = e.timestamp;
        d.tool = name;
        d.writing = false;
        break;
      case 'tool.completed':
      case 'tool.failed':
        d = d ?? { tools: 0 };
        d.lastTool = name ?? d.tool;
        d.lastFailed = e.type === 'tool.failed';
        d.tool = undefined;
        d.toolSince = undefined;
        d.tools++;
        break;
      case 'session.text_delta':
        d = d ?? { tools: 0 };
        d.writing = true;
        break;
      case 'session.turn_completed':
        d = null;
        break;
    }
  }
  return d;
}

/** "3m", "1h 5m", "40s". */
export function ago(iso: string | undefined, now = Date.now()): string {
  if (!iso) return '';
  const s = Math.max(0, Math.round((now - new Date(iso).getTime()) / 1000));
  if (s < 60) return `${s}s`;
  const m = Math.floor(s / 60);
  if (m < 60) return `${m}m`;
  return `${Math.floor(m / 60)}h ${m % 60}m`;
}

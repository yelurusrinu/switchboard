import { describe, expect, it } from 'vitest';
import { hasToolTwin } from './pageActionTools';
import inboxSource from '../components/Inbox.tsx?raw';
import tasksSource from '../components/Tasks.tsx?raw';

// Every page action the pet can propose from a page that is not open must either have a server twin or be about the
// screen itself. If someone adds a page action with its own logic and forgets this, the pet strands on it again.
const SCREEN_ONLY = new Set(['pet.news', 'brief.show', 'focus.set', 'notify.set', 'call.join', 'inbox.layout', 'inbox.drafts', 'inbox.open', 'inbox.search', 'inbox.action_run', 'mail.new', 'meeting.start', 'tasks.open', 'session.draft']);

describe('page actions the pet proposes', () => {
  it('each one has a server twin or is deliberately about the screen', () => {
    const types = new Set<string>();
    for (const src of [inboxSource, tasksSource]) for (const m of src.matchAll(/type: '([a-z]+\.[A-Za-z_]+)'/g)) types.add(m[1]);
    const stranded = [...types].filter((t) => !hasToolTwin(t) && !SCREEN_ONLY.has(t));
    expect(stranded, `page actions with no server twin and not listed as screen-only: ${stranded.join(', ')}`).toEqual([]);
    expect(types.size).toBeGreaterThan(30);
  });
});

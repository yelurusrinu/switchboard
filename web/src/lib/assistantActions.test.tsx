import { describe, expect, it } from 'vitest';
import { render } from '@testing-library/react';
import { activeAssistantProvider, assistantActions, useAssistantProvider, type AssistantProvider } from './assistant';

const make = (id: string, priority: number, types: string[]): AssistantProvider => ({
  id, priority, page: id, context: () => null,
  actions: types.map((type) => ({ type, description: type, run: async () => type })),
});
function Reg({ p }: { p: AssistantProvider }) { useAssistantProvider(p); return null; }

describe('assistantActions', () => {
  it('adds going to another area to any page, without duplicates', () => {
    render(<><Reg p={make('app', 0, ['app.go', 'session.open'])} /><Reg p={make('inbox', 1, ['inbox.done'])} /></>);
    const active = activeAssistantProvider();
    expect(active?.id).toBe('inbox');
    expect(assistantActions(active).map((a) => a.type)).toEqual(['inbox.done', 'app.go']);
  });
});

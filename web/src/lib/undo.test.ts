import { afterEach, describe, expect, it } from 'vitest';
import { installUndoKeys, pushUndo, redo, resetUndo, undo } from './undo';

afterEach(() => resetUndo());

describe('undo store', () => {
  it('undoes and redoes in order; a new action clears redo', async () => {
    const log: string[] = [];
    pushUndo({ label: 'A', undo: () => void log.push('undo A'), redo: () => void log.push('redo A') });
    pushUndo({ label: 'B', undo: () => void log.push('undo B'), redo: () => void log.push('redo B') });
    await undo();
    await undo();
    await redo();
    expect(log).toEqual(['undo B', 'undo A', 'redo A']);
    pushUndo({ label: 'C', undo: () => void log.push('undo C'), redo: () => void log.push('redo C') });
    expect(await redo()).toBeNull();
    expect((await undo())?.label).toBe('C');
  });
  it('keeps an entry that failed to undo, so it can be tried again', async () => {
    let fail = true;
    pushUndo({ label: 'Marked done', undo: async () => { if (fail) throw new Error('offline'); }, redo: () => {} });
    expect(await undo()).toBeNull();
    fail = false;
    expect((await undo())?.label).toBe('Marked done');
  });
  it('⌘Z undoes when not typing, and leaves text undo alone while typing', async () => {
    const off = installUndoKeys();
    let n = 0;
    pushUndo({ label: 'x', undo: () => void n++, redo: () => {} });
    const input = document.createElement('input');
    document.body.appendChild(input);
    input.focus();
    window.dispatchEvent(new KeyboardEvent('keydown', { key: 'z', metaKey: true }));
    await Promise.resolve();
    expect(n).toBe(0);
    input.blur();
    const ev = new KeyboardEvent('keydown', { key: 'z', metaKey: true, cancelable: true });
    window.dispatchEvent(ev);
    await Promise.resolve();
    expect(n).toBe(1);
    expect(ev.defaultPrevented).toBe(true);
    // The Mac menu's hook answers whether the page handled it.
    expect((window as unknown as { __wmUndo: (k: string) => boolean }).__wmUndo('undo')).toBe(false);
    off();
    input.remove();
  });
});

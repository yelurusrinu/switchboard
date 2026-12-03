import { describe, expect, it } from 'vitest';
import { applyPick, pickOf } from './textSelection';

const box = (value: string, start: number, end: number) => ({ value, selectionStart: start, selectionEnd: end }) as HTMLTextAreaElement;

describe('the wand on a plain text box', () => {
  it('sees only a real selection', () => {
    expect(pickOf(null)).toBeNull();
    expect(pickOf(box('hello world', 3, 3))).toBeNull();
    expect(pickOf(box('hello world', 0, 5))).toEqual({ start: 0, end: 5, text: 'hello' });
    expect(pickOf(box('a   b', 1, 4))).toBeNull(); // only spaces selected
  });

  it('puts the rewrite exactly where the selection was and leaves the rest alone', () => {
    const v = 'Hi Jane, yes will sign friday. Thanks, B';
    const s = v.indexOf('yes will sign friday');
    const out = applyPick(v, { start: s, end: s + 'yes will sign friday'.length, text: 'yes will sign friday' }, 'I can sign by Friday');
    expect(out?.value).toBe('Hi Jane, I can sign by Friday. Thanks, B');
    expect(out?.caret).toBe('Hi Jane, I can sign by Friday'.length);
  });

  it('finds the words again if the text above them changed while it wrote', () => {
    const picked = { start: 9, end: 29, text: 'yes will sign friday' };
    const moved = 'Hello there Jane, yes will sign friday. Thanks, B';
    expect(applyPick(moved, picked, 'I can sign by Friday')?.value).toBe('Hello there Jane, I can sign by Friday. Thanks, B');
  });

  it('changes nothing when the selected words are gone, or the rewrite is empty', () => {
    expect(applyPick('something else', { start: 0, end: 3, text: 'abc' }, 'x')).toBeNull();
    expect(applyPick('abc def', { start: 0, end: 3, text: 'abc' }, '   ')).toBeNull();
  });
});

describe('applyPick keeps the space a selection had', () => {
  it('a selection that ends with a space does not glue the rewrite to the next word', () => {
    const out = applyPick('add dark mode toggle to settings. keep it small', { start: 0, end: 24, text: 'add dark mode toggle to ' }, 'Add a dark mode toggle to the ');
    expect(out?.value).toBe('Add a dark mode toggle to the settings. keep it small');
  });
});

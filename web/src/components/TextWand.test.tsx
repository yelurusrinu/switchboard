/**
 * @vitest-environment jsdom
 */
import { afterEach, describe, expect, it, vi } from 'vitest';
import { act, cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { useRef, useState } from 'react';
import { TextWandButton, useTextWand, type WandAsk } from './TextWand';

// The wand on a plain text box, with a real <textarea> (jsdom keeps a real selection):
// nothing typed writes, typed text is rewritten, a selection rewrites only itself, and
// nothing it does can send anything.

afterEach(() => cleanup());

function Harness({ ask, start = '' }: { ask: WandAsk; start?: string }) {
  const ref = useRef<HTMLTextAreaElement>(null);
  const [text, setText] = useState(start);
  const wand = useTextWand({ boxRef: ref, value: text, setValue: setText, ask });
  return (
    <div>
      <textarea ref={ref} value={text} onChange={(e) => setText(e.target.value)} aria-label="Message" />
      <TextWandButton wand={wand} />
      <p data-testid="err">{wand.error}</p>
    </div>
  );
}
const box = () => screen.getByLabelText('Message') as HTMLTextAreaElement;
const wandBtn = () => screen.getByTestId('text-wand');
const select = (from: number, to: number) => {
  box().focus();
  box().setSelectionRange(from, to);
  fireEvent.select(box());
  document.dispatchEvent(new Event('selectionchange'));
};

describe('the wand on a plain text box', () => {
  it('writes a message when nothing is typed', async () => {
    const ask = vi.fn<WandAsk>(async () => 'Hello, can we move the call to Friday?');
    render(<Harness ask={ask} />);
    expect(wandBtn().getAttribute('data-mode')).toBe('write');
    fireEvent.click(wandBtn());
    await waitFor(() => expect(box().value).toBe('Hello, can we move the call to Friday?'));
    expect(ask.mock.calls[0][0]).toMatchObject({ current: '', selection: undefined });
  });

  it('rewrites the whole message when text is typed and nothing is selected', async () => {
    const ask = vi.fn<WandAsk>(async () => 'Could you send the numbers by Friday?');
    render(<Harness ask={ask} start="send numbers friday" />);
    await waitFor(() => expect(wandBtn().getAttribute('data-mode')).toBe('message'));
    fireEvent.click(wandBtn());
    await waitFor(() => expect(box().value).toBe('Could you send the numbers by Friday?'));
    expect(ask.mock.calls[0][0].current).toBe('send numbers friday');
    expect(ask.mock.calls[0][0].selection).toBeUndefined();
  });

  it('rewrites only the selection, in place, and leaves the rest', async () => {
    const ask = vi.fn<WandAsk>(async () => 'I can sign it by Friday');
    render(<Harness ask={ask} start="Hi Jane, yes will sign friday. Thanks, B" />);
    const at = box().value.indexOf('yes will sign friday');
    select(at, at + 'yes will sign friday'.length);
    await waitFor(() => expect(wandBtn().getAttribute('data-mode')).toBe('selection'));
    fireEvent.click(wandBtn());
    await waitFor(() => expect(box().value).toBe('Hi Jane, I can sign it by Friday. Thanks, B'));
    expect(ask.mock.calls[0][0]).toMatchObject({ selection: 'yes will sign friday', current: 'Hi Jane, yes will sign friday. Thanks, B' });
  });

  it('uses the selection as it is at the press, not as it was a moment ago', async () => {
    const ask = vi.fn<WandAsk>(async () => 'whole');
    render(<Harness ask={ask} start="Hi Jane, yes will sign friday." />);
    select(9, 12);
    await waitFor(() => expect(wandBtn().getAttribute('data-mode')).toBe('selection'));
    box().setSelectionRange(5, 5);
    fireEvent.click(wandBtn());
    await waitFor(() => expect(ask).toHaveBeenCalled());
    expect(ask.mock.calls[0][0].selection).toBeUndefined();
  });

  it('is the stop button while it writes, and a stopped write changes nothing', async () => {
    let signal: AbortSignal | undefined;
    const ask: WandAsk = ({ signal: s }) => new Promise((_, reject) => ((signal = s), s.addEventListener('abort', () => reject(new Error('aborted')))));
    render(<Harness ask={ask} start="my own start" />);
    fireEvent.click(wandBtn());
    await waitFor(() => expect(wandBtn().getAttribute('data-mode')).toBe('busy'));
    expect(wandBtn().getAttribute('aria-label')).toBe('Stop writing');
    fireEvent.click(wandBtn());
    await waitFor(() => expect(wandBtn().getAttribute('data-mode')).not.toBe('busy'));
    expect(signal?.aborted).toBe(true);
    expect(box().value).toBe('my own start');
    expect(screen.getByTestId('err').textContent).toBe('');
  });

  it('says so, and changes nothing, when the selected words changed while it wrote', async () => {
    let release: (t: string) => void = () => {};
    const ask: WandAsk = () => new Promise((r) => (release = r));
    render(<Harness ask={ask} start="Hi Jane, yes will sign friday." />);
    select(9, 29);
    fireEvent.click(wandBtn());
    await waitFor(() => expect(wandBtn().getAttribute('data-mode')).toBe('busy'));
    fireEvent.change(box(), { target: { value: 'Something else entirely' } });
    act(() => release('I can sign it by Friday'));
    await waitFor(() => expect(screen.getByTestId('err').textContent).toContain('changed while it was being rewritten'));
    expect(box().value).toBe('Something else entirely');
  });

  it('shows a failure and leaves the message as it was', async () => {
    render(<Harness ask={async () => Promise.reject(new Error('The assistant could not answer'))} start="keep me" />);
    fireEvent.click(wandBtn());
    await waitFor(() => expect(screen.getByTestId('err').textContent).toContain('could not answer'));
    expect(box().value).toBe('keep me');
  });

  it('an empty answer changes nothing', async () => {
    render(<Harness ask={async () => '   '} start="keep me" />);
    fireEvent.click(wandBtn());
    await waitFor(() => expect(wandBtn().getAttribute('data-mode')).toBe('message'));
    expect(box().value).toBe('keep me');
  });
});

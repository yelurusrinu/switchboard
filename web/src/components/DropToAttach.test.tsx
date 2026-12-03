import { afterEach, describe, expect, it, vi } from 'vitest';
import { cleanup, createEvent, fireEvent, render, screen } from '@testing-library/react';
import { DropToAttach } from './DropToAttach';
import { installDropGuard } from '../lib/dropGuard';

afterEach(cleanup);

const file = (name: string, type = 'application/pdf') => new File(['x'], name, { type });
const dt = (files: File[]) => ({ files, types: files.length ? ['Files'] : ['text/plain'], dropEffect: 'none', items: files.map((f) => ({ kind: 'file', getAsFile: () => f })) });

describe('Drop to attach', () => {
  it('shows "Drop to attach" while a file is over it, and hides it when it leaves', () => {
    render(<DropToAttach onFiles={() => {}}><p data-testid="inside">x</p></DropToAttach>);
    const zone = screen.getByTestId('drop-zone');
    fireEvent.dragEnter(zone, { dataTransfer: dt([file('a.pdf')]) });
    expect(screen.getByTestId('drop-overlay').textContent).toContain('Drop to attach');
    fireEvent.dragLeave(zone, { dataTransfer: dt([file('a.pdf')]) });
    expect(screen.queryByTestId('drop-overlay')).toBeNull();
  });

  it('moving over something inside it does not flicker the overlay off (enter and leave fire for every child)', () => {
    render(<DropToAttach onFiles={() => {}}><p data-testid="inside">x</p></DropToAttach>);
    const zone = screen.getByTestId('drop-zone');
    const inside = screen.getByTestId('inside');
    const d = dt([file('a.pdf')]);
    fireEvent.dragEnter(zone, { dataTransfer: d });
    fireEvent.dragEnter(inside, { dataTransfer: d }); // onto the child
    fireEvent.dragLeave(zone, { dataTransfer: d }); // the zone's own leave, because the pointer is now on the child
    expect(screen.getByTestId('drop-overlay')).toBeTruthy();
    fireEvent.dragLeave(inside, { dataTransfer: d });
    expect(screen.queryByTestId('drop-overlay')).toBeNull();
  });

  it('ignores a drag that is not a file (text, a row), with no overlay and no files given', () => {
    const onFiles = vi.fn();
    render(<DropToAttach onFiles={onFiles}><p>x</p></DropToAttach>);
    const zone = screen.getByTestId('drop-zone');
    fireEvent.dragEnter(zone, { dataTransfer: dt([]) });
    expect(screen.queryByTestId('drop-overlay')).toBeNull();
    fireEvent.drop(zone, { dataTransfer: dt([]) });
    expect(onFiles).not.toHaveBeenCalled();
  });

  it('hands over every dropped file, and the drop is taken (so the editor inside does not also insert it)', () => {
    const onFiles = vi.fn();
    const inner = vi.fn();
    render(<DropToAttach onFiles={onFiles}><div data-testid="editor" onDrop={inner}>x</div></DropToAttach>);
    const files = [file('a.pdf'), file('b.png', 'image/png')];
    const ev = createEvent.drop(screen.getByTestId('editor'), { dataTransfer: dt(files) });
    fireEvent(screen.getByTestId('editor'), ev);
    expect(onFiles).toHaveBeenCalledTimes(1);
    expect(onFiles.mock.calls[0][0].map((f: File) => f.name)).toEqual(['a.pdf', 'b.png']);
    expect(ev.defaultPrevented).toBe(true);
    expect(inner).not.toHaveBeenCalled(); // stopped in the capture phase, before the editor
    expect(screen.queryByTestId('drop-overlay')).toBeNull(); // and the overlay is gone
  });

  it('allows the drop (dragover is taken, with a copy cursor)', () => {
    render(<DropToAttach onFiles={() => {}}><p>x</p></DropToAttach>);
    const d = dt([file('a.pdf')]);
    const ev = createEvent.dragOver(screen.getByTestId('drop-zone'), { dataTransfer: d });
    fireEvent(screen.getByTestId('drop-zone'), ev);
    expect(ev.defaultPrevented).toBe(true);
    expect(d.dropEffect).toBe('copy');
  });

  it('a composer that cannot send files says so, in words, and takes nothing', () => {
    const onFiles = vi.fn();
    render(<DropToAttach onFiles={onFiles} refuse="Files cannot be sent to Teams from here yet."><p>x</p></DropToAttach>);
    const zone = screen.getByTestId('drop-zone');
    const d = dt([file('a.pdf')]);
    fireEvent.dragEnter(zone, { dataTransfer: d });
    expect(screen.getByTestId('drop-overlay').textContent).toContain('cannot be sent to Teams');
    const over = createEvent.dragOver(zone, { dataTransfer: d });
    fireEvent(zone, over);
    expect(d.dropEffect).toBe('none');
    fireEvent.drop(zone, { dataTransfer: d });
    expect(onFiles).not.toHaveBeenCalled();
    expect(screen.getByTestId('drop-refused').textContent).toContain('cannot be sent to Teams');
  });
});

describe('the window guard', () => {
  it('a file dropped on nothing is taken, so the window does not open it', () => {
    const off = installDropGuard();
    const ev = createEvent.drop(document.body, { dataTransfer: dt([file('a.pdf')]) });
    fireEvent(document.body, ev);
    expect(ev.defaultPrevented).toBe(true);
    off();
  });

  it('shows the "no" cursor over a place that does not take files', () => {
    const off = installDropGuard();
    const d = dt([file('a.pdf')]);
    const ev = createEvent.dragOver(document.body, { dataTransfer: d });
    fireEvent(document.body, ev);
    expect(d.dropEffect).toBe('none');
    off();
  });

  it('leaves other drags alone (text, a row, a group)', () => {
    const off = installDropGuard();
    const ev = createEvent.drop(document.body, { dataTransfer: dt([]) });
    fireEvent(document.body, ev);
    expect(ev.defaultPrevented).toBe(false);
    off();
  });

  it('does not undo a drop zone that took the drag (it keeps its copy cursor)', () => {
    const off = installDropGuard();
    render(<DropToAttach onFiles={() => {}}><p data-testid="inside">x</p></DropToAttach>);
    const d = dt([file('a.pdf')]);
    fireEvent(screen.getByTestId('inside'), createEvent.dragOver(screen.getByTestId('inside'), { dataTransfer: d }));
    expect(d.dropEffect).toBe('copy');
    off();
  });

  it('stops listening when removed', () => {
    const off = installDropGuard();
    off();
    const ev = createEvent.drop(document.body, { dataTransfer: dt([file('a.pdf')]) });
    fireEvent(document.body, ev);
    expect(ev.defaultPrevented).toBe(false);
  });
});

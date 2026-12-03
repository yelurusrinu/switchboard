import { afterEach, describe, expect, it } from 'vitest';
import { act, fireEvent, render, screen } from '@testing-library/react';
import { FindBar } from './FindBar';
import { findRanges } from '../lib/findInPage';

afterEach(() => document.body.replaceChildren());

function Layout() {
  return (
    <div>
      <nav data-find-area="rail" data-find-label="the left bar">
        <button>Customers</button>
      </nav>
      <section data-find-area="list" data-find-input="list-search">
        <input id="list-search" aria-label="Search list" />
        <button>row</button>
      </section>
      <div data-find-area="reader" data-find-label="this message">
        <p>The PAN check failed. PAN again.</p>
        <p>pan lower</p>
      </div>
      <FindBar />
    </div>
  );
}

const ctrlF = () => fireEvent.keyDown(window, { key: 'f', ctrlKey: true });

describe('Find (⌘F / Ctrl+F) in the part you are in', () => {
  it('finds in the message: counts, steps, closes', async () => {
    render(<Layout />);
    fireEvent.pointerDown(screen.getByText(/The PAN check/));
    ctrlF();
    const box = await screen.findByLabelText('Find in this message');
    fireEvent.change(box, { target: { value: 'pan' } });
    expect(screen.getByTestId('find-count').textContent).toBe('1 of 3');
    fireEvent.keyDown(box, { key: 'Enter' });
    expect(screen.getByTestId('find-count').textContent).toBe('2 of 3');
    fireEvent.keyDown(box, { key: 'Enter', shiftKey: true });
    fireEvent.keyDown(box, { key: 'Enter', shiftKey: true });
    expect(screen.getByTestId('find-count').textContent).toBe('3 of 3');
    fireEvent.change(box, { target: { value: 'zzz' } });
    expect(screen.getByTestId('find-count').textContent).toBe('No matches');
    fireEvent.keyDown(box, { key: 'Escape' });
    expect(screen.queryByTestId('find-bar')).toBeNull();
    // Nothing in the page was changed.
    expect(screen.getByText('The PAN check failed. PAN again.')).toBeTruthy();
  });
  it('hands Find to the list’s own search box', () => {
    render(<Layout />);
    fireEvent.pointerDown(screen.getByText('row'));
    ctrlF();
    expect(document.activeElement).toBe(screen.getByLabelText('Search list'));
    expect(screen.queryByTestId('find-bar')).toBeNull();
  });
  it('asks the left bar to filter itself', () => {
    render(<Layout />);
    let asked = 0;
    const on = () => asked++;
    window.addEventListener('wm-rail-find', on);
    fireEvent.pointerDown(screen.getByText('Customers'));
    act(() => void ctrlF());
    window.removeEventListener('wm-rail-find', on);
    expect(asked).toBe(1);
  });
  it('matches every occurrence, case-insensitively, skipping inputs', () => {
    const el = document.createElement('div');
    el.innerHTML = '<p>aXa xa</p><textarea>xa</textarea><span data-find-skip>xa</span>';
    expect(findRanges(el, 'XA').length).toBe(2);
    expect(findRanges(el, '  ').length).toBe(0);
  });
});

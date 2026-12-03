/**
 * @vitest-environment jsdom
 */
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { MemoryReview } from './MemoryReview';
import type { MemoryReviewItem } from '../lib/api';

/**
 * A pass over a memory store nobody has ever looked at.
 *
 * This screen ends in deletions, so what matters is that it explains why each
 * memory is here and never removes anything on its own.
 */

const DUPLICATE: MemoryReviewItem = {
  id: 'dup_a',
  category: 'fact',
  content: 'Pincode lookup falls back to the postal API.',
  accessCount: 2,
  reason: 'duplicate',
  counterpart: {
    id: 'dup_b',
    category: 'fact',
    content: 'Pincode lookup falls back to the postal service API.',
    accessCount: 1,
  },
};

const UNSURE: MemoryReviewItem = {
  id: 'unsure_a',
  category: 'fact',
  content: 'The working directory is /tmp.',
  accessCount: 0,
  reason: 'unsure',
};

let fetchMock: ReturnType<typeof vi.fn>;

function mockReview(items: MemoryReviewItem[], total = 1968) {
  fetchMock = vi.fn(async (url: string) => {
    const body = String(url).includes('/memories/review')
      ? { items, total }
      : { removed: true };
    return new Response(JSON.stringify(body), {
      status: 200,
      headers: { 'Content-Type': 'application/json' },
    });
  });
  vi.stubGlobal('fetch', fetchMock);
}

function setup() {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  });
  const onClose = vi.fn();
  render(
    <QueryClientProvider client={client}>
      <MemoryReview onClose={onClose} />
    </QueryClientProvider>,
  );
  return { onClose };
}

beforeEach(() => mockReview([DUPLICATE, UNSURE]));

describe('reviewing what is remembered', () => {
  /** The shortlist is meaningless without the denominator. */
  it('says how much was looked at, not just what it found', async () => {
    setup();
    expect(await screen.findByText(/2 of 1,968/)).toBeTruthy();
  });

  it('promises that nothing goes without a decision', async () => {
    setup();
    expect(await screen.findByText(/nothing is deleted unless you say so/i)).toBeTruthy();
  });

  /**
   * The reason has to be on screen. "Here are some memories" is not something
   * anyone can act on, and this list ends in deletions.
   */
  it('explains why each memory is here', async () => {
    setup();
    expect(await screen.findByText(/says nearly the same thing/i)).toBeTruthy();
    expect(screen.getByText(/recorded as a guess, never used since/i)).toBeTruthy();
  });

  /**
   * Both halves of a duplicate are shown, because the question is which of the
   * two to keep and that cannot be answered from one of them.
   */
  it('shows both halves of a duplicate pair', async () => {
    setup();
    expect(await screen.findByText(/pincode lookup falls back to the postal api/i)).toBeTruthy();
    expect(screen.getByText(/pincode lookup falls back to the postal service api/i)).toBeTruthy();
  });

  it('deletes nothing on its own', async () => {
    setup();
    await screen.findByText(/says nearly the same thing/i);
    // Long enough for a stray request to have landed if one were made.
    await new Promise((resolve) => setTimeout(resolve, 50));

    const wrote = fetchMock.mock.calls.filter(
      ([, init]) => init && (init as RequestInit).method === 'DELETE',
    );
    expect(wrote).toHaveLength(0);
  });

  it('keeps both when told to, without asking the server anything', async () => {
    const user = userEvent.setup();
    setup();

    await user.click(await screen.findByRole('button', { name: /keep both/i }));
    expect(screen.queryByText(/says nearly the same thing/i)).toBeNull();

    /*
     * Waited on rather than checked once.
     *
     * A first version asserted immediately after the click and passed against
     * a mutant where Keep deleted the memory: the request had been fired but
     * had not reached the mock yet, so "no DELETEs" was true and meaningless.
     */
    await waitFor(() => expect(fetchMock).toHaveBeenCalled());
    await new Promise((resolve) => setTimeout(resolve, 50));

    const wrote = fetchMock.mock.calls.filter(
      ([, init]) => init && (init as RequestInit).method === 'DELETE',
    );
    expect(wrote, 'Keep must not delete anything').toHaveLength(0);
  });

  it('forgets the second of a pair when asked', async () => {
    const user = userEvent.setup();
    setup();

    await user.click(await screen.findByRole('button', { name: /forget the second/i }));

    await waitFor(() => {
      const call = fetchMock.mock.calls.find(
        ([, init]) => init && (init as RequestInit).method === 'DELETE',
      );
      expect(call).toBeTruthy();
      // The counterpart, never the one shown first.
      expect(String(call![0])).toContain('dup_b');
    });
  });

  /**
   * A lone memory gets no one-click delete.
   *
   * Deleting half a duplicate is safe because the fact survives in the other
   * half. A memory with no counterpart has no such safety net, so it goes
   * through the row's own Forget control, which confirms first.
   */
  it('offers no one-click delete for a memory with no counterpart', async () => {
    mockReview([UNSURE]);
    setup();
    await screen.findByText(/recorded as a guess/i);

    expect(screen.queryByRole('button', { name: /forget the second/i })).toBeNull();
    // The row's own control is there, and it is the one that confirms.
    expect(screen.getByRole('button', { name: /forget this memory/i })).toBeTruthy();
  });

  /**
   * A clean store is a real answer, not an empty screen.
   *
   * It is also the answer somebody gets after working through the list, which
   * is the moment to say the work is done.
   */
  it('says so when nothing needs a second look', async () => {
    mockReview([], 1968);
    setup();

    expect(await screen.findByText(/nothing needs a second look/i)).toBeTruthy();
    expect(screen.getByText(/all 1,968 memories/i)).toBeTruthy();
  });
});

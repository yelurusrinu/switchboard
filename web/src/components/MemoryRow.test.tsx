/**
 * @vitest-environment jsdom
 */
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { MemoryRow } from './MemoryRow';
import type { Memory } from '../lib/api';

/**
 * Correcting or forgetting a stored memory.
 *
 * These are not notes. The agent retrieves them and acts on them, so a wrong
 * one keeps steering every session in the project. The panel could previously
 * only display them.
 */

const MEMORY: Memory = {
  id: 'mem_1',
  category: 'fact',
  content: 'The deploy target is staging.',
  accessCount: 3,
};

function setup(memory: Memory = MEMORY) {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  });
  render(
    <QueryClientProvider client={client}>
      <ul>
        <MemoryRow memory={memory} />
      </ul>
    </QueryClientProvider>,
  );
}

let fetchMock: ReturnType<typeof vi.fn>;

beforeEach(() => {
  fetchMock = vi.fn(async () =>
    new Response(JSON.stringify({ id: 'mem_1', content: 'ok' }), {
      status: 200,
      headers: { 'Content-Type': 'application/json' },
    }),
  );
  vi.stubGlobal('fetch', fetchMock);
});

describe('a stored memory', () => {
  it('shows the text, which is the thing being read', () => {
    setup();
    expect(screen.getByText(/the deploy target is staging/i)).toBeTruthy();
  });

  it('sends the corrected text to the right memory', async () => {
    const user = userEvent.setup();
    setup();

    await user.click(screen.getByRole('button', { name: /edit this memory/i }));
    const box = screen.getByRole('textbox', { name: /memory text/i });
    // Pre-filled, so a correction is an edit rather than a retype.
    expect((box as HTMLTextAreaElement).value).toBe(MEMORY.content);

    await user.clear(box);
    await user.type(box, 'The deploy target is production.');
    await user.click(screen.getByRole('button', { name: /^save$/i }));

    await waitFor(() => expect(fetchMock).toHaveBeenCalled());
    const [url, init] = fetchMock.mock.calls.at(-1)!;
    expect(String(url)).toContain('/memories/mem_1');
    expect(init.method).toBe('PATCH');
    expect(JSON.parse(init.body)).toEqual({ content: 'The deploy target is production.' });
  });

  /** An empty memory is not a deleted one: it is retrieved and says nothing. */
  it('will not save an empty memory', async () => {
    const user = userEvent.setup();
    setup();

    await user.click(screen.getByRole('button', { name: /edit this memory/i }));
    await user.clear(screen.getByRole('textbox', { name: /memory text/i }));

    expect((screen.getByRole('button', { name: /^save$/i }) as HTMLButtonElement).disabled).toBe(
      true,
    );
  });

  it('abandons an edit without saving it', async () => {
    const user = userEvent.setup();
    setup();

    await user.click(screen.getByRole('button', { name: /edit this memory/i }));
    await user.type(screen.getByRole('textbox', { name: /memory text/i }), ' and more');
    await user.click(screen.getByRole('button', { name: /^cancel$/i }));

    expect(fetchMock).not.toHaveBeenCalled();
    expect(screen.getByText(/the deploy target is staging/i)).toBeTruthy();

    // And the abandoned text is not still sitting there next time.
    await user.click(screen.getByRole('button', { name: /edit this memory/i }));
    expect((screen.getByRole('textbox', { name: /memory text/i }) as HTMLTextAreaElement).value).toBe(
      MEMORY.content,
    );
  });

  describe('forgetting one', () => {
    /**
     * Confirmed first, because jcode's store keeps no history: once the key is
     * gone the text is gone.
     */
    it('asks before deleting anything', async () => {
      const user = userEvent.setup();
      setup();

      await user.click(screen.getByRole('button', { name: /forget this memory/i }));

      expect(fetchMock).not.toHaveBeenCalled();
      expect(screen.getByText(/permanently/i)).toBeTruthy();
    });

    it('deletes only once confirmed', async () => {
      const user = userEvent.setup();
      setup();

      await user.click(screen.getByRole('button', { name: /forget this memory/i }));
      await user.click(screen.getByRole('button', { name: /^forget$/i }));

      await waitFor(() => expect(fetchMock).toHaveBeenCalled());
      const [url, init] = fetchMock.mock.calls.at(-1)!;
      expect(String(url)).toContain('/memories/mem_1');
      expect(init.method).toBe('DELETE');
    });

    it('can be talked out of it', async () => {
      const user = userEvent.setup();
      setup();

      await user.click(screen.getByRole('button', { name: /forget this memory/i }));
      await user.click(screen.getByRole('button', { name: /^keep$/i }));

      expect(fetchMock).not.toHaveBeenCalled();
      expect(screen.queryByText(/permanently/i)).toBeNull();
      expect(screen.getByText(/the deploy target is staging/i)).toBeTruthy();
    });
  });

  /**
   * A failure has to be visible on the row that failed.
   *
   * The panel refetches on success, so silence would look like success: the
   * row would sit there unchanged and the user would assume it saved.
   */
  it('says so when the change did not go through', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(async () =>
        new Response(JSON.stringify({ error: { message: 'That memory is no longer stored.' } }), {
          status: 404,
          headers: { 'Content-Type': 'application/json' },
        }),
      ),
    );
    const user = userEvent.setup();
    setup();

    await user.click(screen.getByRole('button', { name: /forget this memory/i }));
    await user.click(screen.getByRole('button', { name: /^forget$/i }));

    expect(await screen.findByText(/no longer stored/i)).toBeTruthy();
  });
});

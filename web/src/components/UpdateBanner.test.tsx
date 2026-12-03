import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { UpdateBanner } from './UpdateBanner';

/**
 * The banner that says the app is behind.
 *
 * Its job is to be seen once and then stay out of the way. A banner that
 * reappears on every launch after being dismissed is one people learn to look
 * past, which costs the warning that actually matters later.
 */

function serverSays(body: Record<string, unknown>) {
  vi.stubGlobal(
    'fetch',
    vi.fn(async () =>
      new Response(JSON.stringify(body), {
        status: 200,
        headers: { 'Content-Type': 'application/json' },
      }),
    ),
  );
}

function renderBanner() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(
    <QueryClientProvider client={client}>
      <UpdateBanner />
    </QueryClientProvider>,
  );
}

beforeEach(() => {
  window.localStorage.clear();
});

afterEach(() => {
  vi.unstubAllGlobals();
});

describe('telling the user their app is behind', () => {
  /**
   * The overwhelmingly common case renders nothing at all.
   *
   * Anything else means a permanent strip above the app for a state that has
   * no action attached to it.
   */
  it('says nothing when the app is current', async () => {
    serverSays({ status: 'current' });
    renderBanner();

    await new Promise((resolve) => setTimeout(resolve, 30));
    expect(screen.queryByRole('button', { name: /dismiss/i })).toBeNull();
  });

  it('offers the new version when one exists', async () => {
    serverSays({ status: 'outdated', latest: '1.2.0', message: 'Work Manager 1.2.0 is available.' });
    renderBanner();

    expect(await screen.findByText(/1\.2\.0 is available/i)).toBeTruthy();
  });

  /**
   * Deprecated is a different kind of message from outdated, and has to look
   * like one: the user can carry on, but the server has stopped promising this
   * build works.
   */
  it('warns rather than informs when the build is deprecated', async () => {
    serverSays({
      status: 'deprecated',
      latest: '1.2.0',
      message: 'Work Manager 1.0.5 is out of date and no longer fully supported.',
    });
    renderBanner();

    expect(await screen.findByText(/no longer fully supported/i)).toBeTruthy();
  });

  /**
   * Dismissal sticks, and is remembered per version.
   *
   * Both halves matter: forgetting it nags, and remembering it forever would
   * silence the announcement of the release after this one.
   */
  it('stays dismissed for that version', async () => {
    const user = userEvent.setup();
    serverSays({ status: 'outdated', latest: '1.2.0', message: 'Work Manager 1.2.0 is available.' });
    renderBanner();

    await user.click(await screen.findByRole('button', { name: /dismiss/i }));
    await waitFor(() => expect(screen.queryByText(/1\.2\.0 is available/i)).toBeNull());
    expect(window.localStorage.getItem('jcode-manager.dismissed-update')).toBe('1.2.0');
  });

  it('announces the next version even though the last one was dismissed', async () => {
    window.localStorage.setItem('jcode-manager.dismissed-update', '1.2.0');
    serverSays({ status: 'outdated', latest: '1.3.0', message: 'Work Manager 1.3.0 is available.' });
    renderBanner();

    expect(await screen.findByText(/1\.3\.0 is available/i)).toBeTruthy();
  });

  /**
   * A Manager too old to know the endpoint answers 404. That is a fine
   * "nothing to report", not an error worth showing anybody.
   */
  it('stays silent when the server does not answer', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(async () => new Response('not found', { status: 404 })),
    );
    renderBanner();

    await new Promise((resolve) => setTimeout(resolve, 30));
    expect(screen.queryByRole('button', { name: /dismiss/i })).toBeNull();
  });
});

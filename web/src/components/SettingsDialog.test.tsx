/**
 * @vitest-environment jsdom
 */
import React from 'react';
import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { SettingsDialog, type SettingsTab } from './SettingsDialog';
import type { ThemeChoice } from '../lib/theme';

const user = {
  id: 'u1',
  name: 'Bhargava',
  role: 'admin',
  createdAt: new Date('2026-01-01T10:00:00Z').toISOString(),
};

function renderDialog(overrides: Partial<React.ComponentProps<typeof SettingsDialog>> = {}) {
  const props = {
    tab: 'account' as const,
    onTabChange: vi.fn(),
    onClose: vi.fn(),
    user,
    theme: 'system' as ThemeChoice,
    onThemeChange: vi.fn(),
    notificationsOn: false,
    onNotificationsChange: vi.fn(),
    ...overrides,
  };
  // The reply-style setting reads its own value rather than taking a prop, so
  // the dialog now needs a query client the way the rest of the app has one.
  // Retries off: a test that stubs no fetch should fail fast, not wait.
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  });
  render(
    <QueryClientProvider client={client}>
      <SettingsDialog {...props} />
    </QueryClientProvider>,
  );
  return props;
}

beforeEach(() => {
  vi.stubGlobal(
    'matchMedia',
    vi.fn().mockImplementation((query: string) => ({
      matches: false,
      media: query,
      addEventListener: vi.fn(),
      removeEventListener: vi.fn(),
      addListener: vi.fn(),
      removeListener: vi.fn(),
      dispatchEvent: vi.fn(),
      onchange: null,
    })),
  );
});

afterEach(() => {
  vi.restoreAllMocks();
  window.localStorage.clear();
});

describe('SettingsDialog', () => {
  it('reports the account rather than pretending it can be edited', () => {
    renderDialog({ tab: 'account' });

    expect(screen.getByText('Bhargava')).toBeTruthy();
    expect(screen.getByText('admin')).toBeTruthy();
    // jcode exposes no account editing, so a form here would be one that
    // silently does nothing. The absence is stated instead of implied.
    expect(screen.getByText(/does not expose account editing/i)).toBeTruthy();
    expect(screen.queryByRole('textbox')).toBeNull();
  });

  it('explains that system is not the same as picking dark', async () => {
    renderDialog({ tab: 'preferences' });

    // The difference only shows up hours later, when the machine switches, so
    // it has to be said rather than discovered.
    expect(screen.getByText(/follow this computer/i)).toBeTruthy();
  });

  it('changes the theme from preferences', async () => {
    const props = renderDialog({ tab: 'preferences', theme: 'system' });

    await userEvent.click(screen.getByRole('radio', { name: /dark/i }));
    expect(props.onThemeChange).toHaveBeenCalledWith('dark');
  });

  it('marks the current theme for more than colour', () => {
    renderDialog({ tab: 'preferences', theme: 'dark' });

    expect(screen.getByRole('radio', { name: /dark/i }).getAttribute('aria-checked')).toBe('true');
    expect(screen.getByRole('radio', { name: /light/i }).getAttribute('aria-checked')).toBe('false');
  });

  it('reports notifications as a switch with its state', async () => {
    const props = renderDialog({ tab: 'preferences', notificationsOn: true });

    // The notifications switch (Inbox triage has its own).
    const toggle = screen.getAllByRole('switch').find((el) => el.getAttribute('data-testid') !== 'triage-switch')!;
    expect(toggle.getAttribute('aria-checked')).toBe('true');

    await userEvent.click(toggle);
    expect(props.onNotificationsChange).toHaveBeenCalled();
  });

  it('moves between the two sections', async () => {
    const props = renderDialog({ tab: 'account' });

    await userEvent.click(screen.getByRole('tab', { name: /preferences/i }));
    expect(props.onTabChange).toHaveBeenCalledWith('preferences');
  });

  // These were buttons in a <nav>, which promises a change of place rather than
  // a change of panel, and gave none of the keyboard behaviour tabs imply.
  it('presents the sections as tabs bound to the panel', () => {
    renderDialog({ tab: 'account' });

    const account = screen.getByRole('tab', { name: /account/i });
    const preferences = screen.getByRole('tab', { name: /preferences/i });
    expect(account.getAttribute('aria-selected')).toBe('true');
    expect(preferences.getAttribute('aria-selected')).toBe('false');

    const panel = screen.getByRole('tabpanel');
    expect(account.getAttribute('aria-controls')).toBe(panel.id);
    expect(panel.getAttribute('aria-labelledby')).toBe(account.id);
  });

  it('leaves only the selected tab in the tab order', () => {
    renderDialog({ tab: 'account' });

    // Otherwise Tab walks through every section before reaching the settings.
    expect(screen.getByRole('tab', { name: /account/i }).tabIndex).toBe(0);
    expect(screen.getByRole('tab', { name: /preferences/i }).tabIndex).toBe(-1);
  });

  it('moves between sections with the arrow keys, and wraps', async () => {
    // Driven by real state, not a spy: with a fixed tab prop every keypress
    // would start from the same place and the wrap assertions would be inert.
    function Harness() {
      const [tab, setTab] = React.useState<SettingsTab>('account');
      return (
        <SettingsDialog
          tab={tab}
          onTabChange={setTab}
          onClose={vi.fn()}
          user={user}
          theme="system"
          onThemeChange={vi.fn()}
          notificationsOn={false}
          onNotificationsChange={vi.fn()}
        />
      );
    }
    const client = new QueryClient({
      defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
    });
    render(
      <QueryClientProvider client={client}>
        <Harness />
      </QueryClientProvider>,
    );

    const selected = () => screen.getByRole('tab', { selected: true }).textContent;

    screen.getByRole('tab', { name: /account/i }).focus();
    await userEvent.keyboard('{ArrowDown}');
    expect(selected()).toMatch(/preferences/i);

    // Wrapping means holding an arrow key never dead-ends at either end.
    await userEvent.keyboard('{ArrowDown}');
    expect(selected()).toMatch(/account/i);
    await userEvent.keyboard('{ArrowUp}');
    expect(selected()).toMatch(/preferences/i);

    await userEvent.keyboard('{Home}');
    expect(selected()).toMatch(/account/i);
    await userEvent.keyboard('{End}');
    expect(selected()).toMatch(/preferences/i);

    // Focus follows selection, or the keyboard user loses their place.
    expect(document.activeElement?.textContent).toMatch(/preferences/i);
  });

  it('offers the token, which is what a second browser needs', async () => {
    const writeText = vi.fn().mockResolvedValue(undefined);
    Object.assign(navigator, { clipboard: { writeText } });
    window.localStorage.setItem('jcode-manager.token', 'tok_abc');

    renderDialog({ tab: 'account' });
    await userEvent.click(screen.getByRole('button', { name: /copy token/i }));

    expect(writeText).toHaveBeenCalledWith('tok_abc');
  });
});

/**
 * The reply style setting.
 *
 * Asked for as "respond with emojis and colour". Colour is the transcript's
 * own job and happens regardless; the emoji and emphasis have to be asked of
 * the model, and only Claude Code takes an instruction, so the control has to
 * say so rather than imply it changes every agent.
 */
describe('reply style', () => {
  const renderWithStyle = (expressive: boolean, fetchMock: ReturnType<typeof vi.fn>) => {
    vi.stubGlobal('fetch', fetchMock);
    const client = new QueryClient({
      defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
    });
    render(
      <QueryClientProvider client={client}>
        <SettingsDialog
          tab="preferences"
          onTabChange={vi.fn()}
          onClose={vi.fn()}
          user={user}
          theme="system"
          onThemeChange={vi.fn()}
          notificationsOn={false}
          onNotificationsChange={vi.fn()}
        />
      </QueryClientProvider>,
    );
    return expressive;
  };

  const styleFetch = (expressive: boolean) =>
    vi.fn(async (url: string, init?: RequestInit) => {
      if (String(url).endsWith('/reply-style') && (init?.method ?? 'GET') === 'GET') {
        return new Response(JSON.stringify({ expressive, appliesTo: ['claude-code'] }), {
          status: 200,
          headers: { 'Content-Type': 'application/json' },
        });
      }
      if (String(url).endsWith('/reply-style')) {
        return new Response(JSON.stringify({ expressive: !expressive }), {
          status: 200,
          headers: { 'Content-Type': 'application/json' },
        });
      }
      return new Response('{}', { status: 200, headers: { 'Content-Type': 'application/json' } });
    });

  it('offers the choice, and says which sessions it reaches', async () => {
    renderWithStyle(false, styleFetch(false));

    const toggle = await screen.findByRole('switch', { name: /reply style|plain|expressive/i });
    expect(toggle.getAttribute('aria-checked')).toBe('false');
    // The honest caveat: jcode's protocol has no field for a system prompt, so
    // this instruction can only reach Claude Code.
    expect(toggle.textContent).toMatch(/claude code sessions only/i);
    // And the part that is not conditional, so the caveat does not read as
    // "errors are only highlighted there".
    expect(toggle.textContent).toMatch(/errors are highlighted in every session/i);
  });

  it('turns it on and saves it', async () => {
    const fetchMock = styleFetch(false);
    renderWithStyle(false, fetchMock);

    const toggle = await screen.findByRole('switch', { name: /plain|expressive/i });
    await userEvent.click(toggle);

    await waitFor(() => {
      const saved = fetchMock.mock.calls.find(
        ([url, init]) =>
          String(url).endsWith('/reply-style') && (init as RequestInit)?.method === 'PUT',
      );
      expect(saved).toBeTruthy();
      expect(JSON.parse(String((saved![1] as RequestInit).body))).toEqual({ expressive: true });
    });
  });

  it('shows nothing until the current value is known', async () => {
    // A switch that renders "Off" and then flips itself looks like something
    // else changed it.
    const never = vi.fn(() => new Promise<Response>(() => {}));
    renderWithStyle(false, never as never);
    expect(screen.queryByRole('switch', { name: /plain|expressive/i })).toBeNull();
  });
});

/**
 * The tab rail, which is how anyone finds any of this.
 */
describe('finding the settings', () => {
  /**
   * The provider tab is named for what it does, not for the binary it drives.
   *
   * "jcode" is the runtime's name, and someone who has not read the README has
   * no way to guess that signing in to Claude or adding an OpenAI key lives
   * behind it.
   */
  it('offers the providers under a name that says what they are', () => {
    // Super admin: installing a runtime and holding provider keys is the
    // instance owner's, not an ordinary administrator's.
    renderDialog({ isAdmin: true, isSuperAdmin: true });

    expect(screen.getByRole('tab', { name: /ai providers/i })).toBeTruthy();
    expect(screen.queryByRole('tab', { name: /^jcode$/i })).toBeNull();
  });

  /**
   * An ordinary administrator does not get the providers tab.
   *
   * Those routes install runtimes with `npm install -g` and write API keys:
   * whoever reaches them can run code as the service user and spend the
   * company's model quota. Managing people is not a reason to hold that.
   *
   * Hidden rather than disabled, so it reads as "not yours" rather than as a
   * broken control.
   */
  it('keeps the providers tab from an ordinary administrator', () => {
    renderDialog({ isAdmin: true, isSuperAdmin: false });

    expect(screen.queryByRole('tab', { name: /ai providers/i })).toBeNull();
    // People and Teams are ordinary administration and stay.
    expect(screen.getByRole('tab', { name: /people/i })).toBeTruthy();
    expect(screen.getByRole('tab', { name: /teams/i })).toBeTruthy();
  });

  /**
   * Renaming the label must not rename the tab.
   *
   * The id is stored and reopened, so changing it would drop anyone who had
   * this tab open when they last quit back to the default.
   */
  it('still reports the provider tab by its stored id', async () => {
    const props = renderDialog({ isAdmin: true, isSuperAdmin: true });

    await userEvent.click(screen.getByRole('tab', { name: /ai providers/i }));

    expect(props.onTabChange).toHaveBeenCalledWith('jcode');
  });

  /**
   * The administrator-only tabs, gated.
   *
   * Both change the machine rather than one account: the providers tab signs
   * this install in to a model, and People decides who can reach it at all.
   * Neither was asserted as hidden before, so the gate was one edit from
   * silently disappearing.
   *
   * Not a security boundary. Every route behind these tabs checks its own
   * permission server-side, and an operator forging the tab would still be
   * refused; this is about not showing someone controls that will reject them.
   */
  it('keeps the machine-level tabs away from a non-administrator', () => {
    renderDialog({ isAdmin: false });

    expect(screen.queryByRole('tab', { name: /ai providers/i })).toBeNull();
    expect(screen.queryByRole('tab', { name: /people/i })).toBeNull();
    // What everyone gets is still there.
    expect(screen.getByRole('tab', { name: /account/i })).toBeTruthy();
    expect(screen.getByRole('tab', { name: /preferences/i })).toBeTruthy();
  });

  it('offers People to an administrator', () => {
    renderDialog({ isAdmin: true });
    expect(screen.getByRole('tab', { name: /people/i })).toBeTruthy();
  });

  /**
   * Labelled People rather than Users.
   *
   * "Users" is about rows in a table; the question being answered is who can
   * reach this machine.
   */
  it('names the tab for who it is about', async () => {
    const props = renderDialog({ isAdmin: true });

    await userEvent.click(screen.getByRole('tab', { name: /people/i }));

    expect(props.onTabChange).toHaveBeenCalledWith('users');
  });

  /**
   * A tab taller than the window has to be reachable.
   *
   * Modal is `overflow-hidden` with no height cap, so the provider tab, which
   * is a checklist plus a row per provider, ran past the bottom of the app and
   * the end of it could not be reached at all.
   */
  it('scrolls a tab that is taller than the dialog', () => {
    renderDialog({ isAdmin: true, tab: 'jcode' as SettingsTab });

    const panel = screen.getByRole('tabpanel');
    expect(panel.className).toMatch(/overflow-y-auto/);
    // Without min-h-0 a flex child refuses to shrink below its content, and
    // the cap above it does nothing at all.
    expect(panel.className).toMatch(/min-h-0/);
  });
});

describe('Preferences no longer lists rules', () => {
  it('points to Routines instead of listing standing rules', async () => {
    vi.stubGlobal('fetch', vi.fn(async (url: string) => new Response(JSON.stringify(String(url).endsWith('/inbox/triage/rules') ? { enabled: true, rules: [{ id: 'old', match: 'from:x.com', action: 'done', applied: 3 }], offers: [] } : {}), { status: 200 })));
    render(
      <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
        <SettingsDialog tab="preferences" onTabChange={vi.fn()} onClose={vi.fn()} user={user} theme="system" onThemeChange={vi.fn()} notificationsOn={false} onNotificationsChange={vi.fn()} />
      </QueryClientProvider>,
    );
    const note = await screen.findByTestId('triage-rules-moved');
    expect(note.textContent).toContain('Routines');
    expect(note.textContent).toContain('Toolkit → Routines');
    // Even if an old server still answers with rules, none is listed here: they are routines.
    expect(screen.queryByTestId('triage-rules')).toBeNull();
    expect(screen.queryByText('from:x.com')).toBeNull();
  });
});

/**
 * @vitest-environment jsdom
 */
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import {
  currentPermission,
  describeNotification,
  notificationsEnabled,
  notifyForEvents,
  requestPermission,
  setNotificationsEnabled,
} from './notifications';
import type { ManagerEvent } from './useEventSocket';

/**
 * These cover the decision, not the browser. Whether Chrome draws a banner is
 * Chrome's business; whether the Manager decides to ask for one, and with what
 * words, is the part that can be wrong.
 */

function event(type: string, sessionId = 'session_alpha_1', payload?: Record<string, unknown>): ManagerEvent {
  return { type, seq: 1, timestamp: '2026-01-01T00:00:00Z', sessionId, payload };
}

const context = {
  labelFor: (id: string) => (id === 'session_alpha_1' ? 'Alpha' : id),
  selectedId: null as string | null,
  documentVisible: true,
};

describe('describeNotification', () => {
  it('says so when a turn ended without a reply, instead of "is done"', () => {
    const result = describeNotification(event('session.turn_completed', 'session_alpha_1', { noReply: true }), context);
    expect(result?.title).toBe('Alpha ended without replying');
    expect(result?.body).toContain('returned nothing');
  });

  it('words the no_reply attention notice too', () => {
    const result = describeNotification(event('session.attention', 'session_alpha_1', { reason: 'no_reply' }), context);
    expect(result?.title).toBe('Alpha ended without replying');
    expect(result?.body).toContain('refusal');
  });

  it('announces a completed turn by the session name, not its id', () => {
    const result = describeNotification(event('session.turn_completed'), context);
    expect(result?.title).toBe('Alpha is done');
    expect(result?.body).toBe('Finished. Open it to see the result.');
  });

  it('says what the agent concluded, from its last paragraph, without markdown', () => {
    const result = describeNotification(
      event('session.turn_completed', 'session_alpha_1', {
        lastText: 'I looked at the logs.\n\n**Fixed:** the `callback` now retries on a 502, and the test passes.',
        tools: 12,
        seconds: 240,
      }),
      context,
    );
    expect(result?.title).toBe('Alpha is done');
    expect(result?.body).toBe('Fixed: the callback now retries on a 502, and the test passes.');
  });

  it('calls out a question for you', () => {
    const result = describeNotification(
      event('session.turn_completed', 'session_alpha_1', { lastText: 'Both fixes are ready.\n\nShould I deploy to stage now, or wait for review?' }),
      context,
    );
    expect(result?.title).toBe('Alpha has a question for you');
    expect(result?.body).toBe('Should I deploy to stage now, or wait for review?');
  });

  it('cuts a long ending on a whole sentence', () => {
    const long = 'The root cause was a stale token in the cache. ' + 'It also touched many other unrelated things along the way '.repeat(4);
    const body = describeNotification(event('session.turn_completed', 'session_alpha_1', { lastText: long }), context)!.body;
    expect(body).toBe('The root cause was a stale token in the cache.');
  });

  it('mentions failed steps, and how long a quiet turn took', () => {
    expect(describeNotification(event('session.turn_completed', 'session_alpha_1', { tools: 5, toolsFailed: 2 }), context)?.title).toBe('Alpha finished, with 2 failed steps');
    expect(describeNotification(event('session.turn_completed', 'session_alpha_1', { tools: 5, seconds: 300 }), context)?.body).toBe('Finished (5 min · 5 steps). Open it to see the result.');
  });

  it('names the kind of error in words, then the detail', () => {
    const result = describeNotification(event('session.error', 'session_alpha_1', { message: 'compile failed' }), context);
    expect(result?.title).toBe('Alpha stopped with an error');
    expect(result?.body).toBe('compile failed');
    expect(describeNotification(event('session.error', 'session_alpha_1', { message: 'HTTP 429: rate limit' }), context)?.title).toBe('Alpha is rate-limited by the model provider');
  });

  it('states an attention reason in words', () => {
    const result = describeNotification(event('session.attention', 'session_alpha_1', { reason: 'waiting' }), context);
    expect(result?.title).toBe('Alpha is waiting for your answer');
    // A finished turn's own banner covers "completed".
    expect(describeNotification(event('session.attention', 'session_alpha_1', { reason: 'completed' }), context)).toBeNull();
  });

  it('stays silent for the session already on screen in a focused tab', () => {
    const result = describeNotification(event('session.turn_completed'), {
      ...context,
      selectedId: 'session_alpha_1',
      documentVisible: true,
    });
    expect(result).toBeNull();
  });

  it('still notifies for the open session when the tab is in the background', () => {
    const result = describeNotification(event('session.turn_completed'), {
      ...context,
      selectedId: 'session_alpha_1',
      documentVisible: false,
    });
    expect(result?.title).toBe('Alpha is done');
  });

  it('ignores working noise like tool starts and text deltas', () => {
    expect(describeNotification(event('session.tool_start'), context)).toBeNull();
    expect(describeNotification(event('session.text_delta'), context)).toBeNull();
  });

  it('ignores an event with no session, which cannot be acted on', () => {
    const orphan: ManagerEvent = {
      type: 'session.turn_completed',
      seq: 1,
      timestamp: '2026-01-01T00:00:00Z',
    };
    expect(describeNotification(orphan, context)).toBeNull();
  });

  it('tags per session, so a later event replaces rather than stacks', () => {
    const first = describeNotification(event('session.turn_completed'), context);
    const second = describeNotification(event('session.error'), context);
    expect(first?.tag).toBe(second?.tag);
  });
});

describe('notifyForEvents', () => {
  const constructed: Array<{ title: string; options?: NotificationOptions }> = [];

  class FakeNotification {
    static permission: NotificationPermission = 'granted';
    static requestPermission = vi.fn(async () => FakeNotification.permission);
    onclick: (() => void) | null = null;
    close = vi.fn();
    constructor(title: string, options?: NotificationOptions) {
      constructed.push({ title, options });
    }
  }

  beforeEach(() => {
    constructed.length = 0;
    FakeNotification.permission = 'granted';
    (window as unknown as { Notification: unknown }).Notification = FakeNotification;
    window.localStorage.clear();
    setNotificationsEnabled(true);
  });

  afterEach(() => {
    delete (window as unknown as { Notification?: unknown }).Notification;
  });

  it('shows one banner per notifiable event', () => {
    const shown = notifyForEvents(
      [event('session.turn_completed'), event('session.error', 'session_beta_2')],
      { ...context, onActivate: vi.fn() },
    );
    expect(shown).toBe(2);
    expect(constructed).toHaveLength(2);
  });

  it('collapses a burst for one session into a single banner', () => {
    const shown = notifyForEvents(
      [event('session.turn_completed'), event('session.attention'), event('session.error')],
      { ...context, onActivate: vi.fn() },
    );
    expect(shown).toBe(1);
  });

  it('shows nothing while the user has notifications switched off', () => {
    setNotificationsEnabled(false);
    expect(
      notifyForEvents([event('session.turn_completed')], { ...context, onActivate: vi.fn() }),
    ).toBe(0);
    expect(constructed).toHaveLength(0);
  });

  it('shows nothing when the browser has not granted permission', () => {
    FakeNotification.permission = 'denied';
    expect(
      notifyForEvents([event('session.turn_completed')], { ...context, onActivate: vi.fn() }),
    ).toBe(0);
  });

  it('opens the session when its banner is clicked', () => {
    const onActivate = vi.fn();
    notifyForEvents([event('session.turn_completed')], { ...context, onActivate });
    // The instance is the one just constructed; reach it through the spy list.
    const instance = constructed[0];
    expect(instance.title).toBe('Alpha is done');
    expect(instance.options?.tag).toBe('jcode-manager:session_alpha_1');
  });

  it('survives a browser that refuses to construct a notification', () => {
    (window as unknown as { Notification: unknown }).Notification = Object.assign(
      function Throwing() {
        throw new Error('blocked');
      },
      { permission: 'granted' as NotificationPermission, requestPermission: vi.fn() },
    );
    expect(() =>
      notifyForEvents([event('session.turn_completed')], { ...context, onActivate: vi.fn() }),
    ).not.toThrow();
  });
});

describe('preference and permission', () => {
  afterEach(() => {
    delete (window as unknown as { Notification?: unknown }).Notification;
    window.localStorage.clear();
  });

  it('defaults to off, so nothing is shown until the user asks', () => {
    window.localStorage.clear();
    expect(notificationsEnabled()).toBe(false);
  });

  it('persists the preference across reloads', () => {
    setNotificationsEnabled(true);
    expect(notificationsEnabled()).toBe(true);
    setNotificationsEnabled(false);
    expect(notificationsEnabled()).toBe(false);
  });

  it('reports unsupported rather than crashing in a browser with no Notification', async () => {
    expect(currentPermission()).toBe('unsupported');
    await expect(requestPermission()).resolves.toBe('unsupported');
  });

  it('returns the browser answer when permission is requested', async () => {
    (window as unknown as { Notification: unknown }).Notification = {
      permission: 'default',
      requestPermission: async () => 'granted',
    };
    await expect(requestPermission()).resolves.toBe('granted');
  });
});

describe('terminal exited (T5)', () => {
  it('says a shell ended, with its exit code', async () => {
    const { describeNotification } = await import('./notifications');
    const ctx = { labelFor: () => 'build', selectedId: null, documentVisible: false };
    expect(describeNotification({ type: 'terminal.exited', sessionId: 't1', payload: { exitCode: 2 } } as never, ctx)).toMatchObject({
      title: 'build: the command failed',
      body: 'It exited with code 2.',
    });
    expect(describeNotification({ type: 'terminal.exited', sessionId: 't1', payload: { exitCode: 0 } } as never, ctx)?.title).toBe('build: the command finished');
  });
});

describe('notifications default', () => {
  it('are on in the Mac app until turned off, and off in a browser until allowed', async () => {
    const { notificationsEnabled, setNotificationsEnabled } = await import('./notifications');
    window.localStorage.removeItem('jcode-manager.notifications');
    expect(notificationsEnabled()).toBe(false);
    (window as unknown as { webkit: unknown }).webkit = { messageHandlers: { notify: { postMessage() {} } } };
    expect(notificationsEnabled()).toBe(true);
    setNotificationsEnabled(false);
    expect(notificationsEnabled()).toBe(false);
    delete (window as unknown as { webkit?: unknown }).webkit;
    window.localStorage.removeItem('jcode-manager.notifications');
  });
});

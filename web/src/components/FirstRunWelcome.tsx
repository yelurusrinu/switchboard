import { useEffect, useState } from 'react';
import { UIcon } from '@equal-work/ui';

/**
 * What a new person sees while Switchboard installs its engine (about a minute, once).
 *
 * It used to be a spinner and "Getting things ready". A minute of that says nothing about what the app is for, so this
 * shows what it does, one card at a time, that the person can also click through. It carries no setup of its own: it is
 * only the waiting room, and the real steps sit beside the cards so the wait reads as progress and not as a hang.
 */
export const SHOWCASE: { id: string; icon: string; title: string; line: string; example: string[] }[] = [
  {
    id: 'inbox',
    icon: 'solar:inbox-in-bold-duotone',
    title: 'One inbox for everything',
    line: 'Gmail, Outlook, Slack and Teams in one place, with what needs you first and the rest out of the way.',
    example: ['Client: order status update needed', 'Manager: can you review the report?', '3 newsletters filed away'],
  },
  {
    id: 'agents',
    icon: 'solar:magic-stick-3-bold-duotone',
    title: 'Hand a message to an agent',
    line: 'Pick a message and an agent reads the thread, checks your files and drafts the reply or does the work.',
    example: ['"Find the invoice and reply to the client"', 'Agent reads the thread and your files', 'Draft ready for you to send'],
  },
  {
    id: 'routines',
    icon: 'solar:bolt-linear',
    title: 'Routines that run themselves',
    line: 'Teach it once. The next message like it is handled the same way, or snoozed, or marked done.',
    example: ['When: a weekly report email arrives', 'Then: file it and mark done', 'Wrong? Tell it once and it learns'],
  },
  {
    id: 'pet',
    icon: 'solar:bell-bing-bold-duotone',
    title: 'A pet that watches for you',
    line: 'It sits on your screen, tells you what changed, and can be asked things out loud.',
    example: ['"Anything urgent today?"', 'Two things, and one is overdue', 'Opens the message for you'],
  },
  {
    id: 'views',
    icon: 'solar:document-text-bold-duotone',
    title: 'Views of your own',
    line: 'Ask for a page you want to see every morning. The pet keeps it fresh, and you can share it.',
    example: ['"Promises I made this week"', 'Pinned to your inbox', 'Refreshed every morning at 9'],
  },
  {
    id: 'meetings',
    icon: 'solar:microphone-3-bold-duotone',
    title: 'Meetings that write themselves up',
    line: 'Record a call, get notes and the tasks that came out of it.',
    example: ['Recording: Weekly sync', 'Notes and decisions', '4 tasks added to your list'],
  },
];

/** The steps of the first minute, shown beside the cards. */
const STEPS = ['Downloading the engine', 'Setting it up on this machine', 'Checking it works'];

export function FirstRunWelcome({ slow = false, onRetry }: { slow?: boolean; onRetry?: () => void }) {
  const [i, setI] = useState(0);
  const [paused, setPaused] = useState(false);
  const [step, setStep] = useState(0);

  // Turns by itself until the person takes over by choosing a card.
  useEffect(() => {
    if (paused) return;
    const t = window.setInterval(() => setI((n) => (n + 1) % SHOWCASE.length), 5000);
    return () => window.clearInterval(t);
  }, [paused]);

  // The install does not report its stages, so the steps are a gentle estimate that never claims to be done.
  useEffect(() => {
    const t = window.setInterval(() => setStep((s) => Math.min(s + 1, STEPS.length - 1)), 14000);
    return () => window.clearInterval(t);
  }, []);

  const card = SHOWCASE[i];
  return (
    <div className="flex h-screen items-center justify-center overflow-y-auto p-6" data-testid="silent-install">
      <div className="w-full max-w-3xl space-y-6 py-8">
        <div className="text-center">
          <p className="text-xs font-medium uppercase tracking-wide text-fg-subtle">Switchboard</p>
          <h1 className="mt-1 text-2xl font-semibold tracking-tight text-fg">Welcome. Getting things ready.</h1>
          <p className="mt-1 text-sm text-fg-muted">This takes a minute the first time. Here is what you will be able to do.</p>
        </div>

        <div className="card overflow-hidden p-0" onMouseEnter={() => setPaused(true)} onMouseLeave={() => setPaused(false)}>
          <div className="grid gap-0 sm:grid-cols-[13rem_1fr]">
            <div className="flex gap-1 overflow-x-auto border-b border-border p-2 sm:flex-col sm:border-b-0 sm:border-r" role="tablist" aria-label="What Switchboard does">
              {SHOWCASE.map((c, n) => (
                <button
                  key={c.id}
                  role="tab"
                  aria-selected={n === i}
                  data-testid={`showcase-tab-${c.id}`}
                  onClick={() => {
                    setI(n);
                    setPaused(true);
                  }}
                  className={`flex shrink-0 items-center gap-2 rounded-md px-2.5 py-2 text-left text-[13px] transition-colors ${
                    n === i ? 'bg-brand-500/10 font-medium text-brand-700 dark:text-brand-200' : 'text-fg-muted hover:bg-bg-subtle/60'
                  }`}
                >
                  <UIcon name={c.icon} size={16} aria-hidden />
                  <span className="whitespace-nowrap sm:whitespace-normal">{c.title}</span>
                </button>
              ))}
            </div>
            <div className="min-h-[15rem] p-5" role="tabpanel" data-testid="showcase-panel" key={card.id}>
              <div className="flex items-center gap-2 text-brand-700 dark:text-brand-200">
                <UIcon name={card.icon} size={22} aria-hidden />
                <h2 className="text-lg font-semibold text-fg">{card.title}</h2>
              </div>
              <p className="mt-2 text-sm text-fg-muted">{card.line}</p>
              <ol className="mt-4 space-y-2">
                {card.example.map((e, n) => (
                  <li
                    key={e}
                    className="flex items-center gap-2 rounded-lg border border-border bg-bg-subtle/40 px-3 py-2 text-[13px] text-fg"
                    style={{ animation: `fadeInUp 0.45s ease ${n * 0.18}s both` }}
                  >
                    <span className="grid h-5 w-5 shrink-0 place-items-center rounded-full bg-brand-500/15 text-[11px] font-medium text-brand-700 dark:text-brand-200">{n + 1}</span>
                    {e}
                  </li>
                ))}
              </ol>
            </div>
          </div>
        </div>

        <div className="flex items-center justify-center gap-1.5" aria-hidden>
          {SHOWCASE.map((c, n) => (
            <span key={c.id} className={`h-1.5 rounded-full transition-all ${n === i ? 'w-5 bg-brand-500' : 'w-1.5 bg-border'}`} />
          ))}
        </div>

        <ul className="mx-auto flex max-w-xl flex-wrap items-center justify-center gap-x-5 gap-y-1 text-xs text-fg-muted" data-testid="install-steps">
          {STEPS.map((s, n) => (
            <li key={s} className={`flex items-center gap-1.5 ${n === step ? 'text-fg' : ''}`}>
              {n < step ? (
                <UIcon name="solar:check-circle-bold-duotone" size={14} className="text-success" aria-hidden />
              ) : n === step ? (
                <span className="h-3 w-3 animate-spin rounded-full border-2 border-brand-500 border-t-transparent" aria-hidden />
              ) : (
                <span className="h-3 w-3 rounded-full border border-border" aria-hidden />
              )}
              {s}
            </li>
          ))}
        </ul>

        {slow && (
          <p className="text-center text-xs text-fg-muted" data-testid="install-slow">
            This is taking longer than usual.{' '}
            {onRetry && (
              <button className="underline" onClick={onRetry}>
                Try again
              </button>
            )}
          </p>
        )}
      </div>
    </div>
  );
}

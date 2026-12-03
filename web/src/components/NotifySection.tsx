import { Button, Dropdown, UIcon } from '@equal-work/ui';
import { useState } from 'react';
import { useInbox } from './Inbox';
import { readNotifyPrefs, writeNotifyPrefs, type AccountLevel, type InboxNotifyPrefs } from '../lib/inboxNotify';
import { INTERRUPTS, setAllInterrupts, setInterrupt, useInterrupt, type InterruptKind } from '../lib/interrupts';

const LEVELS: { value: AccountLevel; label: string }[] = [
  { value: 'all', label: 'Everything' },
  { value: 'mentions', label: 'Mentions, DMs and urgent' },
  { value: 'none', label: 'Nothing' },
];

const GROUPS: { id: 'messages' | 'agents' | 'day'; title: string }[] = [
  { id: 'messages', title: 'Messages' },
  { id: 'agents', title: 'Your agents' },
  { id: 'day', title: 'Your day' },
];

/** One switch: a kind of thing that may interrupt you. */
function InterruptSwitch({ kind, label, help }: { kind: InterruptKind; label: string; help: string }) {
  const on = useInterrupt(kind);
  return (
    <li className="flex items-start gap-3 px-3 py-2.5">
      <div className="min-w-0 flex-1">
        <p className="text-[13px] text-fg">{label}</p>
        <p className="text-[12px] text-fg-muted">{help}</p>
      </div>
      <button
        type="button"
        role="switch"
        aria-checked={on}
        aria-label={label}
        onClick={() => setInterrupt(kind, !on)}
        data-testid={`interrupt-${kind}`}
        className={`relative mt-0.5 h-5 w-9 shrink-0 rounded-full transition-colors ${on ? 'bg-brand-500' : 'bg-bg-muted ring-1 ring-inset ring-border'}`}
      >
        <span className={`absolute top-0.5 h-4 w-4 rounded-full bg-white shadow transition-all ${on ? 'left-[1.1rem]' : 'left-0.5'}`} />
      </button>
    </li>
  );
}

/**
 * Preferences → Notifications: what may interrupt you, one switch for each kind. A kind switched off makes no pet card,
 * no hop, no banner and no toast; the thing itself stays where it is (the message in the Inbox, the answer in its agent).
 */
function InterruptsSection() {
  // Re-render when any switch moves, so Quiet mode's button and label follow.
  const states = INTERRUPTS.map((i) => useInterrupt(i.kind));
  const quiet = states.every((on) => !on);
  return (
    <section data-testid="interrupts">
      <div className="mb-2 flex items-start gap-3">
        <div className="min-w-0 flex-1">
          <h3 className="text-[13px] font-medium text-fg">What may interrupt you</h3>
          <p className="text-[12px] text-fg-muted">
            Switch off what you do not want to be told about. Nothing is lost: it is still in the Inbox, the agent or the draft. A send an agent is
            waiting for you to approve always shows, because the agent is stuck until you answer.
          </p>
        </div>
        <button
          type="button"
          onClick={() => setAllInterrupts(quiet)}
          data-testid="interrupts-quiet"
          className="shrink-0 rounded-lg border border-border/70 px-2.5 py-1 text-[12px] font-medium text-fg hover:bg-bg-muted"
        >
          {quiet ? 'Turn everything back on' : 'Quiet mode: all off'}
        </button>
      </div>
      {GROUPS.map((g) => (
        <div key={g.id} className="mb-3">
          <p className="mb-1 text-[12px] font-medium uppercase tracking-wide text-fg-subtle">{g.title}</p>
          <ul className="divide-y divide-border/50 rounded-lg border border-border/60">
            {INTERRUPTS.filter((i) => i.group === g.id).map((i) => (
              <InterruptSwitch key={i.kind} kind={i.kind} label={i.label} help={i.help} />
            ))}
          </ul>
        </div>
      ))}
    </section>
  );
}

/**
 * Preferences → Notifications (Inbox v2, D5): which new messages raise a
 * banner. Per account, a list of people who always get through, and quiet
 * hours. Kept on this device.
 */
export function NotifySection() {
  const inbox = useInbox();
  const [p, setP] = useState<InboxNotifyPrefs>(() => readNotifyPrefs());
  const [vip, setVip] = useState('');
  const save = (next: InboxNotifyPrefs) => {
    setP(next);
    writeNotifyPrefs(next);
  };
  const accounts = (inbox.data?.sources ?? []).filter((s) => s.connected);
  const label = (s: (typeof accounts)[number]) =>
    `${s.account || s.source}${s.account && (s.source === 'outlook' || s.source === 'teams') ? (s.source === 'outlook' ? ' · Mail' : ' · Chat') : ''}`;
  return (
    <div className="space-y-6" data-testid="notify-section">
      <InterruptsSection />
      <section>
        <h3 className="text-[13px] font-medium text-fg">New messages, per account</h3>
        <p className="mb-2 text-[12px] text-fg-muted">Banners for new mail and chats. Turn banners on or off altogether in General.</p>
        <ul className="divide-y divide-border/50 rounded-lg border border-border/60">
          {accounts.map((s) => {
            const conn = s.conn ?? s.source;
            return (
              <li key={conn} className="flex items-center gap-3 px-3 py-2">
                <span className="min-w-0 flex-1 truncate text-[13px] text-fg">{label(s)}</span>
                <Dropdown
                  className="w-56"
                  triggerSize="sm"
                  value={p.accounts[conn] ?? 'mentions'}
                  onChange={(v) => save({ ...p, accounts: { ...p.accounts, [conn]: v as AccountLevel } })}
                  options={LEVELS}
                />
              </li>
            );
          })}
        </ul>
      </section>

      <section>
        <h3 className="text-[13px] font-medium text-fg">People who always get through</h3>
        <p className="mb-2 text-[12px] text-fg-muted">A name or email. Their messages notify you whatever the account is set to.</p>
        <div className="flex flex-wrap gap-1.5">
          {p.vips.map((v) => (
            <span key={v} className="inline-flex items-center gap-1 rounded-full border border-border/70 px-2.5 py-0.5 text-[12px] text-fg">
              {v}
              <button type="button" aria-label={`Remove ${v}`} onClick={() => save({ ...p, vips: p.vips.filter((x) => x !== v) })} className="text-fg-subtle hover:text-fg">
                <UIcon name="solar:close-circle-linear" size={13} aria-hidden />
              </button>
            </span>
          ))}
        </div>
        <form
          className="mt-2 flex gap-2"
          onSubmit={(e) => {
            e.preventDefault();
            const v = vip.trim();
            if (v && !p.vips.includes(v)) save({ ...p, vips: [...p.vips, v] });
            setVip('');
          }}
        >
          <input value={vip} onChange={(e) => setVip(e.target.value)} placeholder="e.g. priya@acme.com" aria-label="Add a person" className="h-8 min-w-0 flex-1 rounded-lg border border-border/70 bg-bg px-2.5 text-[13px] text-fg placeholder:text-fg-subtle focus:border-brand-500/50 focus:outline-none" data-testid="vip-input" />
          <Button size="sm" variant="outline" type="submit" disabled={!vip.trim()}>Add</Button>
        </form>
      </section>

      <section>
        <label className="flex items-center gap-2 text-[13px] font-medium text-fg">
          <input type="checkbox" checked={p.quiet.on} onChange={(e) => save({ ...p, quiet: { ...p.quiet, on: e.target.checked } })} className="accent-brand-500" data-testid="quiet-on" />
          Quiet hours
        </label>
        <p className="mb-2 mt-0.5 text-[12px] text-fg-muted">No banners in this window. Messages still arrive in the Inbox.</p>
        <div className={`flex flex-wrap items-center gap-2 text-[13px] text-fg ${p.quiet.on ? '' : 'pointer-events-none opacity-50'}`}>
          From
          <input type="time" value={p.quiet.from} onChange={(e) => save({ ...p, quiet: { ...p.quiet, from: e.target.value } })} className="h-8 rounded-lg border border-border/70 bg-bg px-2 text-[13px]" aria-label="Quiet from" />
          to
          <input type="time" value={p.quiet.to} onChange={(e) => save({ ...p, quiet: { ...p.quiet, to: e.target.value } })} className="h-8 rounded-lg border border-border/70 bg-bg px-2 text-[13px]" aria-label="Quiet until" />
          <label className="ml-2 flex items-center gap-1.5 text-[12.5px] text-fg-muted">
            <input type="checkbox" checked={p.quiet.vipsBreakThrough} onChange={(e) => save({ ...p, quiet: { ...p.quiet, vipsBreakThrough: e.target.checked } })} className="accent-brand-500" />
            Still let the people above through
          </label>
        </div>
      </section>
    </div>
  );
}

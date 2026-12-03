import { Button, UIcon } from '@equal-work/ui';
import { useEffect, useState } from 'react';
import { dismissOutbox, onOutbox, undoOutbox, type OutboxNote } from '../lib/outbox';

/**
 * "Sending in 10s · Undo" at the bottom of the window (Inbox v2, B7).
 * Shown only while an email is held, then "Sent" for a moment. ⌘Z undoes.
 */
export function OutboxNoteBar() {
  const [note, setNote] = useState<OutboxNote | null>(null);
  useEffect(() => onOutbox(setNote), []);
  useEffect(() => {
    if (note?.state !== 'waiting') return;
    const onKey = (e: KeyboardEvent) => {
      if ((e.metaKey || e.ctrlKey) && !e.shiftKey && e.key.toLowerCase() === 'z') {
        const t = e.target as HTMLElement | null;
        if (t && (t.isContentEditable || t.tagName === 'INPUT' || t.tagName === 'TEXTAREA')) return;
        e.preventDefault();
        e.stopPropagation();
        void undoOutbox();
      }
    };
    window.addEventListener('keydown', onKey, true);
    return () => window.removeEventListener('keydown', onKey, true);
  }, [note?.state]);
  if (!note) return null;
  const text =
    note.state === 'waiting'
      ? `Sending in ${note.secondsLeft}s`
      : note.state === 'sent'
        ? 'Sent'
        : note.state === 'cancelled'
          ? 'Not sent. Your text is back in the composer.'
          : `Not sent: ${note.error ?? 'something went wrong'}`;
  return (
    <div className="pointer-events-none fixed inset-x-0 bottom-5 z-50 flex justify-center" data-testid="outbox-note">
      <div role="status" aria-live="polite"
        className={`pointer-events-auto flex items-center gap-3 rounded-full border bg-bg-elevated py-1.5 pl-4 pr-1.5 text-[13px] shadow-xl ${note.state === 'failed' ? 'border-danger/50' : 'border-border/80'}`}>
        <UIcon name={note.state === 'sent' ? 'solar:check-circle-bold-duotone' : note.state === 'failed' ? 'solar:danger-triangle-bold-duotone' : 'solar:letter-unread-linear'} size={16}
          className={note.state === 'sent' ? 'text-success' : note.state === 'failed' ? 'text-danger' : 'text-brand-400'} aria-hidden />
        <span className="text-fg">{text}</span>
        <span className="max-w-[18rem] truncate text-fg-subtle">{note.label}</span>
        {note.state === 'waiting' ? (
          <Button size="sm" variant="outline" onClick={() => void undoOutbox()} data-testid="outbox-undo">Undo</Button>
        ) : (
          <button type="button" onClick={dismissOutbox} aria-label="Close" className="grid h-7 w-7 place-items-center rounded-full text-fg-subtle hover:bg-bg-muted">
            <UIcon name="solar:close-circle-linear" size={15} aria-hidden />
          </button>
        )}
      </div>
    </div>
  );
}

/**
 * Who an email will reach that the sender may not have meant (Inbox v2, B10):
 * addresses outside their own domains, and a large list. Empty means send
 * without asking.
 */
export function sendWarnings(recipients: string[], myDomains: string[]): string[] {
  const addr = (a: string) => (a.match(/<([^>]+)>/)?.[1] ?? a).trim().toLowerCase();
  const domain = (a: string) => addr(a).split('@')[1] ?? '';
  const mine = new Set(myDomains.map((d) => d.toLowerCase()).filter(Boolean));
  const unique = [...new Set(recipients.map(addr).filter(Boolean))];
  const outside = mine.size ? unique.filter((a) => !mine.has(domain(a))) : [];
  const out: string[] = [];
  if (outside.length) {
    const names = outside.slice(0, 3).join(', ') + (outside.length > 3 ? ` and ${outside.length - 3} more` : '');
    out.push(`${outside.length === 1 ? 'This goes' : `${outside.length} people are`} outside your organisation: ${names}.`);
  }
  if (unique.length > 10) out.push(`This goes to ${unique.length} people.`);
  return out;
}

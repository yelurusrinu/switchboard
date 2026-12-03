import { useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { UIcon } from '@equal-work/ui';
import { api } from '../lib/api';

/**
 * The earlier emails under a reply, shown where you write it. Whoever gets the email sees the conversation so far under
 * your words (as in Gmail), which is what keeps a client in the picture; this shows exactly that, and a checkbox decides
 * whether it goes. On by default: leaving it out is the choice you make on purpose.
 *
 * Gmail builds this trail here and so can show it. Outlook adds the conversation itself when it sends, so there is
 * nothing to preview there; the choice is still offered, and honoured.
 */
export function MailTrail({
  itemId,
  include,
  onInclude,
  compact = false,
  testId = 'mail-trail',
}: {
  itemId: string;
  include: boolean;
  onInclude: (on: boolean) => void;
  compact?: boolean;
  testId?: string;
}) {
  const trail = useQuery({ queryKey: ['inbox-trail', itemId], queryFn: () => api.inboxTrail(itemId), staleTime: 60_000, retry: 0 });
  const [open, setOpen] = useState(false);
  const messages = trail.data?.messages ?? [];
  const shown = trail.data?.supported ?? false;
  const count = messages.length;
  // Nothing to say while it loads, or for a thread with no earlier emails (a first message).
  if (trail.isLoading || (shown && count === 0 && trail.isSuccess)) return null;
  return (
    <div className="border-t border-border/50 px-3.5 py-2 text-[12.5px]" data-testid={testId} data-include={include ? '1' : '0'}>
      <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
        <label className="inline-flex cursor-pointer items-center gap-2 text-fg-muted hover:text-fg">
          <input type="checkbox" checked={include} onChange={(e) => onInclude(e.target.checked)} className="h-3.5 w-3.5 accent-brand-500" data-testid={`${testId}-include`} />
          Include the earlier emails
          {shown && count > 0 && <span className="text-fg-subtle">({count})</span>}
        </label>
        {shown && count > 0 && (
          <button type="button" onClick={() => setOpen((v) => !v)} aria-expanded={open} className="inline-flex items-center gap-1 text-fg-subtle hover:text-fg" data-testid={`${testId}-toggle`}>
            <UIcon name={open ? 'solar:alt-arrow-down-linear' : 'solar:alt-arrow-right-linear'} size={12} aria-hidden />
            {open ? 'Hide' : 'Show what goes under your reply'}
          </button>
        )}
        {!include && <span className="text-warning" data-testid={`${testId}-off`}>{compact ? 'Not included' : 'They will not see the conversation so far.'}</span>}
      </div>
      {!shown && include && !compact && <p className="mt-1 text-[11.5px] text-fg-subtle">Outlook adds the conversation under your reply itself.</p>}
      {open && shown && (
        <div className={`mt-2 max-h-64 space-y-2 overflow-y-auto rounded-lg border border-border/50 bg-bg-muted/30 p-2.5 ${include ? '' : 'opacity-50'}`} data-testid={`${testId}-body`}>
          {messages.map((m, i) => (
            <div key={i} className="border-l-2 border-border pl-2.5">
              <p className="text-[11.5px] text-fg-subtle">{m.lead}</p>
              <p className="mt-0.5 line-clamp-6 whitespace-pre-wrap break-words text-[12.5px] text-fg-muted">{m.text}</p>
            </div>
          ))}
          {(trail.data?.cut ?? 0) > 0 && <p className="text-[11.5px] text-fg-subtle">{trail.data!.cut} older {trail.data!.cut === 1 ? 'email is' : 'emails are'} left out to keep this one a sensible size.</p>}
        </div>
      )}
    </div>
  );
}

import { Button, Spinner, UIcon } from '@equal-work/ui';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { useState } from 'react';
import { api, type MemoryReviewItem } from '../lib/api';
import { MemoryRow } from './MemoryRow';

/**
 * A pass over the memories worth a second look.
 *
 * Editing one memory assumes you already know which one is wrong. This is for
 * the other case, which is the common one: a store that has quietly grown to
 * two thousand entries and nobody has ever looked at it.
 *
 * What it does not do is sort by age. That was the obvious idea and measuring
 * a real store killed it — the oldest memory there was 27 days old and the
 * median was 8, so an "oldest first" list would have been arbitrary. The two
 * signals that did separate anything, on the same store:
 *
 *   - 70 pairs sharing more than 80% of their words. The agent re-records what
 *     it already knows and then retrieves both copies.
 *   - 95 memories the agent itself marked below 0.35 confidence, 37 never
 *     retrieved since. The clearest was "the working directory is /tmp".
 *
 * Both are things the agent said about its own memories, which matters,
 * because the user is being asked to delete something on the strength of them.
 */

const REASON: Record<
  MemoryReviewItem['reason'],
  { icon: string; tone: string; title: string; why: string }
> = {
  duplicate: {
    icon: 'solar:copy-bold-duotone',
    tone: 'text-warning',
    title: 'Says nearly the same thing as another',
    why: 'Both get retrieved, so the agent reads the same fact twice. Keep whichever is clearer.',
  },
  unsure: {
    icon: 'solar:question-circle-bold-duotone',
    tone: 'text-fg-subtle',
    title: 'Recorded as a guess, never used since',
    why: 'The agent was unsure when it wrote this and has never needed it. Often a detail that was only true for one session.',
  },
};

export function MemoryReview({ onClose }: { onClose: () => void }) {
  const queryClient = useQueryClient();
  const review = useQuery({
    queryKey: ['memories', 'review'],
    queryFn: api.memoriesToReview,
    // Scanning every store is not free, and the answer does not change while
    // you are reading it.
    staleTime: 60_000,
  });

  if (review.isLoading) {
    return (
      <div className="flex items-center justify-center py-8">
        <Spinner size="sm" label="Looking through the memories" />
      </div>
    );
  }

  const items = review.data?.items ?? [];
  const total = review.data?.total ?? 0;

  if (items.length === 0) {
    return (
      <div className="space-y-3 py-6 text-center">
        <UIcon
          name="solar:check-circle-bold-duotone"
          size={24}
          className="text-success"
          aria-hidden
        />
        <p className="text-[13px] text-fg">Nothing needs a second look.</p>
        <p className="text-[12px] text-fg-muted">
          All {total.toLocaleString()} memories are distinct, or have earned their place by being
          used.
        </p>
        <Button size="sm" variant="ghost" onClick={onClose}>
          Close
        </Button>
      </div>
    );
  }

  return (
    <div className="space-y-3">
      <p className="text-[12px] text-fg-muted">
        {/* The denominator matters: it says this is a shortlist, not a verdict
            on the store as a whole. */}
        {items.length} of {total.toLocaleString()} memories are worth a look. Nothing is deleted
        unless you say so.
      </p>

      <ul className="space-y-2">
        {items.map((item) => (
          <ReviewCard
            key={item.id}
            item={item}
            onChanged={() => {
              void queryClient.invalidateQueries({ queryKey: ['memories', 'review'] });
              void queryClient.invalidateQueries({ queryKey: ['insights'] });
            }}
          />
        ))}
      </ul>
    </div>
  );
}

/**
 * One thing to decide about.
 *
 * A duplicate shows both halves, because the question is which of the two to
 * keep and that cannot be answered from one of them.
 */
function ReviewCard({ item, onChanged }: { item: MemoryReviewItem; onChanged: () => void }) {
  const [dismissed, setDismissed] = useState(false);
  const reason = REASON[item.reason];

  const remove = useMutation({
    mutationFn: (id: string) => api.deleteMemory(id),
    onSuccess: onChanged,
  });

  // Kept out of the list once decided, rather than vanishing under the cursor
  // as the query refetches and everything below shifts up a row.
  if (dismissed) return null;

  return (
    <li className="rounded-lg border border-border/60 bg-bg/40 p-2">
      <p className="flex items-start gap-1.5">
        <UIcon name={reason.icon} size={14} className={`mt-0.5 shrink-0 ${reason.tone}`} aria-hidden />
        <span className="min-w-0">
          <span className="block text-[12px] font-medium text-fg">{reason.title}</span>
          <span className="block text-[12px] text-fg-muted">{reason.why}</span>
        </span>
      </p>

      <ul className="mt-2 space-y-1.5 border-t border-border/40 pt-2">
        <MemoryRow memory={item} />
        {item.counterpart && (
          <>
            <li className="text-[12px] font-medium uppercase tracking-wide text-fg-subtle">
              and
            </li>
            <MemoryRow memory={item.counterpart} />
          </>
        )}
      </ul>

      <div className="mt-2 flex items-center gap-1.5">
        {/* "Keep both" rather than a bare dismiss: this is a decision, and the
            list should not ask again next time by implying no answer. */}
        <Button size="sm" variant="ghost" onClick={() => setDismissed(true)}>
          {item.counterpart ? 'Keep both' : 'Keep'}
        </Button>
        {item.counterpart && (
          // Only for a pair, where deleting one is safe because the fact
          // survives in the other. For a lone memory the row's own Forget
          // control is the way, and it confirms first.
          <Button
            size="sm"
            variant="ghost"
            disabled={remove.isPending}
            onClick={() => {
              remove.mutate(item.counterpart!.id);
              setDismissed(true);
            }}
          >
            {remove.isPending ? 'Forgetting…' : 'Forget the second'}
          </Button>
        )}
      </div>
    </li>
  );
}

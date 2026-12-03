import { memo, useEffect, useLayoutEffect, useRef } from 'react';
import { EmptyState, Spinner } from '@equal-work/ui';
import { useVirtualizer } from '@tanstack/react-virtual';
import type { Entry } from '../lib/transcript';

/**
 * Virtualized transcript.
 *
 * A real session on this machine holds 656 messages and 11 MB of transcript;
 * rendering every entry produced a 73,000-character DOM for one session. Only
 * the visible window is mounted here, so a long session costs the same as a
 * short one.
 *
 * Entries vary wildly in height (a one-line reply, a collapsed tool call, a long
 * markdown answer), so heights are measured rather than assumed.
 */
interface Props {
  entries: Entry[];
  loading: boolean;
  renderEntry: (entry: Entry) => React.ReactNode;
  /**
   * Identifies the conversation. When it changes the view jumps to the newest
   * message, because opening a session should show where the agent is now, not
   * where it started.
   */
  conversationId?: string;
}

/**
 * Memoised so typing in the composer, which re-renders the session screen on
 * every key, does not also re-run the virtualizer over a long transcript. The
 * caller keeps `renderEntry` stable for exactly this reason.
 */
export const VirtualTranscript = memo(function VirtualTranscript({
  entries,
  loading,
  renderEntry,
  conversationId,
}: Props) {
  const scrollRef = useRef<HTMLDivElement>(null);
  // Whether the view is following new output. Scrolling up to read must not be
  // interrupted by an agent that keeps talking.
  const pinnedToBottom = useRef(true);
  const lastCount = useRef(entries.length);
  // Rows are measured after they mount, so the first scroll lands on estimated
  // heights and drifts. Stay in "jump to the end" mode until the height stops
  // changing rather than scrolling once and hoping.
  const settlingInitialScroll = useRef(true);

  const virtualizer = useVirtualizer({
    count: entries.length,
    getScrollElement: () => scrollRef.current,
    // A first guess only; measureElement corrects it per row.
    estimateSize: () => 80,
    // Render a little beyond the viewport so scrolling does not flash blank.
    overscan: 8,
    getItemKey: (index) => entries[index]?.id ?? index,
  });

  // A different session is a different conversation: follow its newest message.
  useLayoutEffect(() => {
    pinnedToBottom.current = true;
    settlingInitialScroll.current = true;
  }, [conversationId]);

  // Keep pinning to the true bottom while rows report their real heights.
  //
  // Worth being honest about how much this earns. Removing it entirely and
  // rebuilding, the real-browser check still lands 0px from the bottom on a
  // fresh open, on a reload, and on a switch between sessions: the
  // follow-new-output effect below already fires when entries first arrive,
  // because pinnedToBottom starts true. So this is a belt-and-braces pass, not
  // the mechanism.
  //
  // It is kept because the two do different things. That effect reacts to the
  // entry count changing; this one re-pins while measured heights change the
  // total size underneath a stable count, which is the case a slow-measuring
  // row would produce. The cost is one assignment per size change for 250ms.
  const totalSize = virtualizer.getTotalSize();
  useLayoutEffect(() => {
    if (!settlingInitialScroll.current || loading || entries.length === 0) return;
    const el = scrollRef.current;
    if (!el) return;
    el.scrollTop = el.scrollHeight;
    // Measurement settles within a frame or two; release the override then so
    // the user can scroll up without being dragged back down.
    const timer = window.setTimeout(() => {
      settlingInitialScroll.current = false;
    }, 250);
    return () => window.clearTimeout(timer);
  }, [conversationId, loading, entries.length, totalSize]);

  // Follow new output only while already at the bottom. useLayoutEffect so the
  // scroll happens before paint and the view does not visibly jump.
  useLayoutEffect(() => {
    if (entries.length === lastCount.current) return;
    lastCount.current = entries.length;
    if (!pinnedToBottom.current || entries.length === 0) return;
    virtualizer.scrollToIndex(entries.length - 1, { align: 'end' });
  }, [entries.length, virtualizer]);

  // A streaming entry grows in place without changing the count, so the pinned
  // view has to keep up with it too.
  const lastEntry = entries[entries.length - 1];
  useEffect(() => {
    if (!pinnedToBottom.current || !lastEntry?.streaming) return;
    const el = scrollRef.current;
    if (el) el.scrollTop = el.scrollHeight;
  }, [lastEntry?.text, lastEntry?.streaming]);

  if (loading) {
    return (
      <div className="flex flex-1 items-center justify-center">
        <Spinner size="sm" label="Loading transcript" />
      </div>
    );
  }

  if (entries.length === 0) {
    return (
      <div className="flex flex-1 items-center justify-center p-6">
        <EmptyState title="No messages yet" description="Send a prompt to start this agent." />
      </div>
    );
  }

  const items = virtualizer.getVirtualItems();

  return (
    <div
      ref={scrollRef}
      /* Named, so a browser check can address the transcript's scroller
         directly rather than guessing at the tallest scrollable element. */
      data-transcript-scroll=""
      onScroll={(event) => {
        const el = event.currentTarget;
        // A scroll caused by our own settling pass must not be read as intent.
        if (settlingInitialScroll.current) return;
        pinnedToBottom.current = el.scrollHeight - el.scrollTop - el.clientHeight < 60;
      }}
      // No fill. This was very slightly recessed against the header and
      // composer, which only reads as a recess when those two are themselves
      // filled. With the chrome transparent it became the last tinted rectangle
      // in the pane, and a 10%-opacity wash over the page backdrop is a
      // smudge rather than a surface. The header and footer borders already say
      // where the transcript begins and ends.
      className="relative flex-1 overflow-y-auto px-6 py-5"
      // The transcript updates continuously; announcing every token would flood
      // a screen reader, so changes are not announced from here.
      aria-label="Conversation"
      role="log"
      aria-live="off"
    >
      {/* A centred column with a maximum width. On a 1512px display the
          conversation used to start hard against the sidebar and trail off into
          empty space; centring it puts the reading material where the eye
          already is. */}
      <div className="relative mx-auto w-full max-w-4xl" style={{ height: totalSize }}>
        {items.map((item) => (
          <div
            key={item.key}
            data-index={item.index}
            // measureElement reports each row's real height, which is what makes
            // mixed content scroll smoothly.
            ref={virtualizer.measureElement}
            // Spacing follows the content. A run of tool calls is one action in
            // the reader's mind, so those rows sit close together; prose and
            // messages get room to breathe. A uniform gap made a dozen tool rows
            // look like a dozen separate events.
            className={[
              'absolute left-0 top-0 w-full',
              entries[item.index]?.kind === 'tool' ? 'pb-0.5' : 'pb-4',
            ].join(' ')}
            style={{ transform: `translateY(${item.start}px)` }}
          >
            {renderEntry(entries[item.index])}
          </div>
        ))}
      </div>
    </div>
  );
});

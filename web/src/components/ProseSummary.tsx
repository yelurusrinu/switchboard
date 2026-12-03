import { useState } from 'react';

/**
 * A long piece of agent prose, made scannable.
 *
 * The plan's "user intention" is one paragraph the agent wrote to itself, and
 * on a real session it was 1,647 characters — sixty lines in a 284px pane,
 * pushing everything else off the screen. It is the first thing in the panel
 * and it buried the todo list, which is the part you actually check.
 *
 * Two things happen here, and they are separate problems that looked like one.
 *
 * The first is length: only the opening is shown, with the rest behind a
 * control. Nothing is truncated away permanently, because this is the agent's
 * own account of what it thinks it was asked to do, and that is worth reading
 * when a session has gone wrong.
 *
 * The second is shape. Agent prose is written as one paragraph but is nearly
 * always a sequence of steps — "I did X. Then Y. Had I not, Z." — so it is
 * split on sentence boundaries and shown as points. That is a presentation
 * choice, not a rewrite: every sentence survives, in order.
 */

/**
 * Where to break a paragraph into points.
 *
 * A full stop, question mark or exclamation followed by a space and a capital.
 * Deliberately not a bare `.`, which would split "scan_export.py" and every
 * version number and abbreviation in a technical paragraph — the exact
 * vocabulary these paragraphs are full of.
 */
const SENTENCE_END = /(?<=[.!?])\s+(?=[A-Z(])/;

/**
 * Below this, a paragraph is left alone.
 *
 * Roughly four lines in this pane. Splitting a short paragraph into bullets
 * adds furniture around something that was already one glance.
 */
const LONG_ENOUGH_TO_SPLIT = 220;

/** How much is shown before "More". About the length of an opening claim. */
const POINTS_SHOWN = 2;

export function ProseSummary({
  text,
  className = '',
}: {
  text: string;
  className?: string;
}) {
  const [expanded, setExpanded] = useState(false);

  const trimmed = text.trim();
  if (!trimmed) return null;

  // Short enough to read as it stands.
  if (trimmed.length < LONG_ENOUGH_TO_SPLIT) {
    return <p className={`whitespace-pre-wrap break-words ${className}`}>{trimmed}</p>;
  }

  const points = trimmed.split(SENTENCE_END).filter((s) => s.trim());

  /*
   * One enormous sentence is still one sentence.
   *
   * Splitting found nothing to split on, so there are no points to show; it
   * gets the same expand control against the raw text rather than a bullet
   * list of one item, which would claim a structure that is not there.
   */
  if (points.length < 2) {
    return (
      <div className={className}>
        <p className={expanded ? 'whitespace-pre-wrap break-words' : 'line-clamp-4 break-words'}>
          {trimmed}
        </p>
        <MoreButton expanded={expanded} onToggle={() => setExpanded((v) => !v)} />
      </div>
    );
  }

  const shown = expanded ? points : points.slice(0, POINTS_SHOWN);
  const hidden = points.length - shown.length;

  return (
    <div className={className}>
      <ul className="space-y-1">
        {shown.map((point, index) => (
          <li key={index} className="flex gap-1.5">
            {/* A dash rather than a bullet glyph: these are sentences from a
                paragraph, not a list the agent chose to write. */}
            <span className="select-none text-fg-subtle" aria-hidden>
              –
            </span>
            {/* `break-words` because these paragraphs carry base64 ids, long
                paths and UUIDs, which have nothing to wrap on and were running
                off the right edge of the pane. */}
            <span className="min-w-0 break-words">{point.trim()}</span>
          </li>
        ))}
      </ul>
      {/* One control, which reads "More (12)" collapsed and "Less" open. Two
          buttons meant both showed at once while expanded. */}
      {(hidden > 0 || expanded) && (
        <MoreButton
          expanded={expanded}
          hidden={hidden}
          onToggle={() => setExpanded((v) => !v)}
        />
      )}
    </div>
  );
}

function MoreButton({
  expanded,
  hidden,
  onToggle,
}: {
  expanded: boolean;
  hidden?: number;
  onToggle: () => void;
}) {
  return (
    <button
      type="button"
      onClick={onToggle}
      className="mt-1 text-[12px] text-fg-muted underline-offset-2 transition-colors hover:text-fg hover:underline"
    >
      {expanded ? 'Less' : hidden ? `More (${hidden})` : 'More'}
    </button>
  );
}

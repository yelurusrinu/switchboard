import { useState } from 'react';
import type { Entry } from '../lib/transcript';
import { StateIndicator } from './StateIndicator';

/**
 * One tool call.
 *
 * Deliberately the quietest thing in the transcript. A turn produces one line of
 * prose and a dozen tool calls, and this used to render each as a full-width
 * bordered bar reading "Tool result / Show output": on a real session the pane was
 * a stack of near-identical bars with the agent's actual words squeezed between
 * them. The information is worth keeping and worth being able to open, but it is
 * not worth being the first thing the eye lands on.
 *
 * So: one compact line, no border until hovered, sized to its content rather
 * than to the pane. It reads as a footnote, which is what it is.
 *
 * Large outputs are the norm, not the exception. §38 and §103 require collapsed,
 * truncated, lazily rendered results: a command can print megabytes, and putting
 * that in the DOM stalls the browser.
 */

/** Characters revealed per step. */
const CHUNK = 4000;

/**
 * Status as a shape.
 *
 * Reuses the session-state indicators rather than drawing a second set: a
 * spinner that means "working" in the sidebar should mean the same thing here,
 * and two hand-drawn spinners would drift apart the first time one was touched.
 */
function StatusDot({ status }: { status: 'RUNNING' | 'SUCCESS' | 'FAILED' }) {
  const kind = status === 'RUNNING' ? 'running' : status === 'FAILED' ? 'error' : 'completed';
  return <StateIndicator kind={kind} size={12} className={status === 'SUCCESS' ? 'opacity-60' : undefined} />;
}

/** First line of an output, for the collapsed preview. */
function summarize(body: string): string {
  const line = body.trim().split('\n')[0] ?? '';
  return line.length > 90 ? `${line.slice(0, 90)}…` : line;
}

export function ToolEntry({ entry }: { entry: Entry }) {
  const [expanded, setExpanded] = useState(false);
  // How much of the body is currently allowed into the DOM. Expanding reveals a
  // chunk at a time rather than the whole thing: an earlier version passed the
  // full string once expanded, which made the truncation decorative.
  const [limit, setLimit] = useState(CHUNK);

  const tool = entry.tool;
  if (!tool) return null;

  const body = tool.error || tool.output || '';
  const shown = body.slice(0, limit);
  const remaining = body.length - shown.length;
  const preview = summarize(body);

  return (
    <div
      className={[
        'rounded-lg border text-[13px] transition-colors',
        expanded
          ? 'border-border/70 bg-bg-subtle/40'
          : 'border-transparent hover:border-border/60 hover:bg-bg-subtle/30',
      ].join(' ')}
    >
      <button
        type="button"
        onClick={() => setExpanded((value) => !value)}
        // Only clickable when there is something to reveal; a control that does
        // nothing is worse than no control.
        disabled={!body}
        className="group flex w-full items-center gap-2 px-2 py-1 text-left disabled:cursor-default"
        aria-expanded={expanded}
      >
        <StatusDot status={tool.status} />

        {tool.name ? (
          <span className="shrink-0 font-mono text-[12px] text-fg-muted">{tool.name}</span>
        ) : null}
        {/* No name at all is the persisted-history case, and jcode supplies none
            there. Rather than print the word "tool" on every one of a dozen rows,
            which said nothing and read as noise, the status shape carries it and
            the label is announced only to assistive technology. */}
        {!tool.name && <span className="sr-only">Tool result</span>}

        {/* The first line of the result, inline. This is the whole point of the
            redesign: a collapsed call now tells you something, so opening it is a
            choice rather than the only way to learn anything. */}
        {!expanded && preview && (
          <span className="min-w-0 flex-1 truncate font-mono text-[12px] text-fg-subtle">
            {preview}
          </span>
        )}

        {body && (
          <span className="ml-auto shrink-0 text-[12px] text-fg-subtle opacity-0 transition-opacity group-hover:opacity-100 group-focus-visible:opacity-100">
            {expanded ? 'hide' : 'open'}
          </span>
        )}
      </button>

      {expanded && body && (
        <div className="border-t border-border/70 px-2 py-2">
          <pre className="max-h-96 overflow-auto whitespace-pre-wrap break-words font-mono text-[12px] leading-relaxed text-fg-muted">
            {shown}
          </pre>

          {remaining > 0 && (
            <div className="mt-1 flex items-center gap-3">
              <p className="text-[12px] text-fg-subtle">
                Showing {shown.length.toLocaleString()} of {body.length.toLocaleString()} characters.
              </p>
              <button
                type="button"
                onClick={() => setLimit((value) => value + CHUNK * 4)}
                className="text-[12px] text-brand-300 hover:underline"
              >
                Show more
              </button>
            </div>
          )}

          <button
            type="button"
            // Copy always takes the whole output, even when the DOM shows a slice:
            // the user asked for the result, not for what happens to be rendered.
            onClick={() => void navigator.clipboard?.writeText(body)}
            className="mt-2 text-[12px] text-brand-300 hover:underline"
          >
            Copy output
          </button>
        </div>
      )}
    </div>
  );
}

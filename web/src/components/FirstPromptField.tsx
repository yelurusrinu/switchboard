import { useCallback, useRef, useState } from 'react';
import { UIcon } from '@equal-work/ui';
import { useDictation } from '../lib/useDictation';
import { PromptEditor } from './PromptEditor';
import { TextWandButton, WandError, usePromptWand } from './TextWand';

/**
 * The first prompt, with the same affordances as the composer.
 *
 * This was a single-line `Input`, which is the wrong shape for what people
 * actually type here: the first prompt is usually the longest one of a
 * session, because it carries the whole task. A one-line box meant writing a
 * paragraph through a slot, with no way to read it back before starting a
 * session that would act on it.
 *
 * It is deliberately not the composer itself. The composer is bound to a live
 * session: it queues while a turn runs, resolves @-mentions against that
 * session's files, and keeps prompt history. None of that exists yet here, and
 * hauling it in would mean a component that has to defend against half its own
 * features being absent. What is shared is what matters, and both are lifted
 * from the same places: dictation from `useDictation`, expansion from
 * `PromptEditor`.
 */
export function FirstPromptField({
  value,
  onChange,
  onSubmit,
  id = 'prompt',
}: {
  value: string;
  onChange: (text: string) => void;
  /** Enter without a modifier, matching the composer. */
  onSubmit?: () => void;
  id?: string;
}) {
  const [expanded, setExpanded] = useState(false);
  const box = useRef<HTMLTextAreaElement>(null);
  const wand = usePromptWand({ boxRef: box, value, setValue: onChange, about: 'the first message of a new coding session' });

  // Held in a ref because the recorder captures this callback when recording
  // starts; appending to the value as it was then would discard anything typed
  // while speaking.
  const valueRef = useRef(value);
  valueRef.current = value;

  const dictation = useDictation(
    useCallback(
      (text: string) => {
        const current = valueRef.current.trimEnd();
        onChange(current ? `${current} ${text}` : text);
        box.current?.focus();
      },
      [onChange],
    ),
  );

  return (
    <div>
      <label className="mb-1 block text-xs font-medium text-fg-muted" htmlFor={id}>
        First prompt (optional)
      </label>

      <div className="relative">
        <textarea
          id={id}
          ref={box}
          value={value}
          onChange={(event) => onChange(event.target.value)}
          onKeyDown={(event) => {
            // Enter sends, Shift+Enter breaks the line: the same contract as
            // the composer, so the habit carries over.
            if (event.key === 'Enter' && !event.shiftKey && !event.nativeEvent.isComposing) {
              event.preventDefault();
              onSubmit?.();
            }
          }}
          rows={3}
          placeholder="What should the agent do?"
          // Right padding clears the two buttons stacked in the corner.
          className="w-full resize-y rounded-lg border border-border bg-bg-subtle/60 py-2 pl-3 pr-24 text-sm text-fg placeholder:text-fg-subtle focus:border-brand-500/50 focus:outline-none focus:ring-2 focus:ring-brand-500/20"
        />

        {/* Inside the field rather than under it: they act on this text, and a
            row of controls below would read as belonging to the dialog. */}
        <div className="absolute right-9 top-1.5"><TextWandButton wand={wand} testId="first-prompt-wand" /></div>
        <div className="absolute right-1.5 top-1.5 flex flex-col gap-0.5">
          {/* Only when a local speech server answered: a mic that can only
              ever fail is worse than no mic at all. */}
          {dictation.available && (
            <button
              type="button"
              onClick={() => dictation.toggle()}
              disabled={dictation.state === 'transcribing'}
              aria-pressed={dictation.state === 'recording'}
              aria-label={
                dictation.state === 'recording' ? 'Stop recording' : 'Dictate this prompt'
              }
              title={
                dictation.state === 'recording'
                  ? 'Stop recording'
                  : dictation.state === 'transcribing'
                    ? 'Transcribing…'
                    : 'Dictate'
              }
              className={[
                'rounded-md p-1 transition',
                dictation.state === 'recording'
                  ? 'bg-danger/15 text-danger'
                  : 'text-fg-subtle hover:bg-bg-muted hover:text-fg',
              ].join(' ')}
            >
              <UIcon
                name={
                  dictation.state === 'recording'
                    ? 'solar:stop-circle-bold-duotone'
                    : 'solar:microphone-3-bold-duotone'
                }
                size={14}
                aria-hidden
              />
            </button>
          )}
          <button
            type="button"
            onClick={() => setExpanded(true)}
            aria-label="Expand this prompt into a larger editor"
            title="Expand"
            className="rounded-md p-1 text-fg-subtle transition hover:bg-bg-muted hover:text-fg"
          >
            <UIcon name="solar:maximize-square-3-linear" size={14} aria-hidden />
          </button>
        </div>
      </div>

      {dictation.error && <p className="mt-1 text-xs text-danger">{dictation.error}</p>}
      <WandError error={wand.error} />

      {/* The same editor the composer expands into, so a long first prompt gets
          the markdown preview too. Submitting here only writes the text back:
          the session is created by the dialog's own button, because expanding
          to read something through is not the same as agreeing to start. */}
      <PromptEditor
        open={expanded}
        onClose={() => setExpanded(false)}
        value={value}
        title="Compose the first prompt"
        submitLabel="Done"
        label="First prompt"
        note="Markdown is supported. This is the message the session starts with."
        onSubmit={(text) => {
          onChange(text);
          setExpanded(false);
        }}
      />
    </div>
  );
}

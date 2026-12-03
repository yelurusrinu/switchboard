import { useCallback, useEffect, useRef, useState } from 'react';
import { Button, MarkdownView, Modal, UIcon } from '@equal-work/ui';
import { useDictation } from '../lib/useDictation';

interface Props {
  open: boolean;
  onClose: () => void;
  /** The text to start from. */
  value: string;
  /** Called with the edited text. */
  onSubmit: (text: string) => void;
  title: string;
  description?: string;
  submitLabel: string;
  pending?: boolean;
  /** Shown under the editor, e.g. what submitting will do to a running turn. */
  note?: string;
  /**
   * The editor's accessible name.
   *
   * Two of these can be mounted at once, and a shared placeholder made them
   * indistinguishable to assistive tech and to anything else addressing the
   * page by name. Naming each for its job separates them.
   */
  label: string;
  /**
   * Session terms used to bias speech recognition, passed straight through to
   * dictation. Absent simply means no biasing.
   */
  speechVocabulary?: string;
  /**
   * Called when text arrives by speech, so the caller can note that part of
   * this prompt was dictated. The composer frames dictated messages for the
   * agent, and expanding the editor should not quietly lose that.
   */
  onDictated?: () => void;
}

/**
 * A roomy editor for a prompt, with a markdown preview.
 *
 * The composer is two rows tall, which is right for a sentence and wrong for
 * the long, structured prompts people actually write for an agent: a list of
 * requirements, a pasted stack trace, a spec. Reading one back in a two-line
 * box means scrolling a slot, so mistakes go unnoticed until after sending.
 *
 * Preview rather than a live-formatted editor. Editing markdown in a rendered
 * surface fights the writer over every keystroke, and the agent receives the
 * source text regardless, so what matters is being able to *check* the
 * formatting, not to type inside it. Editing stays in a plain textarea, where
 * selection, undo, and paste all behave the way muscle memory expects.
 *
 * Used for two things that need the same affordance: expanding the composer,
 * and correcting the prompt a turn is already running.
 */
export function PromptEditor({
  open,
  onClose,
  value,
  onSubmit,
  title,
  description,
  submitLabel,
  pending,
  note,
  label,
  speechVocabulary,
  onDictated,
}: Props) {
  const [text, setText] = useState(value);
  const [previewing, setPreviewing] = useState(false);
  const box = useRef<HTMLTextAreaElement>(null);
  // Held in a ref because the recorder captures this callback at start, and
  // appending to the text as it was when recording began would discard
  // anything typed while speaking.
  const textRef = useRef(text);
  textRef.current = text;

  /**
   * Dictation, the same as the composer has.
   *
   * The whole point of this editor is the long, structured prompts that are
   * awkward to type, which is exactly when speaking is most useful. Offering
   * the mic only on the two-row composer meant expanding the box to write
   * something substantial silently took the microphone away.
   *
   * Appends rather than replaces, matching the composer: speaking after typing
   * should extend the sentence, not destroy it.
   */
  const dictation = useDictation(
    useCallback(
      (spoken: string) => {
        const current = textRef.current.trimEnd();
        setText(current ? `${current} ${spoken}` : spoken);
        onDictated?.();
        // Back to the text, so the next thing typed lands where the user is
        // looking rather than in whatever had focus before.
        box.current?.focus();
      },
      [onDictated],
    ),
    speechVocabulary,
    open,
  );

  // Re-seed on open, not on every render: the prop is the starting point, and
  // after that the user owns the text.
  useEffect(() => {
    if (open) {
      setText(value);
      setPreviewing(false);
    }
  }, [open, value]);

  // The caret goes to the end, so a long prompt is ready to add to rather than
  // needing a click first.
  useEffect(() => {
    if (!open || previewing) return;
    const frame = requestAnimationFrame(() => {
      const node = box.current;
      if (!node) return;
      node.focus();
      node.setSelectionRange(node.value.length, node.value.length);
    });
    return () => cancelAnimationFrame(frame);
  }, [open, previewing]);

  const submit = () => {
    const trimmed = text.trim();
    if (!trimmed || pending) return;
    onSubmit(trimmed);
  };

  // A recording left running after the dialog closes would keep the system
  // microphone indicator lit with nothing on screen to explain it.
  useEffect(() => {
    if (!open && dictation.state === 'recording') dictation.stop();
  }, [open, dictation]);

  return (
    <Modal
      open={open}
      onClose={onClose}
      size="xl"
      title={title}
      description={description}
      footer={
        <>
          {/* Toggling the preview is a reading aid, so it sits with the other
              controls rather than floating over the text. */}
          <Button
            variant="ghost"
            size="sm"
            onClick={() => setPreviewing((v) => !v)}
            aria-pressed={previewing}
          >
            <UIcon
              name={previewing ? 'solar:pen-2-bold-duotone' : 'solar:eye-bold-duotone'}
              size={15}
              aria-hidden
              className="mr-1"
            />
            {previewing ? 'Edit' : 'Preview'}
          </Button>
          {dictation.available && (
            <Button
              variant="ghost"
              size="sm"
              onClick={() => dictation.toggle()}
              aria-pressed={dictation.state === 'recording'}
              disabled={dictation.state === 'transcribing' || previewing}
              // Named for this editor rather than "Dictate a prompt", which is
              // the composer's button: two controls with one name are
              // ambiguous to assistive tech and to tests.
              aria-label={
                dictation.state === 'recording'
                  ? 'Stop recording'
                  : 'Dictate into the expanded editor'
              }
            >
              <UIcon
                name={
                  dictation.state === 'recording'
                    ? 'solar:stop-circle-bold-duotone'
                    : 'solar:microphone-3-bold-duotone'
                }
                size={15}
                aria-hidden
                className={`mr-1 ${dictation.state === 'recording' ? 'animate-pulse' : ''}`}
              />
              {dictation.state === 'recording'
                ? 'Stop'
                : dictation.state === 'transcribing'
                  ? 'Transcribing…'
                  : 'Dictate'}
            </Button>
          )}
          <span className="flex-1" />
          <Button variant="ghost" size="sm" onClick={onClose} disabled={pending}>
            Cancel
          </Button>
          <Button size="sm" onClick={submit} disabled={!text.trim() || pending}>
            {pending ? 'Working…' : submitLabel}
          </Button>
        </>
      }
    >
      <div className="space-y-2">
        {previewing ? (
          // Same renderer as the transcript, so the preview is what will
          // actually be shown rather than an approximation of it.
          <div className="max-h-[60vh] min-h-[40vh] overflow-y-auto rounded-lg border border-border/60 bg-bg-subtle/30 px-3 py-2">
            <MarkdownView source={text} className="md-transcript text-sm leading-relaxed" />
          </div>
        ) : (
          <textarea
            ref={box}
            value={text}
            onChange={(event) => setText(event.target.value)}
            onKeyDown={(event) => {
              // ⌘/Ctrl+Enter submits. A bare Enter must stay a newline here:
              // this box exists for multi-line text, so sending on Enter would
              // make it unusable for the thing it is for.
              if (event.key === 'Enter' && (event.metaKey || event.ctrlKey)) {
                event.preventDefault();
                submit();
              }
            }}
            spellCheck
            aria-label={label}
            className="min-h-[40vh] w-full resize-y rounded-lg border border-border bg-bg px-3 py-2 font-mono text-sm leading-relaxed text-fg outline-none focus:border-brand-500/60"
            placeholder="Write your prompt. Markdown is supported."
          />
        )}
        <p className="text-[12px] text-fg-subtle">
          {note ?? 'Markdown is supported. ⌘↵ to send.'}
        </p>
        {dictation.error && (
          // Said out loud, because a silent failure here is indistinguishable
          // from a microphone that simply does not work.
          <p className="text-xs text-danger">{dictation.error}</p>
        )}
      </div>
    </Modal>
  );
}

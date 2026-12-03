import { useRef, useState } from 'react';
import { Button, UIcon } from '@equal-work/ui';
import { api } from '../lib/api';

/**
 * Generate for a New email or New message.
 *
 * There is no thread to answer, so it asks what the message should say (a few
 * words are enough), then writes it. If something is already written it first
 * asks: replace it, or add to it? Add writes what comes next, following the
 * text that is there, and puts it after it. Replace writes fresh. Nothing is
 * changed until the words come back, and Cancel stops it (the text you had is
 * left as it was). The result is always a draft you read and edit; nothing is
 * sent.
 */
export function GenerateNew({
  conn,
  kind,
  to,
  cc,
  subject,
  current,
  onWrite,
  className = '',
}: {
  conn: string;
  kind: 'email' | 'message';
  /** Who it is to, as written (names, addresses). */
  to: string;
  /** The others it goes to (Cc): a group's usual opening is found by To and Cc together. */
  cc?: string;
  subject?: string;
  /** The text in the box now (for an email, the body without its signature). */
  current: string;
  /** Put the generated text in the box: replace everything, or add after what is there. */
  onWrite: (text: string, mode: 'replace' | 'append') => void;
  className?: string;
}) {
  const [step, setStep] = useState<'closed' | 'ask' | 'writing'>('closed');
  const [hint, setHint] = useState('');
  const [mode, setMode] = useState<'replace' | 'append'>('append');
  const [error, setError] = useState<string | null>(null);
  const abort = useRef<AbortController | null>(null);
  const has = current.trim().length > 0;

  const go = async () => {
    setError(null);
    setStep('writing');
    const ctl = new AbortController();
    abort.current = ctl;
    const how = has ? mode : 'replace';
    try {
      const r = await api.inboxComposeDraft(
        { conn, kind, to: to.trim() || undefined, cc: cc?.trim() || undefined, subject: subject?.trim() || undefined, hint: hint.trim() || undefined, current: has ? current : undefined, mode: how },
        ctl.signal,
      );
      if (ctl.signal.aborted) return;
      if (!r.text.trim()) throw new Error('It wrote nothing. Say a little more about what it should say.');
      // An email being added to comes back whole (so the sign-off stays last): it replaces the body.
      onWrite(r.text.trim(), r.whole ? 'replace' : how);
      setHint('');
      setStep('closed');
    } catch (e) {
      if (ctl.signal.aborted) return setStep('closed');
      setError((e as Error).message);
      setStep('ask');
    } finally {
      abort.current = null;
    }
  };
  const cancel = () => {
    abort.current?.abort();
    setStep('closed');
  };

  if (step === 'closed') {
    return (
      <button
        type="button"
        onClick={() => (setError(null), setStep('ask'))}
        className={`inline-flex h-7 shrink-0 items-center gap-1 rounded-md px-2 text-[12px] text-fg-muted hover:bg-bg-muted hover:text-fg ${className}`}
        data-testid="generate-new"
        title="Have it written for you from a few words. You read and edit it; nothing is sent."
      >
        <UIcon name="solar:stars-minimalistic-bold-duotone" size={14} className="text-brand-400" aria-hidden />
        Generate
      </button>
    );
  }
  return (
    <div className={`rounded-xl border border-brand-500/30 bg-brand-500/[0.05] p-3 text-[12.5px] ${className}`} data-testid="generate-new-panel">
      <label className="block text-fg">
        <span className="mb-1 block text-[11.5px] font-medium text-fg-muted">What should {kind === 'email' ? 'the email' : 'the message'} say?</span>
        <textarea
          autoFocus
          value={hint}
          onChange={(e) => setHint(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === 'Enter' && (e.metaKey || e.ctrlKey) && step === 'ask') {
              e.preventDefault();
              void go();
            }
          }}
          disabled={step === 'writing'}
          rows={2}
          placeholder={has && mode === 'append' ? 'What to add (or leave empty to continue it)…' : 'A few words: ask if Friday works, chase the invoice…'}
          aria-label="What it should say"
          className="w-full resize-none rounded-lg border border-border/70 bg-bg px-2.5 py-1.5 text-[13px] text-fg placeholder:text-fg-subtle focus:border-brand-500/50 focus:outline-none"
          data-testid="generate-new-hint"
        />
      </label>
      {has && (
        // Something is already written: replace it, or add to it.
        <fieldset className="mt-2" disabled={step === 'writing'} data-testid="generate-new-mode">
          <legend className="mb-1 text-[11.5px] font-medium text-fg-muted">There is already text here</legend>
          <div className="flex gap-3">
            {(['append', 'replace'] as const).map((m) => (
              <label key={m} className="flex cursor-pointer items-center gap-1.5 text-fg">
                <input type="radio" name="generate-mode" checked={mode === m} onChange={() => setMode(m)} data-testid={`generate-mode-${m}`} />
                {m === 'append' ? 'Add to it' : 'Replace it'}
              </label>
            ))}
          </div>
          <p className="mt-1 text-[11px] text-fg-subtle">
            {mode === 'append' ? 'It writes what comes next, following what you have, and puts it after.' : 'It writes a new one and replaces what you have.'}
          </p>
        </fieldset>
      )}
      {error && <p className="mt-2 text-[12px] text-danger" role="alert" data-testid="generate-new-error">{error}</p>}
      <div className="mt-2 flex items-center gap-2">
        <Button size="sm" variant="primary" onClick={() => void go()} disabled={step === 'writing' || (!hint.trim() && !(has && mode === 'append') && !subject?.trim())} data-testid="generate-new-go">
          {step === 'writing' ? 'Writing…' : has ? (mode === 'append' ? 'Add' : 'Replace') : 'Write it'}
        </Button>
        <Button size="sm" variant="ghost" onClick={step === 'writing' ? cancel : () => setStep('closed')} data-testid="generate-new-cancel">
          {step === 'writing' ? 'Stop' : 'Cancel'}
        </Button>
        <span className="ml-auto text-[11px] text-fg-subtle">You read it before anything is sent</span>
      </div>
    </div>
  );
}

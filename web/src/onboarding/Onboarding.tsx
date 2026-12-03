import { useEffect, useState } from 'react';
import { Button, Spinner, UIcon } from '@equal-work/ui';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { api } from '../lib/api';
import { PACK_INFO, call, type Pack } from '../talk/TalkPage';

const SKIP_KEY = 'onboarding-skipped';
const packs = Object.keys(PACK_INFO) as Pack[];

export function Onboarding({ onOpenTalk }: { onOpenTalk: () => void }) {
  const qc = useQueryClient();
  const config = useQuery({
    queryKey: ['voice-config'],
    queryFn: () => call<{ pack?: Pack | '' }>('/api/v1/voice/config'),
    retry: false,
  });
  const me = useQuery({ queryKey: ['me'], queryFn: api.me, staleTime: 300_000 });
  const [open, setOpen] = useState(false);
  const [step, setStep] = useState(1);
  const [chosen, setChosen] = useState<Pack | null>(null);
  const [busy, setBusy] = useState<Pack | null>(null);
  const [err, setErr] = useState('');

  useEffect(() => {
    if (config.data && 'pack' in config.data && !config.data.pack && localStorage.getItem(SKIP_KEY) !== '1') setOpen(true);
  }, [config.data]);

  if (!open) return null;

  const skip = () => {
    localStorage.setItem(SKIP_KEY, '1');
    setOpen(false);
  };
  const pick = async (id: Pack) => {
    setBusy(id);
    setErr('');
    try {
      await call('/api/v1/voice/config', { method: 'PUT', body: JSON.stringify({ pack: id }) });
      setChosen(id);
      setStep(3);
      void qc.invalidateQueries({ queryKey: ['voice-config'] });
    } catch (e) {
      setErr((e as Error).message);
    } finally {
      setBusy(null);
    }
  };
  const name = me.data?.name?.split(' ')[0];

  return (
    <div
      className="fixed inset-0 z-50 flex items-center justify-center overflow-y-auto bg-bg p-4"
      role="dialog"
      aria-modal="true"
      aria-labelledby="onboarding-title"
      data-testid="onboarding"
    >
      <div className="w-full max-w-md space-y-4 py-4">
        <p className="text-center text-xs text-fg-muted">Step {step} of 3</p>

        {step === 1 && (
          <div className="space-y-3 text-center">
            <h1 id="onboarding-title" className="text-2xl font-semibold tracking-tight text-fg">
              {name ? `Welcome, ${name}` : 'Welcome'}
            </h1>
            <p className="text-sm text-fg-muted">Switchboard — speak to your whole organisation.</p>
            <Button onClick={() => setStep(2)} autoFocus>Get started</Button>
          </div>
        )}

        {step === 2 && (
          <div className="space-y-3">
            <h1 id="onboarding-title" className="text-center text-lg font-semibold text-fg">
              What kind of organisation is this?
            </h1>
            <div className="grid gap-2.5">
              {packs.map((id) => (
                <button
                  key={id}
                  type="button"
                  disabled={busy !== null}
                  onClick={() => void pick(id)}
                  className="flex items-start gap-3 rounded-xl border border-border/70 bg-bg-subtle/60 p-3.5 text-left hover:border-brand-500/60 focus-visible:outline focus-visible:outline-2 focus-visible:outline-brand-500 disabled:opacity-60"
                >
                  <span className="grid h-9 w-9 shrink-0 place-items-center rounded-lg bg-brand-500/15 text-brand-500">
                    {busy === id ? <Spinner size="sm" /> : <UIcon name={PACK_INFO[id].icon} size={18} aria-hidden />}
                  </span>
                  <span className="min-w-0 text-sm font-semibold text-fg">{PACK_INFO[id].name}</span>
                </button>
              ))}
            </div>
            {err && <p className="text-center text-sm text-danger" role="alert">{err}</p>}
          </div>
        )}

        {step === 3 && chosen && (
          <div className="space-y-3">
            <h1 id="onboarding-title" className="text-center text-lg font-semibold text-fg">Try your first question</h1>
            <ul className="space-y-2">
              {PACK_INFO[chosen].examples.slice(0, 3).map((q) => (
                <li key={q} className="rounded-lg border border-border/70 px-3 py-2 text-sm text-fg">“{q}”</li>
              ))}
            </ul>
            <div className="flex justify-center">
              <Button
                autoFocus
                onClick={() => {
                  setOpen(false);
                  onOpenTalk();
                }}
              >
                Open Talk
              </Button>
            </div>
          </div>
        )}

        {step < 3 && (
          <div className="text-center">
            <button type="button" onClick={skip} className="text-xs text-fg-muted underline focus-visible:outline focus-visible:outline-2 focus-visible:outline-brand-500">
              Skip for now
            </button>
          </div>
        )}
      </div>
    </div>
  );
}

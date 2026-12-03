import { Button, Spinner, UIcon } from '@equal-work/ui';
import { useEffect, useMemo, useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import qrcode from 'qrcode-generator';
import { api } from '../lib/api';
import { RelayBlock } from './RelayBlock';

/**
 * Preferences → Phone (mobile app): pair a phone with this Mac by scanning a
 * QR code, see paired phones, unpair one, or switch phone access off.
 */
export function PhoneSection() {
  const queryClient = useQueryClient();
  const devices = useQuery({ queryKey: ['devices'], queryFn: api.devices, refetchInterval: 5000 });
  const [pair, setPair] = useState<{ code: string; urls: string[]; until: number } | null>(null);
  const [urlIndex, setUrlIndex] = useState(0);
  const [now, setNow] = useState(Date.now());
  useEffect(() => {
    if (!pair) return;
    const t = window.setInterval(() => setNow(Date.now()), 1000);
    return () => window.clearInterval(t);
  }, [pair]);
  const start = useMutation({
    mutationFn: api.deviceCode,
    onSuccess: (r) => {
      setPair({ code: r.code, urls: r.urls, until: Date.now() + r.expiresIn * 1000 });
      setUrlIndex(0);
      void queryClient.invalidateQueries({ queryKey: ['devices'] });
    },
  });
  const remove = useMutation({ mutationFn: api.deviceRemove, onSuccess: () => void queryClient.invalidateQueries({ queryKey: ['devices'] }) });
  const off = useMutation({ mutationFn: api.devicesOff, onSuccess: () => (setPair(null), void queryClient.invalidateQueries({ queryKey: ['devices'] })) });
  const link = pair && pair.urls[urlIndex] ? `${pair.urls[urlIndex]}/#pair=${pair.code}` : '';
  const svg = useMemo(() => {
    if (!link) return '';
    const q = qrcode(0, 'M');
    q.addData(link);
    q.make();
    return q.createSvgTag({ cellSize: 5, margin: 2, scalable: true });
  }, [link]);
  const left = pair ? Math.max(0, Math.round((pair.until - now) / 1000)) : 0;
  // A new phone that paired shows up in the list: the code is spent.
  const count = devices.data?.devices.length ?? 0;
  const [countAtStart, setCountAtStart] = useState(0);
  useEffect(() => {
    if (pair && count > countAtStart) setPair(null);
  }, [count, countAtStart, pair]);

  return (
    <div className="space-y-5" data-testid="phone-section">
      <p className="text-[13px] leading-relaxed text-fg-muted">
        Use Switchboard on your phone: your inbox, chats, tasks and the assistant, from this Mac. The phone connects over your Wi-Fi, or from anywhere through the
        internet relay below. Terminals, AI access settings and connecting accounts stay on the Mac.
      </p>
      {pair && left > 0 ? (
        <div className="flex flex-col items-center gap-3 rounded-xl border border-border/70 bg-bg-subtle/40 p-5" data-testid="phone-qr">
          <div className="h-52 w-52 rounded-lg bg-white p-2" dangerouslySetInnerHTML={{ __html: svg }} aria-label="Pairing QR code" role="img" />
          <p className="text-[13px] text-fg">Scan with your phone's camera</p>
          <p className="text-[12px] text-fg-subtle">
            Or open <span className="font-mono text-fg-muted">{pair.urls[urlIndex]}</span> on the phone and type{' '}
            <span className="font-mono text-fg-muted">{pair.code.slice(0, 8)}…</span> · expires in {Math.floor(left / 60)}:{String(left % 60).padStart(2, '0')}
          </p>
          {pair.urls.length > 1 && (
            <button type="button" onClick={() => setUrlIndex((i) => (i + 1) % pair.urls.length)} className="text-[12px] text-brand-400 hover:underline">
              Phone not connecting? Try another address ({urlIndex + 1} of {pair.urls.length})
            </button>
          )}
          {pair.urls.length === 0 && <p className="text-[12px] text-warning">This Mac has no network address a phone can reach. Connect to Wi-Fi first.</p>}
          <Button size="sm" variant="ghost" onClick={() => setPair(null)}>Done</Button>
        </div>
      ) : (
        <Button
          variant="primary"
          onClick={() => {
            setCountAtStart(count);
            start.mutate();
          }}
          disabled={start.isPending}
          data-testid="phone-pair"
        >
          <UIcon name="solar:smartphone-linear" size={16} aria-hidden />
          {start.isPending ? 'Preparing…' : 'Pair a phone'}
        </Button>
      )}
      {start.error && <p className="text-[12px] text-danger" role="alert">{(start.error as Error).message}</p>}

      <RelayBlock />

      <div>
        <div className="mb-2 flex items-center justify-between">
          <h3 className="text-[13px] font-medium text-fg">Paired phones</h3>
          {devices.data?.on && (
            <button type="button" onClick={() => off.mutate()} className="text-[12px] text-fg-subtle hover:text-fg" title="Phones stay paired and work again when you pair or switch it on">
              Switch phone access off
            </button>
          )}
        </div>
        {devices.isLoading ? (
          <Spinner size="sm" />
        ) : count === 0 ? (
          <p className="text-[12px] text-fg-subtle">None yet.</p>
        ) : (
          <ul className="divide-y divide-border/50 rounded-lg border border-border/60">
            {devices.data!.devices.map((d) => (
              <li key={d.id} className="flex items-center gap-3 px-3 py-2.5">
                <UIcon name="solar:smartphone-2-linear" size={18} className="text-fg-muted" aria-hidden />
                <div className="min-w-0 flex-1">
                  <p className="text-[13px] text-fg">{d.name}</p>
                  <p className="text-[11.5px] text-fg-subtle">
                    Paired {new Date(d.createdAt).toLocaleDateString()}
                    {d.lastSeenAt && !d.lastSeenAt.startsWith('0001') ? ` · last used ${new Date(d.lastSeenAt).toLocaleString()}` : ''}
                  </p>
                </div>
                <Button size="sm" variant="ghost" onClick={() => remove.mutate(d.id)} data-testid="phone-unpair">
                  Unpair
                </Button>
              </li>
            ))}
          </ul>
        )}
        {devices.data && !devices.data.on && count > 0 && (
          <p className="mt-2 text-[12px] text-fg-subtle">Phone access is off. Pair a phone (or press it again) to switch it back on.</p>
        )}
      </div>
    </div>
  );
}

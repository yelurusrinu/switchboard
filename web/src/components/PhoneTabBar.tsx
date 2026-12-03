import { requestMeeting } from './Meetings';
import { VDots } from './VDots';
import { ColorIcon, UIcon } from '@equal-work/ui';
import { useState } from 'react';

/**
 * The phone's tab bar (mobile app): the most used areas either side of one large
 * centre button. With the Voice area present the button opens it (one voice entry,
 * not two); otherwise it opens the assistant. A long press starts a voice
 * conversation straight away. The rest of the areas sit under More.
 */
export function PhoneTabBar({
  areas,
  active,
  onArea,
}: {
  areas: { area: string; label: string; icon: string; badge?: number }[];
  active: string;
  onArea: (area: string) => void;
}) {
  const [more, setMore] = useState(false);
  const order = ['inbox', 'sessions', 'tasks', 'meetings'];
  const main = order.map((a) => areas.find((x) => x.area === a)).filter((x): x is (typeof areas)[number] => !!x);
  const rest = areas.filter((a) => !order.includes(a.area) && a.area !== 'voice');
  const hasVoice = areas.some((a) => a.area === 'voice');
  const left = main.slice(0, 2);
  const right = main.slice(2);
  const openAssistant = (voice: boolean) => window.dispatchEvent(new CustomEvent('assistant:open', { detail: { voice } }));
  let pressTimer = 0;
  const tab = (a: (typeof areas)[number]) => (
    <button
      key={a.area}
      type="button"
      onClick={() => (setMore(false), onArea(a.area))}
      aria-current={active === a.area ? 'page' : undefined}
      className="relative flex min-w-0 flex-1 flex-col items-center gap-0.5 py-1.5"
      data-testid={`tab-${a.area}`}
    >
      <span className={active === a.area ? '' : 'opacity-60 saturate-[.8]'}>
        <ColorIcon name={a.icon} size={24} desaturate={false} />
      </span>
      <span className={`text-[10.5px] ${active === a.area ? 'font-semibold text-fg' : 'text-fg-subtle'}`}>{a.label.split(' · ')[0]}</span>
      {a.badge ? (
        <span className="absolute left-1/2 top-0 ml-2 grid h-4 min-w-[16px] place-items-center rounded-full bg-brand-500 px-1 text-[10px] font-semibold text-white">
          {a.badge > 99 ? '99+' : a.badge}
        </span>
      ) : null}
    </button>
  );
  return (
    <>
      {more && (
        <div className="fixed inset-0 z-40 bg-black/30" onClick={() => setMore(false)} aria-hidden>
          <div
            className="absolute inset-x-3 bottom-[calc(5.5rem+var(--inset-bottom))] rounded-2xl border border-border/70 bg-bg-elevated p-2 shadow-2xl"
            onClick={(e) => e.stopPropagation()}
            role="menu"
            aria-label="More"
          >
            {/* Meetings and notes from anywhere on the phone. */}
            {(['meeting'] as const).map((k) => (
              <button
                key={k}
                type="button"
                role="menuitem"
                onClick={() => {
                  setMore(false);
                  onArea('inbox' as typeof areas[number]['area']);
                  // After the Inbox mounts, ask it to open the recorder.
                  window.setTimeout(() => requestMeeting(k), 250);
                }}
                className="flex w-full items-center gap-3 rounded-xl px-3 py-2.5 text-left text-[14px] text-fg hover:bg-bg-muted"
                data-testid={`more-${k}`}
              >
                <UIcon name={k === 'meeting' ? 'solar:microphone-3-bold-duotone' : 'solar:notes-bold-duotone'} size={22} className="text-danger" aria-hidden />
                New recording
              </button>
            ))}
            <div className="my-1 h-px bg-border/60" />
            {rest.map((a) => (
              <button
                key={a.area}
                type="button"
                role="menuitem"
                aria-label={a.label}
                onClick={() => (setMore(false), onArea(a.area))}
                className="flex w-full items-center gap-3 rounded-xl px-3 py-2.5 text-left text-[14px] text-fg hover:bg-bg-muted"
              >
                <ColorIcon name={a.icon} size={22} desaturate={false} />
                {a.label}
              </button>
            ))}
            <button
              type="button"
              role="menuitem"
              onClick={() => (setMore(false), window.dispatchEvent(new CustomEvent('wm-open-preferences')))}
              className="flex w-full items-center gap-3 rounded-xl px-3 py-2.5 text-left text-[14px] text-fg hover:bg-bg-muted"
            >
              <UIcon name="solar:settings-linear" size={22} aria-hidden />
              Preferences
            </button>
          </div>
        </div>
      )}
      <nav
        aria-label="Areas"
        data-testid="phone-tabbar"
        className="phone-tabbar fixed inset-x-0 bottom-0 z-40 border-t border-border/70 bg-bg-elevated/95 pb-[var(--inset-bottom)] backdrop-blur"
      >
        <div className="mx-auto flex max-w-lg items-end px-2">
          {left.map(tab)}
          <div className="relative flex flex-1 justify-center">
            <button
              type="button"
              aria-label={hasVoice ? 'Voice' : 'Assistant'}
              title={hasVoice ? 'Voice' : 'Assistant'}
              aria-current={active === 'voice' ? 'page' : undefined}
              onClick={() => (setMore(false), hasVoice ? onArea('voice') : openAssistant(false))}
              onPointerDown={() => {
                pressTimer = window.setTimeout(() => {
                  pressTimer = -1;
                  openAssistant(true);
                }, 450);
              }}
              onPointerUp={(e) => {
                if (pressTimer === -1) e.preventDefault();
                window.clearTimeout(pressTimer);
              }}
              className="-mt-6 grid h-14 w-14 place-items-center rounded-full bg-gradient-to-br from-brand-400 to-brand-600 text-white shadow-lg shadow-brand-500/30 ring-4 ring-bg-elevated active:scale-95"
              data-testid="tab-assistant"
            >
              <UIcon name={hasVoice ? 'solar:microphone-3-bold' : 'solar:stars-minimalistic-bold'} size={26} aria-hidden />
            </button>
          </div>
          {right.map(tab)}
          <button
            type="button"
            onClick={() => setMore((v) => !v)}
            aria-expanded={more}
            className="relative flex min-w-0 flex-1 flex-col items-center gap-0.5 py-1.5"
            data-testid="tab-more"
          >
            <VDots size={24} className="text-fg-muted" />
            <span className="text-[10.5px] text-fg-subtle">More</span>
          </button>
        </div>
      </nav>
    </>
  );
}

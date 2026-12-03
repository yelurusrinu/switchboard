import { useCallback, useEffect, useRef, useState } from 'react';
import { createPortal } from 'react-dom';
import { UIcon } from '@equal-work/ui';

/**
 * An image, large: the whole window (dimmed), fitted at first, with zoom
 * (buttons, +/-, ⌘/Ctrl-scroll or a pinch, double-click to toggle 2×), pan
 * (drag, or the arrow keys, when zoomed), true full screen (f), and
 * download. Esc steps back: out of full screen, then closed.
 */
export function ImageViewer({
  src,
  name,
  downloadHref,
  onClose,
}: {
  src: string;
  name: string;
  downloadHref?: string;
  onClose: () => void;
}) {
  const root = useRef<HTMLDivElement>(null);
  const [scale, setScale] = useState(1);
  const [pos, setPos] = useState({ x: 0, y: 0 });
  const [full, setFull] = useState(false);
  const drag = useRef<{ x: number; y: number; px: number; py: number } | null>(null);
  const MIN = 1;
  const MAX = 8;

  const zoomTo = useCallback((next: number) => {
    const s = Math.min(MAX, Math.max(MIN, next));
    setScale(s);
    if (s === 1) setPos({ x: 0, y: 0 });
  }, []);

  const toggleFull = useCallback(() => {
    const el = root.current;
    if (!el) return;
    if (document.fullscreenElement) void document.exitFullscreen?.();
    else void el.requestFullscreen?.().catch(() => setFull((f) => !f));
  }, []);

  useEffect(() => {
    const onFs = () => setFull(!!document.fullscreenElement);
    document.addEventListener('fullscreenchange', onFs);
    return () => document.removeEventListener('fullscreenchange', onFs);
  }, []);

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        e.stopPropagation();
        if (document.fullscreenElement) void document.exitFullscreen?.();
        else onClose();
      } else if (e.key === '+' || e.key === '=') zoomTo(scale * 1.5);
      else if (e.key === '-') zoomTo(scale / 1.5);
      else if (e.key === '0') zoomTo(1);
      else if (e.key.toLowerCase() === 'f') toggleFull();
      else if (scale > 1 && e.key.startsWith('Arrow')) {
        const d = 80;
        setPos((p) => ({
          x: p.x + (e.key === 'ArrowLeft' ? d : e.key === 'ArrowRight' ? -d : 0),
          y: p.y + (e.key === 'ArrowUp' ? d : e.key === 'ArrowDown' ? -d : 0),
        }));
      } else return;
      e.preventDefault();
    };
    window.addEventListener('keydown', onKey, true);
    return () => window.removeEventListener('keydown', onKey, true);
  }, [scale, zoomTo, toggleFull, onClose]);

  const onWheel = (e: React.WheelEvent) => {
    // Pinch on a trackpad arrives as ctrl+wheel; ⌘-scroll zooms too. A plain
    // scroll pans when zoomed.
    if (e.ctrlKey || e.metaKey) zoomTo(scale * Math.exp(-e.deltaY / 200));
    else if (scale > 1) setPos((p) => ({ x: p.x - e.deltaX, y: p.y - e.deltaY }));
  };

  const btn = 'grid h-9 w-9 place-items-center rounded-lg text-white/85 hover:bg-white/15 hover:text-white disabled:opacity-40';
  return createPortal(
    <div
      ref={root}
      role="dialog"
      aria-modal="true"
      aria-label={name}
      data-testid="image-viewer"
      data-fullscreen={full || undefined}
      className="fixed inset-0 z-[400] flex flex-col bg-black/90 backdrop-blur-sm"
      onWheel={onWheel}
    >
      <div className="flex shrink-0 items-center gap-1 px-3 py-2 text-white" onClick={(e) => e.stopPropagation()}>
        <span className="min-w-0 flex-1 truncate px-2 text-[13px] text-white/85">{name}</span>
        <button type="button" className={btn} onClick={() => zoomTo(scale / 1.5)} disabled={scale <= MIN} aria-label="Zoom out" title="Zoom out (−)">
          <UIcon name="solar:magnifer-zoom-out-linear" size={18} aria-hidden />
        </button>
        <button type="button" className="h-9 min-w-[3.5rem] rounded-lg px-2 text-[12.5px] tabular-nums text-white/85 hover:bg-white/15" onClick={() => zoomTo(1)} title="Fit (0)" data-testid="viewer-zoom">
          {Math.round(scale * 100)}%
        </button>
        <button type="button" className={btn} onClick={() => zoomTo(scale * 1.5)} disabled={scale >= MAX} aria-label="Zoom in" title="Zoom in (+)">
          <UIcon name="solar:magnifer-zoom-in-linear" size={18} aria-hidden />
        </button>
        <button type="button" className={btn} onClick={toggleFull} aria-label={full ? 'Exit full screen' : 'Full screen'} title="Full screen (f)" data-testid="viewer-full">
          <UIcon name={full ? 'solar:quit-full-screen-linear' : 'solar:full-screen-linear'} size={18} aria-hidden />
        </button>
        {downloadHref && (
          <a href={downloadHref} className={btn} aria-label="Download" title="Download">
            <UIcon name="solar:download-minimalistic-linear" size={18} aria-hidden />
          </a>
        )}
        <button type="button" className={btn} onClick={onClose} aria-label="Close" title="Close (Esc)" data-testid="viewer-close">
          <UIcon name="solar:close-circle-linear" size={20} aria-hidden />
        </button>
      </div>
      <div
        className={`relative min-h-0 flex-1 overflow-hidden ${scale > 1 ? (drag.current ? 'cursor-grabbing' : 'cursor-grab') : 'cursor-zoom-in'}`}
        onClick={(e) => e.target === e.currentTarget && scale === 1 && onClose()}
        onPointerDown={(e) => {
          if (scale <= 1) return;
          (e.target as HTMLElement).setPointerCapture?.(e.pointerId);
          drag.current = { x: e.clientX, y: e.clientY, px: pos.x, py: pos.y };
        }}
        onPointerMove={(e) => {
          const d = drag.current;
          if (d && Number.isFinite(e.clientX) && Number.isFinite(e.clientY)) setPos({ x: d.px + e.clientX - d.x, y: d.py + e.clientY - d.y });
        }}
        onPointerUp={() => (drag.current = null)}
        onDoubleClick={() => zoomTo(scale > 1 ? 1 : 2)}
      >
        <img
          src={src}
          alt={name}
          draggable={false}
          data-testid="viewer-image"
          className="absolute left-1/2 top-1/2 max-h-[calc(100%-2rem)] max-w-[calc(100%-2rem)] select-none object-contain transition-transform duration-75"
          style={{ transform: `translate(calc(-50% + ${pos.x}px), calc(-50% + ${pos.y}px)) scale(${scale})` }}
        />
      </div>
      <p className="shrink-0 pb-2 text-center text-[11.5px] text-white/50">
        Scroll with ⌘ or pinch to zoom · drag to move · double-click for 2× · f for full screen · Esc to close
      </p>
    </div>,
    document.body,
  );
}

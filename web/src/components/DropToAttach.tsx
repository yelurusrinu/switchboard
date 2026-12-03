import { useRef, useState, type ReactNode } from 'react';
import { UIcon } from '@equal-work/ui';

/**
 * A drop zone around a whole composer: drag a file over it, see "Drop to attach", let go, and the file is attached.
 *
 * Before, a drop only worked where the editor happened to catch it, and what the editor did with a file was wrong for mail: it
 * put the file's bytes into the BODY of the email as a chip (a data: address in the message's HTML), and nothing turned that into
 * a real attachment, so the mail went out with a blob in its text and nothing attached. A drop anywhere else on the composer did
 * nothing, and the browser could take the file and open it, leaving the app.
 *
 * Here the zone is the composer itself, in the capture phase, so it sees the drop before the editor inside does. `onFiles` is told
 * what was dropped; the composer decides what a file is for it (an attachment). `refuse` says why a composer cannot take files
 * (Teams, GitHub and Freshdesk cannot send them from here), shown instead of silently ignoring the drop.
 */
export function DropToAttach({
  onFiles,
  refuse,
  label = 'Drop to attach',
  className = '',
  children,
}: {
  onFiles: (files: File[]) => void;
  /** Why files cannot be attached here. The drop is taken and this is said, rather than nothing happening. */
  refuse?: string;
  label?: string;
  className?: string;
  children: ReactNode;
}) {
  const [over, setOver] = useState(false);
  const [said, setSaid] = useState<string | null>(null);
  // dragenter and dragleave fire for every child the pointer crosses; counting them is what tells "left the zone" from "moved
  // onto something inside it".
  const depth = useRef(0);
  const timer = useRef<number | undefined>(undefined);
  const carriesFiles = (e: React.DragEvent) => Array.from(e.dataTransfer?.types ?? []).includes('Files');
  const reset = () => {
    depth.current = 0;
    setOver(false);
  };
  return (
    <div
      className={`relative ${className}`}
      data-testid="drop-zone"
      data-over={over ? 'true' : undefined}
      onDragEnterCapture={(e) => {
        if (!carriesFiles(e)) return;
        depth.current += 1;
        setOver(true);
      }}
      onDragOverCapture={(e) => {
        if (!carriesFiles(e)) return;
        // Taking the dragover is what allows the drop at all; without it the browser refuses and may open the file.
        e.preventDefault();
        e.dataTransfer.dropEffect = refuse ? 'none' : 'copy';
      }}
      onDragLeaveCapture={(e) => {
        if (!carriesFiles(e)) return;
        depth.current = Math.max(0, depth.current - 1);
        if (depth.current === 0) setOver(false);
      }}
      onDropCapture={(e) => {
        const files = Array.from(e.dataTransfer?.files ?? []);
        if (files.length === 0) return;
        // Ours, whatever is under the pointer: the editor must not also insert the file into the text.
        e.preventDefault();
        e.stopPropagation();
        reset();
        if (refuse) {
          setSaid(refuse);
          window.clearTimeout(timer.current);
          timer.current = window.setTimeout(() => setSaid(null), 6000);
          return;
        }
        setSaid(null);
        onFiles(files);
      }}
    >
      {children}
      {over && (
        <div
          className={`pointer-events-none absolute inset-0 z-20 grid place-items-center rounded-xl border-2 border-dashed backdrop-blur-[1px] ${refuse ? 'border-warning/60 bg-warning/10' : 'border-brand-500/60 bg-brand-500/10'}`}
          data-testid="drop-overlay"
          role="status"
        >
          <span className="inline-flex items-center gap-2 rounded-full bg-bg px-3 py-1.5 text-[13px] font-medium text-fg shadow-sm">
            <UIcon name={refuse ? 'solar:forbidden-circle-linear' : 'solar:paperclip-linear'} size={15} aria-hidden />
            {refuse ?? label}
          </span>
        </div>
      )}
      {said && (
        <p className="mt-1.5 text-[12px] text-warning" role="alert" data-testid="drop-refused">
          {said}
        </p>
      )}
    </div>
  );
}

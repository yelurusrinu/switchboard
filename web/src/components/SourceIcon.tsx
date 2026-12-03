import type { InboxSource } from '../lib/api';

/**
 * Gmail, Slack, Outlook and Teams marks, inline like RuntimeIcon's, so they render offline:
 * UIcon ships only a Solar subset, and an unknown Iconify set is fetched from
 * the network at runtime (or draws nothing).
 */
export function SourceIcon({ source, size = 16, className, muted }: { source: InboxSource; size?: number; className?: string; muted?: boolean }) {
  const style = muted ? { filter: 'grayscale(1)', opacity: 0.45 } : undefined;
  if (source === 'meetings') {
    // Meetings and notes: a red microphone, Switchboard's own.
    return (
      <svg width={size} height={size} viewBox="0 0 24 24" aria-hidden className={className} style={style}>
        <rect x="8" y="2" width="8" height="13" rx="4" fill="#e5484d" />
        <path d="M5 11a7 7 0 0 0 14 0" fill="none" stroke="#e5484d" strokeWidth="2" strokeLinecap="round" />
        <path d="M12 18v4" stroke="#e5484d" strokeWidth="2" strokeLinecap="round" />
      </svg>
    );
  }
  if (source === 'whatsapp') {
    // WhatsApp: the green speech bubble with the handset.
    return (
      <svg width={size} height={size} viewBox="0 0 24 24" aria-hidden className={className} style={style}>
        <path fill="#25d366" d="M12 2a10 10 0 0 0-8.6 15.1L2 22l5.1-1.3A10 10 0 1 0 12 2z" />
        <path fill="#fff" d="M8.4 7.2c.2-.3.5-.3.7-.3h.5c.2 0 .4.1.5.4l.7 1.7c.1.2 0 .4-.1.6l-.4.5c-.1.2-.1.3 0 .5.5.9 1.3 1.6 2.3 2.1.2.1.4.1.5-.1l.6-.7c.2-.2.3-.2.5-.1l1.6.8c.2.1.3.2.3.4 0 .5-.2 1-.6 1.4-.4.4-1 .6-1.6.5-2.5-.5-4.5-2.2-5.7-4.5-.3-.7-.2-1.5.3-2.2z" />
      </svg>
    );
  }
  if (source === 'freshdesk') {
    // Freshdesk: the green speech bubble with the headset arc.
    return (
      <svg width={size} height={size} viewBox="0 0 24 24" aria-hidden className={className} style={style}>
        <path fill="#25c16f" d="M12 2a10 10 0 0 0-10 10v8a2 2 0 0 0 2 2h8a10 10 0 0 0 0-20z" />
        <path d="M7.5 13v-1.5a4.5 4.5 0 0 1 9 0V13" fill="none" stroke="#fff" strokeWidth="1.6" strokeLinecap="round" />
        <rect x="6.3" y="12.3" width="2.4" height="3.8" rx="1" fill="#fff" />
        <rect x="15.3" y="12.3" width="2.4" height="3.8" rx="1" fill="#fff" />
      </svg>
    );
  }
  if (source === 'github') {
    // The Octocat mark, in the text colour so it reads on light and dark.
    return (
      <svg width={size} height={size} viewBox="0 0 16 16" aria-hidden className={className} style={style} fill="currentColor">
        <path d="M8 0C3.58 0 0 3.58 0 8c0 3.54 2.29 6.53 5.47 7.59.4.07.55-.17.55-.38 0-.19-.01-.82-.01-1.49-2.01.37-2.53-.49-2.69-.94-.09-.23-.48-.94-.82-1.13-.28-.15-.68-.52-.01-.53.63-.01 1.08.58 1.23.82.72 1.21 1.87.87 2.33.66.07-.52.28-.87.51-1.07-1.78-.2-3.64-.89-3.64-3.95 0-.87.31-1.59.82-2.15-.08-.2-.36-1.02.08-2.12 0 0 .67-.21 2.2.82.64-.18 1.32-.27 2-.27.68 0 1.36.09 2 .27 1.53-1.04 2.2-.82 2.2-.82.44 1.1.16 1.92.08 2.12.51.56.82 1.27.82 2.15 0 3.07-1.87 3.75-3.65 3.95.29.25.54.73.54 1.48 0 1.07-.01 1.93-.01 2.2 0 .21.15.46.55.38A8.013 8.013 0 0016 8c0-4.42-3.58-8-8-8z" />
      </svg>
    );
  }
  if (source === 'outlook') {
    // The Outlook mark, simplified: the blue envelope with the "O" tile.
    return (
      <svg width={size} height={size} viewBox="0 0 48 48" aria-hidden className={className} style={style}>
        <path fill="#1a73c8" d="M18 10h24a2 2 0 0 1 2 2v24a2 2 0 0 1-2 2H18z" />
        <path fill="#50b4f0" d="M18 10h24a2 2 0 0 1 2 2v3L31 24 18 16z" />
        <path fill="#0f5ba6" d="M44 16v20a2 2 0 0 1-2 2H22l9-14z" />
        <rect x="4" y="13" width="22" height="22" rx="2.5" fill="#0364b8" />
        <ellipse cx="15" cy="24" rx="5.2" ry="6.2" fill="none" stroke="#fff" strokeWidth="2.6" />
      </svg>
    );
  }
  if (source === 'teams') {
    // The Teams mark, simplified: the purple "T" tile with the people.
    return (
      <svg width={size} height={size} viewBox="0 0 48 48" aria-hidden className={className} style={style}>
        <circle cx="37" cy="13" r="5" fill="#7b83eb" />
        <path fill="#7b83eb" d="M30 20h13a2 2 0 0 1 2 2v10a7 7 0 0 1-7 7h-1a7 7 0 0 1-7-7z" />
        <circle cx="25" cy="11" r="6" fill="#5059c9" />
        <path fill="#5059c9" d="M16 19h18a2 2 0 0 1 2 2v12a10 10 0 0 1-20 0z" />
        <rect x="3" y="14" width="22" height="22" rx="2.5" fill="#4b53bc" />
        <path fill="#fff" d="M8 19h12v3h-4.4v10h-3.2V22H8z" />
      </svg>
    );
  }
  if (source === 'gmail') {
    return (
      <svg width={size} height={size} viewBox="0 0 48 48" aria-hidden className={className} style={style}>
        <path fill="#4caf50" d="M45 16.2l-5 2.75-5 4.75V40h7a3 3 0 0 0 3-3V16.2z" />
        <path fill="#1e88e5" d="M3 16.2l3.61 1.71L13 23.7V40H6a3 3 0 0 1-3-3V16.2z" />
        <path fill="#e53935" d="M35 11.2L24 19.45 13 11.2 12 17l1 6.7 11 8.25 11-8.25 1-6.7z" />
        <path fill="#c62828" d="M3 12.3v3.9l10 7.5V11.2L9.88 8.86A4.3 4.3 0 0 0 3 12.3z" />
        <path fill="#fbc02d" d="M45 12.3v3.9l-10 7.5V11.2l3.12-2.34A4.3 4.3 0 0 1 45 12.3z" />
      </svg>
    );
  }
  return (
    <svg width={size} height={size} viewBox="0 0 48 48" aria-hidden className={className} style={style}>
      <path fill="#33d375" d="M33 8a4 4 0 0 0-8 0v11a4 4 0 0 0 8 0V8zm10 11a4 4 0 0 0-4-4h-4v4a4 4 0 0 0 8 0z" />
      <path fill="#40c4ff" d="M8 14a4 4 0 0 0 0 8h11a4 4 0 0 0 0-8H8zm11-10a4 4 0 0 0-4 4v4h4a4 4 0 0 0 0-8z" />
      <path fill="#e91e63" d="M14 29a4 4 0 0 0 8 0V18a4 4 0 0 0-8 0v11zM4 29a4 4 0 0 0 4 4h4v-4a4 4 0 0 0-8 0z" />
      <path fill="#ffc107" d="M40 34a4 4 0 0 0 0-8H29a4 4 0 0 0 0 8h11zM29 44a4 4 0 0 0 4-4v-4h-4a4 4 0 0 0 0 8z" />
    </svg>
  );
}

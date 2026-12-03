/**
 * Call links (Inbox v2, C8): a meeting link in a message becomes one "Join"
 * button that opens Zoom, Meet, Teams, Webex or a Slack huddle in its own
 * app or the browser. No calls inside Switchboard.
 */
export interface CallLink {
  service: 'Zoom' | 'Google Meet' | 'Teams' | 'Webex' | 'Slack huddle';
  url: string;
}

const PATTERNS: { service: CallLink['service']; re: RegExp }[] = [
  { service: 'Zoom', re: /https:\/\/(?:[\w-]+\.)?zoom\.us\/(?:j|my|w|s)\/[^\s<>"')\]]+/i },
  { service: 'Google Meet', re: /https:\/\/meet\.google\.com\/[a-z]{3}-[a-z]{4}-[a-z]{3}(?:\?[^\s<>"')\]]*)?/i },
  { service: 'Teams', re: /https:\/\/teams\.(?:microsoft|live)\.com\/(?:l\/meetup-join|meet)\/[^\s<>"')\]]+/i },
  { service: 'Webex', re: /https:\/\/[\w-]+\.webex\.com\/(?:meet|join|[\w-]+\/j\.php)[^\s<>"')\]]*/i },
  { service: 'Slack huddle', re: /https:\/\/app\.slack\.com\/huddle\/[^\s<>"')\]]+/i },
];

/** The first call link in the text, per service, in the order found. */
export function findCallLinks(text: string): CallLink[] {
  if (!text) return [];
  const found: (CallLink & { at: number })[] = [];
  for (const p of PATTERNS) {
    const m = p.re.exec(text);
    if (m) found.push({ service: p.service, url: m[0].replace(/[.,;:]+$/, ''), at: m.index });
  }
  return found.sort((a, b) => a.at - b.at).map(({ service, url }) => ({ service, url }));
}

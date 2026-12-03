import type { SlackChannelRef, SlackPersonRef } from './api';

/**
 * Mentions in a Slack reply you type in the Inbox.
 *
 * In the box you write the way Slack shows it: @Jay, #support, @here. Slack's
 * API wants its own markup, or the names arrive as plain text and nobody is
 * notified: <@U123>, <#C123>, <!here>, <!channel>, <!everyone>. The mentions
 * picked from the suggestions are remembered with their ids; a name typed by
 * hand is matched to the directory when it is unambiguous.
 */

export const GROUP_MENTIONS = [
  { name: 'here', hint: 'Notify everyone active in this channel' },
  { name: 'channel', hint: 'Notify everyone in this channel' },
  { name: 'everyone', hint: 'Notify everyone in the workspace (#general)' },
] as const;

/** Picked mentions: the text shown in the box, and what Slack should get. */
export type Picked = { text: string; markup: string };

const escapeRe = (s: string) => s.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');

export function toSlackMarkup(text: string, picked: Picked[], people: SlackPersonRef[] = [], channels: SlackChannelRef[] = []): string {
  let out = text;
  // Longest first, so "@Jay Kumar" wins over "@Jay".
  const known: Picked[] = [
    ...picked,
    ...people.flatMap((p) => [p.name, p.handle].filter(Boolean).map((n) => ({ text: `@${n}`, markup: `<@${p.id}>` }))),
    ...channels.map((c) => ({ text: `#${c.name}`, markup: `<#${c.id}>` })),
  ].sort((a, b) => b.text.length - a.text.length);
  const seen = new Set<string>();
  for (const k of known) {
    if (seen.has(k.text)) continue;
    seen.add(k.text);
    // A whole mention: not part of a longer name or an email address.
    out = out.replace(new RegExp(`(^|[^\\w@<])${escapeRe(k.text)}(?![\\w-])`, 'g'), (_m, pre: string) => `${pre}${k.markup}`);
  }
  // @here / @channel / @everyone (and @all, which people type for everyone).
  out = out.replace(/(^|[^\w<])@(here|channel|everyone|all)\b/gi, (_m, pre: string, g: string) => `${pre}<!${g.toLowerCase() === 'all' ? 'channel' : g.toLowerCase()}>`);
  return out;
}

/** The word being typed at the cursor, if it starts a mention (@ or #). */
export function mentionAt(text: string, cursor: number): { trigger: '@' | '#'; query: string; start: number } | null {
  const before = text.slice(0, cursor);
  const m = /(^|\s)([@#])([\w.-]{0,40})$/.exec(before);
  if (!m) return null;
  return { trigger: m[2] as '@' | '#', query: m[3], start: cursor - m[3].length - 1 };
}

export function suggest(q: { trigger: '@' | '#'; query: string }, people: SlackPersonRef[], channels: SlackChannelRef[]) {
  const needle = q.query.toLowerCase();
  if (q.trigger === '#') {
    return channels
      .filter((c) => c.name.toLowerCase().includes(needle))
      .slice(0, 8)
      .map((c) => ({ label: `#${c.name}`, hint: c.private ? 'private' : '', insert: `#${c.name}`, markup: `<#${c.id}>` }));
  }
  const groups = GROUP_MENTIONS.filter((g) => g.name.startsWith(needle)).map((g) => ({ label: `@${g.name}`, hint: g.hint, insert: `@${g.name}`, markup: `<!${g.name}>` }));
  const ppl = people
    .filter((p) => [p.name, p.realName, p.handle].some((n) => n?.toLowerCase().includes(needle)))
    .slice(0, 8 - groups.length)
    .map((p) => ({ label: `@${p.name}`, hint: p.realName && p.realName !== p.name ? p.realName : '', insert: `@${p.name}`, markup: `<@${p.id}>` }));
  return [...ppl, ...groups];
}

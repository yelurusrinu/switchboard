import SHORTCODES from './slack-emoji.json';

/**
 * Slack's :shortcodes: as the emoji they stand for ("vaakay :+1:" → "vaakay
 * 👍"), from the standard set (emojibase's GitHub shortcodes, which Slack's
 * mostly match; a few Slack spellings are added). A workspace's own custom
 * emoji (:cool-doge:) are images only Slack has; reading them needs the
 * emoji:read permission, so until then they stay as their :name:.
 */
const MAP = SHORTCODES as Record<string, string>;

const CODE = /:([a-z0-9_+'-]+)(?:::skin-tone-(\d))?:/gi;
const TONE = ['', '', '\u{1F3FB}', '\u{1F3FC}', '\u{1F3FD}', '\u{1F3FE}', '\u{1F3FF}'];

export function emojify(text: string): string {
  if (!text || !text.includes(':')) return text;
  return text.replace(CODE, (whole, name: string, tone?: string) => {
    const e = MAP[name.toLowerCase()];
    if (!e) return whole;
    return tone && TONE[Number(tone)] ? e.replace(/\uFE0F$/, '') + TONE[Number(tone)] : e;
  });
}

/** Just the emoji for one name, or undefined (for reactions). */
export function emojiFor(name: string): string | undefined {
  return MAP[name.toLowerCase()];
}

/**
 * Emoji whose name matches what is typed after ":", best first: names that
 * start with it, then ones containing it; the workspace's own (custom) are
 * included when given. At most `limit`.
 */
export function searchEmoji(query: string, custom: Record<string, string> = {}, limit = 8): { name: string; glyph?: string; url?: string }[] {
  const q = query.toLowerCase();
  const starts: { name: string; glyph?: string; url?: string }[] = [];
  const has: typeof starts = [];
  const add = (name: string, v: { glyph?: string; url?: string }) => {
    if (name.startsWith(q)) starts.push({ name, ...v });
    else if (name.includes(q)) has.push({ name, ...v });
  };
  for (const [name, glyph] of Object.entries(MAP)) add(name, { glyph });
  for (const [name, url] of Object.entries(custom)) if (!url.startsWith('alias:')) add(name, { url });
  const byLen = (a: { name: string }, b: { name: string }) => a.name.length - b.name.length || a.name.localeCompare(b.name);
  return [...starts.sort(byLen), ...has.sort(byLen)].slice(0, limit);
}

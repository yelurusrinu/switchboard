import { beforeEach, describe, expect, it } from 'vitest';
import type { Approval, InboxItem, PetAsk, PetBriefing, PetDraft } from './api';
import type { PetNews } from './petNews';
import { approvalEvent, askEvent, briefEvent, clip, DEVICE_QUESTION_MAX, DEVICE_TEXT_MAX, diffShown, draftEvent, heardText, meetingEvent, newsEvent, parseAction, readDevicePrivacy, replyEvent, setDevicePrivacy, splitDeviceId, talkEvent, type Shown } from './petDevice';

const item = (over: Partial<InboxItem> = {}): InboxItem =>
  ({ id: 'm1', source: 'slack', title: 't', summary: 's', sender: 'Priya Sharma', status: 'pending', read: false, sourceTime: '2026-10-14T10:00:00Z', ...over }) as InboxItem;
const news = (over: Partial<PetNews> = {}): PetNews => ({ item: item(), count: 1, line: 'Can you confirm the batch?', read: true, ...over });
const shown = (cards: [string, Record<string, unknown>][], phase: Shown['phase'] = 'idle', kind: Shown['kind'] = 'owl'): Shown => ({
  cards: new Map(cards.map(([id, e]) => [id, { v: 1 as const, e: 'x', id, ...e }])),
  phase,
  kind,
});

describe('pet device: text', () => {
  it('clips at a word, adds an ellipsis, and never exceeds the limit', () => {
    const long = 'word '.repeat(200);
    const c = clip(long, 50);
    expect(c.length).toBeLessThanOrEqual(50);
    expect(c.endsWith('…')).toBe(true);
    expect(c).not.toMatch(/wor…$/);
    expect(clip('short', 50)).toBe('short');
    expect(clip('  a   b\n c ', 50)).toBe('a b c');
  });

  it('does not split an emoji (a surrogate pair)', () => {
    const s = `${'a'.repeat(48)}😀😀😀`;
    const c = clip(s, 50);
    for (let i = 0; i < c.length; i++) {
      const code = c.charCodeAt(i);
      if (code >= 0xd800 && code <= 0xdbff) expect(c.charCodeAt(i + 1)).toBeGreaterThanOrEqual(0xdc00);
    }
  });
});

describe('pet device: events from the cards', () => {
  beforeEach(() => localStorage.clear());

  it('a message becomes a news event with the sender, the read, the count and urgency', () => {
    const e = newsEvent(news({ count: 3, item: item({ triage: { ask: 'x', urgency: 'high', forMe: true, suggestion: 'reply', updatedAt: '' } as InboxItem['triage'] }) }));
    expect(e).toMatchObject({ e: 'news', id: 'news:m1', from: 'Priya Sharma', line: 'Can you confirm the batch?', n: 3, urg: 1 });
  });

  it('a stale read is not urgent', () => {
    const e = newsEvent(news({ item: item({ triage: { ask: 'x', urgency: 'high', stale: true, forMe: true, suggestion: 'reply', updatedAt: '' } as InboxItem['triage'] }) }));
    expect(e.urg).toBe(0);
  });

  it('a long message fits what the device can hold', () => {
    const e = newsEvent(news({ line: 'x y '.repeat(500) }));
    expect((e.line as string).length).toBeLessThanOrEqual(DEVICE_TEXT_MAX);
  });

  it('privacy: sender only drops the words, minimal drops the sender too', () => {
    expect(newsEvent(news(), 'sender')).toMatchObject({ from: 'Priya Sharma', line: '' });
    expect(newsEvent(news(), 'minimal')).toMatchObject({ from: 'New message', line: '' });
    const a: PetAsk = { sessionId: 's1', title: 'Billing', question: 'Resend the invoice to Acme?', options: ['Yes', 'No'], at: '2026-10-14T10:00:00Z' };
    expect(askEvent(a, 'full')).toMatchObject({ q: 'Resend the invoice to Acme?', opts: ['Yes', 'No'] });
    expect(askEvent(a, 'minimal')).toMatchObject({ q: 'Needs an answer', opts: [] });
  });

  it('privacy setting is remembered, defaults to full, and ignores junk', () => {
    expect(readDevicePrivacy()).toBe('full');
    setDevicePrivacy('minimal');
    expect(readDevicePrivacy()).toBe('minimal');
    localStorage.setItem('dispatch.pet-device-privacy', 'nonsense');
    expect(readDevicePrivacy()).toBe('full');
  });

  it('a question keeps at most three options', () => {
    const a: PetAsk = { sessionId: 's1', title: 'T', question: 'Q', options: ['a', 'b', 'c', 'd', 'e'], at: 't' };
    expect((askEvent(a).opts as string[]).length).toBe(3);
  });

  it('an approval names the app and the tool, and carries its summary only when privacy allows', () => {
    const ap = { id: 'ap1', clientId: 'c', client: 'Claude', tool: 'send_email', summary: 'to hr@example.com', status: 'pending', createdAt: '' } as Approval;
    expect(approvalEvent(ap)).toMatchObject({ e: 'approval', id: 'approval:ap1', what: 'Claude: send email. to hr@example.com' });
    expect(approvalEvent(ap, 'minimal').what).toBe('Claude: send email');
  });

  it('a draft, a meeting (in seconds, never negative) and a briefing (markdown stripped)', () => {
    expect(draftEvent({ itemId: 'i1', subject: 'Re: batch', at: 't' } as PetDraft)).toMatchObject({ e: 'draft', id: 'draft:i1', subject: 'Re: batch' });
    const now = Date.parse('2026-10-14T10:00:00Z');
    expect(meetingEvent({ id: 'e1', title: 'Sync', start: '2026-10-14T10:05:00Z' }, now)).toMatchObject({ e: 'meeting', in: 300 });
    expect(meetingEvent({ id: 'e1', title: 'Sync', start: '2026-10-14T09:00:00Z' }, now).in).toBe(0);
    expect(briefEvent({ day: 'd', text: '**4 meetings** today', source: 'morning', createdAt: '', seen: false } as PetBriefing).text).toBe('4 meetings today');
  });
});

describe('pet device: what to send', () => {
  it('the first state says hello and sends every card and the phase', () => {
    const ev = diffShown(null, shown([['news:a', { e: 'news' }]], 'thinking', 'fox'));
    expect(ev.map((e) => e.e)).toEqual(['hello', 'news', 'state']);
    expect(ev[0]).toMatchObject({ kind: 'fox' });
  });

  it('a steady state sends nothing', () => {
    const s = shown([['news:a', { e: 'news' }]]);
    expect(diffShown(s, shown([['news:a', { e: 'news' }]]))).toEqual([]);
  });

  it('a new card is added, a card that went is cleared, a changed phase is sent', () => {
    const prev = shown([['news:a', { e: 'news' }]], 'idle');
    const next = shown([['ask:b', { e: 'ask' }]], 'thinking');
    const ev = diffShown(prev, next);
    expect(ev.map((e) => `${e.e}:${e.id ?? ''}`)).toEqual(['ask:ask:b', 'clear:news:a', 'state:']);
  });

  it('a changed card (the count went up) is sent again', () => {
    const ev = diffShown(shown([['news:a', { e: 'news', n: 1 }]]), shown([['news:a', { e: 'news', n: 2 }]]));
    expect(ev).toHaveLength(1);
    expect(ev[0]).toMatchObject({ n: 2 });
  });

  it('a species change is its own event, and a reconnect resends everything', () => {
    const a = shown([['news:a', { e: 'news' }]], 'idle', 'owl');
    expect(diffShown(a, shown([['news:a', { e: 'news' }]], 'idle', 'cat')).map((e) => e.e)).toEqual(['kind']);
    expect(diffShown(a, a, true).map((e) => e.e)).toEqual(['hello', 'news', 'state']);
  });
});

describe('pet device: what comes back', () => {
  it('accepts a well-formed action', () => {
    expect(parseAction('{"v":1,"a":"done","id":"news:m1"}')).toEqual({ a: 'done', id: 'news:m1', val: undefined });
    expect(parseAction('{"a":"answer","id":"ask:s:t","val":"Yes"}')).toMatchObject({ a: 'answer', val: 'Yes' });
  });

  it('refuses junk: not JSON, wrong types, odd action names, empty or huge ids', () => {
    for (const bad of ['', 'nope', '[]', '1', 'null', '{"a":1,"id":"x"}', '{"a":"done"}', '{"a":"done","id":""}', '{"a":"Do It","id":"x"}', '{"a":"a;rm","id":"x"}', `{"a":"done","id":"${'x'.repeat(300)}"}`])
      expect(parseAction(bad)).toBeNull();
  });

  it('cuts a long value', () => {
    expect(parseAction(`{"a":"answer","id":"x","val":"${'v'.repeat(900)}"}`)?.val?.length).toBe(300);
  });

  it('splits a device id into its card type and the app id', () => {
    expect(splitDeviceId('news:m1')).toEqual({ type: 'news', rest: 'm1' });
    expect(splitDeviceId('ask:s1:2026-10-14T10:00:00Z')).toEqual({ type: 'ask', rest: 's1:2026-10-14T10:00:00Z' });
    expect(splitDeviceId('brief')).toEqual({ type: 'brief', rest: '' });
  });
});

describe('pet device: talking to the pet', () => {
  it('what was heard is tidied, and silence or noise is nothing', () => {
    expect(heardText('  what   is\n on my plate ')).toBe('what is on my plate');
    for (const noise of ['', '   ', '[BLANK_AUDIO]', '(silence)', '[Music]', '(music).', '...', '?!', '\u266a']) expect(heardText(noise)).toBe('');
    expect(heardText('Hello [BLANK_AUDIO] there')).toBe('Hello [BLANK_AUDIO] there');
  });

  it('a very long question is cut, not refused', () => {
    const t = heardText('word '.repeat(400));
    expect(t.length).toBeLessThanOrEqual(DEVICE_QUESTION_MAX);
    expect(t.length).toBeGreaterThan(100);
  });

  it('numbers and non-English letters count as words', () => {
    expect(heardText('310')).toBe('310');
    expect(heardText('\u0928\u092e\u0938\u094d\u0924\u0947')).toBe('\u0928\u092e\u0938\u094d\u0924\u0947');
  });

  it('progress events fit the board: a short text', () => {
    const e = talkEvent('heard', 'x'.repeat(200));
    expect(e).toMatchObject({ v: 1, e: 'talk', s: 'heard' });
    expect(String(e.t).length).toBeLessThanOrEqual(40);
    expect(talkEvent('thinking')).toMatchObject({ s: 'thinking', t: '' });
  });

  it('the answer is a card with the question as its heading, plain text, and fits the device buffer', () => {
    const e = replyEvent('What is on my plate today?', '**Three things:** `reply` to Priya, # the batch, > and a call.', 1700000000000);
    expect(e).toMatchObject({ v: 1, e: 'reply', id: 'reply:1700000000000', q: 'What is on my plate today?' });
    expect(String(e.text)).not.toMatch(/[*`#>]/);
    const long = replyEvent('q', 'sentence. '.repeat(200));
    expect(String(long.text).length).toBeLessThanOrEqual(DEVICE_TEXT_MAX);
    expect(JSON.stringify(long).length).toBeLessThan(700);          // the Mac shell refuses a line over 700 bytes
  });

  it('a reply card is not something the device can act on, but it can be dismissed like any card', () => {
    expect(parseAction('{"v":1,"a":"dismiss","id":"reply:1"}')).toEqual({ a: 'dismiss', id: 'reply:1', val: undefined });
    expect(splitDeviceId('reply:1700000000000')).toEqual({ type: 'reply', rest: '1700000000000' });
  });
});

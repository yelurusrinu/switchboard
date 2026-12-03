import { describe, expect, it } from 'vitest';
import { mentionAt, suggest, toSlackMarkup } from './slackMentions';

const people = [
  { id: 'U1', name: 'Jay', realName: 'Jay Kumar', handle: 'jay.k' },
  { id: 'U2', name: 'Jay Patel', realName: 'Jay Patel', handle: 'jayp' },
  { id: 'U3', name: 'Mei', realName: 'Mei Chen', handle: 'mei' },
];
const channels = [{ id: 'C1', name: 'support' }, { id: 'C2', name: 'prod-releases' }];

describe('Slack mentions', () => {
  it('turns people, channels and group mentions into Slack markup', () => {
    expect(toSlackMarkup('@Jay Patel and @Mei, see #prod-releases. @here', [], people, channels)).toBe('<@U2> and <@U3>, see <#C2>. <!here>');
    expect(toSlackMarkup('thanks @Jay!', [], people, channels)).toBe('thanks <@U1>!');
    expect(toSlackMarkup('hi @all', [], people, channels)).toBe('hi <!channel>');
    // Emails and unknown names stay text.
    expect(toSlackMarkup('mail jay@acme.com or @nobody', [], people, channels)).toBe('mail jay@acme.com or @nobody');
    // A pick from the list wins (right id even for a shared name).
    expect(toSlackMarkup('@Jay can you look', [{ text: '@Jay', markup: '<@U9>' }], people, channels)).toBe('<@U9> can you look');
  });

  it('suggests as you type @ or #, including @here / @channel / @everyone', () => {
    const q = mentionAt('ping @ja', 8)!;
    expect(q).toMatchObject({ trigger: '@', query: 'ja' });
    expect(suggest(q, people, channels).map((o) => o.label)).toEqual(['@Jay', '@Jay Patel']);
    expect(suggest({ trigger: '@', query: 'h' }, people, channels).map((o) => o.label)).toContain('@here');
    expect(suggest({ trigger: '#', query: 'sup' }, people, channels)[0]).toMatchObject({ label: '#support', markup: '<#C1>' });
    expect(mentionAt('email a@b', 9)).toBeNull();
  });
});

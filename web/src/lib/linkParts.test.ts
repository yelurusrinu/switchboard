import { describe, expect, it } from 'vitest';
import { linkParts } from '../components/Inbox';

describe('linkParts', () => {
  it('makes labelled and bare links clickable, leaving punctuation out', () => {
    const p = linkParts('go thru [this doc](https://claude.ai/artifact/abc?sk=B-uz#x), and see https://acme.com/a. Or www.x.io!');
    expect(p.filter((x) => x.href)).toEqual([
      { text: 'this doc', href: 'https://claude.ai/artifact/abc?sk=B-uz#x' },
      { text: 'https://acme.com/a', href: 'https://acme.com/a' },
      { text: 'www.x.io', href: 'https://www.x.io' },
    ]);
    expect(p.map((x) => x.text).join('')).toBe('go thru this doc, and see https://acme.com/a. Or www.x.io!');
  });
  it('keeps balanced brackets in an address and drops a closing one', () => {
    expect(linkParts('(https://en.wikipedia.org/wiki/Go_(game))').find((x) => x.href)?.href).toBe('https://en.wikipedia.org/wiki/Go_(game)');
    expect(linkParts('(see https://a.com/x)').find((x) => x.href)?.href).toBe('https://a.com/x');
  });
  it('never links other schemes', () => {
    expect(linkParts('[x](javascript:alert(1)) file:///etc').every((x) => !x.href)).toBe(true);
  });
});

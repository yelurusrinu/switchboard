import { describe, expect, it } from 'vitest';
import { isSpokenNo, isSpokenYes, speakable } from './useVoice';

describe('voice helpers', () => {
  it('reads answers without markup or long links', () => {
    expect(speakable('**Two** items: see [the doc](https://x.io/a) or https://y.io/b')).toBe('Two items: see the doc or a link');
    expect(speakable('Run ```\ncode\n``` now')).toBe('Run (code omitted) now');
  });
  it('hears yes and no', () => {
    expect(isSpokenYes('Yes please')).toBe(true);
    expect(isSpokenYes('send it')).toBe(true);
    expect(isSpokenYes('what is yes')).toBe(false);
    expect(isSpokenNo('no, skip it')).toBe(true);
    expect(isSpokenNo('know what')).toBe(false);
  });
});

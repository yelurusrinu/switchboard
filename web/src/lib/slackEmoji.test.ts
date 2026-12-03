import { describe, expect, it } from 'vitest';
import { emojify } from './slackEmoji';

describe('emojify', () => {
  it('turns Slack shortcodes into emoji, and leaves custom ones as they are', () => {
    expect(emojify('vaakay :+1: :pray: :white_check_mark:')).toBe('vaakay 👍️ 🙏 ✅️');
    expect(emojify('thanks :thumbsup: :slightly_smiling_face:')).toBe('thanks 👍️ 🙂');
    expect(emojify('vaakay :cool-doge:')).toBe('vaakay :cool-doge:');
    expect(emojify(':wave::skin-tone-3:')).toBe('👋🏼');
    expect(emojify('time 10:30: done')).toBe('time 10:30: done');
  });
});

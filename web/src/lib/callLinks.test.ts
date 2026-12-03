import { describe, expect, it } from 'vitest';
import { findCallLinks } from './callLinks';

describe('findCallLinks', () => {
  it('finds each service once, in order', () => {
    const t = 'Join https://us02web.zoom.us/j/8123456789?pwd=abc. or https://meet.google.com/abc-defg-hij, also https://zoom.us/j/999';
    expect(findCallLinks(t)).toEqual([
      { service: 'Zoom', url: 'https://us02web.zoom.us/j/8123456789?pwd=abc' },
      { service: 'Google Meet', url: 'https://meet.google.com/abc-defg-hij' },
    ]);
  });
  it('knows Teams, Webex and huddles', () => {
    const t = '<https://teams.microsoft.com/l/meetup-join/19%3ameeting_x/0?context=%7b%7d> https://acme.webex.com/meet/jane https://app.slack.com/huddle/T1/C2';
    expect(findCallLinks(t).map((c) => c.service)).toEqual(['Teams', 'Webex', 'Slack huddle']);
  });
  it('ignores ordinary links and plain http', () => {
    expect(findCallLinks('see https://zoom.us/pricing and http://meet.google.com/abc-defg-hij')).toEqual([]);
  });
});

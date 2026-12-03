import { render, screen } from '@testing-library/react';
import { describe, expect, it } from 'vitest';
import { parseConversation } from './Inbox';
import type { InboxItem } from '../lib/api';

const NOTE = '(This is what Dispatch saw in WhatsApp Web. Older messages are only in WhatsApp.)';
const chat = (full: string) =>
  ({ id: 'whatsapp-abc', source: 'whatsapp', title: 'Equal <> HDFC - Hyper support', sender: 'Ravi', fullContent: full + '\n\n' + NOTE }) as unknown as InboxItem;

describe('WhatsApp photos in a thread', () => {
  it('turns the photo line into a photo on that message, with its words', () => {
    const m = parseConversation(chat('[10:15 AM] Ravi: see the error\n[photo:ab12cd]\n\n[10:20 AM] You: thanks'));
    expect(m[0]).toMatchObject({ who: 'Ravi', body: 'see the error', photo: { key: 'ab12cd', chat: 'Equal <> HDFC - Hyper support' } });
    expect(m[1]).toMatchObject({ who: 'You', body: 'thanks' });
    expect(m[1].photo).toBeUndefined();
  });

  it('a photo with no words is a message of only a photo, and one with no preview says so', () => {
    const m = parseConversation(chat('[10:15 AM] Ravi: \n[photo:ab12cd]\n\n[10:16 AM] Ravi: nice\n[photo]'));
    expect(m[0].body).toBe('');
    expect(m[0].photo?.key).toBe('ab12cd');
    expect(m[1]).toMatchObject({ body: 'nice', photo: { key: '' } });
  });

  it('only the LAST line of a message is a photo marker: the words of a message that mention one stay words', () => {
    const m = parseConversation(chat('[10:15 AM] Ravi: type [photo] in the box and send\n\n[10:16 AM] Ravi: ok'));
    expect(m[0].photo).toBeUndefined();
    expect(m[0].body).toContain('[photo]');
  });
});

import { WhatsAppPhotoForTest } from './Inbox';
describe('the photo element', () => {
  it('points at the preview of that chat and says when there is none', () => {
    const { rerender } = render(<WhatsAppPhotoForTest photo={{ key: 'ab12', chat: 'Ops team' }} />);
    expect((screen.getByAltText('Photo') as HTMLImageElement).src).toContain('/api/v1/whatsapp/photo?chat=Ops%20team&key=ab12');
    rerender(<WhatsAppPhotoForTest photo={{ key: '', chat: 'Ops team' }} />);
    expect(screen.getByTestId('whatsapp-photo-missing').textContent).toContain('no preview kept');
  });
});

import { render } from '@testing-library/react';
import { describe, expect, it } from 'vitest';
import { HtmlMessage } from './Inbox';

const att = (id: string, contentId: string) => ({ id, name: `${contentId}.png`, mimetype: 'image/png', size: 10, contentId });
const frameDoc = (c: HTMLElement) => c.querySelector('iframe')!.getAttribute('srcdoc') ?? '';

describe('pictures in a mail message', () => {
  it('shows a picture that is an attachment of the same message', () => {
    const { container } = render(<HtmlMessage html='<img src="cid:logo1">' messageId="M1" attachments={[att('A1', 'logo1')]} />);
    expect(frameDoc(container)).toContain('gmail-attachment?message=M1&amp;id=A1'.replace('&amp;', '&'));
    expect(frameDoc(container)).not.toContain('cid:logo1');
  });

  it('shows a quoted picture that came on an EARLIER message of the thread (live: 27 of 173 pictures were blank)', () => {
    const { container } = render(
      <HtmlMessage
        html='<blockquote><img src="cid:ii_old"></blockquote>'
        messageId="M2"
        attachments={[]}
        siblings={[{ messageId: 'M1', attachments: [att('A9', 'ii_old')] }]}
      />,
    );
    const d = frameDoc(container);
    expect(d).toContain('message=M1&id=A9');
    expect(d).not.toContain('cid:ii_old');
  });

  it('prefers the message\'s own picture over a sibling with the same id, and survives a stray % in the id', () => {
    const { container } = render(
      <HtmlMessage
        html='<img src="cid:same"><img src="cid:100%bad">'
        messageId="M2"
        attachments={[att('OWN', 'same')]}
        siblings={[{ messageId: 'M1', attachments: [att('THEIRS', 'same')] }]}
      />,
    );
    const d = frameDoc(container);
    expect(d).toContain('id=OWN');
    expect(d).not.toContain('id=THEIRS');
  });

  it('a Outlook sibling downloads from the sibling\'s own account', () => {
    const { container } = render(
      <HtmlMessage html='<img src="cid:x1">' messageId="M2" siblings={[{ messageId: 'M1', conn: 'outlook~2', attachments: [att('A1', 'x1')] }]} />,
    );
    expect(frameDoc(container)).toContain('conn=outlook~2');
  });
});

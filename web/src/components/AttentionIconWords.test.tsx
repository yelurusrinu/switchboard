import { render } from '@testing-library/react';
import { describe, expect, it } from 'vitest';
import { AttentionIcon } from './StateBadge';

describe('AttentionIcon', () => {
  it('says in words that a session ended without a reply, not the raw code', () => {
    const { container } = render(<AttentionIcon reasons={['no_reply']} />);
    const title = container.querySelector('[title]')?.getAttribute('title') ?? '';
    expect(title).toContain('ended without a reply');
    expect(title).not.toContain('no_reply');
  });
});

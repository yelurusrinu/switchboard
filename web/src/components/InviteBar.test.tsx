import { describe, expect, it, vi, beforeEach } from 'vitest';
import { render, screen, fireEvent, waitFor } from '@testing-library/react';
import { InviteBar } from './Inbox';
import { api } from '../lib/api';

describe('InviteBar', () => {
  beforeEach(() => vi.restoreAllMocks());
  it('sends the answer and shows it', async () => {
    const spy = vi.spyOn(api, 'inboxInviteRespond').mockResolvedValue({ sent: true });
    render(<InviteBar itemId="outlook-conv-A" messageId="m1" invite={{ response: 'none' }} />);
    fireEvent.click(screen.getByTestId('invite-tentative'));
    await waitFor(() => expect(screen.getByRole('status').textContent).toContain('answered maybe'));
    expect(spy).toHaveBeenCalledWith('outlook-conv-A', 'm1', 'tentative');
    expect(screen.getByTestId('invite-tentative').getAttribute('aria-pressed')).toBe('true');
  });
  it('shows an earlier answer without sending', () => {
    const spy = vi.spyOn(api, 'inboxInviteRespond');
    render(<InviteBar itemId="x" messageId="m" invite={{ response: 'declined' }} />);
    expect(screen.getByRole('status').textContent).toContain('You declined');
    expect(spy).not.toHaveBeenCalled();
  });
  it('asks to reconnect and does not claim it was sent', async () => {
    vi.spyOn(api, 'inboxInviteRespond').mockResolvedValue({ sent: false, reconnect: true });
    render(<InviteBar itemId="x" messageId="m" invite={{ response: 'none' }} />);
    fireEvent.click(screen.getByTestId('invite-accept'));
    await waitFor(() => expect(screen.getByRole('status').textContent).toContain('Reconnect'));
    expect(screen.getByTestId('invite-accept').getAttribute('aria-pressed')).toBe('false');
  });
  it('says a cancelled meeting is cancelled', () => {
    render(<InviteBar itemId="x" messageId="m" invite={{ response: 'none', cancelled: true }} />);
    expect(screen.getByTestId('invite-cancelled')).toBeTruthy();
    expect(screen.queryByTestId('invite-accept')).toBeNull();
  });
});

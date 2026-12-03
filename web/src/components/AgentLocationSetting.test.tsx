import { describe, expect, it, vi, beforeEach } from 'vitest';
import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { AgentLocationSetting } from './SettingsDialog';
import { api, type AgentLocation } from '../lib/api';

vi.mock('../lib/api', async (orig) => {
  const real = await orig<typeof import('../lib/api')>();
  return { ...real, api: { ...real.api, agentLocation: vi.fn(), setAgentLocation: vi.fn(), browse: vi.fn() } };
});

const base: AgentLocation = { editable: true, chosen: '', home: '/h/.dispatch', fallback: '/h/.dispatch/local-trust' };
const wrap = () =>
  render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <AgentLocationSetting />
    </QueryClientProvider>,
  );

beforeEach(() => {
  vi.mocked(api.agentLocation).mockReset();
  vi.mocked(api.setAgentLocation).mockReset();
  vi.mocked(api.browse).mockResolvedValue({
    path: '/Users/me/code', parent: '/Users/me', root: '/', items: [],
  } as never);
});

describe('Default agent location', () => {
  it('says the Switchboard folder is used when nothing is chosen', async () => {
    vi.mocked(api.agentLocation).mockResolvedValue(base);
    wrap();
    expect((await screen.findByTestId('agent-location-current')).textContent).toContain('/h/.dispatch/local-trust');
    expect(screen.queryByText('Use the Switchboard folder')).toBeNull();
  });

  it('shows the chosen folder and resets to the Switchboard folder', async () => {
    vi.mocked(api.agentLocation).mockResolvedValue({ ...base, chosen: '/Users/me/code' });
    vi.mocked(api.setAgentLocation).mockResolvedValue(base);
    wrap();
    expect((await screen.findByTestId('agent-location-current')).textContent).toContain('/Users/me/code');
    await userEvent.click(screen.getByText('Use the Switchboard folder'));
    await waitFor(() => expect(api.setAgentLocation).toHaveBeenCalledWith(''));
    await waitFor(() => expect(screen.getByTestId('agent-location-current').textContent).toContain('local-trust'));
  });

  it('saves a folder picked in the browser', async () => {
    vi.mocked(api.agentLocation).mockResolvedValue(base);
    vi.mocked(api.setAgentLocation).mockResolvedValue({ ...base, chosen: '/Users/me/code' });
    wrap();
    await userEvent.click(await screen.findByText('Choose a folder'));
    await userEvent.click(await screen.findByText('Use this'));
    await waitFor(() => expect(api.setAgentLocation).toHaveBeenCalledWith('/Users/me/code'));
  });

  it('shows the refusal when the server says no', async () => {
    vi.mocked(api.agentLocation).mockResolvedValue(base);
    vi.mocked(api.setAgentLocation).mockRejectedValue(new Error('Agents cannot run there: that is the root of the disk.'));
    wrap();
    await userEvent.click(await screen.findByText('Choose a folder'));
    await userEvent.click(await screen.findByText('Use this'));
    expect((await screen.findByRole('alert')).textContent).toContain('root of the disk');
  });

  it('shows a stored folder that cannot be used, and offers no change to a phone', async () => {
    vi.mocked(api.agentLocation).mockResolvedValue({ ...base, editable: false, chosen: '/x', problem: 'that folder does not exist' });
    wrap();
    expect((await screen.findByRole('alert')).textContent).toContain('does not exist');
    expect(screen.queryByText('Choose a folder')).toBeNull();
    expect(screen.getByText(/Only the person at the Mac/)).toBeTruthy();
  });
});

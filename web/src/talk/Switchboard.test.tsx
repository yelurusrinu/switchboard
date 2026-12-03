import { describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { OrgTree, type OrgUnit } from './OrgTree';
import { CommsView, type Comms } from './CommsView';
import { KnowledgeView, type DocRow } from './KnowledgeView';
import org from './fixtures/factory-org.json';
import comms from './fixtures/factory-comms.json';
import docs from './fixtures/factory-docs.json';

// Fixtures are real /api/v1/voice/{org,comms,docs} responses for the factory pack, so a backend shape change breaks these.
const units = org.units as unknown as OrgUnit[];

describe('Organisation tree', () => {
  it('shows the plant with its units, marks the speaker and asks about a unit', () => {
    const onAsk = vi.fn();
    render(<OrgTree units={units} personId="ravi" onAsk={onAsk} />);
    expect(screen.getByTestId('org-row-fa-line2')).toBeTruthy();
    expect(screen.getAllByText('you').length).toBeGreaterThan(0);
    fireEvent.click(screen.getByTestId('org-row-fa-maint'));
    const detail = screen.getByTestId('org-detail');
    expect(within(detail).getAllByText('Maintenance & reliability').length).toBeGreaterThan(0);
    fireEvent.click(within(detail).getByRole('button', { name: /Ask about this/ }));
    expect(onAsk).toHaveBeenCalledWith(expect.stringContaining('Maintenance & reliability'));
  });

  it('waits for data without crashing', () => {
    render(<OrgTree units={undefined} />);
    expect(screen.queryByTestId('org-tree')).toBeNull();
  });
});

describe('People and communication', () => {
  it('profiles how the speaker writes and sends a message as them', async () => {
    const onSend = vi.fn(async () => {});
    render(<CommsView data={comms as unknown as Comms} personId="ravi" onSend={onSend} />);
    const profile = screen.getByTestId('comms-profile');
    expect(within(profile).getByText('Ravi Kumar')).toBeTruthy();
    expect(profile.textContent).toMatch(/Hinglish/);
    fireEvent.change(within(profile).getByLabelText('Message'), { target: { value: 'P-3 check kar lo' } });
    fireEvent.submit(within(profile).getByLabelText('Message').closest('form')!);
    await waitFor(() => expect(onSend).toHaveBeenCalledWith('ravi', expect.any(String), 'P-3 check kar lo'));
  });
});

describe('Knowledge', () => {
  const rows = docs.docs as unknown as DocRow[];
  const view = (upload = vi.fn(async () => null as string | null)) =>
    render(<KnowledgeView docs={rows} units={units.map((u) => ({ id: u.id, name: u.name }))} by="Ravi Kumar" upload={upload} remove={async () => {}} />);

  it('lists every source with its type, language and authority, and filters them', () => {
    view();
    expect(screen.getAllByTestId('knowledge-row')).toHaveLength(rows.length);
    expect(screen.getAllByText('SOP').length).toBeGreaterThan(0);
    fireEvent.change(screen.getByLabelText('Filter'), { target: { value: 'tamil' } });
    expect(screen.getAllByTestId('knowledge-row').length).toBeLessThan(rows.length);
  });

  it('will not upload an empty document, and sends the speaker with a real one', async () => {
    const upload = vi.fn(async () => null as string | null);
    view(upload);
    fireEvent.click(screen.getByTestId('upload-toggle'));
    const form = screen.getByTestId('upload-form');
    fireEvent.submit(form);
    expect(await within(form).findByText('Choose a file or paste the text.')).toBeTruthy();
    expect(upload).not.toHaveBeenCalled();
    fireEvent.change(within(form).getByPlaceholderText(/Any language/), { target: { value: 'Pump P-3: grease every 500 hours.' } });
    fireEvent.submit(form);
    await waitFor(() => expect(upload).toHaveBeenCalledTimes(1));
    const sent = (upload.mock.calls[0] as unknown as [FormData])[0];
    expect(sent.get('by')).toBe('Ravi Kumar');
    await waitFor(() => expect(screen.queryByTestId('upload-form')).toBeNull());
  });
});

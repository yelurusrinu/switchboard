import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { Approval, PetAsk, PetBriefing, PetDraft } from '../lib/api';
import { runDeviceAction, type DeviceCards, type DeviceHandlers } from './usePetDevice';

const sent: { event: Record<string, unknown> }[] = [];
beforeEach(() => {
  sent.length = 0;
  (window as unknown as { webkit: unknown }).webkit = { messageHandlers: { petDevice: { postMessage: (m: { action: string; event: Record<string, unknown> }) => m.action === 'send' && sent.push(m) } } };
});

const none: DeviceCards = { approval: null, ask: null, draft: null, news: null, brief: null, meeting: null };
type Mocked = { [K in keyof DeviceHandlers]: ReturnType<typeof vi.fn> };
const handlers = (): Mocked & DeviceHandlers => ({
  openItem: vi.fn(),
  openSession: vi.fn(),
  join: vi.fn(),
  doneItem: vi.fn().mockResolvedValue(undefined),
  snoozeItem: vi.fn().mockResolvedValue(undefined),
  answerAsk: vi.fn().mockResolvedValue(undefined),
  dismissAsk: vi.fn(),
  dismissDraft: vi.fn(),
  dismissNews: vi.fn(),
  dismissBrief: vi.fn(),
  dismissMeeting: vi.fn(),
}) as unknown as Mocked & DeviceHandlers;
const ask: PetAsk = { sessionId: 's1', title: 'Billing', question: 'Resend?', options: ['Yes', 'No'], at: 't1' };
const lastAck = () => sent[sent.length - 1]?.event;

describe('what a tap on the desk pet is allowed to do', () => {
  it('done and snooze change the message, then the card goes and the board is told', async () => {
    const h = handlers();
    await runDeviceAction({ a: 'done', id: 'news:m1' }, none, h);
    expect(h.doneItem).toHaveBeenCalledWith('m1');
    expect(h.dismissNews).toHaveBeenCalled();
    expect(lastAck()).toMatchObject({ e: 'ack', id: 'news:m1', ok: true });
    await runDeviceAction({ a: 'snooze', id: 'news:m1' }, none, h);
    expect(h.snoozeItem).toHaveBeenCalledWith('m1');
  });

  it('open and reply go to the main window, never send anything', async () => {
    const h = handlers();
    await runDeviceAction({ a: 'open', id: 'news:m1' }, none, h);
    expect(h.openItem).toHaveBeenCalledWith('m1');
    await runDeviceAction({ a: 'reply', id: 'news:m1' }, none, h);
    expect(h.openItem).toHaveBeenLastCalledWith('m1', 'reply');
    expect(h.answerAsk).not.toHaveBeenCalled();
  });

  it('an approval is NEVER decided from the board, whatever it asks for', async () => {
    const h = handlers();
    const ap = { id: 'ap1', status: 'pending' } as Approval;
    for (const act of ['approve', 'decline', 'answer', 'done', 'open', 'ack']) await runDeviceAction({ a: act, id: 'approval:ap1', val: 'Yes' }, { ...none, approval: ap }, h);
    for (const fn of Object.values(h)) expect(fn).not.toHaveBeenCalled();
    expect(sent.every((s) => s.event.ok === false && s.event.note === 'decide on the Mac')).toBe(true);
  });

  it('only an answer the question offered is sent', async () => {
    const h = handlers();
    await runDeviceAction({ a: 'answer', id: 'ask:s1:t1', val: 'Yes' }, { ...none, ask }, h);
    expect(h.answerAsk).toHaveBeenCalledWith('s1', 'Yes');
    expect(lastAck()).toMatchObject({ ok: true });
    (h.answerAsk as unknown as ReturnType<typeof vi.fn>).mockClear();
    await runDeviceAction({ a: 'answer', id: 'ask:s1:t1', val: 'Delete everything' }, { ...none, ask }, h);
    await runDeviceAction({ a: 'answer', id: 'ask:s1:t1' }, { ...none, ask }, h);
    expect(h.answerAsk).not.toHaveBeenCalled();
    expect(lastAck()).toMatchObject({ ok: false, note: 'not handled' });
  });

  it('a tap about a question that is no longer showing is refused', async () => {
    const h = handlers();
    await runDeviceAction({ a: 'answer', id: 'ask:s1:OLD', val: 'Yes' }, { ...none, ask }, h);
    await runDeviceAction({ a: 'open', id: 'ask:s1:t1' }, none, h);
    expect(h.answerAsk).not.toHaveBeenCalled();
    expect(h.openSession).not.toHaveBeenCalled();
    expect(sent.every((s) => s.event.ok === false)).toBe(true);
  });

  it('join only opens the call link of the meeting that is showing', async () => {
    const h = handlers();
    const meeting = { id: 'e1', title: 'Sync', start: '', joinUrl: 'https://meet.example.com/x', nudge: 'early' } as unknown as DeviceCards['meeting'];
    await runDeviceAction({ a: 'join', id: 'meeting:OTHER' }, { ...none, meeting }, h);
    expect(h.join).not.toHaveBeenCalled();
    await runDeviceAction({ a: 'join', id: 'meeting:e1' }, { ...none, meeting }, h);
    expect(h.join).toHaveBeenCalledWith('https://meet.example.com/x');
  });

  it('a draft and a briefing can be dismissed or opened, nothing more', async () => {
    const h = handlers();
    const draft = { itemId: 'i1', subject: 's', at: 't' } as PetDraft;
    await runDeviceAction({ a: 'dismiss', id: 'draft:i1' }, { ...none, draft }, h);
    expect(h.dismissDraft).toHaveBeenCalledWith(draft);
    await runDeviceAction({ a: 'open', id: 'draft:i1' }, { ...none, draft }, h);
    expect(h.openItem).toHaveBeenCalledWith('i1');
    const brief = { day: 'd', text: 't', source: 'morning', createdAt: 'c', seen: false } as PetBriefing;
    await runDeviceAction({ a: 'dismiss', id: 'brief' }, { ...none, brief }, h);
    expect(h.dismissBrief).toHaveBeenCalledWith(brief);
    await runDeviceAction({ a: 'done', id: 'draft:i1' }, { ...none, draft }, h);
    expect(h.doneItem).not.toHaveBeenCalled();
  });

  it('an unknown card type or action is refused, and a failing handler is reported, not thrown', async () => {
    const h = handlers();
    await runDeviceAction({ a: 'done', id: 'whatever:1' }, none, h);
    expect(lastAck()).toMatchObject({ ok: false, note: 'not handled' });
    (h.doneItem as unknown as ReturnType<typeof vi.fn>).mockRejectedValueOnce(new Error('network down'));
    await expect(runDeviceAction({ a: 'done', id: 'news:m1' }, none, h)).resolves.toBeUndefined();
    expect(lastAck()).toMatchObject({ ok: false, note: 'network down' });
    expect(h.dismissNews).not.toHaveBeenCalled();
  });
});

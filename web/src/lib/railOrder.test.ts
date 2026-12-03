import { beforeEach, describe, expect, it } from 'vitest';
import { DEFAULT_ORDER, moveItem, normalizeOrder, nudgeItem, RAIL_IDS, RAIL_ORDER_KEY, readOrder, resetOrder, writeOrder } from './railOrder';

beforeEach(() => localStorage.clear());
const all = (o: { top: string[]; group: string[] }) => [...o.top, ...o.group].sort();

describe('the left bar order', () => {
  it('defaults to four items at the top and the rest in the group', () => {
    expect(readOrder()).toEqual(DEFAULT_ORDER);
  });
  it('every item is somewhere exactly once, whatever was stored', () => {
    for (const raw of [null, 'x', 5, {}, { top: 'no' }, { top: ['saved', 'saved', 'nope'], group: ['saved', 'done'] }, { top: [], group: [] }]) {
      expect(all(normalizeOrder(raw)), JSON.stringify(raw)).toEqual([...RAIL_IDS].sort());
    }
  });
  it('keeps the stored order and puts a new item where it goes by default', () => {
    const o = normalizeOrder({ top: ['done', 'waiting'], group: ['saved'] });
    expect(o.top.slice(0, 2)).toEqual(['done', 'waiting']);
    expect(o.top).toContain('snoozed');
    expect(o.group).toEqual(['saved', 'drafts', 'meetings']);
  });
  it('moves an item before another, across places, and to the end', () => {
    expect(moveItem(DEFAULT_ORDER, 'drafts', 'top', 'waiting').top).toEqual(['drafts', 'waiting', 'snoozed', 'awaiting', 'done']);
    expect(moveItem(DEFAULT_ORDER, 'drafts', 'top').top.at(-1)).toBe('drafts');
    const m = moveItem(DEFAULT_ORDER, 'done', 'group', 'saved');
    expect(m.group).toEqual(['drafts', 'done', 'saved', 'meetings']);
    expect(m.top).not.toContain('done');
  });
  it('moving an item before itself changes nothing', () => {
    expect(moveItem(DEFAULT_ORDER, 'waiting', 'top', 'waiting')).toBe(DEFAULT_ORDER);
  });
  it('a move never loses or doubles an item', () => {
    let o = DEFAULT_ORDER;
    for (const [id, to, before] of [['done', 'group', 'drafts'], ['saved', 'top', null], ['waiting', 'group', null], ['meetings', 'top', 'snoozed']] as const) o = moveItem(o, id, to, before);
    expect(all(o)).toEqual([...RAIL_IDS].sort());
  });
  it('nudges one step inside its place, and stops at the ends', () => {
    expect(nudgeItem(DEFAULT_ORDER, 'snoozed', -1).top.slice(0, 2)).toEqual(['snoozed', 'waiting']);
    expect(nudgeItem(DEFAULT_ORDER, 'waiting', -1)).toBe(DEFAULT_ORDER);
    expect(nudgeItem(DEFAULT_ORDER, 'meetings', 1)).toBe(DEFAULT_ORDER);
  });
  it('writes, reads back, and resets', () => {
    writeOrder(moveItem(DEFAULT_ORDER, 'drafts', 'top', 'waiting'));
    expect(readOrder().top[0]).toBe('drafts');
    resetOrder();
    expect(localStorage.getItem(RAIL_ORDER_KEY)).toBeNull();
    expect(readOrder()).toEqual(DEFAULT_ORDER);
  });
});

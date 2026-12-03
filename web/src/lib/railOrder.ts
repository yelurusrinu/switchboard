/**
 * The order of the Inbox's left bar, as the person arranged it.
 *
 * The bar's navigation items (Waiting on you, Later, Waiting on others, Done, Drafts, Saved, Meeting notes) live in one of
 * two places: loose at the top, or inside the "Conversations" group. Drag an item to reorder it, or across to the other
 * place. The arrangement is kept on this Mac. A new item the app adds later lands in its default place; an item that no
 * longer exists is dropped; nothing is ever lost or shown twice.
 */
export type RailId = 'waiting' | 'snoozed' | 'awaiting' | 'done' | 'drafts' | 'saved' | 'meetings';
export type RailPlace = 'top' | 'group';
export type RailOrder = { top: RailId[]; group: RailId[] };

export const RAIL_IDS: RailId[] = ['waiting', 'snoozed', 'awaiting', 'done', 'drafts', 'saved', 'meetings'];
/** The group that holds mail, Slack messages, GitHub items and the rest: everything that arrives, in one place. */
export const RAIL_GROUP_LABEL = 'Conversations';
export const RAIL_ORDER_KEY = 'dispatch.rail-order';
export const RAIL_ORDER_EVENT = 'rail-order:changed';

export const DEFAULT_ORDER: RailOrder = {
  top: ['waiting', 'snoozed', 'awaiting', 'done'],
  group: ['drafts', 'saved', 'meetings'],
};

/** Make any stored value a valid order: known ids only, each once, and every id somewhere. */
export function normalizeOrder(raw: unknown): RailOrder {
  const seen = new Set<RailId>();
  const take = (list: unknown): RailId[] =>
    (Array.isArray(list) ? list : []).filter((id): id is RailId => {
      if (!RAIL_IDS.includes(id as RailId) || seen.has(id as RailId)) return false;
      seen.add(id as RailId);
      return true;
    });
  const stored = (raw && typeof raw === 'object' ? raw : {}) as Partial<Record<RailPlace, unknown>>;
  const top = take(stored.top);
  const group = take(stored.group);
  // Anything not placed yet goes where it goes by default.
  for (const id of RAIL_IDS) {
    if (seen.has(id)) continue;
    (DEFAULT_ORDER.top.includes(id) ? top : group).push(id);
    seen.add(id);
  }
  return { top, group };
}

export function readOrder(): RailOrder {
  try {
    const raw = localStorage.getItem(RAIL_ORDER_KEY);
    return normalizeOrder(raw ? JSON.parse(raw) : null);
  } catch {
    return normalizeOrder(null);
  }
}

export function writeOrder(order: RailOrder) {
  try {
    localStorage.setItem(RAIL_ORDER_KEY, JSON.stringify(order));
  } catch {
    /* not kept */
  }
  window.dispatchEvent(new Event(RAIL_ORDER_EVENT));
}

export function resetOrder() {
  try {
    localStorage.removeItem(RAIL_ORDER_KEY);
  } catch {
    /* nothing kept */
  }
  window.dispatchEvent(new Event(RAIL_ORDER_EVENT));
}

/**
 * Move an item to a place, in front of `before` (or last when there is none). Moving an item onto itself, or in front of
 * itself, changes nothing.
 */
export function moveItem(order: RailOrder, id: RailId, to: RailPlace, before?: RailId | null): RailOrder {
  if (before === id) return order;
  const next: RailOrder = { top: order.top.filter((x) => x !== id), group: order.group.filter((x) => x !== id) };
  const at = before ? next[to].indexOf(before) : -1;
  if (at < 0) next[to].push(id);
  else next[to].splice(at, 0, id);
  return next;
}

/** Move one step up or down inside its place (the keyboard's way to reorder). */
export function nudgeItem(order: RailOrder, id: RailId, by: -1 | 1): RailOrder {
  const place: RailPlace = order.top.includes(id) ? 'top' : 'group';
  const list = [...order[place]];
  const i = list.indexOf(id);
  const j = i + by;
  if (i < 0 || j < 0 || j >= list.length) return order;
  [list[i], list[j]] = [list[j], list[i]];
  return { ...order, [place]: list };
}

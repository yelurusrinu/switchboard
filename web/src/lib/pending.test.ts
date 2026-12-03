import { describe, expect, it } from 'vitest';
import { parsePendingPage, type PendingState } from './pending';
import type { SidePanelPage } from './api';

const page = (content: string): SidePanelPage => ({
  id: 'pending',
  title: 'Pending — HDFC',
  content,
  focused: true,
});

const states = (content: string): Array<[string, PendingState]> =>
  parsePendingPage(page(content)).groups.flatMap((group) =>
    group.items.map((item) => [item.text, item.state] as [string, PendingState]),
  );

/**
 * The format the Manager asks a session to write.
 *
 * Ordinary markdown task lists, so the page still reads correctly in jcode, in
 * an editor and on GitHub. A format only this app understood would be a format
 * that rots.
 */
describe('the structured format', () => {
  const structured = [
    '# Pending — HDFC',
    '',
    'Owner shorthand: B = Bhargava.',
    '',
    '## Open now',
    '- [ ] Prod DRY RUN unexplained @B',
    '      Windows: 29 Aug 10:35, 3 Sep 12:07',
    '- [ ] (waiting) Vendor NOC @Sid',
    '- [ ] (blocked) S3 payload recovery',
    '',
    '## Done',
    '- [x] PR #350 merged',
  ].join('\n');

  it('takes the state from the checkbox and the marker, not from the wording', () => {
    const list = parsePendingPage(page(structured));
    expect(list.groups.map((group) => group.title)).toEqual(['Open now', 'Done']);

    const open = list.groups[0];
    expect(open.items.map((item) => item.state)).toEqual(['open', 'waiting', 'blocked']);
    // The marker is consumed, not left in the text a reader sees.
    expect(open.items[1].text).toBe('Vendor NOC');
    expect(list.groups[1].items[0].state).toBe('done');
  });

  it('reads the owner from @name and keeps it out of the headline', () => {
    const list = parsePendingPage(page(structured));
    expect(list.groups[0].items[0].owner).toBe('B');
    expect(list.groups[0].items[0].text).toBe('Prod DRY RUN unexplained');
    expect(list.groups[0].items[1].owner).toBe('Sid');
  });

  it('treats an indented line as the item’s detail', () => {
    const list = parsePendingPage(page(structured));
    // Out of the headline so a row is one line until asked to be more.
    expect(list.groups[0].items[0].detail).toContain('29 Aug 10:35');
    expect(list.groups[0].items[0].text).not.toContain('29 Aug');
  });

  it('counts what is done, for the section badge', () => {
    const list = parsePendingPage(page(structured));
    expect(list.total).toBe(4);
    expect(list.done).toBe(1);
  });

  it('keeps the preamble as prose rather than as a task', () => {
    const list = parsePendingPage(page(structured));
    expect(list.preamble).toContain('Owner shorthand');
    expect(states(structured).map(([text]) => text)).not.toContain('Owner shorthand: B = Bhargava.');
  });

  it('prefers the checkbox when a marker contradicts it', () => {
    // `- [x] (waiting)` is contradictory; ticked is the stronger claim.
    const list = parsePendingPage(page('## Open\n- [x] (waiting) Already went out\n'));
    expect(list.groups[0].items[0].state).toBe('done');
  });
});

/**
 * Pages that already exist.
 *
 * The tracker being read was written before any format was asked for: headings,
 * a five-column table, bold sub-headings and bullets. Asking the agent to
 * rewrite weeks of work in order to be displayed would be the app dictating to
 * the work rather than serving it. These cases are taken verbatim from that
 * file.
 */
describe('a page written before the format existed', () => {
  const tracker = [
    '# Pending Tracker — HDFC / idg-integration-hub',
    '',
    'Live file: `output/PENDING.md`. Newest session at top.',
    '',
    '---',
    '',
    '## Open now',
    '',
    '| # | Item | Owner | State | Next action |',
    '|---|---|---|---|---|',
    '| 1 | **Prod DRY RUN** unexplained | B | not investigated | 29 Aug 10:35 |',
    '| 2 | **Blast-radius sweep** | A | not started | Higher priority now |',
    '',
    '**Waiting on others**',
    '',
    '| Item | Waiting for |',
    '|---|---|',
    '| **RITM7481806** vendor NOC | Sid to send the `radio36` screenshot |',
    '',
    '**Done**',
    '- PR **#350** `ignorePriorResult` flag — merged `280062d6`.',
    '- **8 candidates restored**, zero collateral damage:',
    '  RH181084, RH134090, RH129807',
  ].join('\n');

  it('reads a table by its header, not by column position', () => {
    // The two tables disagree: "# | Item | Owner | State | Next action" against
    // "Item | Waiting for". Assuming column 1 would put a row number in the
    // headline of one and the right text in the other.
    const list = parsePendingPage(page(tracker));
    const open = list.groups.find((group) => group.title === 'Open now')!;
    expect(open.items[0].text).toBe('**Prod DRY RUN** unexplained');
    expect(open.items[0].owner).toBe('B');
    expect(open.items[0].detail).toContain('29 Aug 10:35');
    // The row number is not detail worth reading.
    expect(open.items[0].detail).not.toMatch(/^1 /);
  });

  it('treats a bold line as a group, because that is what it is', () => {
    const list = parsePendingPage(page(tracker));
    expect(list.groups.map((group) => group.title)).toEqual([
      'Open now',
      'Waiting on others',
      'Done',
    ]);
  });

  it('takes an item’s state from its column or heading, never its prose', () => {
    /**
     * The bug this pins down. Guessing from an item's own words marked
     * "absent by 4 Sep" as done, because "absent" contains "sent", and did the
     * same to "Sid to send the screenshot" which is plainly waiting. A tracker
     * that reports open work as finished is worse than one that reports
     * nothing.
     */
    const list = parsePendingPage(page(tracker));
    const open = list.groups.find((group) => group.title === 'Open now')!;
    expect(open.items.map((item) => item.state)).toEqual(['open', 'open']);

    const waiting = list.groups.find((group) => group.title === 'Waiting on others')!;
    expect(waiting.items[0].state).toBe('waiting');

    const done = list.groups.find((group) => group.title === 'Done')!;
    expect(done.items.every((item) => item.state === 'done')).toBe(true);
  });

  it('does not read "not started" as started', () => {
    const list = parsePendingPage(
      page('## Sweep\n\n| Item | State |\n|---|---|\n| Do the thing | not started |\n'),
    );
    expect(list.groups[0].items[0].state).toBe('open');
  });

  it('does not let a word inside another word set the state', () => {
    // `includes` is what let "absent" satisfy "sent".
    const list = parsePendingPage(
      page('## Root cause\n\n| Item | State |\n|---|---|\n| Fields absent by 4 Sep | open |\n'),
    );
    expect(list.groups[0].items[0].state).toBe('open');
  });

  it('keeps a continuation line with its bullet', () => {
    const list = parsePendingPage(page(tracker));
    const done = list.groups.find((group) => group.title === 'Done')!;
    expect(done.items[1].detail).toContain('RH181084');
  });

  it('keeps loose prose as a group note rather than a fake task', () => {
    /**
     * An earlier version turned every stray paragraph into a checklist item,
     * which split a three-line "Standing context" note into three ticked rows,
     * each reading as outstanding work.
     */
    const list = parsePendingPage(
      page('## Standing context\n\nKeep replies SHORT.\nNo root-cause narrative.\n'),
    );
    expect(list.total).toBe(0);
    expect(list.groups[0].note).toContain('Keep replies SHORT.');
    expect(list.groups[0].note).toContain('No root-cause narrative.');
  });
});

describe('pages that are not trackers at all', () => {
  it('reads an empty page as nothing, without throwing', () => {
    const list = parsePendingPage(page(''));
    expect(list.total).toBe(0);
    expect(list.groups).toEqual([]);
  });

  it('keeps a page of pure prose as a preamble', () => {
    // A scratch note is a legitimate page, and mangling it into tasks would be
    // worse than showing it as written.
    const list = parsePendingPage(page('# Scratch\n\nJust some thoughts.\n'));
    expect(list.total).toBe(0);
    expect(list.preamble).toContain('Just some thoughts.');
  });

  it('drops a heading the author left empty', () => {
    const list = parsePendingPage(page('## Open now\n\n## Done\n- [x] Something\n'));
    expect(list.groups.map((group) => group.title)).toEqual(['Done']);
  });

  it('files items written before any heading', () => {
    // A bullet at the top of a page is still work, and losing it would be the
    // parser hiding something the author wrote.
    const list = parsePendingPage(page('- [ ] Untitled work\n'));
    expect(list.total).toBe(1);
    expect(list.groups[0].items[0].text).toBe('Untitled work');
  });
});

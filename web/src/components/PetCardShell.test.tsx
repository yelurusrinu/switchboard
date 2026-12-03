import { describe, expect, it } from 'vitest';
import { render, screen } from '@testing-library/react';
import { PetApprovalCard } from './PetApproval';
import { PetAskCard } from './PetAsk';
import { PetBriefingCard } from './PetBriefing';
import { PetDraftCard } from './PetDraft';
import { PetRoutineCard } from './PetRoutine';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';

/**
 * Every pet card scrolls as one piece: what is inside (message, widgets, buttons) is in the scrolling
 * part, capped at the window's height, and the close button is outside it so it stays put. Before, only
 * the message scrolled and a tall widget was cropped.
 */
const noop = () => undefined;
const wrap = (ui: JSX.Element) => render(<QueryClientProvider client={new QueryClient()}>{ui}</QueryClientProvider>);
const scroll = () => screen.getByTestId('pet-card-scroll');

describe('every pet card scrolls as a whole', () => {
  const cases: [string, () => JSX.Element, string[]][] = [
    ['approval', () => <PetApprovalCard approval={{ id: 'a', clientId: 'c', tool: 'send_reply', summary: 'x '.repeat(500), status: 'pending', createdAt: '' }} done={null} busy={false} onDecide={noop} onClose={noop} />, ['approval-approve', 'approval-decline']],
    ['ask', () => <PetAskCard ask={{ sessionId: 's', title: 'T', question: 'Which?', options: ['1', '2', '3', '4', '5', '6'], at: '' }} onClose={noop} onOpen={noop} />, ['pet-ask-actions', 'pet-ask-input']],
    ['briefing', () => <PetBriefingCard brief={{ day: 'd', text: 'Long '.repeat(500), source: 'morning', createdAt: '', seen: false }} onClose={noop} onOpenChat={noop} />, ['pet-briefing-text', 'pet-briefing-chat']],
    ['draft', () => <PetDraftCard draft={{ itemId: 'i', subject: 'S', at: '' }} onClose={noop} onOpen={noop} />, ['pet-draft-open']],
    ['routine', () => <PetRoutineCard run={{ id: 'r', routineId: 'x', itemId: 'i', subject: 'S', state: 'draft_ready', startedAt: '', seen: false }} onClose={noop} onOpen={noop} />, ['pet-routine-open']],
  ];
  for (const [name, make, inside] of cases) {
    it(`${name}: capped at the window's height, with its widgets inside what scrolls`, () => {
      wrap(make());
      expect(scroll().className).toContain('max-h-[calc(100vh-7rem)]');
      expect(scroll().className).toContain('overflow-y-auto');
      for (const id of inside) expect(scroll().contains(screen.getByTestId(id))).toBe(true);
    });
  }
  it('the close button stays outside the scrolling part', () => {
    wrap(<PetDraftCard draft={{ itemId: 'i', subject: 'S', at: '' }} onClose={noop} onOpen={noop} />);
    expect(scroll().contains(screen.getByTestId('pet-draft-close'))).toBe(false);
  });
});

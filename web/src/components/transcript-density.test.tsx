/**
 * @vitest-environment jsdom
 */
import { render, screen } from '@testing-library/react';
import { describe, expect, it } from 'vitest';
import toolEntrySource from './ToolEntry.tsx?raw';
import detailSource from './SessionDetail.tsx?raw';
import indexCss from '../index.css?inline';
import { ToolEntry } from './ToolEntry';
import type { Entry } from '../lib/transcript';

/**
 * The transcript's visual hierarchy.
 *
 * A real session showed the problem plainly: a turn produces one line of prose
 * and a dozen tool calls, and each call rendered as a full-width bordered bar
 * saying "Tool result / Show output". The pane became a stack of near-identical
 * bars with the agent's actual words squeezed between them, and the tool rows
 * said nothing until each was opened by hand.
 *
 * These pin the properties that fixed it, because "looks cluttered" is not
 * something a type checker or a DOM assertion notices on its own.
 */

function toolEntry(overrides: Partial<NonNullable<Entry['tool']>> = {}): Entry {
  return {
    id: 't1',
    kind: 'tool',
    text: '',
    tool: {
      callId: 'c1',
      name: 'bash',
      status: 'SUCCESS',
      output: 'first line of output\nsecond line\nthird line',
      ...overrides,
    },
  };
}

describe('tool rows are footnotes, not headlines', () => {
  it('previews the first line of output while collapsed', () => {
    render(<ToolEntry entry={toolEntry()} />);

    // The point of the redesign: a collapsed call tells you something, so opening
    // it is a choice rather than the only way to learn anything.
    expect(screen.getByText('first line of output')).toBeTruthy();
    // Only the first line, though: this is a footnote, not the output itself.
    expect(screen.queryByText(/second line/)).toBeNull();
    expect(document.querySelector('pre')).toBeNull();
  });

  it('truncates a very long first line rather than pushing the row wide', () => {
    render(<ToolEntry entry={toolEntry({ output: 'x'.repeat(500) })} />);
    const preview = screen.getByText(/x+…/);
    expect(preview.textContent!.length).toBeLessThan(100);
  });

  it('draws no border until hovered, so a run of calls reads as one block', () => {
    const { container } = render(<ToolEntry entry={toolEntry()} />);
    const row = container.firstElementChild as HTMLElement;
    // A visible box per call is what made a dozen of them look like a dozen
    // separate events.
    expect(row.className).toContain('border-transparent');
  });

  it('does not print the word "tool" where jcode supplies no name', () => {
    const { container } = render(<ToolEntry entry={toolEntry({ name: '' })} />);
    // Repeating a meaningless label down every row was pure noise, but it still
    // has to be announced to assistive technology.
    const srOnly = container.querySelector('.sr-only');
    expect(srOnly?.textContent).toBe('Tool result');
    const visible = Array.from(container.querySelectorAll('span'))
      .filter((el) => !el.className.includes('sr-only'))
      .map((el) => el.textContent);
    expect(visible).not.toContain('tool');
  });

  it('offers no open control when there is nothing to open', () => {
    render(<ToolEntry entry={toolEntry({ output: '' })} />);
    // A control that does nothing is worse than no control.
    // jest-dom is not installed, so this checks the attribute directly rather
    // than pulling in a matcher library for one assertion.
    expect(screen.getByRole('button').hasAttribute('disabled')).toBe(true);
  });

  it('reuses the shared state shapes rather than drawing a second set', () => {
    // Two hand-drawn spinners would drift apart the first time one was touched,
    // and a spinner should mean the same thing here as in the sidebar.
    expect(toolEntrySource).toContain("from './StateIndicator'");
    expect(toolEntrySource).not.toContain('animateTransform');
  });
});

describe('transcript markdown', () => {
  // The shared library styles inline code as text-danger. That is a fine accent
  // on a form, but agents write file paths and identifiers in backticks
  // constantly, and a wall of red reads as a wall of errors.
  /**
   * The CSS arrives compiled, so `@apply` is already expanded into properties and
   * the assertions read those. That is the point: it proves the rule survived the
   * build, which is exactly where the first attempt failed.
   */
  const ruleFor = (selector: string): string => {
    const at = indexCss.indexOf(selector);
    expect(at, `${selector} should be in the stylesheet`).toBeGreaterThan(-1);
    const open = indexCss.indexOf('{', at);
    return indexCss.slice(open, indexCss.indexOf('}', open));
  };

  it('overrides the library\'s red inline code', () => {
    // Scoped, because the library's rules sit in the same @layer and are imported
    // first: a bare `.md-prose code` override lost the cascade and did nothing.
    const rule = ruleFor('.md-transcript.md-prose code');
    expect(rule).toContain('--c-fg-muted');
    expect(rule).not.toContain('--c-danger');
  });

  /**
   * A long path must wrap inside its bubble.
   *
   * A prompt mentioning
   * `@ripplehire-handler/src/main/java/com/equal/ihub/handler/...Executor.java`
   * has no spaces to break at, so the default `overflow-wrap: normal` kept it on
   * one line and the text ran clean out through the right edge of the tinted
   * user bubble and off the pane. Breaking mid-word is the correct trade here:
   * the alternative is text that cannot be read at all.
   */
  it('breaks a long unspaced path rather than letting it escape the bubble', () => {
    const rule = ruleFor('.md-transcript.md-prose');
    expect(rule).toContain('overflow-wrap: break-word');
  });

  it('caps the bubble so the wrapping has a width to work against', () => {
    // Breaking words does nothing on its own: the bubble is an item in a column
    // flex container, so it shrink-to-fits to max-content and simply grew to the
    // path's full length. Measured in the unfixed build, a 1036px bubble inside a
    // 384px allowance, hanging off the left because the row is justify-end.
    // `min-w-0` is the usual fix and is wrong here: in a column the automatic
    // minimum size applies to the height.
    expect(detailSource).toContain('max-w-full rounded-2xl rounded-br-md');
  });

  it('keeps a long path in backticks inside the bubble too', () => {
    // Inline code is the usual way a path arrives, and the library's own `code`
    // rule does not wrap: this is where the overflow was actually seen.
    const rule = ruleFor('.md-transcript.md-prose code');
    expect(rule).toContain('overflow-wrap: break-word');
  });

  it('keeps turn headings smaller than the page furniture around them', () => {
    // The library's scale gave a `##` inside a reply 1.5rem and a bottom border,
    // making it louder than the session name in the header above it.
    const rule = ruleFor('.md-transcript.md-prose h1');
    expect(rule).toContain('font-size: 15px');
    expect(rule).toContain('border-width: 0px');
  });
});

/**
 * Errors and emphasis have to be visible, not merely present.
 *
 * An error in a long transcript competes with dozens of tool rows, and an
 * agent's `**bold**` marks the one phrase in an answer that matters. Both were
 * rendered at the same weight and colour as ordinary prose.
 */
describe('urgency in the transcript', () => {
  const ruleFor = (selector: string): string => {
    const at = indexCss.indexOf(selector);
    expect(at, `${selector} should be in the stylesheet`).toBeGreaterThan(-1);
    const open = indexCss.indexOf('{', at);
    return indexCss.slice(open, indexCss.indexOf('}', open));
  };

  it('gives bold text somewhere to stand out to', () => {
    // The library leaves `strong` at the inherited colour, so in muted prose a
    // bolded phrase was barely louder than the rest.
    const rule = ruleFor('.md-transcript.md-prose strong');
    expect(rule).toContain('--c-fg');
    expect(rule).toContain('font-weight: 600');
  });

  it('renders an error in red and bold, not in body text', () => {
    // Three reinforcing signals, so an error is unmissable while scrolling: a
    // red rule at the margin, a symbol, and weight on the message itself.
    // Shape and weight as well as colour, so it survives colour blindness.
    expect(detailSource).toContain('border-l-4 border-l-danger');
    expect(detailSource).toContain('font-semibold text-danger');
    expect(detailSource).toContain('solar:danger-triangle-bold');
  });

  it('uses colour names the palette actually defines', () => {
    // `danger` has no numeric scale in this theme, so `text-danger-400` and
    // `bg-danger-500/10` compiled to nothing: the header's error banner
    // announced a failed rename in default grey on no tint at all. Caught by
    // compiling the stylesheet and finding the classes absent.
    expect(detailSource).not.toMatch(/(text|bg|border)-danger-\d/);
    expect(detailSource).not.toMatch(/(text|bg|border)-success-\d/);
    expect(detailSource).not.toMatch(/(text|bg|border)-warning-\d/);
  });
});

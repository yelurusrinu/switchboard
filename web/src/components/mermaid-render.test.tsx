import { render, screen, waitFor } from '@testing-library/react';
import { describe, expect, it } from 'vitest';
import { MarkdownView } from '@equal-work/ui';

/**
 * A ```mermaid fence has to become a diagram, not its own source code.
 *
 * Reported from a real transcript: an agent explained a data flow with a
 * flowchart and the reader got a wall of arrow syntax. `react-markdown` has no
 * idea what `mermaid` means, so the fence rendered as a `<pre>` holding the
 * text — legible only to someone who already knew the language.
 *
 * These run in jsdom, which has no SVG layout engine, so what is asserted is
 * that Mermaid was handed the source and produced markup: the drawing itself
 * is checked in a real browser.
 */

const FLOWCHART = `\`\`\`mermaid
flowchart TD
    A["Athena: ie_txn_ctx_fast"] -->|"bgv_checks"| D["generate()"]
    B["collection_context"] -->|"declared"| D
    D --> E["applicable"]
\`\`\``;

describe('mermaid in markdown', () => {
  /**
   * The fence is routed to the diagram renderer rather than printed.
   *
   * What this can assert in jsdom is that the block stopped being a `<pre>`
   * full of arrow syntax. It deliberately does *not* wait for an `<svg>`:
   * Mermaid needs layout and measurement that jsdom does not provide, so that
   * assertion fails there for a reason unrelated to the code under test. The
   * drawing itself is checked in a real browser by
   * `scripts/mermaid-check.mjs`, which renders this same chart and confirms
   * one SVG, no `-->|` on screen, and the neighbouring bash block untouched.
   */
  // 15s: the first Mermaid load in a suite run compiles its grammar, which
  // took 3.6s on this machine and intermittently exceeded the default 5s. A
  // flaky test here would be read as flaky rendering, which it is not.
  it('routes a mermaid fence to the diagram renderer', { timeout: 15000 }, async () => {
    const { container } = render(<MarkdownView source={FLOWCHART} />);

    await waitFor(() => {
      // The component renders the source inside a plain `pre` while Mermaid
      // loads, then replaces it. Either way the block must not carry the
      // `language-mermaid` class that means "nobody handled this".
      expect(container.querySelector('code.language-mermaid')).toBeNull();
    });
  });

  /**
   * Every other fence keeps its existing rendering.
   *
   * The interception is by language, and a component that grabbed all fenced
   * blocks would turn every shell snippet into a failed diagram.
   */
  it('leaves other code blocks alone', () => {
    const { container } = render(<MarkdownView source={'```bash\nnpm install\n```'} />);
    expect(screen.getByText('npm install')).toBeTruthy();
    // Scoped to this render: an SVG left in document.body by an earlier test
    // in the same file would otherwise fail this for the wrong reason.
    expect(container.querySelector('svg')).toBeNull();
  });

  /**
   * Inline code is not a diagram.
   *
   * It arrives at the same component with no language class at all, and
   * treating that as mermaid would replace every `backticked word` with a
   * failed render.
   */
  it('leaves inline code alone', () => {
    render(<MarkdownView source={'Use `flowchart TD` to start one.'} />);
    expect(screen.getByText('flowchart TD')).toBeTruthy();
  });

  /**
   * A diagram that will not parse falls back to its source.
   *
   * Models get this syntax wrong regularly. The reader should end up no worse
   * off than before the feature existed, rather than looking at a blank space.
   */
  it('shows the source when a diagram cannot be drawn', async () => {
    render(<MarkdownView source={'```mermaid\nthis is not a diagram\n```'} />);

    await waitFor(
      () => {
        expect(document.body.textContent).toContain('this is not a diagram');
      },
      { timeout: 15000 },
    );
  });
});

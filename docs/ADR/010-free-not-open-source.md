# 010. Free to use, not open source

**Status:** accepted
**Date:** 2026-09-07

## Context

Work Manager was licensed MIT, and the Phase 1 plan called it an "open-source
agent execution product". That was a decision made early and never really
examined.

Two things are being conflated in the usual framing, and only one of them was
actually wanted:

- **Free.** Nobody pays, nothing is withheld behind a licence key, and there is
  no seat count. This is the part that matters: the tool should be something a
  developer can simply use.
- **Open source.** The source is licensed for anyone to modify, fork,
  redistribute, and build a competing product from. This was never the goal; it
  came along attached to MIT.

Nothing had been published. Measured at the time of the decision rather than
assumed: the repository had no remote and no tags, and the LICENSE file existed
in exactly one commit. So no third party had ever received the MIT grant, and
revoking it took nothing away from anybody. That is why it was decided then
rather than later, because an MIT grant, once someone has a copy, cannot be
withdrawn from that copy.

The repository was pushed to a private remote shortly afterwards
(`inifity-tech/equal-work-manager`, private, forking disabled). That does not
weaken the above: the code went out under this licence, never the old one.

## Decision

Free to use, not open source. A proprietary licence granting a perpetual,
royalty-free right to install and use the software for any purpose including
commercial work, on any number of machines, while reserving the rights to
modify, redistribute, and resell.

The licence states plainly that software written *with* Work Manager belongs
entirely to its author. A developer tool that left any doubt about ownership of
its user's work would be worse than useless.

## Consequences

Users lose nothing they had, because nobody had received the old licence. What
they gain is a licence that says clearly what it is, rather than an MIT grant
that promised more than was intended.

The repository is no longer a contribution target. The README section that
invited pull requests is now "How this code is written", which explains the
conventions for the benefit of whoever reads the code later rather than as an
invitation to change it. Bug reports and feature requests are still wanted.

Third-party open source components keep their own licences, which are
unaffected. jcode, Claude Code and Codex remain separate programs under their
own terms.

Distribution mechanics now matter more than they did, because "free to use"
implies people receiving builds rather than compiling their own. That makes ADR
008 (code signing) the more pressing of the open questions: a downloaded `.dmg`
is currently Gatekeeper-blocked, which is a poor first impression for software
whose whole proposition is that it is free to use.

This is reversible in one direction only. Going back to MIT later is always
possible; a proprietary licence can be loosened at any time. The reverse is not
true once copies are out, which is the asymmetry that makes deciding now the
cheap moment.

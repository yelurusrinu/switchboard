# 009. Consuming @equal-work/ui as a local link

**Status:** open — the current arrangement works, but the alternative is a
decision for the project owner
**Date:** 2026-09-07

## Context

`web/package.json` consumes the design system as
`"@equal-work/ui": "link:../../equal-work-ui-lib/packages/ui"`, so the two
checkouts must be siblings and the library must be built before the Manager
will install.

The library is a real published package (`@equal-work/ui`, currently 0.20.3)
in a private CodeArtifact repository. The link is not for lack of a registry.

The reason is a practical one about tokens. The global `~/.npmrc` routes
**every** package to CodeArtifact, and that token expires every 12 hours, so a
stale token breaks `pnpm install` for unrelated public dependencies. `web/.npmrc`
pins this project to public npm to avoid that, which in turn means the private
package cannot be resolved from here. The link sidesteps both.

It also removes a publish from the loop: work that spans the Manager and the
design system, as `GlowEdge` and the KaTeX support in `MarkdownView` both did,
is otherwise publish-install-test per iteration.

## Options

**1. Keep the link.** Today's arrangement. Costs a required sibling checkout
and a build ordering, both checked by `web/scripts/check-ui-library.mjs` as
pnpm's `prebuild` with a message naming the missing path. Anyone cloning only
this repository cannot build it without also cloning the library.

**2. Consume the published package.** `aws codeartifact login`, drop
`web/.npmrc`, pin a version. The Manager builds from one checkout, but only
after an AWS login, and the 12-hour token expiry returns for every dependency.
Cross-repository work needs a publish per iteration.

**3. Vendor the components into the Manager.** No dependency at all. Loses the
design system as a shared thing, which is the point of it existing: the
Manager is not its only consumer.

**4. Check the library out as a sibling in CI.** Added 2026-09-07, and missed
when this record was first written: the library is already a private repository
in the same organisation, so CI can clone it beside this one exactly as a
developer has it. No registry, no AWS login, no vendoring, and the local
arrangement is unchanged.

This is implemented. It needs one secret, `UI_LIB_TOKEN`: a fine-grained PAT
with Contents: read on `inifity-tech/equal-work-ui-lib`. GitHub's automatic
`GITHUB_TOKEN` is scoped to a single repository and cannot read another private
one even within the same organisation, which is the only reason a secret is
involved at all.

## Decision

Not yet made; the link stands locally. It is the only option that keeps both
repositories buildable without an AWS login.

**CI has now forced the question, 2026-09-07.** The repository was pushed to
`inifity-tech/equal-work-manager` and the `web` job fails on exactly this: pnpm
writes the symlink whether or not its target exists, so Install passes and
Typecheck fails with a hundred TS2307s. GitHub Actions has no sibling checkout
and no AWS credentials, so neither option 1 nor option 2 works there today.

Option 4 now implements the CI half: the workflow checks out both repositories
side by side and builds the library so the link resolves. The job is still red
only because `UI_LIB_TOKEN` does not exist yet, and it says so in the log rather
than failing obscurely.

Verified by simulation rather than by reasoning, since the token cannot be
tested without creating one. Cloning both repositories side by side and running
the exact CI sequence: the library installs with `--frozen-lockfile` and builds
in a clean environment with no CodeArtifact access (its lockfile holds no
CodeArtifact URLs and it has no private dependencies), and the Manager's web
steps then all pass -- typecheck clean, 856 tests, build clean.

That simulation also caught an ordering bug that would have survived adding the
token: the guard inspects `node_modules`, so running it before `pnpm install`
failed even with the checkout working.

Left red on purpose rather than papered over with `continue-on-error`, which is
what the job used to do and which made a green tick meaningless. The one
exception is the sibling checkout step itself, which continues on error so that
the check after it can explain the missing secret in a sentence.

## Consequences of deferring

The friction is bounded and signposted: the prebuild check names the missing
directory and distinguishes "not installed" from "dangling link" from "not
built", and
`docs/DEVELOPMENT.md` records the CodeArtifact escape hatch and the
`ERR_PNPM_FETCH_401`-on-a-public-package trap that the routing creates.

Nothing about the link leaks into the application code, so switching to the
published package later is a `package.json` edit and an `.npmrc` deletion.

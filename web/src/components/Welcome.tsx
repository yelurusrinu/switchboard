import { UIcon } from '@equal-work/ui';

/**
 * The first page's greeting. The message box under it is the way in: type what you want, Enter. (There used to be two door cards,
 * "Start something new" and "Continue a project"; the box does the first, and a link under it does the second.)
 */

/** The greeting over the message box on the first page. */
export function Greeting({
  name,
}: {
  /** Used only to address the greeting, when we know who is here. */
  name?: string | null;
}) {
  return (
    <div className="text-center">
      <h2 className="text-balance text-2xl font-semibold tracking-tight text-fg sm:text-3xl">
        {name ? `What are we building, ${capitalise(name)}?` : 'What are we building today?'}
      </h2>
      <p className="mx-auto mt-2 max-w-xl text-balance text-[14px] leading-relaxed text-fg-muted">
        Say it in plain words. Agents do the work in a sandbox on your machine, keep an auditable trail, and hand back something you can
        actually ship.
      </p>
    </div>
  );
}

/**
 * What comes with the building, said once.
 *
 * The three words a builder is braced to pay for. Each line names the
 * mechanism, because a badge that says "Secure" is decoration and a sentence
 * that says what is sandboxed is evidence.
 */
const ASSURANCES = [
  {
    icon: 'solar:server-square-bold-duotone',
    title: 'Scalable by default',
    body: 'Run many agents at once, each in its own session. Start one more without thinking about it.',
  },
  {
    icon: 'solar:lock-keyhole-bold-duotone',
    title: 'Secure by default',
    body: 'Every agent is confined to its own workspace. Sessions are private to whoever started them.',
  },
  {
    icon: 'solar:document-text-bold-duotone',
    title: 'Compliant by default',
    body: 'Every turn, tool call and file change is recorded, so what happened can always be shown.',
  },
];

export function Assurances() {
  return (
    <section aria-labelledby="welcome-assurances" className="card p-4">
      <h3
        id="welcome-assurances"
        className="flex items-center gap-2 text-[13px] font-semibold text-fg"
      >
        <UIcon
          name="solar:verified-check-bold-duotone"
          size={16}
          className="text-success"
          aria-hidden
        />
        You get this without building it
      </h3>

      <dl className="mt-3 grid gap-3 sm:grid-cols-3">
        {ASSURANCES.map((item) => (
          <div key={item.title} className="flex gap-2.5">
            <UIcon
              name={item.icon}
              size={18}
              className="mt-0.5 shrink-0 text-brand-400"
              aria-hidden
            />
            <div className="min-w-0">
              <dt className="text-[13px] font-medium text-fg">{item.title}</dt>
              <dd className="mt-0.5 text-[12px] leading-relaxed text-fg-muted">{item.body}</dd>
            </div>
          </div>
        ))}
      </dl>
    </section>
  );
}

/**
 * A name as a greeting would write it.
 *
 * Accounts are created from whatever was typed at sign-up, and "bhargava" in
 * 28px next to a claim about being production-ready reads as a database field
 * rather than as somebody being addressed. Only the first letter is touched:
 * lowercasing the rest would break McDonald and O'Neill.
 */
function capitalise(name: string): string {
  return name.charAt(0).toUpperCase() + name.slice(1);
}

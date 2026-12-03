import { useEffect, useState } from 'react';
import { PET_KINDS, PetFrame, SPECIES, usePetBehaviour } from './PetSprite';
import { setPet, usePet } from '../lib/pet';
import { PET_NEWS_EVENT, petNewsOn, setPetNews } from '../lib/petNews';

/**
 * Choose your pet: the assistant in the corner, the one running while a
 * session works, the favicon and the Dock icon. Each option is the pet
 * itself; the chosen one plays, so you see it as it will be.
 */
export function PetPicker() {
  const current = usePet();
  return (
    <fieldset className="border-t border-border/60 pt-3" data-testid="pet-picker">
      <legend className="text-[13px] font-medium text-fg">Your pet</legend>
      <p className="mt-0.5 text-[12px] text-fg-muted">The assistant in the corner, the app icon and the one that runs while an agent works.</p>
      <div role="radiogroup" aria-label="Pet" className="mt-2 grid grid-cols-4 gap-1.5 sm:grid-cols-7">
        {PET_KINDS.map((kind) => {
          const active = kind === current;
          return (
            <button
              key={kind}
              type="button"
              role="radio"
              aria-checked={active}
              aria-label={SPECIES[kind].name}
              title={SPECIES[kind].blurb}
              onClick={() => setPet(kind)}
              data-testid={`pet-${kind}`}
              className={[
                'flex flex-col items-center gap-0.5 rounded-lg border px-1 pb-1.5 pt-1 transition-colors',
                active ? 'border-brand-500/60 bg-brand-500/10' : 'border-border/70 hover:border-border hover:bg-bg-muted',
              ].join(' ')}
            >
              {active ? <LivePet kind={kind} /> : <PetFrame kind={kind} anim="idle1" frame={0} size={44} id={`pick-${kind}`} />}
              <span className={`text-[11.5px] ${active ? 'text-fg' : 'text-fg-muted'}`}>{SPECIES[kind].name}</span>
            </button>
          );
        })}
      </div>
      <p className="mt-1.5 text-[11.5px] text-fg-subtle">{SPECIES[current].name}: {SPECIES[current].blurb.toLowerCase()}.</p>
      <PetNewsToggle />
    </fieldset>
  );
}

function LivePet({ kind }: { kind: (typeof PET_KINDS)[number] }) {
  const pet = usePetBehaviour({ thinking: false, home: false });
  // Show off a little on choosing: happy first.
  const [greeted, setGreeted] = useState(false);
  useEffect(() => {
    if (!greeted) {
      pet.pat();
      setGreeted(true);
    }
  }, [greeted, pet]);
  return <PetFrame kind={kind} anim={pet.anim} frame={pet.frame} size={44} id={`live-${kind}`} />;
}

/** The pet brings new messages (lib/petNews.ts): on by default. */
function PetNewsToggle() {
  const [on, setOn] = useState(petNewsOn());
  useEffect(() => {
    const changed = () => setOn(petNewsOn());
    window.addEventListener(PET_NEWS_EVENT, changed);
    return () => window.removeEventListener(PET_NEWS_EVENT, changed);
  }, []);
  return (
    <label className="mt-2.5 flex cursor-pointer items-start gap-2 text-[12.5px]" data-testid="pet-news-setting">
      <input type="checkbox" checked={on} onChange={(e) => setPetNews(e.target.checked)} className="mt-0.5" />
      <span>
        <span className="text-fg">Brings new messages</span>
        <span className="block text-[11.5px] text-fg-muted">When one worth your attention arrives, it hops and shows what it is about and what to do (Reply, Done, Task, Snooze). Follows your notification settings and quiet hours.</span>
      </span>
    </label>
  );
}

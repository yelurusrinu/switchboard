import { useEffect, useRef } from 'react';
import { UIcon } from '@equal-work/ui';
import type { Skill } from '../lib/api';

interface Props {
  skills: Skill[];
  /** Index of the highlighted row, owned by the composer so the keyboard can move it. */
  activeIndex: number;
  onActiveIndexChange: (index: number) => void;
  onChoose: (skill: Skill) => void;
  onDismiss: () => void;
  /** What was typed after the slash, so the empty state can name it. */
  query?: string;
  loading?: boolean;
  /** Labels the control that opened this, for screen readers. */
  labelledBy?: string;
}

/**
 * The list of skills, shown above the composer.
 *
 * One component for both entry points: the `/` typed inline and the button in
 * the composer's toolbar. They differ only in what fills the text afterwards,
 * which is the caller's business, so duplicating the list for each would mean
 * two things to keep in visual and keyboard agreement.
 *
 * Deliberately not a library Dropdown. This needs the keyboard to stay in the
 * textarea while the menu is open, since the user is mid-sentence: focus must
 * not move, arrow keys are forwarded from the composer, and a Dropdown that
 * takes focus would break typing to filter. So the composer owns the selection
 * state and this renders it.
 */
export function SkillPicker({
  skills,
  activeIndex,
  onActiveIndexChange,
  onChoose,
  onDismiss,
  query,
  loading,
  labelledBy,
}: Props) {
  const listRef = useRef<HTMLDivElement>(null);

  // Keep the highlighted row in view when the keyboard walks past the edge of
  // the scroll area, which is the whole point of arrow navigation in a list
  // that shows six of ninety options.
  useEffect(() => {
    const list = listRef.current;
    if (!list) return;
    const active = list.querySelector<HTMLElement>('[data-active="true"]');
    active?.scrollIntoView({ block: 'nearest' });
  }, [activeIndex]);

  // Clicking anywhere else means the user has moved on.
  useEffect(() => {
    const onPointerDown = (event: MouseEvent) => {
      if (!listRef.current?.contains(event.target as Node)) onDismiss();
    };
    // Capture, so a click on another control dismisses before that control acts.
    window.addEventListener('mousedown', onPointerDown, true);
    return () => window.removeEventListener('mousedown', onPointerDown, true);
  }, [onDismiss]);

  return (
    <div
      ref={listRef}
      role="listbox"
      aria-label="Skills"
      aria-labelledby={labelledBy}
      data-skill-picker
      className="mb-2 max-h-64 overflow-y-auto rounded-xl border border-border bg-bg-elevated shadow-lg"
    >
      {loading && <p className="px-3 py-2 text-xs text-fg-muted">Looking for skills…</p>}

      {!loading && skills.length === 0 && (
        <p className="px-3 py-2 text-xs text-fg-muted">
          {query
            ? `No skill matches "${query}".`
            : 'No skills found. Add one under ~/.jcode/skills or .claude/skills in this project.'}
        </p>
      )}

      {skills.map((skill, index) => (
        <button
          key={`${skill.source}:${skill.name}`}
          type="button"
          role="option"
          aria-selected={index === activeIndex}
          data-active={index === activeIndex}
          // The composer keeps focus while this is open, so the row must not
          // steal it on the way down or the textarea loses its caret.
          onMouseDown={(event) => event.preventDefault()}
          onMouseEnter={() => onActiveIndexChange(index)}
          onClick={() => onChoose(skill)}
          className={[
            'flex w-full items-start gap-2 px-3 py-2 text-left transition-colors',
            index === activeIndex ? 'bg-bg-subtle' : 'hover:bg-bg-subtle/60',
          ].join(' ')}
        >
          <UIcon
            name={skill.source === 'template' ? 'solar:document-text-bold-duotone' : 'solar:magic-stick-3-bold-duotone'}
            size={15}
            className="mt-0.5 shrink-0 text-brand-400"
            aria-hidden
          />
          <span className="min-w-0 flex-1">
            <span className="flex items-baseline gap-2">
              <span className="truncate text-[13px] font-medium text-fg">/{skill.name}</span>
              {/* Where it came from, because two skills can share a name and
                  the nearer one is the one that will actually run. */}
              <span className="shrink-0 text-[11px] text-fg-subtle">{skill.source === 'template' ? 'your template' : skill.source}</span>
            </span>
            {skill.description && (
              <span className="mt-0.5 line-clamp-2 block text-[12px] leading-snug text-fg-muted">
                {skill.description}
              </span>
            )}
          </span>
        </button>
      ))}
    </div>
  );
}

import type { Skill, Template } from './api';

/**
 * Templates beside skills in the composer's / menu. A template rides in the
 * same list as a Skill whose source is "template", so ranking, the keyboard
 * and the picker are shared; choosing one inserts its text instead of
 * /name.
 */
export const TEMPLATE_SOURCE = 'template';

export function templateAsSkill(t: Template): Skill {
  const first = t.body.split('\n').find((l) => l.trim()) ?? '';
  return { name: t.name, description: first.length > 140 ? `${first.slice(0, 140)}…` : first, source: TEMPLATE_SOURCE, path: `template:${t.id}` };
}

export const templateIdOf = (s: Skill) => (s.source === TEMPLATE_SOURCE && s.path.startsWith('template:') ? s.path.slice(9) : null);

/** The body with each {{var}} replaced by its value (unfilled ones stay as typed). */
export function fillTemplate(body: string, values: Record<string, string>): string {
  return body.replace(/\{\{\s*([A-Za-z][\w .-]{0,40}?)\s*\}\}/g, (whole, name: string) => {
    const v = values[name.trim()];
    return v && v.trim() ? v : whole;
  });
}

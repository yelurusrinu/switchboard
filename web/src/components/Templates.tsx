import { useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { Button, Spinner, UIcon } from '@equal-work/ui';
import { api, type Template } from '../lib/api';

/**
 * Toolkit → Templates (ROADMAP S4): prompts you send often. Type / in a
 * session's box and they are listed first, beside skills; {{name}} marks a
 * blank asked for when you insert it. Yours, or shared with everyone on this
 * Manager.
 */
export function TemplatesLibrary() {
  const queryClient = useQueryClient();
  const list = useQuery({ queryKey: ['templates'], queryFn: api.templates });
  const [editing, setEditing] = useState<Partial<Template> | null>(null);
  const del = useMutation({
    mutationFn: (id: string) => api.templateDelete(id),
    onSuccess: () => void queryClient.invalidateQueries({ queryKey: ['templates'] }),
  });
  if (list.isLoading) return <Spinner size="sm" label="Reading templates" />;
  const items = list.data?.items ?? [];
  return (
    <div className="space-y-3" data-testid="templates">
      <div className="flex items-center gap-2">
        <p className="min-w-0 flex-1 text-[12.5px] text-fg-muted">
          Type <kbd className="rounded bg-bg-muted px-1">/</kbd> in a session to use one. <code className="rounded bg-bg-muted px-1">{'{{branch}}'}</code> is a blank you fill in when you insert it.
        </p>
        <Button size="sm" variant="primary" onClick={() => setEditing({ name: '', body: '', shared: false })} data-testid="template-new">
          <UIcon name="solar:add-circle-linear" size={14} aria-hidden />
          New template
        </Button>
      </div>
      {editing && <TemplateEditor initial={editing} onClose={() => setEditing(null)} />}
      {items.length === 0 && !editing ? (
        <p className="rounded-lg border border-dashed border-border/70 px-4 py-6 text-center text-[12.5px] text-fg-muted">
          No templates yet. Make one for a prompt you type often, like “Review this PR for {'{{focus}}'}, then summarise the risks”.
        </p>
      ) : (
        <ul className="divide-y divide-border/40 overflow-hidden rounded-xl border border-border/70">
          {items.map((t) => (
            <li key={t.id} className="flex items-start gap-3 px-4 py-3" data-testid="template-row">
              <UIcon name="solar:document-text-bold-duotone" size={16} className="mt-0.5 shrink-0 text-brand-400" aria-hidden />
              <div className="min-w-0 flex-1">
                <p className="flex items-baseline gap-2 text-[13px]">
                  <span className="font-medium text-fg">/{t.name}</span>
                  {t.shared && <span className="rounded bg-bg-muted px-1.5 text-[10.5px] text-fg-muted">shared</span>}
                  {t.uses > 0 && <span className="text-[11px] text-fg-subtle">used {t.uses}×</span>}
                </p>
                <p className="mt-0.5 line-clamp-2 whitespace-pre-wrap text-[12px] text-fg-muted">{t.body}</p>
                {t.vars.length > 0 && <p className="mt-1 text-[11px] text-fg-subtle">Blanks: {t.vars.join(', ')}</p>}
              </div>
              <button type="button" onClick={() => setEditing(t)} aria-label={`Edit ${t.name}`} className="grid h-7 w-7 place-items-center rounded-md text-fg-subtle hover:bg-bg-muted hover:text-fg">
                <UIcon name="solar:pen-linear" size={14} aria-hidden />
              </button>
              <button
                type="button"
                onClick={() => window.confirm(`Delete /${t.name}?`) && del.mutate(t.id)}
                aria-label={`Delete ${t.name}`}
                className="grid h-7 w-7 place-items-center rounded-md text-fg-subtle hover:bg-bg-muted hover:text-danger"
              >
                <UIcon name="solar:trash-bin-minimalistic-linear" size={14} aria-hidden />
              </button>
            </li>
          ))}
        </ul>
      )}
      {del.error && <p className="text-[12px] text-danger">{(del.error as Error).message}</p>}
    </div>
  );
}

function TemplateEditor({ initial, onClose }: { initial: Partial<Template>; onClose: () => void }) {
  const queryClient = useQueryClient();
  const [name, setName] = useState(initial.name ?? '');
  const [body, setBody] = useState(initial.body ?? '');
  const [shared, setShared] = useState(!!initial.shared);
  const save = useMutation({
    mutationFn: () => api.templateSave({ id: initial.id, name: name.trim(), body, shared }),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: ['templates'] });
      onClose();
    },
  });
  const slug = (v: string) => v.toLowerCase().replace(/[^a-z0-9-]+/g, '-').replace(/^-+/, '').slice(0, 40);
  const blanks = [...new Set([...body.matchAll(/\{\{\s*([A-Za-z][\w .-]{0,40}?)\s*\}\}/g)].map((m) => m[1].trim()))];
  return (
    <div className="space-y-2 rounded-xl border border-brand-500/40 bg-brand-500/[0.05] p-4" data-testid="template-editor">
      <label className="block text-[11.5px] text-fg-muted">
        Name (typed after /)
        <div className="mt-1 flex h-8 items-center rounded-md border border-border/60 bg-bg/60 px-2.5 focus-within:border-brand-500/50">
          <span className="text-fg-subtle">/</span>
          <input value={name} onChange={(e) => setName(slug(e.target.value))} autoFocus aria-label="Template name" placeholder="review-pr" className="min-w-0 flex-1 bg-transparent text-[13px] text-fg placeholder:text-fg-subtle focus:outline-none" />
        </div>
      </label>
      <label className="block text-[11.5px] text-fg-muted">
        Text
        <textarea
          value={body}
          onChange={(e) => setBody(e.target.value)}
          rows={6}
          aria-label="Template text"
          placeholder="Review the changes on {{branch}} for {{focus}}. List the risks, then what you would change."
          className="mt-1 block w-full resize-y rounded-md border border-border/60 bg-bg/60 px-2.5 py-2 font-mono text-[12.5px] text-fg placeholder:text-fg-subtle focus:border-brand-500/50 focus:outline-none"
        />
      </label>
      <p className="text-[11.5px] text-fg-subtle">{blanks.length ? `Asks for: ${blanks.join(', ')}` : 'Add {{name}} where something changes each time.'}</p>
      <div className="flex items-center gap-2">
        <label className="flex items-center gap-1.5 text-[12px] text-fg-muted">
          <input type="checkbox" checked={shared} onChange={(e) => setShared(e.target.checked)} className="accent-brand-500" />
          Share with everyone on this Manager
        </label>
        <span className="min-w-0 flex-1 text-[11.5px] text-danger">{(save.error as Error | null)?.message}</span>
        <Button size="sm" variant="ghost" onClick={onClose}>
          Cancel
        </Button>
        <Button size="sm" variant="primary" disabled={!name || !body.trim() || save.isPending} onClick={() => save.mutate()} data-testid="template-save">
          {save.isPending ? 'Saving…' : 'Save'}
        </Button>
      </div>
    </div>
  );
}

/**
 * Filling a template's blanks before it goes into the box: one field each,
 * the first focused, Enter on the last inserts. Shown above the composer
 * where the / list was.
 */
export function TemplateFill({
  template,
  values,
  onChange,
  onCancel,
  onInsert,
}: {
  template: Template;
  values: Record<string, string>;
  onChange: (v: Record<string, string>) => void;
  onCancel: () => void;
  onInsert: () => void;
}) {
  return (
    <form
      className="mb-2 space-y-2 rounded-xl border border-border bg-bg-elevated p-3 shadow-lg"
      onSubmit={(e) => (e.preventDefault(), onInsert())}
      onKeyDown={(e) => e.key === 'Escape' && (e.preventDefault(), onCancel())}
      data-testid="template-fill"
    >
      <p className="text-[12.5px] text-fg">
        <span className="font-medium">/{template.name}</span>
        <span className="text-fg-subtle"> · fill in the blanks</span>
      </p>
      {template.vars.map((v, i) => (
        <label key={v} className="flex items-center gap-2 text-[12px] text-fg-muted">
          <span className="w-24 shrink-0 truncate text-right">{v}</span>
          <input
            value={values[v] ?? ''}
            onChange={(e) => onChange({ ...values, [v]: e.target.value })}
            autoFocus={i === 0}
            aria-label={v}
            className="h-7 min-w-0 flex-1 rounded-md border border-border/60 bg-bg/60 px-2 text-[12.5px] text-fg focus:border-brand-500/50 focus:outline-none"
          />
        </label>
      ))}
      <div className="flex justify-end gap-2">
        <Button size="sm" variant="ghost" type="button" onClick={onCancel}>
          Cancel
        </Button>
        <Button size="sm" variant="primary" type="submit" data-testid="template-insert">
          Insert
        </Button>
      </div>
    </form>
  );
}

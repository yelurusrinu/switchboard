import { useEffect, useMemo, useRef, useState, type ReactNode } from 'react';
import { EditorContent, Extension, useEditor, type Editor } from '@tiptap/react';
import StarterKit from '@tiptap/starter-kit';
import Link from '@tiptap/extension-link';
import Placeholder from '@tiptap/extension-placeholder';
import Underline from '@tiptap/extension-underline';
import Suggestion, { type SuggestionProps } from '@tiptap/suggestion';
import { PluginKey } from '@tiptap/pm/state';
import { cx } from './cx';
import { UIcon } from './icons';

export interface MentionPerson {
  name?: string;
  email: string;
}

export interface RichTextEditorProps {
  value: string;
  onChange: (html: string) => void;
  placeholder?: string;
  minHeight?: number;
  maxHeight?: number;
  toolbar?: 'full' | 'compact' | 'none';
  toolbarEnd?: ReactNode;
  hideToolbar?: boolean;
  readOnly?: boolean;
  autoFocus?: boolean;
  allowMedia?: boolean;
  allowFiles?: boolean;
  allowImages?: boolean;
  maxFileSize?: number;
  mention?: { search: (query: string) => Promise<MentionPerson[]> | MentionPerson[] };
  className?: string;
}

interface MentionState {
  items: MentionPerson[];
  active: number;
  pick: (p: MentionPerson) => void;
}

const tools: { label: string; icon: string; full?: boolean; run: (e: Editor) => void; on: (e: Editor) => boolean }[] = [
  { label: 'Bold (Mod+B)', icon: 'solar:text-bold-linear', run: (e) => e.chain().focus().toggleBold().run(), on: (e) => e.isActive('bold') },
  { label: 'Italic (Mod+I)', icon: 'solar:text-italic-linear', run: (e) => e.chain().focus().toggleItalic().run(), on: (e) => e.isActive('italic') },
  { label: 'Underline (Mod+U)', icon: 'solar:text-underline-linear', full: true, run: (e) => e.chain().focus().toggleUnderline().run(), on: (e) => e.isActive('underline') },
  { label: 'Bulleted list', icon: 'solar:list-linear', run: (e) => e.chain().focus().toggleBulletList().run(), on: (e) => e.isActive('bulletList') },
  { label: 'Numbered list', icon: 'solar:list-arrow-down-linear', run: (e) => e.chain().focus().toggleOrderedList().run(), on: (e) => e.isActive('orderedList') },
  { label: 'Quote', icon: 'solar:chat-square-linear', full: true, run: (e) => e.chain().focus().toggleBlockquote().run(), on: (e) => e.isActive('blockquote') },
  {
    label: 'Link (Mod+K)',
    icon: 'solar:link-linear',
    run: (e) => {
      const prev = e.getAttributes('link').href as string | undefined;
      const url = window.prompt('Link address', prev ?? 'https://');
      if (url === null) return;
      if (url === '') e.chain().focus().extendMarkRange('link').unsetLink().run();
      else e.chain().focus().extendMarkRange('link').setLink({ href: url }).run();
    },
    on: (e) => e.isActive('link'),
  },
];

export function RichTextEditor({
  value,
  onChange,
  placeholder,
  minHeight = 120,
  maxHeight,
  toolbar = 'full',
  toolbarEnd,
  hideToolbar,
  readOnly,
  autoFocus,
  mention,
  className,
}: RichTextEditorProps) {
  const [menu, setMenu] = useState<MentionState | null>(null);
  const menuRef = useRef<MentionState | null>(null);
  menuRef.current = menu;
  const onChangeRef = useRef(onChange);
  onChangeRef.current = onChange;
  const searchRef = useRef(mention?.search);
  searchRef.current = mention?.search;

  const extensions = useMemo(() => {
    const list = [
      StarterKit,
      Underline,
      Link.configure({ openOnClick: false, autolink: true }),
      Placeholder.configure({ placeholder: placeholder ?? '' }),
    ];
    if (!mention) return list;
    const MentionAt = Extension.create({
      name: 'mentionAt',
      addProseMirrorPlugins() {
        return [
          Suggestion<MentionPerson>({
            editor: this.editor,
            char: '@',
            pluginKey: new PluginKey('mentionAt'),
            items: async ({ query }) => {
              try {
                return (await searchRef.current?.(query)) ?? [];
              } catch {
                return [];
              }
            },
            command: ({ editor, range, props }) => {
              editor
                .chain()
                .focus()
                .deleteRange(range)
                .insertContent([
                  { type: 'text', text: props.email, marks: [{ type: 'link', attrs: { href: `mailto:${props.email}` } }] },
                  { type: 'text', text: ' ' },
                ])
                .run();
            },
            render: () => {
              const show = (p: SuggestionProps<MentionPerson>) =>
                setMenu(p.items.length ? { items: p.items, active: 0, pick: (person) => p.command(person) } : null);
              return {
                onStart: show,
                onUpdate: show,
                onExit: () => setMenu(null),
                onKeyDown: ({ event }) => {
                  const m = menuRef.current;
                  if (!m) return false;
                  if (event.key === 'ArrowDown' || event.key === 'ArrowUp') {
                    const d = event.key === 'ArrowDown' ? 1 : -1;
                    setMenu({ ...m, active: (m.active + d + m.items.length) % m.items.length });
                    return true;
                  }
                  if (event.key === 'Enter' || event.key === 'Tab') {
                    m.pick(m.items[m.active]);
                    return true;
                  }
                  if (event.key === 'Escape') {
                    setMenu(null);
                    return true;
                  }
                  return false;
                },
              };
            },
          }),
        ];
      },
    });
    return [...list, MentionAt];
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [!!mention, placeholder]);

  const editor = useEditor(
    {
      extensions,
      content: value,
      editable: !readOnly,
      autofocus: autoFocus ? 'end' : false,
      onUpdate: ({ editor: e }) => onChangeRef.current(e.getHTML()),
    },
    [extensions],
  );

  useEffect(() => {
    if (editor && !editor.isDestroyed && value !== editor.getHTML()) editor.commands.setContent(value, false);
  }, [editor, value]);

  useEffect(() => {
    editor?.setEditable(!readOnly);
  }, [editor, readOnly]);

  const showBar = !hideToolbar && !readOnly && toolbar !== 'none';
  return (
    <div className={cx('card relative', className)}>
      {showBar && (
        <div data-testid="editor-toolbar" className="flex flex-wrap items-center gap-0.5 border-b border-border/60 px-1.5 py-1">
          {tools
            .filter((t) => toolbar === 'full' || !t.full)
            .map((t) => (
              <button
                key={t.label}
                type="button"
                title={t.label}
                aria-label={t.label}
                aria-pressed={editor ? t.on(editor) : false}
                disabled={!editor}
                onMouseDown={(e) => e.preventDefault()}
                onClick={() => editor && t.run(editor)}
                className={cx(
                  'grid h-7 w-7 place-items-center rounded transition-colors',
                  editor && t.on(editor) ? 'bg-bg-muted text-fg' : 'text-fg-muted hover:bg-bg-muted hover:text-fg',
                )}
              >
                <UIcon name={t.icon} size={15} aria-hidden />
              </button>
            ))}
          {toolbarEnd && <div className="ml-auto flex items-center">{toolbarEnd}</div>}
        </div>
      )}
      <div className="overflow-y-auto" style={{ minHeight, maxHeight }}>
        <EditorContent editor={editor} className="ew-rte px-3 py-2 text-[13.5px] leading-relaxed text-fg [&_.ProseMirror]:outline-none" style={{ minHeight }} />
      </div>
      {menu && (
        <div data-testid="mention-list" role="listbox" className="absolute left-3 z-50 mt-1 w-72 rounded-lg border border-border/70 bg-bg-elevated py-1 shadow-elevated">
          {menu.items.map((p, i) => (
            <button
              key={p.email}
              type="button"
              role="option"
              aria-selected={i === menu.active}
              data-testid="mention-option"
              onMouseDown={(e) => e.preventDefault()}
              onClick={() => menu.pick(p)}
              className={cx('flex w-full flex-col px-3 py-1.5 text-left', i === menu.active ? 'bg-bg-muted' : 'hover:bg-bg-muted/60')}
            >
              {p.name && <span className="truncate text-[13px] text-fg">{p.name}</span>}
              <span className="truncate text-[12px] text-fg-muted">{p.email}</span>
            </button>
          ))}
        </div>
      )}
    </div>
  );
}

import { useMutation, useQuery } from '@tanstack/react-query';
import { Button, UIcon } from '@equal-work/ui';
import { api } from '../lib/api';

/**
 * Preferences → AI: the folder of documents the meeting copilot answers from
 * (policies, security questionnaires, product facts). Files stay on this Mac;
 * only the few passages that match a question go to the AI with it.
 */
export function KnowledgeSection() {
  const k = useQuery({ queryKey: ['knowledge'], queryFn: api.knowledge, refetchInterval: 10_000 });
  const open = useMutation({ mutationFn: api.knowledgeOpen, onSuccess: () => void k.refetch() });
  return (
    <section className="mt-6 rounded-xl border border-border/70 bg-bg-subtle/40 px-4 py-3" data-testid="knowledge">
      <div className="flex items-center gap-3">
        <UIcon name="solar:book-bookmark-bold-duotone" size={22} className="text-brand-400" aria-hidden />
        <div className="min-w-0 flex-1">
          <p className="text-[14px] font-medium text-fg">Answers in meetings</p>
          <p className="text-[12px] text-fg-muted">
            When someone asks a question in a meeting you are taking notes of, Switchboard answers from these documents, your past meetings and your messages.
          </p>
        </div>
        <Button size="sm" variant="outline" onClick={() => open.mutate()} disabled={open.isPending}>
          <UIcon name="solar:folder-open-linear" size={15} aria-hidden />
          Open folder
        </Button>
      </div>
      <p className="mt-2 text-[12px] text-fg-subtle">
        {k.data ? (k.data.files ? `${k.data.files} document${k.data.files === 1 ? '' : 's'} (${k.data.passages} passages) in ` : 'No documents yet in ') : ''}
        <span className="font-mono">{k.data?.dir}</span>. Drop in PDFs, Word, Markdown or text files: policies, security answers, product facts.
      </p>
    </section>
  );
}

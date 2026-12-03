import { useState } from 'react';
import { Button, Modal, UIcon } from '@equal-work/ui';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { api, ApiError } from '../lib/api';

/**
 * Share a session with a person or a team.
 *
 * Sessions are private to whoever created them, which is right and, on its
 * own, a dead end: two people on the same problem could not look at the same
 * transcript. This is the way out of that.
 *
 * Read access, and said so plainly in the dialog. Whether someone you share
 * with may also send a prompt is the same question as write access to a
 * project, which belongs with the per-team roles in ADR 011 phase 2. Implying
 * an answer here would be worse than leaving it open.
 *
 * Only the owner sees this: the server answers 404 to anyone else, so a share
 * that is refused looks exactly like a session that does not exist.
 */
export function ShareDialog({
  sessionId,
  open,
  onClose,
}: {
  sessionId: string;
  open: boolean;
  onClose: () => void;
}) {
  const queryClient = useQueryClient();
  const [error, setError] = useState<string | null>(null);

  const shares = useQuery({
    queryKey: ['session-shares', sessionId],
    queryFn: () => api.shares(sessionId),
    // Only while the dialog is open: this is a rarely-used screen and there is
    // no reason for every session view to carry the request.
    enabled: open,
  });

  const subjects = useQuery({
    queryKey: ['share-subjects'],
    queryFn: () => api.shareSubjects(),
    enabled: open,
    // People and teams change rarely; refetching per open would be noise.
    staleTime: 60_000,
  });

  const grant = useMutation({
    mutationFn: ({ kind, id }: { kind: 'user' | 'team'; id: string }) =>
      api.share(sessionId, kind, id),
    onSuccess: () => {
      setError(null);
      void queryClient.invalidateQueries({ queryKey: ['session-shares', sessionId] });
    },
    onError: (err) =>
      setError(err instanceof ApiError ? err.message : 'That could not be shared.'),
  });

  const revoke = useMutation({
    mutationFn: ({ kind, id }: { kind: 'user' | 'team'; id: string }) =>
      api.unshare(sessionId, kind, id),
    onSuccess: () => {
      setError(null);
      void queryClient.invalidateQueries({ queryKey: ['session-shares', sessionId] });
    },
    onError: (err) =>
      setError(err instanceof ApiError ? err.message : 'That could not be withdrawn.'),
  });

  const current = shares.data?.items ?? [];
  const isShared = (kind: 'user' | 'team', id: string) =>
    current.some((share) => share.subjectKind === kind && share.subjectId === id);

  const people = subjects.data?.users ?? [];
  const teams = subjects.data?.teams ?? [];
  const nobodyToShareWith = !subjects.isLoading && people.length === 0 && teams.length === 0;

  return (
    <Modal open={open} onClose={onClose} title="Share this session" size="sm">
      <div className="space-y-3">
        <p className="text-[13px] text-fg-muted">
          {/* Said plainly, because the alternative is someone assuming a share
              is read-only when it is not, or the reverse. */}
          Anyone you share with can read this session and follow it live. They
          cannot share it onwards.
        </p>

        {error && (
          <p className="text-[13px] text-danger" role="alert">
            {error}
          </p>
        )}

        {shares.isError && (
          <p className="text-[13px] text-danger">
            {shares.error instanceof ApiError
              ? shares.error.message
              : 'Could not read who this is shared with.'}
          </p>
        )}

        {current.length > 0 && (
          <div>
            <p className="mb-1 text-[12px] font-medium text-fg-muted">Shared with</p>
            <ul className="space-y-1">
              {current.map((share) => (
                <li
                  key={`${share.subjectKind}:${share.subjectId}`}
                  className="flex items-center gap-2 rounded-lg border border-border bg-bg-subtle/50 px-2 py-1"
                >
                  <UIcon
                    name={
                      share.subjectKind === 'team'
                        ? 'solar:users-group-rounded-bold-duotone'
                        : 'solar:user-bold-duotone'
                    }
                    size={14}
                    className="shrink-0 text-fg-subtle"
                    aria-hidden
                  />
                  <span className="min-w-0 flex-1 truncate text-[13px] text-fg">
                    {share.subjectName || share.subjectId}
                  </span>
                  {/* The kind in words as well as by icon: "Platform" could be
                      a person's team or a person's name. */}
                  <span className="shrink-0 text-[11px] text-fg-subtle">
                    {share.subjectKind === 'team' ? 'team' : 'person'}
                  </span>
                  <button
                    type="button"
                    onClick={() =>
                      revoke.mutate({ kind: share.subjectKind, id: share.subjectId })
                    }
                    disabled={revoke.isPending}
                    aria-label={`Stop sharing with ${share.subjectName || share.subjectId}`}
                    className="shrink-0 rounded p-0.5 text-fg-subtle transition-colors hover:text-danger disabled:opacity-40"
                  >
                    <UIcon name="solar:close-circle-linear" size={14} aria-hidden />
                  </button>
                </li>
              ))}
            </ul>
          </div>
        )}

        <div>
          <p className="mb-1 text-[12px] font-medium text-fg-muted">Add</p>
          {subjects.isLoading ? (
            <p className="text-[13px] text-fg-subtle">Loading…</p>
          ) : nobodyToShareWith ? (
            // A single-person install. Said rather than shown as an empty box,
            // which reads as something failing to load.
            <p className="text-[13px] text-fg-subtle">
              There is nobody else on this Manager yet.
            </p>
          ) : (
            <ul className="max-h-48 space-y-0.5 overflow-y-auto">
              {[
                ...teams.map((team) => ({ kind: 'team' as const, ...team })),
                ...people.map((person) => ({ kind: 'user' as const, ...person })),
              ].map((subject) => {
                const already = isShared(subject.kind, subject.id);
                return (
                  <li key={`${subject.kind}:${subject.id}`}>
                    <button
                      type="button"
                      disabled={already || grant.isPending}
                      onClick={() => grant.mutate({ kind: subject.kind, id: subject.id })}
                      className="flex w-full items-center gap-2 rounded-lg px-2 py-1 text-left transition-colors hover:bg-bg-muted disabled:opacity-40 disabled:hover:bg-transparent"
                    >
                      <UIcon
                        name={
                          subject.kind === 'team'
                            ? 'solar:users-group-rounded-bold-duotone'
                            : 'solar:user-bold-duotone'
                        }
                        size={14}
                        className="shrink-0 text-fg-subtle"
                        aria-hidden
                      />
                      <span className="min-w-0 flex-1 truncate text-[13px] text-fg">
                        {subject.name}
                      </span>
                      {/* Already-shared entries stay listed but disabled, so the
                          list does not reorder under the pointer mid-click. */}
                      <span className="shrink-0 text-[11px] text-fg-subtle">
                        {already ? 'shared' : subject.kind === 'team' ? 'team' : 'person'}
                      </span>
                    </button>
                  </li>
                );
              })}
            </ul>
          )}
        </div>

        <div className="flex justify-end">
          <Button size="sm" variant="ghost" onClick={onClose}>
            Done
          </Button>
        </div>
      </div>
    </Modal>
  );
}

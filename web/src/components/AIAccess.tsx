import { Button, Dropdown, Input, UIcon } from '@equal-work/ui';
import { useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { api, type McpClient, type ToolRisk } from '../lib/api';

/**
 * Preferences → AI access (MCP Phase 0).
 *
 * Who may use the app's tools, how far each may go, and what they did.
 * The in-app assistant is listed first and can be limited too. Others (an
 * agent session, Claude Desktop, Cursor) are added here and get a token,
 * shown once.
 */

const RISK_OPTIONS: { value: ToolRisk; label: string; hint: string }[] = [
  { value: 'read', label: 'Read only', hint: 'Look at the Inbox, tasks and sessions. Changes nothing' },
  { value: 'change', label: 'Read and change', hint: 'Also mark done, snooze, make tasks. Every change can be undone' },
  { value: 'send', label: 'Everything, with my approval', hint: 'Also reply, forward and message people, each only after you approve it here' },
];

function when(iso?: string) {
  if (!iso) return 'never';
  const d = new Date(iso);
  const mins = Math.round((Date.now() - d.getTime()) / 60000);
  if (mins < 1) return 'just now';
  if (mins < 60) return `${mins} min ago`;
  if (mins < 60 * 24) return `${Math.round(mins / 60)} h ago`;
  return d.toLocaleDateString();
}

export function AIAccessSection() {
  const queryClient = useQueryClient();
  const clients = useQuery({ queryKey: ['mcp-clients'], queryFn: api.mcpClients, refetchInterval: 15_000 });
  const refresh = () => void queryClient.invalidateQueries({ queryKey: ['mcp-clients'] });
  const patch = useMutation({ mutationFn: ({ id, ...p }: { id: string; maxRisk?: ToolRisk; revoke?: boolean; rotate?: boolean }) => api.patchMcpClient(id, p), onSuccess: refresh });
  const [name, setName] = useState('');
  const [risk, setRisk] = useState<ToolRisk>('read');
  const [token, setToken] = useState<{ name: string; token: string } | null>(null);
  const add = useMutation({
    mutationFn: () => api.addMcpClient(name.trim(), risk),
    onSuccess: (r) => {
      setToken({ name: r.client.name, token: r.token });
      setName('');
      refresh();
    },
  });
  const data = clients.data;
  const live = (data?.items ?? []).filter((c) => !c.revokedAt);

  return (
    <div className="space-y-5" data-testid="ai-access">
      <p className="text-[12.5px] leading-relaxed text-fg-muted">
        Everything Switchboard can do is also a tool for AI: the assistant here, your agent sessions, or apps like Claude Desktop and Cursor (through MCP). It all stays on this Mac. Sending or messaging anyone always waits for your approval.
      </p>

      <ul className="divide-y divide-border/60 overflow-hidden rounded-xl border border-border/70">
        {live.map((c) => (
          <ClientRow key={c.id} client={c} onRisk={(maxRisk) => patch.mutate({ id: c.id, maxRisk })} onRevoke={() => patch.mutate({ id: c.id, revoke: true })}
            onRotate={async () => {
              const r = await api.patchMcpClient(c.id, { rotate: true });
              if (r.token) setToken({ name: c.name, token: r.token });
              refresh();
            }} />
        ))}
        {!live.length && <li className="px-3 py-3 text-[12.5px] text-fg-muted">Loading…</li>}
      </ul>

      {token && (
        <div className="rounded-xl border border-brand-500/40 bg-brand-500/5 p-3" data-testid="mcp-token">
          <p className="text-[13px] font-medium text-fg">Token for {token.name}, shown once</p>
          <p className="mt-0.5 text-[12px] text-fg-muted">Copy it now. Switchboard keeps only a fingerprint of it, so it cannot be shown again (make a new one if it is lost).</p>
          <code className="mt-2 block break-all rounded-md bg-bg px-2 py-1.5 text-[11.5px] text-fg">{token.token}</code>
          <p className="mt-2 text-[12px] text-fg-muted">
            For apps that take a URL: <code className="text-fg">{data?.endpoint}</code> with header <code className="text-fg">Authorization: Bearer &lt;token&gt;</code>.
            For apps that start a command: <code className="text-fg">"/Applications/Switchboard.app/Contents/MacOS/equal-work-manager" mcp</code> with <code className="text-fg">DISPATCH_MCP_TOKEN</code> set to the token.
          </p>
          <div className="mt-2 flex gap-2">
            <Button size="sm" variant="primary" onClick={() => void navigator.clipboard?.writeText(token.token)}>Copy token</Button>
            <Button size="sm" variant="ghost" onClick={() => setToken(null)}>Done</Button>
          </div>
        </div>
      )}

      <form
        className="flex flex-wrap items-end gap-2"
        onSubmit={(e) => {
          e.preventDefault();
          if (name.trim()) add.mutate();
        }}
      >
        <label className="min-w-[12rem] flex-1">
          <span className="mb-1 block text-[12px] text-fg-muted">Give another app access</span>
          <Input value={name} onChange={(e) => setName(e.target.value)} placeholder="Name, e.g. Claude Desktop" aria-label="App name" />
        </label>
        <Dropdown className="w-auto shrink-0 [&>button]:w-auto" triggerSize="sm" align="start" value={risk} onChange={(v) => setRisk(v as ToolRisk)}
          options={RISK_OPTIONS.map((o) => ({ value: o.value, label: o.label }))} />
        <Button size="sm" variant="outline" type="submit" disabled={!name.trim() || add.isPending} data-testid="mcp-add">Add</Button>
        {add.error && <p className="w-full text-[12px] text-danger">{(add.error as Error).message}</p>}
      </form>

      <section>
        <h3 className="text-[13px] font-medium text-fg">Recent activity</h3>
        <p className="text-[12px] text-fg-subtle">Which app used which tool, and how it went. What was read or written is never kept here.</p>
        {data?.activity.length ? (
          <ul className="mt-2 space-y-1 text-[12px]" data-testid="mcp-activity">
            {data.activity.map((a, i) => (
              <li key={i} className="flex items-center gap-2 text-fg-muted">
                <span className={`h-1.5 w-1.5 shrink-0 rounded-full ${a.outcome === 'ok' || a.outcome === 'done' ? 'bg-success' : a.outcome === 'held' ? 'bg-warning' : 'bg-danger'}`} aria-hidden />
                <span className="text-fg">{a.client}</span>
                <span className="font-mono text-[11.5px]">{a.tool}</span>
                <span>{a.outcome === 'ok' ? 'done' : a.outcome}</span>
                <span className="ml-auto text-fg-subtle">{when(a.at)}</span>
              </li>
            ))}
          </ul>
        ) : (
          <p className="mt-2 text-[12px] text-fg-muted">Nothing yet.</p>
        )}
      </section>
    </div>
  );
}

function label(c: McpClient) {
  if (c.name === 'Switchboard assistant') return 'Assistant (⌘J)';
  if (c.name === 'Agent sessions') return 'Your agent sessions (Claude Code, Codex)';
  return c.name;
}

function ClientRow({ client, onRisk, onRevoke, onRotate }: { client: McpClient; onRisk: (r: ToolRisk) => void; onRevoke: () => void; onRotate: () => void }) {
  const hint = RISK_OPTIONS.find((o) => o.value === client.maxRisk)?.hint;
  return (
    <li className="flex flex-wrap items-start gap-x-3 gap-y-2 px-3 py-2.5" data-testid="mcp-client">
      <UIcon name={client.name === 'Switchboard assistant' ? 'solar:chat-round-dots-bold-duotone' : client.name === 'Agent sessions' ? 'solar:cpu-bolt-bold-duotone' : 'solar:plug-circle-bold-duotone'} size={18} className="mt-0.5 shrink-0 text-brand-400" aria-hidden />
      <div className="min-w-[14rem] flex-1">
        <p className="text-[13px] font-medium text-fg">{label(client)}</p>
        <p className="text-[12px] text-fg-muted">{hint}</p>
        <p className="text-[11.5px] text-fg-subtle">Last used {when(client.lastUsedAt)}</p>
      </div>
      <div className="ml-auto flex shrink-0 items-center gap-1">
        <Dropdown className="w-auto shrink-0 [&>button]:w-auto" triggerSize="sm" align="end" value={client.maxRisk} onChange={(v) => onRisk(v as ToolRisk)}
          options={RISK_OPTIONS.map((o) => ({ value: o.value, label: o.label }))} />
        {!client.builtin && (
          <Button size="sm" variant="ghost" onClick={onRotate} title="Make a new token; the old one stops working">New token</Button>
        )}
        {/* The assistant is part of the app (limit it instead); agent
            sessions and added apps can be switched off entirely. */}
        {client.name !== 'Switchboard assistant' && (
          <Button size="sm" variant="ghost" onClick={() => window.confirm(`Turn off ${label(client)}'s access? It stops working at once.`) && onRevoke()}>Remove</Button>
        )}
      </div>
    </li>
  );
}

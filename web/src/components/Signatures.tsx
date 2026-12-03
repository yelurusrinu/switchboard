import { Button, Textarea } from '@equal-work/ui';
import { useState } from 'react';
import { useMutation, useQueryClient } from '@tanstack/react-query';
import { api, type InboxSourceState } from '../lib/api';
import { useInbox } from './Inbox';

/**
 * Signatures (Inbox v2, B6), one per mail account, in Toolkit → Writing.
 * Put below new emails and replies when the composer opens, so it can be
 * changed or removed before sending. Kept on this Mac.
 */
export function SignaturesSection() {
  const inbox = useInbox();
  const accounts = (inbox.data?.sources ?? []).filter((s) => s.connected && (s.source === 'gmail' || s.source === 'outlook'));
  if (!accounts.length) return null;
  return (
    <section className="space-y-3 border-t border-border/60 pt-4" data-testid="signatures">
      <div>
        <h3 className="text-[13px] font-medium text-fg">Signatures</h3>
        <p className="text-[12px] text-fg-muted">Added below new emails and replies from that account. You can change it in each email before sending.</p>
      </div>
      {accounts.map((a) => <SignatureRow key={a.conn ?? a.source} account={a} />)}
    </section>
  );
}

function SignatureRow({ account }: { account: InboxSourceState }) {
  const queryClient = useQueryClient();
  const conn = account.conn ?? account.source;
  const [text, setText] = useState(account.settings?.signature ?? '');
  const save = useMutation({
    mutationFn: () => api.inboxSaveSettings(conn, { ...(account.settings ?? {}), signature: text.trim() }),
    onSuccess: () => void queryClient.invalidateQueries({ queryKey: ['inbox'] }),
  });
  const changed = text.trim() !== (account.settings?.signature ?? '').trim();
  return (
    <div>
      <p className="mb-1 text-[12px] text-fg-muted">{account.account || conn}</p>
      <Textarea value={text} onChange={(e) => setText(e.target.value)} rows={3} placeholder={'e.g.\nBhargava\nEqual'} aria-label={`Signature for ${account.account || conn}`} />
      {changed && (
        <div className="mt-1.5 flex gap-2">
          <Button size="sm" variant="primary" onClick={() => save.mutate()} disabled={save.isPending}>Save</Button>
          <Button size="sm" variant="ghost" onClick={() => setText(account.settings?.signature ?? '')}>Cancel</Button>
        </div>
      )}
    </div>
  );
}

/** The signature as editor HTML, with a gap above it ("" when none). */
export function signatureHtml(sig?: string): string {
  const t = (sig ?? '').trim();
  if (!t) return '';
  const esc = (x: string) => x.replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;');
  return `<p></p><p>${t.split('\n').map(esc).join('<br>')}</p>`;
}

/**
 * The provider's signature (Gmail's own HTML, with its logo) as the reply box holds it. The box starts with an empty line above it, so
 * the cursor lands there, as in Gmail. It is run through the same editor the box uses (the editor rewrites some markup and keeps the
 * picture and the links), so what is compared later with what is in the box is the same text.
 */
export function signatureFromProvider(html: string): string {
  const doc = new DOMParser().parseFromString(html, 'text/html');
  doc.querySelectorAll('script,style,meta,title,link,iframe,object,embed,form').forEach((n) => n.remove());
  doc.querySelectorAll('*').forEach((el) => {
    for (const a of Array.from(el.attributes)) {
      if (/^on/i.test(a.name)) el.removeAttribute(a.name);
      else if ((a.name === 'href' || a.name === 'src') && /^\s*javascript:/i.test(a.value)) el.removeAttribute(a.name);
    }
  });
  const body = doc.body.innerHTML.trim();
  return body ? `<p></p>${body}` : '';
}


/**
 * The signature the mail provider keeps, shown as it is: its own markup, its logo at the width and height it names, under a "-- "
 * line, the way Gmail shows it in its own compose box. It is not part of the editor (the editor rewrites the markup it holds, which is
 * what made the logo and spacing differ), so what you see here is what the server sends. The x takes it off this message.
 */
export function ProviderSignature({ html, onRemove }: { html: string; onRemove: () => void }) {
  const clean = signatureFromProvider(html).replace(/^<p><\/p>/, '');
  return (
    <div data-testid="provider-signature" className="group relative mx-3 mb-2 rounded-md bg-white px-3 py-2 text-[13px] leading-snug text-[#222]">
      <button
        type="button"
        onClick={onRemove}
        aria-label="Remove the signature from this message"
        title="Remove the signature from this message"
        className="absolute right-1.5 top-1.5 grid h-5 w-5 place-items-center rounded text-[13px] text-[#666] opacity-0 hover:bg-black/10 group-hover:opacity-100 focus:opacity-100"
      >
        ×
      </button>
      <div>-- </div>
      <div dangerouslySetInnerHTML={{ __html: clean }} />
    </div>
  );
}

import { useState } from 'react';
import { createRoot } from 'react-dom/client';
import { MarkdownView } from '@equal-work/ui';
import { VirtualTranscript } from './components/VirtualTranscript';

const CHART = `Here is the flow:

\`\`\`mermaid
flowchart TD
    A["Athena: ie_txn_ctx_fast / _v2<br/>via TransactionService.getList"] -->|"bgv_checks + bgv_applicability<br/>band/source/channel"| D["generate()"]
    B["Athena: collection_app.collection_context<br/>getCollectionTasksQuery"] -->|"what candidate DECLARED<br/>task_id, identity_type, dates"| D
    C["collection-app REST<br/>getTaskDecisions"] -->|"live per-task decision"| D
    D --> E["applicable / collectionStatus / bgvStatus"]
\`\`\`

And some text after it.`;

// Enough entries to make the list scroll, with the diagram in the middle where
// a late height change shifts everything below it. Two short messages cannot
// reproduce this: with nothing to scroll, scrollTop is 0 whatever happens.
const filler = (i: number) => ({
  id: `f${i}`,
  kind: i % 2 ? ('assistant' as const) : ('user' as const),
  text: `Message ${i}. ${'Some text that wraps across a line or two. '.repeat(4)}`,
  streaming: false,
});

const entries = [
  ...Array.from({ length: 12 }, (_, i) => filler(i)),
  { id: 'chart', kind: 'assistant' as const, text: CHART, streaming: false },
  ...Array.from({ length: 12 }, (_, i) => filler(i + 100)),
];

function Probe() {
  const [n] = useState(0);
  return (
    <div style={{ height: '100vh' }}>
      <VirtualTranscript
        entries={entries as never}
        conversationId={`c${n}`}
        loading={false}
        renderEntry={(e) => <MarkdownView source={(e as { text: string }).text} />}
      />
    </div>
  );
}
createRoot(document.getElementById('root')!).render(<Probe />);

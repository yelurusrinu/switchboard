import ReactMarkdown from 'react-markdown';
import remarkGfm from 'remark-gfm';
import remarkMath from 'remark-math';
import rehypeKatex from 'rehype-katex';
import { cx } from './cx';

export function CodeBlock({ code, lang, showLineNumbers, className }: { code: string; lang?: string; showLineNumbers?: boolean; className?: string }) {
  const lines = code.replace(/\n$/, '').split('\n');
  return (
    <div className={cx('relative', className)}>
      {lang && <span className="absolute right-2 top-1.5 text-[10.5px] uppercase tracking-wide text-fg-subtle">{lang}</span>}
      <pre className="ew-code">
        <code>
          {showLineNumbers
            ? lines.map((l, i) => (
                <span key={i} className="table-row">
                  <span className="table-cell select-none pr-3 text-right text-fg-subtle">{i + 1}</span>
                  <span className="table-cell whitespace-pre">{l}</span>
                  {'\n'}
                </span>
              ))
            : lines.join('\n')}
        </code>
      </pre>
    </div>
  );
}

export function MarkdownView({ source, className }: { source: string; className?: string }) {
  return (
    <div className={cx('ew-md', className)}>
      <ReactMarkdown
        remarkPlugins={[remarkGfm, remarkMath]}
        rehypePlugins={[rehypeKatex]}
        components={{
          a: ({ node: _node, ...props }) => <a {...props} target="_blank" rel="noreferrer noopener" />,
          code: ({ node: _node, className: cls, children, ...props }) => {
            const lang = /language-([\w-]+)/.exec(cls ?? '')?.[1];
            const text = String(children ?? '');
            if (!lang && !text.includes('\n')) return <code {...props}>{children}</code>;
            return <CodeBlock code={text} lang={lang} />;
          },
          pre: ({ children }) => <>{children}</>,
        }}
      >
        {source}
      </ReactMarkdown>
    </div>
  );
}

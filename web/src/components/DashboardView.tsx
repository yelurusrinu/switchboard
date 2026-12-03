import { useEffect, useRef } from 'react';
import { cleanDashboardHtml } from '../lib/dashboardHtml';

/**
 * A dashboard view: the pet's page of widgets, shown in the app's own panel instead of a small frame, so it fills the width,
 * scrolls with the page, follows light and dark, and a row opens its message with one click (as a plan's link does).
 *
 * It is drawn inside a shadow root: its styles cannot change the app and the app's cannot change it. The page is cleaned again
 * here (lib/dashboardHtml.ts) before it is drawn, so nothing that can run or reach out is ever put on the screen.
 */
export function DashboardView({ html, title, dark, onOpenItem }: { html: string; title: string; dark: boolean; onOpenItem?: (id: string) => void }) {
  const host = useRef<HTMLDivElement>(null);
  useEffect(() => {
    const el = host.current;
    if (!el) return;
    const root = el.shadowRoot ?? el.attachShadow({ mode: 'open' });
    const { css, html: body } = cleanDashboardHtml(html);
    root.innerHTML = '';
    const style = document.createElement('style');
    style.textContent = `:host{display:block}*{box-sizing:border-box}body,.dash-root{margin:0}.dash-root{min-height:100%;font-family:-apple-system,"Segoe UI",Roboto,sans-serif;font-size:14px;line-height:1.45}\n${css}`;
    const wrap = document.createElement('div');
    wrap.className = 'dash-root';
    wrap.setAttribute('data-theme', dark ? 'dark' : 'light');
    wrap.innerHTML = body;
    // The page's own variables are written for html[data-theme=...]: the same rules apply to our wrapper.
    style.textContent = style.textContent.replace(/html\[data-theme=(["']?)(dark|light)\1\]/g, '.dash-root[data-theme="$2"]').replace(/html:not\(\[data-theme\]\)/g, '.dash-root:not([data-theme])').replace(/(^|[\s,}])html(?=\s|\{|,)/g, '$1.dash-root').replace(/(^|[\s,}])body(?=\s|\{|,)/g, '$1.dash-root');
    root.append(style, wrap);
    const click = (e: Event) => {
      const a = (e.target as HTMLElement).closest?.('a');
      const href = a?.getAttribute('href') ?? '';
      if (!href.startsWith('#item:')) {
        if (a) e.preventDefault();
        return;
      }
      e.preventDefault();
      onOpenItem?.(decodeURIComponent(href.slice('#item:'.length)));
    };
    wrap.addEventListener('click', click);
    return () => wrap.removeEventListener('click', click);
  }, [html, dark, onOpenItem]);
  return <div ref={host} role="region" aria-label={title} className="w-full" data-testid="dashboard-view" />;
}

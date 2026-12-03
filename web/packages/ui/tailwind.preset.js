const c = (name) => `rgb(var(--c-${name}) / <alpha-value>)`;
const brand = Object.fromEntries([50, 100, 200, 300, 400, 500, 600, 700, 800, 900].map((s) => [s, c(`brand-${s}`)]));

export default {
  darkMode: 'class',
  theme: {
    extend: {
      colors: {
        bg: { DEFAULT: c('bg'), subtle: c('bg-subtle'), muted: c('bg-muted'), elevated: c('bg-elevated') },
        fg: { DEFAULT: c('fg'), muted: c('fg-muted'), subtle: c('fg-subtle') },
        border: { DEFAULT: c('border') },
        brand: { DEFAULT: c('brand-500'), ...brand },
        danger: { DEFAULT: c('danger') },
        warning: { DEFAULT: c('warning') },
        success: { DEFAULT: c('success') },
        accent: { DEFAULT: c('accent') },
        'surface-2': c('bg-muted'),
      },
      boxShadow: {
        elevated: '0 1px 2px rgb(0 0 0 / 0.06), 0 8px 24px -8px rgb(0 0 0 / 0.25)',
      },
      fontFamily: {
        sans: ['Inter', 'ui-sans-serif', 'system-ui', '-apple-system', 'Segoe UI', 'Roboto', 'sans-serif'],
        mono: ['ui-monospace', 'SFMono-Regular', 'Menlo', 'Consolas', 'monospace'],
      },
    },
  },
};

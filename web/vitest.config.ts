import { defineConfig, mergeConfig } from 'vitest/config';
import viteConfig from './vite.config';

// Reuse the app's resolve config so tests hit the same single React copy the
// browser does. Without the shared dedupe/alias, rendering any @equal-work/ui
// component that calls a hook fails with a null-context error.
export default mergeConfig(
  viteConfig,
  defineConfig({
    test: {
      environment: 'jsdom',
      globals: true,
      setupFiles: ['./src/test/setup.ts'],
      // Stylesheets are not processed for tests: jsdom cannot apply Tailwind, so
      // it would only cost time. Two exceptions, both read as text rather than
      // applied: the design tokens, which icon-contrast.test.ts measures colour
      // against, and the app's own stylesheet, which transcript-density.test.ts
      // checks for the markdown overrides. With css:false an `?inline` import of
      // either returns an empty string and those assertions pass vacuously.
      css: { include: [/tokens\.css/, /src\/index\.css/] },
      // TipTap (the rich editor) comes through the linked library, and its
      // require('react') would load that store's React when vitest leaves it
      // external; inlined, it goes through the aliases above like the rest.
      server: { deps: { inline: [/@tiptap/, /use-sync-external-store/] } },
    },
  }),
);

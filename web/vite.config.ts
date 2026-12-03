import { defineConfig } from 'vite';
import react from '@vitejs/plugin-react';
import { existsSync, readFileSync, writeFileSync } from 'node:fs';
import { createRequire } from 'node:module';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import process from 'node:process';

const require = createRequire(import.meta.url);

/**
 * Absolute directory of a package as this project resolves it.
 *
 * @equal-work/ui is consumed as a local link, so its transitive dependencies
 * (framer-motion in particular) resolve React from the library's own pnpm store
 * rather than ours. Two React copies make every hook the library calls fail with
 * "Cannot read properties of null (reading 'useContext')", which is what happens
 * the first time a Modal renders. Pinning by resolved path forces one copy.
 */
function packageDir(name: string): string {
  return path.dirname(require.resolve(`${name}/package.json`));
}

// The production build lands in the Go binary's embed directory, so a release is
// a single executable with no Node runtime.
//
// The packaged apps need the same assets somewhere else: they are not served by
// the Go binary at all, they ship the bundle inside the app. VITE_OUT_DIR lets
// one build produce either, so the desktop and Android apps run the same UI as
// the browser rather than a fork of it that drifts.
const outDir = process.env.VITE_OUT_DIR ?? '../backend/internal/web/dist';

/**
 * Put back the embed placeholder that `emptyOutDir` removes.
 *
 * `backend/internal/web/dist/.gitkeep` is tracked because `//go:embed all:dist`
 * refuses to compile against a directory with no files, so it is what lets a
 * fresh clone build the backend before any web build has run. Emptying the
 * output directory deletes it, which showed up as a deletion staged against a
 * clean tree after a routine build, and would have re-broken fresh clones as
 * soon as someone committed it without looking.
 *
 * Restoring it costs nothing: it is empty, Go ignores it when real assets are
 * present, and the alternative is a build that quietly undoes a committed file.
 */
function keepEmbedPlaceholder() {
  return {
    name: 'keep-embed-placeholder',
    closeBundle() {
      const here = path.dirname(fileURLToPath(import.meta.url));
      const marker = path.resolve(here, outDir, '.gitkeep');
      if (!existsSync(marker)) writeFileSync(marker, '');
    },
  };
}

/**
 * The app's own version, read from package.json at build time.
 *
 * Injected rather than fetched, because the question this answers is "which
 * build is this", and a build can only know that at the moment it is built.
 */
const appVersion = JSON.parse(
  readFileSync(new URL('./package.json', import.meta.url), 'utf8'),
).version;

const backendHost = process.env.MANAGER_BACKEND ?? '127.0.0.1:7777';

export default defineConfig({
  define: {
    'import.meta.env.VITE_APP_VERSION': JSON.stringify(appVersion),
  },
  plugins: [react(), keepEmbedPlaceholder()],
  resolve: {
    dedupe: ['react', 'react-dom', 'framer-motion', '@iconify/react'],
    alias: [
      // Order matters: the more specific subpaths must precede the bare names.
      { find: /^react\/(.*)$/, replacement: `${packageDir('react')}/$1` },
      { find: /^react-dom\/(.*)$/, replacement: `${packageDir('react-dom')}/$1` },
      { find: /^react$/, replacement: packageDir('react') },
      { find: /^react-dom$/, replacement: packageDir('react-dom') },
      { find: /^framer-motion$/, replacement: packageDir('framer-motion') },
      // Same story as framer-motion: UIcon pulls @iconify/react from the linked
      // library's own store, which brings a second React with it.
      { find: /^@iconify\/react$/, replacement: packageDir('@iconify/react') },
    ],
  },
  build: {
    outDir,
    emptyOutDir: true,
    rollupOptions: {
      output: {
        // @equal-work/ui inlines an 8.5 MB Solar icon set into its bundle, which
        // no consumer-side tree shaking can remove because it is registered as a
        // side effect. Splitting it into its own chunk keeps it out of the entry
        // chunk, so it is cached separately and does not block first paint.
        manualChunks: {
          'equal-work-ui': ['@equal-work/ui'],
          react: ['react', 'react-dom'],
          query: ['@tanstack/react-query'],
        },
      },
    },
    // The icon chunk is legitimately large (the Solar set alone is ~8.5 MB);
    // warn on anything else growing. The limit sits just above that chunk's
    // observed size (~8.8 MB) so it stays quiet for the expected case and
    // still fires if anything else, or the icon chunk itself, balloons
    // further.
    chunkSizeWarningLimit: 9000,
  },
  server: {
    port: 5173,
    fs: {
      // @equal-work/ui is a symlink to a sibling checkout, so its files are
      // outside the project root. The production build inlines the backdrop
      // SVGs as data URIs and never needs this, but the dev server rewrites
      // `url()` to an /@fs/ path and refuses anything it has not been told to
      // allow, which showed up as a 403 and no backdrop.
      allow: ['..', packageDir('@equal-work/ui')],
    },
    // Bind IPv4 loopback explicitly.
    //
    // Vite's default host is "localhost", which Node resolves to ::1 first on
    // this machine, so the dev server listened on IPv6 only and
    // http://127.0.0.1:5173 was refused outright. That is the address the README
    // gives and the one the backend uses, so the two now agree. Browsers still
    // reach it as localhost, because they fall back across both families.
    host: '127.0.0.1',
    // Dev server proxies to the Go backend so the browser sees one origin and
    // the CORS/WebSocket allowlist stays strict.
    // The backend's address is overridable, so a dev UI can be pointed at a
    // second Manager while the usual one keeps 7777. Without this, testing a
    // new build meant stopping whatever was already serving.
    proxy: {
      '/api': { target: `http://${backendHost}`, changeOrigin: false },
      '/ws': { target: `ws://${backendHost}`, ws: true },
    },
  },
});

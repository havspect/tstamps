import { defineConfig } from 'vitest/config'
import { svelte } from '@sveltejs/vite-plugin-svelte'

// Every server serves workspaces under /w/{slug}; the root is the public
// homepage and the workspace prompt. Vite serves the shell in dev, so mirror the
// marker the Go handler injects.
const hosted = true

// index.html is an html/template that Go fills per request: the request origin,
// the hosted/demo/legal meta tags and the session bootstrap. Vite serves the
// same file in dev, where no Go handler runs, so dev gets fixed values and a
// bootstrap that makes the client ask /api/v1/me. A production build leaves the
// actions in place for the Go shell that embeds dist.
const devOrigin = 'http://localhost:5173'
const devBootstrap = `{"session_loaded":false,"hosted":${hosted},"user":null}`

// `just dev [port]` puts the API on that port and exports it as TSTAMPS_ADDR, the
// server's own setting. Follow it here so the proxy and the API agree. A bare
// `pnpm --dir web dev` keeps the server default, 8080.
const apiAddr = process.env.TSTAMPS_ADDR || ':8080'
const apiTarget = `http://localhost:${apiAddr.slice(apiAddr.lastIndexOf(':') + 1)}`

function fillDevActions(html: string): string {
  return html
    .replaceAll('{{.Origin}}', devOrigin)
    .replace('{{.Head}}', hosted ? '<meta name="tstamps-hosted" content="1">' : '')
    .replace('{{.Bootstrap}}', devBootstrap)
}

export default defineConfig(({ command }) => ({
  build: {
    // scripts/check-bundle.mjs reads dist/.vite/manifest.json to prove that page
    // chunks and chart.js stay out of the first load.
    manifest: true,
  },
  plugins: [
    svelte(),
    {
      name: 'tstamps-shell-actions',
      transformIndexHtml: (html) => (command === 'serve' ? fillDevActions(html) : html),
    },
  ],
  server: {
    // Keep the browser's Host header (localhost:5173) on Go routes instead of
    // setting changeOrigin: true. That satisfies the API's Origin == Host CSRF
    // check without header rewriting and ensures OAuth/MCP discovery advertises
    // http://localhost:5173 (where Vite serves /w/{slug}/oauth/authorize and
    // /w/{slug}/auth/device) rather than the UI-less Go server on the API port.
    proxy: {
      '/api': {
        target: apiTarget,
      },
      '/.well-known': {
        target: apiTarget,
      },
      '/w': {
        target: apiTarget,
        // A browser navigation under /w is an SPA route, not an API call: let
        // Vite serve the shell instead of the Go build's embedded HTML.
        // Exception: /w/{slug}/oauth2/... is the Go OAuth entry redirect.
        bypass(req) {
          if (req.url && /^\/w\/[^/]+\/oauth2(?:\/|$|\?)/.test(req.url)) return
          if (req.headers.accept?.includes('text/html')) return req.url
        },
      },
      '/oauth2': {
        target: apiTarget,
      },
      '/mcp': {
        target: apiTarget,
      },
      '/login': {
        target: apiTarget,
      },
      '/docs': {
        target: 'http://localhost:5174',
        changeOrigin: true,
      },
    },
  },
  test: {
    environment: 'node',
    include: ['src/**/*.test.ts'],
  },
}))

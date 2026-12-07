import { _api, addIcon } from '@iconify/vue'

/**
 * Cuts the Iconify runtime off from its online API (api.iconify.design and its mirrors).
 *
 * Every icon is bundled at build time (`uiIcons` in theme.ts): the dashboard and the mobile app must never ask a
 * third-party server for one, neither offline (PWA, app) nor on a network without Internet access. An icon missing
 * from the bundle is reported as not found instead of being fetched, and named in the console during development.
 * Imported first by the entry points of the embedded dashboard and the mobile app.
 */
_api.setAPIModule('', {
  prepare: (provider, prefix, icons) => [{ type: 'icons', provider, prefix, icons }],
  send: (_host, params, callback) => {
    if (import.meta.env.DEV && params.type === 'icons') {
      console.warn(`Icons not bundled, add them in full to the sources: ${params.icons.map((i) => `${params.prefix}:${i}`).join(', ')}`)
    }
    callback('abort', 404)
  },
})

/**
 * GitHub (the link to the repository): an icon of Lucide that it hides as a deprecated brand icon, so that the bundling
 * of Nuxt UI leaves it out. Registered here under its own name (`i-lucide-github`), the same drawing.
 */
addIcon('lucide:github', {
  width: 24,
  height: 24,
  body: '<g fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="2"><path d="M15 22v-4a4.8 4.8 0 0 0-1-3.5c3 0 6-2 6-5.5c.08-1.25-.27-2.48-1-3.5c.28-1.15.28-2.35 0-3.5c0 0-1 0-3 1.5c-2.64-.5-5.36-.5-8 0C6 2 5 2 5 2c-.3 1.15-.3 2.35 0 3.5A5.4 5.4 0 0 0 4 9c0 3.5 3 5.5 6 5.5c-.39.49-.68 1.05-.85 1.65S8.93 17.38 9 18v4"/><path d="M9 18c-4.51 2-5-2-7-2"/></g>',
})

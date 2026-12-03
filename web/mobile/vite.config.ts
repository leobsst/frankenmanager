/// <reference types="node" />
import { fileURLToPath, URL } from 'node:url'
import { defineConfig } from 'vite'
import vue from '@vitejs/plugin-vue'
import ui from '@nuxt/ui/vite'
import { uiCss, uiIcons, uiTheme } from '../app/src/theme.ts'
// @ts-expect-error Node script without type declarations
import { appVersion } from './scripts/app-version.mjs'

const { version, build } = appVersion()

// OneSignal App ID of the update notifications (src/lib/push.ts), from the environment or .env.local (loaded by
// app-version.mjs). Not a secret: it ships in every app. Empty: no push.
const oneSignalAppId = process.env.ONESIGNAL_APP_ID?.trim() ?? ''
if (oneSignalAppId && !/^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$/i.test(oneSignalAppId)) {
  throw new Error(`Invalid ONESIGNAL_APP_ID ("${oneSignalAppId}"): the App ID of OneSignal is a UUID.`)
}

// Domain of the pairing links the system opens the app with (App Links, Universal Links): the same as
// DASHBOARD_PAIR_HOST of the daemon, and as the Android manifest and the iOS entitlements, built from PAIR_HOST too.
const pairHost = (process.env.PAIR_HOST?.trim() || 'frankenmanager.dev').toLowerCase()
if (!/^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z]{2,63}$/.test(pairHost)) {
  throw new Error(`Invalid PAIR_HOST ("${pairHost}"): a domain name without https://, port or path expected.`)
}

/**
 * Mobile app (Capacitor). The pages, components and store come from web/app (@app alias), shared with the embedded
 * dashboard; this package only adds the instance list, pairing, the native shell (tab bar, splash screen, secure
 * storage) and its own router.
 *
 * Same Nuxt UI settings as the embedded dashboard (mockup colours, bundled Lucide icons): the app makes no network
 * call besides the FrankenManager instances, and OneSignal once the update notifications are set up (src/lib/push.ts).
 */
export default defineConfig({
  plugins: [
    vue(),
    // Bundled Lucide icons, the shared pages and .ts files included: no calls to the Iconify API.
    ui({ ui: uiTheme, icon: uiIcons, ...uiCss }),
  ],
  resolve: {
    alias: { '@app': fileURLToPath(new URL('../app/src', import.meta.url)) },
    dedupe: ['vue', 'vue-router', '@nuxt/ui'],
  },
  // Version shown in the app: the same as the native projects' (scripts/app-version.mjs).
  // vue-i18n (web/app/src/i18n.ts): Composition API only, no devtools in production.
  define: {
    __APP_VERSION__: JSON.stringify(version),
    __APP_BUILD__: JSON.stringify(build),
    __ONESIGNAL_APP_ID__: JSON.stringify(oneSignalAppId),
    __PAIR_HOST__: JSON.stringify(pairHost),
    __VUE_I18N_FULL_INSTALL__: true,
    __VUE_I18N_LEGACY_API__: false,
    __INTLIFY_PROD_DEVTOOLS__: false,
  },
  // Relative paths: the Capacitor WebView serves dist/ from its own origin.
  base: './',
  build: { emptyOutDir: true },
  server: { port: 5174, host: 'localhost' },
})

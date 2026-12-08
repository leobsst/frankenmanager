import '@app/assets/main.css'
import '@app/lib/icons'
import '@app/lib/toastFocus'

import { createApp } from 'vue'
import ui from '@nuxt/ui/vue-plugin'
import { Capacitor } from '@capacitor/core'
import { Device } from '@capacitor/device'
import { i18n, setLanguage, setSystemLanguages } from '@app/i18n'
import { state } from '@app/composables/useFm'
import { setBeforeRequest, setUnauthorizedHandler, setUnreachableHint } from '@app/lib/api'
import App from './App.vue'
import { router } from './router'
import { patchInstance, setInstancePlatform } from '@app/lib/instances'
import { mobilePlatform } from './lib/instances'
import { allowLocalNetwork, localNetworkHint } from './lib/localNetwork'
import { handOffNativeSplash } from './lib/splash'
import { registerDemo } from './demo'
import { appLock, loadAppLock, readInstances } from './lib/appLock'
import { setUpDisplay } from './lib/display'
import { followSystemBars } from './lib/systemBars'
import { setSettingsCard, shell } from '@app/lib/shell'
import { shareText, shareUrl } from './lib/share'
import { setAppIcon } from './lib/appIcon'
import { openLinksInApp } from './lib/externalLinks'
import AppSettings from './components/settings/AppSettings.vue'
import { allowPinchZoom } from '@app/lib/viewport'

allowPinchZoom()

// Android: the safe areas come from Capacitor only (main.css), env() of an older WebView reporting them while
// Capacitor has already moved the page clear of the system bars.
if (Capacitor.getPlatform() === 'android') document.documentElement.classList.add('capacitor-android')
// Android: the icons of the system bars follow the theme of the app.
followSystemBars()

// External links (documentation, S3 objects, sites…): the browser built into the app, not the phone's default one.
openLinksInApp()

// The HTML splash screen is already displayed (index.html): the native one can go.
handOffNativeSplash()

// Demo mode: the `demo:` instance is answered in memory (src/demo), before anything connects.
registerDemo()

// The instance list (shared with the dashboard), stored in Preferences and the Keychain / Keystore.
setInstancePlatform(mobilePlatform)

// Local network: Android 17 needs the user's permission, asked before the first request (iOS asks by itself).
// Refused, the « unreachable » message says where to allow it.
setBeforeRequest(allowLocalNetwork)
setUnreachableHint(localNetworkHint)

// Session rejected by the daemon (revoked, expired, password changed): the instance is marked, DashboardLayout then
// leads to its sign-in, and the list shows it.
setUnauthorizedHandler((inst) => {
  // The tokens are tied to the lock and not read yet: a request without one is not a rejected session.
  if (appLock.tokensPending) return
  void patchInstance(inst.id, { expired: true })
})

/**
 * The phone's language, which the WebView does not always report (iOS gives the app's localizations): the system
 * language of the dashboard follows it. Read before mounting, so the first screen is already in the right language.
 */
async function loadPhoneLanguage() {
  try {
    const { value } = await Device.getLanguageTag()
    setSystemLanguages([value])
    setLanguage(state.prefs.language)
  } catch {
    // Browser without the plugin: navigator.languages stays.
  }
}

// The database admin interfaces (phpMyAdmin, pgAdmin) are meant for a computer: no link to them in the app.
shell.dbAdmin = false

// The app's icon as the logo (header, menu), drawn from assets/icon-only.png (pnpm assets); 128 px for the larger text
// sizes.
shell.logo = 'assets/icons/icon-128.webp'

// Settings › the lock of the app and the update notifications, only where they exist (iPhone, iPad, Android). The WebView ignores downloads: the
// logs export and the S3 object downloads open the share sheet.
if (Capacitor.isNativePlatform()) {
  setSettingsCard(AppSettings)
  shell.saveText = shareText
  shell.saveUrl = shareUrl
  // The icon of a theme on the home screen (themes of web/app: `appIcon`)
  shell.setAppIcon = setAppIcon
}

// Before mounting: the lock (nothing shows before LockScreen) and the interface size (the first screen has it).
// The lock first: it says whether the tokens can be read yet.
void Promise.all([loadAppLock().catch(() => {}).then(() => readInstances()), loadPhoneLanguage(), setUpDisplay()])
  .then(() => createApp(App).use(i18n).use(router).use(ui).mount('#app'))

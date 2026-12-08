<script setup lang="ts">
import { onMounted, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useToast } from '@nuxt/ui/composables'
import { App as CapApp } from '@capacitor/app'
import { Capacitor } from '@capacitor/core'
import ConfirmPassword from '@app/components/auth/ConfirmPassword.vue'
import DownloadCancel from '@app/components/downloads/DownloadCancel.vue'
import LockScreen from './components/app-lock/LockScreen.vue'
import { uiLocale } from '@app/i18n'
import { bindNotifier, state } from '@app/composables/useFm'
import { useApplyPrefs } from '@app/composables/usePrefs'
import ThemeHost from '@app/themes/ThemeHost.vue'
import { hideSplash } from './lib/splash'
import { listenPairingLinks } from './lib/pairing'
import { mountBackSwipe } from './lib/backSwipe'
import { mountSettingsTab } from './lib/nativeTabBar'
import { setUpPush } from './lib/push'

const router = useRouter()

// The splash screen stays until the app is ready: right away for the instance list, after the first read of the
// instance for the dashboard (successful or not). 10 seconds at most, whatever happens.
const route = useRoute()
watch([() => route.matched.length, () => route.meta.dashboard, () => state.loaded], ([matched, dashboard, loaded]) => {
  if (matched && (!dashboard || loaded)) hideSplash()
}, { immediate: true })
setTimeout(hideSplash, 10_000)

// Store notifications (operation progress).
const toast = useToast()
bindNotifier(
  (t) => (t.id && toast.toasts.value.some((x) => x.id === t.id) ? toast.update(t.id, t) : toast.add(t)),
  (id) => toast.remove(id),
)
useApplyPrefs()

/**
 * Reka (under the Nuxt UI toasts) suspends their timer while the toast area has the focus or the window lost it,
 * and resumes it on focusout, pointerleave or window.focus. On iOS these events are missing: the ✕ button removed
 * from the DOM fires no focusout, coming back to the foreground fires no focus. The pause then stayed for good, and
 * no toast disappeared any more. It is lifted after each touch and on return to the foreground.
 */
function resumeToasts() {
  const viewport = document.querySelector<HTMLElement>('ol[data-slot="viewport"]')
  if (!viewport) return
  const active = document.activeElement
  if (active instanceof HTMLElement && viewport.contains(active)) active.blur()
  viewport.dispatchEvent(new PointerEvent('pointerleave'))
  viewport.dispatchEvent(new MouseEvent('mouseleave'))
  window.dispatchEvent(new Event('focus'))
}

onMounted(() => {
  document.addEventListener('touchend', () => setTimeout(resumeToasts, 50), { capture: true, passive: true })
  void CapApp.addListener('appStateChange', ({ isActive }) => { if (isActive) setTimeout(resumeToasts, 50) })
  // Android back button: go back, or quit from the instance list.
  if (Capacitor.getPlatform() === 'android') {
    void CapApp.addListener('backButton', ({ canGoBack }) => {
      if (canGoBack && router.currentRoute.value.path !== '/instances') router.back()
      else void CapApp.exitApp()
    })
  }
  // Pairing links (https://frankenmanager.dev/pair#…) opening the app: system camera, link from another app.
  void listenPairingLinks(router)
  // iOS: swipe from the left edge to go back to the previous page.
  mountBackSwipe(router)
  // Réglages on the instance list: the native bubble of iOS 26 and later (a floating button elsewhere).
  mountSettingsTab(router)
  // Update notifications (OneSignal), started once the app is mounted.
  void setUpPush(router)
})
</script>

<template>
  <!-- Notifications at the top, below the safe area (notch, status bar): the shared theme (web/app/src/theme.ts) offsets them. -->
  <UApp :locale="uiLocale" :toaster="{ position: 'top-center', max: 3 }">
    <ThemeHost />
    <RouterView />
    <ConfirmPassword />
    <DownloadCancel />
    <LockScreen />
  </UApp>
</template>

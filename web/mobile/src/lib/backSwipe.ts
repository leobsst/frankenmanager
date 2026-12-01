import { watch } from 'vue'
import type { Router } from 'vue-router'
import { Capacitor, registerPlugin } from '@capacitor/core'
import { dialogOpen, watchOverlays } from './overlays'

/**
 * Swipe from the left edge to go back to the previous page, on iOS (ios/App/App/BackSwipePlugin.swift; Android has its
 * system back gesture, App.vue). Only from one page of the dashboard to the previous one: never back to the instance
 * list (or to its forms), which the dashboard leaves through its menu; and from the settings of the device back to the
 * list. Off while a modal, the menu or the lock screen
 * is open: the page would change behind it.
 */
const BackSwipe = registerPlugin<{ setEnabled(options: { enabled: boolean }): Promise<void> }>('BackSwipe')

export function mountBackSwipe(router: Router) {
  if (Capacitor.getPlatform() !== 'ios') return
  /** The previous history entry is a dashboard page (vue-router keeps its path in history.state.back). */
  const backToDashboard = () => {
    const back: unknown = window.history.state?.back
    return typeof back === 'string' && !!router.resolve(back).meta.dashboard
  }
  watchOverlays()
  // Read after each navigation: vue-router has already written the history entry when the route changes.
  watch([dialogOpen, () => router.currentRoute.value], ([dialog, route]) => {
    // The settings of the device go back to the list they were opened from.
    const back = route.meta.backToList === true ? typeof window.history.state?.back === 'string' : !!route.meta.dashboard && backToDashboard()
    void BackSwipe.setEnabled({ enabled: !dialog && back }).catch(() => {})
  }, { immediate: true, flush: 'sync' })
}

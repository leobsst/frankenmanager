import { Capacitor, SystemBars, SystemBarsStyle } from '@capacitor/core'

/**
 * Icons of the Android status and navigation bars, which the page lies under (MainActivity: edge to edge): dark on the
 * light theme of the app, light on its dark one, whatever the phone's own appearance. Follows the `dark` class of
 * <html> (theme of Settings, « Système » included).
 */
export function followSystemBars() {
  if (Capacitor.getPlatform() !== 'android') return
  let last: boolean | null = null
  const apply = () => {
    const dark = document.documentElement.classList.contains('dark')
    if (dark === last) return
    last = dark
    void SystemBars.setStyle({ style: dark ? SystemBarsStyle.Dark : SystemBarsStyle.Light }).catch(() => {})
  }
  new MutationObserver(apply).observe(document.documentElement, { attributes: true, attributeFilter: ['class'] })
  apply()
}

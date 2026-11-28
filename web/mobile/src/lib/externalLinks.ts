import { Capacitor } from '@capacitor/core'
import { Browser } from '@capacitor/browser'

/**
 * External links of the app (documentation, S3 objects, sites, phpMyAdmin / pgAdmin, release notes…) open in the
 * browser built into the app (@capacitor/browser: SFSafariViewController on iOS, Custom Tabs on Android), not in the
 * phone's default browser: the user stays in the app and comes back to it by closing the sheet.
 *
 * Every way the shared pages (web/app) open a link goes through here, so a new link needs nothing: `window.open()`
 * and the clicks on an `<a href>` (ULink, menus, sidebar) whose address is an http(s) one of another origin than the
 * app's (capacitor://localhost on iOS, https://localhost on Android). The other links (the app's own pages, mailto:,
 * tel:…) keep their usual behaviour.
 */
export function openLinksInApp() {
  if (!Capacitor.isNativePlatform()) return

  const external = (href: string | URL | undefined | null): string | null => {
    if (!href) return null
    try {
      const url = new URL(String(href), location.href)
      return (url.protocol === 'https:' || url.protocol === 'http:') && url.origin !== location.origin ? url.href : null
    } catch {
      return null
    }
  }

  const nativeOpen = window.open.bind(window)
  const open = (url: string) => {
    // Browser unavailable (plugin missing in an old native build): the system's default browser, as before.
    Browser.open({ url }).catch(() => nativeOpen(url, '_blank'))
  }

  window.open = (href?: string | URL, target?: string, features?: string) => {
    const url = external(href)
    if (!url) return nativeOpen(href, target, features)
    open(url)
    return null
  }

  // Bubbling phase: a link whose own handler already took the click (defaultPrevented) is left alone.
  document.addEventListener('click', (e) => {
    if (e.defaultPrevented || e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return
    const a = (e.target as Element | null)?.closest?.('a[href]') as HTMLAnchorElement | null
    if (!a || a.hasAttribute('download')) return
    const url = external(a.href)
    if (!url) return
    e.preventDefault()
    open(url)
  })
}

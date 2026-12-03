import { Capacitor, registerPlugin } from '@capacitor/core'
import { Browser } from '@capacitor/browser'

/** Safari in a sheet, or full screen (iOS: ios/App/App/InAppBrowserPlugin.swift). */
const InAppBrowser = registerPlugin<{ open(options: { url: string; fullscreen: boolean }): Promise<void> }>('InAppBrowser')

/** GitHub (repository, releases, issues) is read at length: full screen. The other sites open in a sheet. */
const fullscreen = (url: string) => /^(.+\.)?github\.com$/i.test(new URL(url).hostname)

/**
 * External links of the app (documentation, S3 objects, sites, phpMyAdmin / pgAdmin, release notes…) open in the
 * browser built into the app, not in the phone's default browser: the user stays in the app and comes back to it by
 * closing it. On iOS, Safari in a sheet over the app, full screen for GitHub (InAppBrowser); on Android, Custom Tabs
 * (@capacitor/browser).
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

  // Addresses that would run in (or replace) the app's document, which holds the instances' tokens through the
  // native bridge: never opened, whatever the page or instance that asks.
  const protocol = (href: string | URL | undefined | null): string => {
    if (!href) return ''
    try {
      return new URL(String(href), location.href).protocol
    } catch {
      return ''
    }
  }
  const script = (href: string | URL | undefined | null) => ['javascript:', 'vbscript:'].includes(protocol(href))
  const blocked = (href: string | URL | undefined | null) => script(href) || ['data:', 'file:', 'blob:'].includes(protocol(href))

  const nativeOpen = window.open.bind(window)
  const browser = (url: string) => Browser.open({ url }).catch(() => nativeOpen(url, '_blank'))
  const open = (url: string) => {
    // Plugins unavailable (missing in an older native build): the full-screen browser, then the system's default
    // browser, as before.
    if (Capacitor.getPlatform() === 'ios') InAppBrowser.open({ url, fullscreen: fullscreen(url) }).catch(() => browser(url))
    else void browser(url)
  }

  window.open = (href?: string | URL, target?: string, features?: string) => {
    if (blocked(href)) return null
    const url = external(href)
    if (!url) return nativeOpen(href, target, features)
    open(url)
    return null
  }

  // Bubbling phase: a link whose own handler already took the click (defaultPrevented) is left alone.
  document.addEventListener('click', (e) => {
    if (e.defaultPrevented || e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return
    const a = (e.target as Element | null)?.closest?.('a[href]') as HTMLAnchorElement | null
    if (!a) return
    // A file saved by the page itself (download attribute) keeps its blob: or data: address; a script one never runs
    if (a.hasAttribute('download') ? script(a.href) : blocked(a.href)) {
      e.preventDefault()
      return
    }
    if (a.hasAttribute('download')) return
    const url = external(a.href)
    if (!url) return
    e.preventDefault()
    open(url)
  })
}

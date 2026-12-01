import { ref, watch } from 'vue'
import type { Router } from 'vue-router'
import { Capacitor, registerPlugin, type PluginListenerHandle } from '@capacitor/core'
import { language, t } from '@app/i18n'
import { splashDone } from './splash'
import { dialogOpen, watchOverlays } from './overlays'
import { hexColor } from './color'
import { APP_SETTINGS_PATH } from '@app/lib/instances'

/**
 * Native iOS tab bar (ios/App/App/NativeTabBarPlugin.swift): Liquid Glass from iOS 26 on. It replaces BottomNav on
 * iPhone; the HTML bar stays on Android, in the browser, and if the plugin does not answer.
 */
interface NativeTabBarPlugin {
  /** bubble: the single tab as a glass button alone (the instance list); refused before iOS 26. */
  show(options: { items: { id: string; title: string; icon: string; separate?: boolean }[]; selected?: string; bubble?: boolean }): Promise<Insets>
  select(options: { id?: string }): Promise<void>
  setHidden(options: { hidden: boolean }): Promise<void>
  remove(): Promise<void>
  /** Colours as #RRGGBB (empty: the system's), and the look of the page. */
  setAppearance(options: { tint: string; normal: string; theme: 'light' | 'dark' }): Promise<void>
  addListener(event: 'tabSelected', fn: (data: { id: string }) => void): Promise<PluginListenerHandle>
  addListener(event: 'insetsChanged', fn: (data: Insets) => void): Promise<PluginListenerHandle>
}
/** What the bar covers of the page, in screen points: its bottom, or a side when iOS stands it upright (iOS 27). */
interface Insets {
  height: number
  left: number
  right: number
}
const NativeTabBar = registerPlugin<NativeTabBarPlugin>('NativeTabBar')

/**
 * The BottomNav tabs, with the SF Symbols closest to their Lucide icons; the id is the route. Settings stands apart
 * from the pages of the instance (iOS 26: its own glass button at the end of the bar).
 */
interface Tab { id: string; labelKey: string; icon: string; separate?: boolean }
const TABS: Tab[] = [
  { id: '/', labelKey: 'tabs.overview', icon: 'square.grid.2x2' },
  { id: '/projets', labelKey: 'tabs.projects', icon: 'globe' },
  { id: '/conteneurs', labelKey: 'tabs.services', icon: 'shippingbox' },
  { id: '/parametres', labelKey: 'tabs.settings', icon: 'slider.horizontal.3', separate: true },
]
/** The bar of the instance list (mountSettingsTab): Réglages alone, the settings of the device, in its own bubble. */
const SETTINGS_TABS: Tab[] = [{ id: APP_SETTINGS_PATH, labelKey: 'tabs.settings', icon: 'slider.horizontal.3', separate: true }]

/** The tabs with their titles in the active language. */
const items = (tabs: Tab[]) => tabs.map(({ id, labelKey, icon, separate }) => ({ id, title: t(labelKey), icon, ...(separate ? { separate } : {}) }))

/** The native bar is displayed: BottomNav hides and the content leaves its height free at the bottom. */
export const nativeTabs = ref(false)
/** The bar of the instance list is displayed (iOS 26 and later): the list shows no floating settings button. */
export const settingsTab = ref(false)
/**
 * Last mount that showed the bar: a mount removes it only while it is its own. The list's bar, shown late (after the
 * splash screen), must not remove the dashboard's which reused it.
 */
let owner = 0

/** Colour of a CSS variable of the page, as it shows it now (light or dark), as #RRGGBB; null when unreadable. */
function cssColor(variable: string): string | null {
  const probe = document.createElement('span')
  probe.style.cssText = `display:none;color:var(${variable})`
  document.body.append(probe)
  const value = getComputedStyle(probe).color
  probe.remove()
  return hexColor(value)?.slice(0, 7) ?? null
}

/**
 * Gives the bar the colours of the BottomNav it replaces: the active tab in `--ui-primary`, the others in
 * `--ui-text-muted`, and the light or dark look of the page. Read from the page itself, so they follow every change of
 * `<html>` (its `dark` class, its colour variables); returns the function that stops following.
 */
function followAppearance(): () => void {
  let last = ''
  const apply = () => {
    const appearance = {
      tint: cssColor('--ui-primary') ?? '',
      normal: cssColor('--ui-text-muted') ?? '',
      theme: document.documentElement.classList.contains('dark') ? 'dark' as const : 'light' as const,
    }
    const key = JSON.stringify(appearance)
    if (key === last) return
    last = key
    void NativeTabBar.setAppearance(appearance).catch(() => {})
  }
  const observer = new MutationObserver(apply)
  observer.observe(document.documentElement, { attributes: true, attributeFilter: ['class', 'style'] })
  apply()
  return () => observer.disconnect()
}

const INSET_VARS = ['--native-tabbar-height', '--native-tabbar-left', '--native-tabbar-right']
/**
 * The space the bar covers, as CSS variables the layout leaves free: --native-tabbar-height at the bottom (home indicator
 * included), --native-tabbar-left / --native-tabbar-right when iOS stands the bar upright against a side (iOS 27, the
 * folded iPhone Duo). Screen points, divided by the interface zoom (main.css) to stay the same on screen.
 */
function setInsets({ height, left, right }: Insets) {
  const root = document.documentElement.style
  ;[height, left, right].forEach((value, i) => root.setProperty(INSET_VARS[i]!, `calc(${value}px / var(--fm-zoom, 1))`))
}

/**
 * Shows the native bar and links it to the router; returns the function that removes it. `list`: the bar of the
 * instance list (mountSettingsTab), on iOS 26 and later only.
 */
export async function mountNativeTabBar(router: Router, list = false): Promise<() => void> {
  const tabs = list ? SETTINGS_TABS : TABS
  const shown = list ? settingsTab : nativeTabs
  // iPhone only, whatever its width: the plugin refuses the iPad (sidebar). The width once decided it, at the opening
  // of the dashboard: an iPhone Duo opened unfolded (wider) never had the bar, even folded afterwards.
  if (Capacitor.getPlatform() !== 'ios') return () => {}
  // The bar is a native view above the page: it would cover the splash screen.
  await splashDone
  const current = () => (tabs.some((t) => t.id === router.currentRoute.value.path) ? router.currentRoute.value.path : undefined)
  const me = ++owner
  let insets: Insets
  try {
    insets = await NativeTabBar.show({ items: items(tabs), selected: current(), ...(list ? { bubble: true } : {}) })
  } catch {
    return () => {}
  }
  shown.value = true
  setInsets(insets)
  // Folded, unfolded or rotated (iPhone Duo): the bar may move from the bottom to a side, and back.
  const moved = await NativeTabBar.addListener('insetsChanged', setInsets)

  // Colours of the bar: those the page shows, read after each change of the theme, of the colours (the Settings
  // preview included) or of the system appearance (theme « Système »).
  const stopAppearance = followAppearance()

  // Only its own tabs: the other bar's listener may still be there while one replaces the other.
  const tap = await NativeTabBar.addListener('tabSelected', ({ id }) => {
    if (owner === me && tabs.some((t) => t.id === id) && router.currentRoute.value.path !== id) void router.push(id)
  })
  const stopRoute = watch(() => router.currentRoute.value.path, () => { void NativeTabBar.select({ id: current() }) })

  // The native bar lies above the whole page: it is hidden while a modal, a slideover or the menu is open, otherwise
  // it would cover its bottom.
  const stopOverlays = watchOverlays()
  let hidden = false
  const sync = () => {
    if (owner === me && dialogOpen.value !== hidden) { hidden = dialogOpen.value; void NativeTabBar.setHidden({ hidden }) }
  }
  // Synchronous: the call leaves as soon as the overlay is in the DOM, while it starts its enter animation.
  const stopHidden = watch(dialogOpen, sync, { immediate: true, flush: 'sync' })

  // Language changed (Settings): the bar is shown again with the new titles. show() reuses the bar and makes it
  // visible, so the hidden state is synced again afterwards.
  const stopLanguage = watch(language, () => {
    if (owner !== me) return
    void NativeTabBar.show({ items: items(tabs), selected: current(), ...(list ? { bubble: true } : {}) }).then(() => { hidden = false; sync() }, () => {})
  })

  return () => {
    stopHidden()
    stopOverlays()
    stopLanguage()
    stopRoute()
    stopAppearance()
    void tap.remove()
    void moved.remove()
    shown.value = false
    if (owner !== me) return
    void NativeTabBar.remove()
    for (const name of INSET_VARS) document.documentElement.style.removeProperty(name)
  }
}

/**
 * Réglages on the instance list (iOS 26 and later): a native glass bubble alone, where the tab set apart sits in the
 * dashboard; not on the settings page it opens, like the floating button of the other platforms. Elsewhere (Android, iPad, before iOS 26) the list shows a
 * floating button instead (platform.settingsButton). After the render: leaving the dashboard, its bar is removed
 * first (DashboardLayout), then this one shown.
 */
export function mountSettingsTab(router: Router) {
  if (Capacitor.getPlatform() !== 'ios') return
  // The list only: on the settings page itself, the way back is its header (and the back swipe).
  const onList = () => router.currentRoute.value.name === 'instances'
  let unmount: (() => void) | null = null
  let mounting = false
  watch(onList, (on) => {
    if (on && !unmount && !mounting) {
      mounting = true
      void mountNativeTabBar(router, true).then((fn) => {
        mounting = false
        if (onList()) unmount = fn
        else fn()
      })
    } else if (!on && unmount) {
      unmount()
      unmount = null
    }
  }, { immediate: true, flush: 'post' })
}

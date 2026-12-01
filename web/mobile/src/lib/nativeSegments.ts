import { markRaw, ref, watch } from 'vue'
import { Capacitor, registerPlugin, type PluginListenerHandle } from '@capacitor/core'
import { state } from '@app/composables/useFm'
import { shell, type PageTab } from '@app/lib/shell'
import { backdropColor, segmentsCover, watchOverlays, type Cover } from './overlays'

/**
 * Native page tabs on iOS (ios/App/App/NativeSegmentsPlugin.swift): a UISegmentedControl in a bar pinned below the
 * header, the content scrolling under it. The pages show them through PageTabs (web/app), on a phone; elsewhere, and
 * if the plugin does not answer, PageTabs draws them in HTML.
 */
interface NativeSegmentsPlugin {
  show(options: { items: { id: string; title: string }[]; selected: string; top: number; hidden: boolean; dim: string }): Promise<{ height: number }>
  hide(): Promise<void>
  setHidden(options: { hidden: boolean }): Promise<void>
  /** Darkens the bar with `color` (#RRGGBBAA, the backdrop of a modal), or lights it up again (empty). */
  setDimmed(options: { color: string }): Promise<void>
  setAppearance(options: { theme: 'light' | 'dark' | 'system' }): Promise<void>
  addListener(event: 'segmentSelected', fn: (data: { id: string }) => void): Promise<PluginListenerHandle>
}
const NativeSegments = registerPlugin<NativeSegmentsPlugin>('NativeSegments')

/** The native tabs are displayed: the content leaves their height free at the top (--native-segments-height). */
export const nativeSegments = ref(false)

/**
 * Height of the bar, in screen points (NativeSegmentsPlugin.swift, its answer to show() afterwards): the content leaves
 * it free as soon as a page asks for its tabs, not once the plugin answers, otherwise the page first shows behind the
 * bar, then moves down.
 */
let barHeight = 48
/** The content leaves `height` screen points free at the top (divided by the interface zoom, main.css). */
function reserve(height: number | null) {
  const root = document.documentElement.style
  if (height === null) root.removeProperty('--native-segments-height')
  else root.setProperty('--native-segments-height', `calc(${height}px / var(--fm-zoom, 1))`)
  nativeSegments.value = height !== null
}

let hold: (on: boolean) => void = () => {}
/**
 * Keeps the room of the bar free while no page shows tabs (the skeleton of a page that has some, until its data
 * arrives): the page then appears at its place, instead of moving down under its tabs.
 */
export function holdSegmentsSpace(on: boolean) {
  hold(on)
}

/** Offset of the bar below the top safe area, in screen points: the header (its height and its border), zoomed. */
function headerOffset() {
  const root = document.documentElement
  const header = parseFloat(getComputedStyle(root).getPropertyValue('--ui-header-height')) || 64
  const zoom = parseFloat(root.style.getPropertyValue('--fm-zoom')) || 1
  return (header + 1) * zoom
}

/** Gives the pages the native tabs (iOS); returns the function that takes them back. */
export async function mountNativeSegments(): Promise<() => void> {
  if (Capacitor.getPlatform() !== 'ios') return () => {}
  /** Page whose tabs are shown. */
  let current: { owner: object; onSelect: (value: string) => void } | null = null
  let tap: PluginListenerHandle
  try {
    tap = await NativeSegments.addListener('segmentSelected', ({ id }) => current?.onSelect(id))
  } catch {
    return () => {}
  }

  // Hidden when a toast, the menu or a modal reaches it, darkened under the backdrop of a modal that leaves it free
  // (overlays.ts). Plain variables: show() is called from a watchEffect of the page, which must not depend on them.
  // Synchronous: the call leaves as soon as the overlay is in the DOM, while it starts its enter animation.
  let cover: Cover = 'none'
  const dim = () => (cover === 'dim' ? backdropColor.value : '')
  const stopOverlays = watchOverlays()
  const stopCover = watch(segmentsCover, (next) => {
    cover = next
    if (!current) return
    // The calls reach the plugin in order: hidden before it lights up again, darkened before it reappears, never
    // shown in between.
    const hide = () => void NativeSegments.setHidden({ hidden: next === 'hide' }).catch(() => {})
    const darken = () => void NativeSegments.setDimmed({ color: dim() }).catch(() => {})
    if (next === 'hide') { hide(); darken() } else { darken(); hide() }
  }, { immediate: true, flush: 'sync' })
  let held = false
  hold = (on) => {
    held = on
    if (!current) reserve(on ? barHeight : null)
  }
  const stopAppearance = watch(() => state.prefs.theme, (theme) => { void NativeSegments.setAppearance({ theme }).catch(() => {}) }, { immediate: true })

  shell.pageTabs = markRaw({
    show(owner: object, items: PageTab[], selected: string, onSelect: (value: string) => void) {
      current = { owner, onSelect }
      const options = { items: items.map((i) => ({ id: i.value, title: i.label })), selected, top: headerOffset(), hidden: cover === 'hide', dim: dim() }
      // Called while the page sets up, before it is drawn: its content starts below the bar.
      reserve(barHeight)
      void NativeSegments.show(options).then(({ height }) => {
        barHeight = height
        if (current?.owner === owner) reserve(height)
      }, () => {
        // Native build without the plugin: the pages draw their tabs in HTML.
        if (current?.owner === owner) reserve(null)
        shell.pageTabs = null
      })
    },
    hide(owner: object) {
      if (current?.owner !== owner) return
      current = null
      reserve(held ? barHeight : null)
      void NativeSegments.hide().catch(() => {})
    },
  })

  return () => {
    hold = () => {}
    shell.pageTabs = null
    current = null
    reserve(null)
    stopCover()
    stopAppearance()
    stopOverlays()
    void tap.remove()
    void NativeSegments.hide().catch(() => {})
  }
}

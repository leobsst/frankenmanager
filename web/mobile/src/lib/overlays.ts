import { ref } from 'vue'
import { hexColor } from './color'

/**
 * Native views laid over the web view (tab bar, page tabs) stay above everything the page opens, its darkened
 * backdrop included: they follow what the page lays over its content.
 *
 * - The tab bar hides while a modal, a slideover or the menu (dialog role in Nuxt UI) is in the page.
 * - The page tabs only hide when something reaches them: a toast (top of the screen), the side menu, a full-screen or
 *   tall modal. Under a modal that leaves them free, they stay and darken like the rest of the page, with the colour
 *   of its backdrop.
 */
export const dialogOpen = ref(false)

/** What covers the page tabs: nothing, the backdrop of a modal (they are darkened), or an element reaching them. */
export type Cover = 'none' | 'dim' | 'hide'
export const segmentsCover = ref<Cover>('none')
/** Colour of the backdrop (#RRGGBBAA) while segmentsCover is 'dim'. */
export const backdropColor = ref('')

/** Where the native page tabs lie, marked by DashboardLayout. */
const SEGMENTS_AREA = '[data-native-segments-area]'

/** `el` reaches `area`: its box, or that of its end of animation, overlaps it. */
function reaches(el: Element, area: DOMRect): boolean {
  // Sliding panel (slideover, side menu): still off screen at the start of its animation.
  if (el.getAnimations().some((a) => a instanceof CSSAnimation && a.animationName.startsWith('slide-'))) return true
  const r = el.getBoundingClientRect()
  if (!r.width || !r.height) return false
  // Margin: a modal grows from 95 % of its size (scale-in), and its shadow goes beyond its box.
  const m = Math.max(r.width, r.height) * 0.03 + 8
  return r.top - m < area.bottom && r.bottom + m > area.top && r.left - m < area.right && r.right + m > area.left
}

function cover(dialogs: Element[]): Cover {
  // Toasts: at the top of the screen, over the header and the page tabs. Reka puts their role="alert" on a hidden
  // live region that only stays while it is read out: the items of the toaster are counted instead.
  if (document.querySelector('ol[data-slot="viewport"] > li')) return 'hide'
  if (!dialogs.length) return 'none'
  const area = document.querySelector(SEGMENTS_AREA)?.getBoundingClientRect()
  if (!area || dialogs.some((d) => reaches(d, area))) return 'hide'
  // Backdrop closing (fade-out): the page tabs light up again with it.
  const backdrop = document.querySelector('[data-slot="overlay"][data-state="open"]')
  if (!backdrop) return 'none'
  const color = hexColor(getComputedStyle(backdrop).backgroundColor)
  if (!color) return 'hide'
  backdropColor.value = color
  return 'dim'
}

const sync = () => {
  const dialogs = [...document.querySelectorAll('[role="dialog"], [role="alertdialog"]')]
  dialogOpen.value = dialogs.length > 0
  segmentsCover.value = cover(dialogs)
}

/** A scrollable modal scrolls in its backdrop: its box moves without any change of the DOM. */
let frame = 0
const onScroll = () => {
  if (!dialogOpen.value || frame) return
  frame = requestAnimationFrame(() => { frame = 0; sync() })
}

let observer: MutationObserver | undefined
let users = 0

/** Starts following the overlays (once for all the native views); returns the function that stops it. */
export function watchOverlays(): () => void {
  if (!users++) {
    observer = new MutationObserver(sync)
    observer.observe(document.body, { childList: true, subtree: true, attributes: true, attributeFilter: ['role', 'data-state'] })
    document.addEventListener('scroll', onScroll, { capture: true, passive: true })
    sync()
  }
  return () => {
    if (--users) return
    observer?.disconnect()
    observer = undefined
    document.removeEventListener('scroll', onScroll, { capture: true })
  }
}

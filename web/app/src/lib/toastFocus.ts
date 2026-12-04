/**
 * Keeps the toasts running when the window loses the focus.
 *
 * The toasts of Nuxt UI (Reka UI) pause their countdown when the window is blurred and start it again when it gets the
 * focus back, so a toast stayed on screen, frozen, while another window was in front. They are not paused by the
 * pointer (hover) or the keyboard (focus inside the viewport), which keep working. The blur and focus events of the
 * window are stopped before Reka UI's listeners see them (capture phase, added first, at startup): events of elements
 * (a field losing the focus) are left alone.
 *
 * A page the browser hides (another tab, a minimised window, an app in the background) stops its animation frames, and
 * the countdown with them: that is up to the system.
 */
// Only the events of the system: the mobile app dispatches a `focus` of its own to lift a pause left by a touch (App.vue).
const stopWindowEvent = (e: Event) => { if (e.target === window && e.isTrusted) e.stopImmediatePropagation() }
window.addEventListener('blur', stopWindowEvent, true)
window.addEventListener('focus', stopWindowEvent, true)
export {}

import { computed, ref } from 'vue'

/** A reopening this soon after a close comes from the same tap. */
const REOPEN_GUARD_MS = 400

/**
 * Open state of a popover toggled by its own button, for its `v-model:open`. In the mobile app (touch), a tap on the
 * button of an open popover could close it and open it again at once: the dismissal and the toggle of the same tap
 * each changed the state. A reopening right after a close is ignored, so the tap closes it, whatever event comes first.
 */
export function usePopoverOpen(initial = false) {
  const open = ref(initial)
  let closedAt = 0
  return computed({
    get: () => open.value,
    set: (v: boolean) => {
      if (v === open.value) return
      if (v && performance.now() - closedAt < REOPEN_GUARD_MS) return
      if (!v) closedAt = performance.now()
      open.value = v
    },
  })
}

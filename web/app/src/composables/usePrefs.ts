import { computed, ref, watchEffect } from 'vue'
import { useRoute } from 'vue-router'
import { useColorMode } from '@vueuse/core'
import { DEFAULT_PREFS, state, TEXT_SCALES, type Prefs, type TextSize } from './useFm'
import { setLanguage } from '../i18n'
import { shell } from '../lib/shell'
import { setThemeChoice, themedColors } from '../themes/engine'

/** Preferences being edited (previewed live on the Settings page). */
export const draftPrefs = ref<Prefs>({ ...state.prefs })

/** Applies theme, colors, animations and language (with `<html lang>`) from the active preferences. */
export function useApplyPrefs() {
  const route = useRoute()
  const mode = useColorMode()
  const effective = computed(() => (route.name === 'settings' ? draftPrefs.value : state.prefs))

  watchEffect(() => {
    const p = effective.value
    mode.value = p.theme === 'system' ? 'auto' : p.theme
    const root = document.documentElement
    // The theme (themes/): its colours for the colour mode in use, over the default ones (the owner's own only when the theme
    // came on its own)
    setThemeChoice(p.appTheme)
    const colors = themedColors({ primary: p.primary, accent: p.accent }, { primary: DEFAULT_PREFS.primary, accent: DEFAULT_PREFS.accent })
    root.style.setProperty('--fm-primary', colors.primary)
    root.style.setProperty('--fm-accent', colors.accent)
    if (colors.tint) root.style.setProperty('--fm-tint', colors.tint)
    else root.style.removeProperty('--fm-tint')
    root.classList.toggle('reduce-motion', p.reduceMotion)
    setLanguage(p.language)
    // CSS zoom of the whole page (main.css).
    root.style.setProperty('--fm-zoom', String(textScale(p.textSize)))
  })
}

/** Interface scale of a text size; `auto`: the one of the device (shell.autoScale). */
export function textScale(size: TextSize) {
  return size === 'auto' ? shell.autoScale : TEXT_SCALES[size] ?? 1
}

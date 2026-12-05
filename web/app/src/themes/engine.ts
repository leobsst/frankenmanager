import { computed, ref, watchEffect } from 'vue'
import { i18n, language } from '../i18n'
import { actions, state } from '../composables/useFm'
import { shell } from '../lib/shell'
import { loadCustomThemes, MAX_CUSTOM_THEMES, saveCustomThemes } from './custom'
import { THEMES } from './registry'
import type { LogoName, ModeValue, Theme, ThemePalette } from './types'

/**
 * Themes: which ones the settings offer, which one is on, and what it changes (colours, logos, the `data-app-theme`
 * attribute of <html> that its CSS hangs on, decorations, the icon of the application). Nothing here knows a theme by
 * name: the built-in ones come from registry.ts, the owner's from custom.ts.
 *
 * The choice (`Prefs.theme`) is `auto` (the theme of the moment, if any), `none` (the default look) or a theme id.
 */

// The names and descriptions of the built-in themes are translations of the dashboard (themes.items.<id>.*).
for (const theme of THEMES) {
  if (!theme.messages) continue
  for (const lang of ['fr', 'en'] as const) {
    i18n.global.mergeLocaleMessage(lang, { themes: { items: { [theme.id]: theme.messages[lang] } } })
  }
}

/** Today, on this device, read again when the app comes back to the screen and every half hour. */
const today = ref(new Date())
const refreshToday = () => { today.value = new Date() }

/** The colour mode in use (the `dark` class of <html>, set by the colour mode of the interface). */
const dark = ref(false)
if (typeof document !== 'undefined') {
  document.addEventListener('visibilitychange', () => { if (!document.hidden) refreshToday() })
  setInterval(refreshToday, 30 * 60 * 1000)
  const root = document.documentElement
  const readMode = () => { dark.value = root.classList.contains('dark') }
  readMode()
  new MutationObserver(readMode).observe(root, { attributes: true, attributeFilter: ['class'] })
}

const dayOf = (month: number, day: number) => month * 100 + day
const parseDay = (mmdd: string) => {
  const m = /^(\d{2})-(\d{2})$/.exec(mmdd)
  return m ? dayOf(Number(m[1]), Number(m[2])) : null
}

/** The theme is offered on this date (no availability: always). */
export function isAvailable(theme: Theme, date: Date): boolean {
  const range = theme.availability
  if (!range) return true
  const from = parseDay(range.from)
  const to = parseDay(range.to)
  if (from === null || to === null) return true
  const now = dayOf(date.getMonth() + 1, date.getDate())
  return from <= to ? now >= from && now <= to : now >= from || now <= to
}

// ---------- The themes ----------
const custom = ref<Theme[]>(typeof localStorage === 'undefined' ? [] : loadCustomThemes())
export const customThemes = computed(() => custom.value)

/** The themes the settings offer today: the built-in ones in their dates, and the owner's. */
export const availableThemes = computed(() => [...THEMES, ...custom.value].filter((t) => isAvailable(t, today.value)))

/** Adds (or replaces) an imported theme; throws when there are too many. */
export function addCustomTheme(theme: Theme): Theme {
  const others = custom.value.filter((t) => t.id !== theme.id)
  if (others.length >= MAX_CUSTOM_THEMES) throw new Error('tooMany')
  custom.value = [...others, theme]
  saveCustomThemes(custom.value)
  return theme
}
export function removeCustomTheme(id: string) {
  custom.value = custom.value.filter((t) => t.id !== id)
  saveCustomThemes(custom.value)
}

/** The colours of a theme in each colour mode, for the preview in the settings. */
export function themePalettes(theme: Theme): { light: ThemePalette; dark: ThemePalette } | null {
  const p = theme.palette
  if (!p) return null
  return 'light' in p && 'dark' in p ? { light: p.light, dark: p.dark } : { light: p as ThemePalette, dark: p as ThemePalette }
}

/** Name and description of a theme in the language of the dashboard. */
export function themeName(theme: Theme): string {
  return theme.label ?? theme.messages?.[language.value]?.name ?? theme.id
}
export function themeDescription(theme: Theme): string {
  return theme.messages?.[language.value]?.description ?? ''
}

// ---------- The choice ----------
// What is previewed in the settings, as saved before the preferences are applied
const choice = ref(state.prefs.appTheme || 'auto')
export const setThemeChoice = (id: string | undefined) => { choice.value = id || 'auto' }

/** A choice that is a theme (not Automatic, not "no theme"). */
const isPick = (id: string) => id !== 'auto' && id !== 'none'

/**
 * The theme a choice stands for, and whether it came on its own (`auto`) rather than being picked. A theme picked by hand
 * that is no longer offered (out of its dates, or removed) counts as Automatic.
 */
function resolve(id: string): { theme: Theme; automatic: boolean } | null {
  if (id === 'none') return null
  const theme = isPick(id) ? availableThemes.value.find((t) => t.id === id) : undefined
  if (theme) return { theme, automatic: false }
  const current = THEMES.find((t) => t.availability && isAvailable(t, today.value))
  return current ? { theme: current, automatic: true } : null
}

/** The theme that is on (previewed in the settings before it is saved). */
export const activeTheme = computed(() => resolve(choice.value))

// A theme picked by hand that is no longer offered goes back to Automatic in the saved preferences too: the settings and the
// device do not keep a theme that is out of date (it is checked again whenever the date or the preferences change).
if (typeof document !== 'undefined') {
  watchEffect(() => {
    const saved = state.prefs.appTheme
    if (saved && isPick(saved) && !availableThemes.value.some((t) => t.id === saved)) actions.savePrefs({ ...state.prefs, appTheme: 'auto' })
  })
}

// The attribute the CSS of the theme hangs on: `html[data-app-theme='<id>']`.
if (typeof document !== 'undefined') {
  watchEffect(() => {
    const root = document.documentElement
    if (activeTheme.value) root.dataset.appTheme = activeTheme.value.theme.id
    else delete root.dataset.appTheme
  })
}

const forMode = <T>(value: ModeValue<T> | undefined): T | undefined =>
  value !== null && typeof value === 'object' && 'light' in value && 'dark' in value
    ? (dark.value ? (value as { dark: T }).dark : (value as { light: T }).light)
    : (value as T | undefined)

/** The logo of the active theme that has one (for the colour mode in use), otherwise `fallback`. Reactive. */
export function themedLogo<T extends string | null | undefined>(name: LogoName, fallback: T): string | T {
  return forMode(activeTheme.value?.theme.logos?.[name]) ?? fallback
}

/** The theme's colour, unless the owner chose another one than the standard one. */
const overDefault = (value: string, chosen: string, standard: string) => (chosen.toLowerCase() === standard.toLowerCase() ? value : chosen)

/**
 * The colours of the interface: those of the active theme for the colour mode in use. A theme that came on its own
 * (`auto`) leaves the colours the owner chose in the settings; one they picked replaces them. `tint` null: it follows the
 * primary colour.
 */
export function themedColors(chosen: { primary: string; accent: string }, defaults: { primary: string; accent: string }) {
  const active = activeTheme.value
  const palette: ThemePalette = forMode(active?.theme.palette) ?? {}
  const pick = (key: 'primary' | 'accent') => {
    const value = palette[key]
    if (!value) return chosen[key]
    return active?.automatic ? overDefault(value, chosen[key], defaults[key]) : value
  }
  return { primary: pick('primary'), accent: pick('accent'), tint: palette.tint ?? null }
}

// ---------- The icon of the application ----------
// The mobile app registers `shell.setAppIcon` (the icon of the home screen, native): asked again only when it changes, and
// for the saved choice only, not for what is previewed in the settings (the system tells the owner each time the icon changes).
let appliedIcon: string | null | undefined
const savedTheme = computed(() => resolve(state.prefs.appTheme || 'auto'))
watchEffect(() => {
  const icon = savedTheme.value?.theme.appIcon ?? null
  if (appliedIcon === icon || !shell.setAppIcon) return
  appliedIcon = icon
  void shell.setAppIcon(icon)
})

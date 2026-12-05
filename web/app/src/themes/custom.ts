import type { ModeValue, Theme, ThemePalette } from './types'

/**
 * Themes imported by the owner: a JSON file of colours, kept on this device. Colours only, checked one by one (`#RRGGBB`):
 * an imported theme never carries CSS or code.
 *
 *   { "name": "Platform team",
 *     "palette": { "light": { "primary": "#0B7285", "accent": "#F59F00" }, "dark": { "primary": "#3BC9DB" } } }
 *
 * `palette` may also hold the colours directly, for both colour modes: { "primary": "#0B7285" }.
 */
const KEY = 'fm-custom-themes'
export const MAX_CUSTOM_THEMES = 12
const HEX = /^#[0-9a-fA-F]{6}$/
const COLORS = ['primary', 'accent', 'tint'] as const

/** Why a file is refused; `key` is a translation key of `themes.errors.*`, `detail` fills it in. */
export class ThemeFileError extends Error {
  constructor(readonly key: string, readonly detail?: string) {
    super(key)
  }
}

function readPalette(value: unknown): ThemePalette {
  if (!value || typeof value !== 'object' || Array.isArray(value)) throw new ThemeFileError('palette')
  const palette: ThemePalette = {}
  for (const [key, color] of Object.entries(value)) {
    if (!(COLORS as readonly string[]).includes(key)) throw new ThemeFileError('unknownColor', key)
    if (typeof color !== 'string' || !HEX.test(color)) throw new ThemeFileError('invalidColor', `${key}: ${String(color)}`)
    palette[key as keyof ThemePalette] = color.toLowerCase()
  }
  if (!Object.keys(palette).length) throw new ThemeFileError('noColor')
  return palette
}

/** The theme described by the text of an imported file; throws a ThemeFileError. */
export function parseTheme(text: string): Theme {
  let data: unknown
  try {
    data = JSON.parse(text)
  } catch {
    throw new ThemeFileError('json')
  }
  if (!data || typeof data !== 'object' || Array.isArray(data)) throw new ThemeFileError('json')
  const { name, palette } = data as { name?: unknown; palette?: unknown }
  if (typeof name !== 'string' || !name.trim()) throw new ThemeFileError('name')
  const label = name.trim().slice(0, 40)
  if (!palette || typeof palette !== 'object' || Array.isArray(palette)) throw new ThemeFileError('palette')
  const modes = palette as Record<string, unknown>
  const value: ModeValue<ThemePalette> = 'light' in modes || 'dark' in modes
    ? { light: readPalette(modes.light ?? modes.dark), dark: readPalette(modes.dark ?? modes.light) }
    : readPalette(palette)
  // The same name replaces the theme of that name
  const slug = label.toLowerCase().normalize('NFD').replace(/[\u0300-\u036f]/g, '').replace(/[^a-z0-9]+/g, '-').replace(/^-|-$/g, '') || 'theme'
  return { id: `custom-${slug}`, label, palette: value, custom: true }
}

export function loadCustomThemes(): Theme[] {
  try {
    const saved = JSON.parse(localStorage.getItem(KEY) ?? '[]') as { label: string; palette: ModeValue<ThemePalette> }[]
    return saved
      .map((t) => {
        try {
          return parseTheme(JSON.stringify({ name: t.label, palette: t.palette }))
        } catch {
          return null
        }
      })
      .filter((t): t is Theme => !!t)
      .slice(0, MAX_CUSTOM_THEMES)
  } catch {
    return []
  }
}

export function saveCustomThemes(themes: Theme[]) {
  try {
    localStorage.setItem(KEY, JSON.stringify(themes.map(({ label, palette }) => ({ label, palette }))))
  } catch {
    // Storage unavailable: the themes last until the page is reloaded.
  }
}

/** The file offered as a model to write one. */
export const THEME_TEMPLATE = JSON.stringify({
  name: 'My team',
  palette: {
    light: { primary: '#0b7285', accent: '#f59f00' },
    dark: { primary: '#3bc9db', accent: '#ffd43b' },
  },
}, null, 2) + '\n'

import type { Component } from 'vue'

/** The logos a theme can replace: the CLI (top of the sidebar), the servers (instance list) and the application. */
export type LogoName = 'cli' | 'servers' | 'app'

/** A value for both colour modes, or one value for each. */
export type ModeValue<T> = T | { light: T; dark: T }

/** Colours of the interface, as `#RRGGBB`. What is not given stays the default one. */
export interface ThemePalette {
  /** Buttons, links, navigation. */
  primary?: string
  /** Charts and highlights. */
  accent?: string
  /** Tints the greys of the interface (surfaces, borders, text): by default the primary colour. */
  tint?: string
}

/**
 * A theme: colours, logos, decorations and CSS that dress the dashboard and the mobile app, chosen in the settings.
 * The built-in ones have a folder each (themes/<id>/) and are listed in themes/registry.ts (see themes/README.md); the
 * ones the owner imports are colours only (themes/custom.ts).
 */
export interface Theme {
  /** Stable identifier (kept in the preferences): also the folder name of a built-in theme. */
  id: string
  /** Name and description shown in the settings, in each language of the dashboard (built-in themes). */
  messages?: Record<'fr' | 'en', { name: string; description: string }>
  /** Name, for a theme imported by the owner (no translation). */
  label?: string
  /** Icon of the settings (`i-lucide-…`, written in full). */
  icon?: string
  /**
   * When the theme comes on its own, from and to included, as `MM-DD` in the device's local time: in "Automatic" it is the
   * theme of the moment, and out of those dates it is no longer offered. A range that ends before it starts spans the new
   * year (`12-15` to `01-05`). Null or absent: always offered, never on its own.
   */
  availability?: { from: string; to: string } | null
  /** Colours, for both colour modes or one each. */
  palette?: ModeValue<ThemePalette>
  /** Image addresses (imported in the theme) replacing the logos of the same name, for both colour modes or one each. */
  logos?: Partial<Record<LogoName, ModeValue<string>>>
  /** Drawn over the whole application (confetti, a garland…): must let every click through. */
  decorations?: Component
  /**
   * Drawn at the end of the content of the dashboard pages (a drift of snow that fell, a signature…), in the page flow: it
   * scrolls with the content. `except`: route names of the pages that do without (the settings).
   */
  pageEnd?: { component: Component; except?: string[] }
  /** The icon of the application on the home screen of the device while the theme is on (mobile app: a native icon of that name). */
  appIcon?: string
  /** Imported by the owner. */
  custom?: boolean
}

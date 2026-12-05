import type { Theme } from './types'
import christmas from './christmas'

/**
 * The built-in themes of the application, the only place that lists them: to add one, import it and add it here; to
 * remove one, delete its line and its folder (themes/README.md). The themes the owner imports are not here (custom.ts).
 */
export const THEMES: Theme[] = [christmas]

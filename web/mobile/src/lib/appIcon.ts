import { Capacitor, registerPlugin } from '@capacitor/core'

/**
 * The icon of the application on the home screen of the device, for a theme that has one (`appIcon`, web/app/src/themes/):
 * the alternate icons of the app, native (ios/App/App/AppIconPlugin.swift: the asset catalog; android/…/AppIconPlugin.java:
 * the launcher aliases of the manifest). The name is the one of the theme's `appIcon`; none: the usual icon.
 */
interface AppIconPlugin {
  /** The icon in use: absent for the usual one. */
  get(): Promise<{ name?: string }>
  set(options: { name?: string }): Promise<void>
}
const AppIcon = registerPlugin<AppIconPlugin>('AppIcon')

/** Puts the icon on the home screen if it is not there yet; the usual one stays when the system refuses. */
export async function setAppIcon(name: string | null) {
  if (!Capacitor.isNativePlatform()) return
  try {
    if (((await AppIcon.get()).name ?? null) === name) return
    await AppIcon.set(name ? { name } : {})
  } catch {
    // Not supported here, or refused: nothing to do.
  }
}

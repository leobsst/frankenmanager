import { reactive, watch } from 'vue'
import type { Router } from 'vue-router'
import { Capacitor } from '@capacitor/core'
import OneSignal from '@onesignal/capacitor-plugin'
import { INSTANCES_PATH, isDemo, store } from '@app/lib/instances'
import { splashDone } from './splash'

/**
 * Push notifications (OneSignal, @onesignal/capacitor-plugin), only to tell that a new version is out: of the daemon,
 * when at least one instance of the list runs an older one, and of the app itself. The release workflow sends them
 * (.github/workflows/notify.yml), filtered on two tags that this device keeps up to date, versions as numbers
 * (X.Y.Z → X × 1 000 000 + Y × 1 000 + Z, compared by OneSignal):
 *
 *   daemon_min    the oldest daemon version among the instances (removed while none is known)
 *   app_version   the version of this app
 *
 * The system permission is asked once, at the first launch (once the splash screen is gone); Settings › Notifications
 * turns them on or off afterwards. Nothing else leaves the phone: no address, no name, no user id. Without an App ID
 * (ONESIGNAL_APP_ID, .env.example), in the browser, or if the native plugin does not answer, push stays off and
 * Settings does not offer it.
 *
 * The SDK is built without its location module (patched plugin on iOS, Gradle exclusion on Android: README ›
 * Update notifications).
 */
const APP_ID = __ONESIGNAL_APP_ID__

export const push = reactive({
  /** OneSignal is set up: Settings offers the notifications. */
  available: false,
  /** The system allows them and this device is subscribed. */
  enabled: false,
  /** Refused in the system settings: only they can allow them again. */
  blocked: false,
})

/** X.Y.Z (a leading v and a -suffix are ignored) as a number OneSignal can compare; null when not a version. */
export function versionNumber(version: string | undefined): number | null {
  const m = version ? /^v?(\d+)\.(\d+)\.(\d+)/.exec(version) : null
  return m ? Number(m[1]) * 1_000_000 + Number(m[2]) * 1_000 + Number(m[3]) : null
}

/** Oldest daemon version of the list (its instances, as last contacted; not the demo), null when none is known. */
function oldestDaemon(): number | null {
  const versions = store.list
    .filter((inst) => !inst.home && !isDemo(inst))
    .map((inst) => versionNumber(inst.version))
    .filter((n): n is number => n !== null)
  return versions.length ? Math.min(...versions) : null
}

async function refresh() {
  const [permission, subscribed, askable] = await Promise.all([
    OneSignal.Notifications.hasPermission(),
    OneSignal.User.pushSubscription.getOptedInAsync(),
    OneSignal.Notifications.canRequestPermission(),
  ])
  push.enabled = permission && subscribed
  push.blocked = !permission && !askable
}

/** Starts OneSignal (after the app is mounted, as its guide asks) and keeps the version tags up to date. */
export async function setUpPush(router: Router) {
  // Screenshot builds: no OneSignal, so no permission prompt over the store screenshots.
  if (!APP_ID || !Capacitor.isNativePlatform() || import.meta.env.MODE === 'screenshots') return
  try {
    await OneSignal.initialize(APP_ID)
  } catch {
    return
  }
  push.available = true
  OneSignal.Notifications.addEventListener('permissionChange', () => void refresh().catch(() => {}))
  OneSignal.User.pushSubscription.addEventListener('change', () => void refresh().catch(() => {}))
  // Tapped: the store page of a new app version (in the in-app browser), or the instance list for a new daemon.
  OneSignal.Notifications.addEventListener('click', ({ notification }) => {
    const data = notification.additionalData as { kind?: string; url?: string } | undefined
    if (data?.url) window.open(data.url)
    else if (data?.kind === 'daemon') void router.push(INSTANCES_PATH)
  })
  void refresh().catch(() => {})
  void askOnFirstLaunch()

  const app = versionNumber(__APP_VERSION__)
  if (app) void OneSignal.User.addTag('app_version', String(app)).catch(() => {})
  // An instance added, removed or updated (its version is noted at each contact): the oldest one follows.
  watch(oldestDaemon, (oldest) => {
    void (oldest ? OneSignal.User.addTag('daemon_min', String(oldest)) : OneSignal.User.removeTag('daemon_min')).catch(() => {})
  }, { immediate: true })
}

/**
 * First launch: the system permission is asked (a refusal is final, Settings then points to the system settings).
 * The system asks only once: afterwards, canRequestPermission is false and nothing is shown.
 */
async function askOnFirstLaunch() {
  try {
    if (!(await OneSignal.Notifications.canRequestPermission())) return
    // Over the app, not over the splash screen.
    await splashDone
    await OneSignal.Notifications.requestPermission(false)
    await refresh()
  } catch {
    // The toggle of Settings stays.
  }
}

/**
 * Turns the notifications on (asks the system permission, or offers its settings when it was refused) or off (this
 * device unsubscribes, the permission stays). Resolves whether they are now in the state asked.
 */
export async function setPush(on: boolean): Promise<boolean> {
  if (on) {
    if (await OneSignal.Notifications.requestPermission(true)) await OneSignal.User.pushSubscription.optIn()
  } else {
    await OneSignal.User.pushSubscription.optOut()
  }
  await refresh()
  return push.enabled === on
}

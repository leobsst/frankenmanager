import { reactive, watch } from 'vue'
import type { Router } from 'vue-router'
import { App as CapApp } from '@capacitor/app'
import { Capacitor } from '@capacitor/core'
import { Preferences } from '@capacitor/preferences'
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
 * turns them on or off afterwards, and so do the notification settings of the phone: the toggle follows both (see
 * sync). Nothing else leaves the phone: no address, no name, no user id. Without an App ID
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

/**
 * What this device last knew, kept across launches (Preferences): `wanted`, the notifications asked for (the toggle);
 * `permission`, the system permission as last seen. A permission granted since then (in the settings of the phone,
 * even while the app was closed) turns them on again, as the user asked in the system.
 */
const KEY = 'fm-push'
let stored: { wanted: boolean; permission: boolean } | null = null

async function load() {
  const { value } = await Preferences.get({ key: KEY }).catch(() => ({ value: null }))
  try {
    const v = value ? JSON.parse(value) : null
    stored = v && typeof v.wanted === 'boolean' && typeof v.permission === 'boolean' ? v : null
  } catch {
    stored = null
  }
}

/**
 * Brings the OneSignal subscription in line with the system permission and `wanted`, then the toggle: subscribed when
 * both allow it (optIn again after an optOut: re-subscribing), unsubscribed when the toggle is off. Run at start-up,
 * on each return to the foreground and on each change OneSignal reports, one at a time.
 */
async function reconcile() {
  const [permission, optedIn, askable] = await Promise.all([
    OneSignal.Notifications.hasPermission(),
    OneSignal.User.pushSubscription.getOptedInAsync(),
    OneSignal.Notifications.canRequestPermission(),
  ])
  const before = stored
  // First run of this version: the state of OneSignal is the one wanted (kept by the SDK across launches); without the
  // permission yet, the notifications come on as soon as it is granted.
  const next = before ? { ...before } : { wanted: permission ? optedIn : true, permission }
  if (before && permission && !before.permission) next.wanted = true
  next.permission = permission
  if (permission && next.wanted && !optedIn) await OneSignal.User.pushSubscription.optIn()
  else if (permission && !next.wanted && optedIn) await OneSignal.User.pushSubscription.optOut()
  stored = next
  if (!before || before.wanted !== next.wanted || before.permission !== next.permission) {
    await Preferences.set({ key: KEY, value: JSON.stringify(next) }).catch(() => {})
  }
  push.enabled = permission && next.wanted
  push.blocked = !permission && !askable
}

let queue: Promise<void> = Promise.resolve()
function sync(): Promise<void> {
  queue = queue.then(reconcile).catch(() => {})
  return queue
}

/**
 * Back in the foreground (the permission may have changed in the settings of the phone): OneSignal reads it again
 * when the app becomes active, asynchronously, hence a second pass a little later.
 */
function onActive() {
  void sync()
  setTimeout(() => void sync(), 1_500)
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
  await load()
  await sync()
  push.available = true
  OneSignal.Notifications.addEventListener('permissionChange', () => void sync())
  OneSignal.User.pushSubscription.addEventListener('change', () => void sync())
  void CapApp.addListener('appStateChange', ({ isActive }) => { if (isActive) onActive() })
  void CapApp.addListener('resume', onActive)
  // Tapped: the store page of a new app version (in the in-app browser), or the instance list for a new daemon.
  OneSignal.Notifications.addEventListener('click', ({ notification }) => {
    const data = notification.additionalData as { kind?: string; url?: string } | undefined
    if (data?.url) window.open(data.url)
    else if (data?.kind === 'daemon') void router.push(INSTANCES_PATH)
  })
  // Cold start: OneSignal may still be reading the permission.
  setTimeout(() => void sync(), 1_500)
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
    await sync()
  } catch {
    // The toggle of Settings stays.
  }
}

/**
 * The toggle of Settings. On: asks the system permission the first time; refused before, offers the settings of the
 * phone (allowing them there turns the notifications on at the return to the app, see reconcile). Off: this device
 * unsubscribes, the permission stays. Resolves whether they are now in the state asked.
 */
export async function setPush(on: boolean): Promise<boolean> {
  await queue
  if (on && !(await OneSignal.Notifications.hasPermission())) {
    if (!(await OneSignal.Notifications.requestPermission(true))) {
      await sync()
      return false
    }
  }
  stored = { wanted: on, permission: stored?.permission ?? false }
  await Preferences.set({ key: KEY, value: JSON.stringify(stored) }).catch(() => {})
  await sync()
  return push.enabled === on
}

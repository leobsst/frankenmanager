import { reactive } from 'vue'
import { App as CapApp } from '@capacitor/app'
import { Capacitor, registerPlugin } from '@capacitor/core'
import { Preferences } from '@capacitor/preferences'
import { t } from '@app/i18n'
import { loadInstances } from '@app/lib/instances'
import { secureProtect, secureStatus } from './secureStore'

/**
 * Lock of the app with Face ID / Touch ID (iOS) or the fingerprint / face unlock (Android), the device passcode as
 * fallback: two small plugins written in the app itself (ios/App/App/AppLockPlugin.swift,
 * android/app/src/main/java/dev/frankenmanager/mobile/AppLockPlugin.java).
 *
 * Turned on in Settings, it asks at launch and on return to the foreground after GRACE_MS away; meanwhile LockScreen
 * covers the app. The choice is kept on this device only.
 *
 * The lock also ties the session tokens to the owner (`bound`, secureStore.ts): once it is on, they cannot be read
 * before the app is unlocked. At launch, the instance list is then read without them (`tokensPending`), and read again
 * once the owner has authenticated. Where the device cannot tie them (Android before 11, no screen lock), the lock only
 * hides the app (`canBind` false).
 */
export type Biometry = 'faceId' | 'touchId' | 'biometric' | 'none'
interface AppLockPlugin {
  status(): Promise<{ available: boolean; biometry: Biometry }>
  authenticate(options: { reason: string; cancelTitle?: string }): Promise<void>
}
const AppLock = registerPlugin<AppLockPlugin>('AppLock')

const KEY = 'fm-app-lock'
/** Away for less than this, the app opens again without asking (a glance at a message, a copied code). */
const GRACE_MS = 30_000

export const appLock = reactive({
  /** The device can authenticate its owner (biometry or passcode), in the native app. */
  supported: false,
  biometry: 'none' as Biometry,
  enabled: false,
  /** Locked: LockScreen covers the app until the owner authenticates. */
  locked: false,
  /** The app is in the background: its content is hidden from the app switcher. */
  covered: false,
  /** A system prompt is open. */
  busy: false,
  /** The session tokens are tied to the lock: they can only be read once the owner has authenticated. */
  bound: false,
  /** This device can tie the session tokens to the lock. */
  canBind: false,
  /** The tokens were not read at launch (locked): requests have none yet, an instance is not "expired" for it. */
  tokensPending: false,
  /** The owner has just authenticated and the tokens are being read: the lock no longer holds them back. */
  unlocking: false,
})

/** Asks the system prompt once; false when cancelled or failed. */
async function authenticate() {
  if (appLock.busy) return false
  appLock.busy = true
  try {
    await AppLock.authenticate({ reason: t('mobile.lock.reason'), cancelTitle: t('common.cancel') })
    return true
  } catch (e) {
    // Nothing left to authenticate with (passcode removed, which itself needs the passcode): the lock cannot be used.
    if ((e as { code?: string }).code === 'unavailable') await readStatus()
    return false
  } finally {
    appLock.busy = false
  }
}

async function readStatus() {
  try {
    const s = await AppLock.status()
    appLock.supported = s.available
    appLock.biometry = s.biometry
  } catch {
    appLock.supported = false
  }
  if (!appLock.supported) appLock.locked = false
}

/** Whether the session tokens are tied to the lock, and whether this device can tie them. */
async function readBinding() {
  try {
    const { bound, canBind } = await secureStatus()
    appLock.bound = bound
    appLock.canBind = canBind
  } catch {
    appLock.bound = false
    appLock.canBind = false
  }
}

/**
 * Reads the instances again, with their tokens, right after the owner has authenticated: `unlocking` lifts the hold the
 * lock puts on them (instances.ts), the app itself staying locked until this is done.
 */
async function readTokens() {
  appLock.unlocking = true
  try {
    await readInstances()
  } finally {
    appLock.unlocking = false
  }
}

/** Tokens the last read of the list left unread (instances.ts), applied once the list holds what was read. */
let unread = false

/** Notes the outcome of a read of the list: left unread, the requests are held back at once. */
export function noteTokensUnread(pending: boolean) {
  unread = pending
  if (pending) appLock.tokensPending = true
}

/**
 * Reads the instance list with the tokens it can. `tokensPending` turns false only once the list holds them: earlier,
 * the instance list would ask its instances again (they are no longer held back) with the tokens of the previous
 * read, empty, and take the refusal for a revoked session.
 */
export async function readInstances() {
  await loadInstances()
  appLock.tokensPending = unread
}

/**
 * Unlocks the app with a single authentication: the same one reads the tokens (the Keychain context on iOS, the Keystore
 * window on Android). True when it is unlocked.
 */
export async function unlock() {
  if (!appLock.locked) return true
  if (!(await authenticate())) return false
  // The app stays covered until its instances have their tokens
  if (appLock.tokensPending) await readTokens()
  appLock.locked = false
  return true
}

/**
 * Reads the tokens again from the instance list, when the app is unlocked but they are not read (the owner cancelled, or
 * the system wanted another authentication): asks once, then reads them. True when they are there.
 */
export async function unlockTokens() {
  if (!appLock.tokensPending) return true
  if (!(await authenticate())) return false
  await readTokens()
  return !appLock.tokensPending
}

/**
 * Turns the lock on or off. Both ways ask the owner first: nobody turns it on with their own face, nor off on a phone
 * left unlocked. The session tokens are tied to the lock, or freed, right after (throws an Error to show when that
 * fails: the lock is then left as it was).
 */
export async function setAppLock(on: boolean) {
  if (on === appLock.enabled) return true
  await readStatus()
  if (!appLock.supported || !(await authenticate())) return false
  await readBinding()
  if (on && appLock.canBind) {
    try {
      appLock.bound = await secureProtect(true)
    } catch {
      throw new Error(t('mobile.lock.bindFailed'))
    }
  } else if (!on && appLock.bound) {
    try {
      appLock.bound = await secureProtect(false)
    } catch {
      throw new Error(t('mobile.lock.unbindFailed'))
    }
  }
  appLock.enabled = on
  await Preferences.set({ key: KEY, value: String(on) })
  return true
}

/**
 * Reads the setting and locks the app if it is on: called before mounting, so that nothing shows before LockScreen.
 * The prompt itself waits for LockScreen (the app must be active for it).
 */
export async function loadAppLock() {
  if (!Capacitor.isNativePlatform()) return
  await readStatus()
  await readBinding()
  appLock.enabled = (await Preferences.get({ key: KEY })).value === 'true'
  appLock.locked = appLock.enabled && appLock.supported
  // Tied tokens cannot be read behind the lock: the instances load without them (instances.ts) until it is unlocked.
  appLock.tokensPending = appLock.locked && appLock.bound

  // `pause` / `resume`: the app goes to the background and comes back. The system prompt only makes the app inactive
  // (appStateChange), so it does not count as leaving. The prompt opens once the app is active again, once per return:
  // cancelled, it leaves the Unlock button of LockScreen.
  let hiddenAt = 0
  let promptOnActive = false
  void CapApp.addListener('pause', () => {
    if (!appLock.enabled) return
    hiddenAt = Date.now()
    appLock.covered = true
  })
  void CapApp.addListener('resume', () => {
    if (!appLock.enabled) return
    if (!appLock.locked && appLock.supported && Date.now() - hiddenAt > GRACE_MS) appLock.locked = true
    appLock.covered = false
    promptOnActive = appLock.locked
    // Android may report the app active before `resume`: the prompt then opens from here.
    setTimeout(() => void CapApp.getState().then(({ isActive }) => { if (isActive) promptNow() }), 250)
  })
  const promptNow = () => {
    if (!promptOnActive) return
    promptOnActive = false
    void unlock()
  }
  void CapApp.addListener('appStateChange', ({ isActive }) => { if (isActive) promptNow() })
}

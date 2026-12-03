import { Capacitor, registerPlugin } from '@capacitor/core'

/**
 * Secret storage of the app, for the session tokens: the iOS Keychain (ios/App/App/SecureStorePlugin.swift) and the
 * Android Keystore (android/app/src/main/java/dev/frankenmanager/mobile/SecureStorePlugin.java), two small plugins
 * written in the app itself and registered by MainViewController / MainActivity.
 *
 * With the lock of the app on (appLock.ts), the values are also tied to the owner's authentication: they cannot be read
 * until the app has been unlocked (iOS: Keychain access control, Android 11+: Keystore key that needs a recent
 * authentication); writing them needs nothing.
 *
 * In a browser (pnpm dev), there is no secure storage: the values go to sessionStorage, forgotten with the tab.
 */
interface SecureStorePlugin {
  get(options: { key: string }): Promise<{ value: string | null }>
  set(options: { key: string; value: string }): Promise<void>
  remove(options: { key: string }): Promise<void>
  /** `bound`: the values are tied to the lock of the app; `canBind`: this device can tie them (a screen lock is set, Android 11+). */
  status(): Promise<{ bound: boolean; canBind: boolean }>
  /** Ties the values to the lock of the app (`on`), or frees them. Frees them only right after an authentication. */
  protect(options: { on: boolean }): Promise<{ bound: boolean }>
}

const web: SecureStorePlugin = {
  async get({ key }) { return { value: sessionStorage.getItem(key) } },
  async set({ key, value }) { sessionStorage.setItem(key, value) },
  async remove({ key }) { sessionStorage.removeItem(key) },
  async status() { return { bound: false, canBind: false } },
  async protect() { return { bound: false } },
}

const SecureStore = Capacitor.isNativePlatform() ? registerPlugin<SecureStorePlugin>('SecureStore') : web

export const secureGet = async (key: string) => (await SecureStore.get({ key })).value ?? null
export const secureSet = (key: string, value: string) => SecureStore.set({ key, value })
export const secureRemove = (key: string) => SecureStore.remove({ key })

/** Whether the values are tied to the lock of the app, and whether this device can tie them. */
export const secureStatus = () => SecureStore.status()
/** Ties the values to the lock of the app, or frees them (the owner must have just authenticated). */
export const secureProtect = async (on: boolean) => (await SecureStore.protect({ on })).bound
/** A read that failed because the owner has not authenticated (the values are tied to the lock). */
export const isAuthRequired = (e: unknown) => (e as { code?: string } | null)?.code === 'authRequired'

import { reactive, watch } from 'vue'
import { toast } from '@app/composables/useFm'
import { t } from '@app/i18n'
import { client, type ApiResponse } from '@app/lib/api'
import { homeInstance } from '@app/lib/instances'
import { session } from './session'

/**
 * Update notifications of the installed dashboard (Web Push), the counterpart of the push notifications of the mobile
 * app (web/mobile/src/lib/push.ts): a new release of the daemon is announced by the daemon itself
 * (internal/daemon/api_push.go), through the push service of the browser, without any third party. Offered on the
 * remote access only, where the service worker is registered (src/pwa.ts), and for this machine's daemon only: a
 * browser subscription is bound to the key of one daemon, the other instances of the list cannot share it.
 *
 * The browsers ask their permission only after a gesture (Safari refuses it otherwise, Firefox and Chrome hide it), and
 * a refusal is final: after the first sign-in, the dashboard offers them once (`offer`, a toast of App.vue), whose
 * button asks the permission; the toggle of Settings stays. Turned on, the subscription is sent again at each start and each new session (the daemon drops it with
 * the session that sent it, and replaces its key if it lost it).
 */
export const push = reactive({
  /** The browser and the daemon support them: Settings offers the notifications. */
  available: false,
  /** Allowed by the browser and subscribed. */
  enabled: false,
  /** Refused in the browser: only its site settings can allow them again. */
  blocked: false,
  /** To offer once after the sign-in: never asked in this browser, nor turned on or off. */
  offer: false,
})

type PushInfo = ApiResponse<'/api/v1/push'>

/** The notifications asked for (the toggle), kept in this browser. */
const KEY = 'fm-push'
const stored = () => { try { return localStorage.getItem(KEY) } catch { return null } }
const wanted = () => stored() === '1'
const setWanted = (on: boolean) => { try { localStorage.setItem(KEY, on ? '1' : '0') } catch { /* storage unavailable */ } }

let reg: ServiceWorkerRegistration | null = null
/** The VAPID public key of the daemon (applicationServerKey). */
let publicKey: Uint8Array<ArrayBuffer> | null = null

const supported = () => 'PushManager' in window && 'Notification' in window

function fromBase64Url(s: string): Uint8Array<ArrayBuffer> {
  const b64 = s.replace(/-/g, '+').replace(/_/g, '/').padEnd(Math.ceil(s.length / 4) * 4, '=')
  return Uint8Array.from(atob(b64), (c) => c.charCodeAt(0))
}

function sameKey(a: ArrayBuffer | null | undefined, b: Uint8Array) {
  if (!a || a.byteLength !== b.length) return false
  const x = new Uint8Array(a)
  return x.every((v, i) => v === b[i])
}

/** This machine's daemon, as signed in. */
function daemon() {
  const home = homeInstance()
  return home ? client(home) : null
}

/** Sends the subscription to the daemon. */
async function register(sub: PushSubscription) {
  const keys = sub.toJSON().keys ?? {}
  await daemon()?.post('/api/v1/push/subscribe', { endpoint: sub.endpoint, p256dh: keys.p256dh ?? '', auth: keys.auth ?? '' })
}

/** The subscription of this browser to the daemon's key: the one kept, or a new one when `create`. */
async function subscription(create: boolean): Promise<PushSubscription | null> {
  if (!reg || !publicKey) return null
  let sub = await reg.pushManager.getSubscription()
  // Made with another key (the daemon generated a new one): no longer usable.
  if (sub && !sameKey(sub.options.applicationServerKey, publicKey)) {
    await sub.unsubscribe().catch(() => {})
    sub = null
  }
  if (!sub && create) sub = await reg.pushManager.subscribe({ userVisibleOnly: true, applicationServerKey: publicKey })
  return sub
}

/** Brings the subscription in line with the toggle and the permission, then the toggle. */
async function reconcile() {
  const permission = Notification.permission
  push.blocked = permission === 'denied'
  const on = wanted() && permission === 'granted'
  const sub = await subscription(on)
  if (on && sub) await register(sub)
  push.enabled = on && !!sub
}

let queue: Promise<void> = Promise.resolve()
function sync(): Promise<void> {
  queue = queue.then(reconcile).catch(() => {})
  return queue
}

/** Starts with the registration of the service worker, once the dashboard is signed in to this machine. */
export function setUpPush(registration: ServiceWorkerRegistration) {
  if (!supported()) return
  reg = registration
  watch(
    () => (session.phase === 'ready' ? homeInstance()?.token : undefined),
    async (token) => {
      if (token === undefined) return
      if (!publicKey) {
        // A daemon without the notifications (older, or without sessions) answers an error: not offered.
        const info = await daemon()?.get<PushInfo>('/api/v1/push').catch(() => null)
        if (!info) return
        publicKey = fromBase64Url(info.public_key)
        push.available = true
      }
      // A new session: the daemon dropped the subscription with the previous one.
      await sync()
      push.offer = stored() === null && Notification.permission === 'default'
    },
    { immediate: true },
  )
  // The permission may change in the site settings while the app is open or in the background.
  document.addEventListener('visibilitychange', () => {
    if (document.visibilityState === 'visible' && push.available) void sync()
  })
}

/**
 * The toggle of Settings. On: asks the permission of the browser the first time (refused, only the site settings can
 * allow it again). Off: this browser unsubscribes. Resolves whether they are now in the state asked.
 */
export async function setPush(on: boolean): Promise<boolean> {
  // Asked first, in the gesture of the toggle: the browsers ignore a request made later.
  if (on && Notification.permission === 'default') await Notification.requestPermission()
  await queue
  setWanted(on)
  if (!on) {
    const sub = await subscription(false)
    if (sub) {
      await daemon()?.post('/api/v1/push/unsubscribe', { endpoint: sub.endpoint }).catch(() => {})
      await sub.unsubscribe()
    }
  }
  // A failure (push service or daemon unreachable) reaches the caller, which tells it.
  const run = queue.then(reconcile)
  queue = run.catch(() => {})
  await run
  return push.enabled === on
}

/** The offer after the sign-in is answered (or dismissed): not offered again, the toggle of Settings stays. */
export function declinePush() {
  push.offer = false
  if (stored() === null) setWanted(false)
}

/**
 * setPush with its feedback (toasts), for the toggle and the offer. To call from the gesture itself: the permission is
 * asked before anything is awaited.
 */
export async function togglePush(on: boolean) {
  push.offer = false
  try {
    if (await setPush(on)) toast('success', on ? t('app.push.enabled') : t('app.push.disabled'))
    else if (on && push.blocked) toast('warning', t('app.push.blocked'))
  } catch (e) {
    toast('error', t('app.push.error'), e instanceof Error ? e.message : String(e))
  }
}

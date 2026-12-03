import { reactive } from 'vue'
import { connect, disconnect, reconnect } from '@app/composables/useFm'
import { setUnauthorizedHandler } from '@app/lib/api'
import { homeInstance, patchInstance, setCurrent, setHomeInstance, type Instance } from '@app/lib/instances'
import { t } from '@app/i18n'

/**
 * Connection of the embedded dashboard to its daemon, based on /config.json (served by the daemon with the pages):
 *
 * - local (https://frankenmanager.test, https://<alias>.test, https://127.0.0.1:DASHBOARD_HTTPS_PORT): the page
 *   opens a session on the 127.0.0.1 HTTPS listener, except with DASHBOARD_LOCAL_AUTH (the password). Without a
 *   session yet (first visit, browser data cleared), the `launch` screen offers, as this machine allows: a click
 *   in a dialog of this machine (POST /api/v1/auth/approval), the dashboard password, or `frankenmanager
 *   dashboard`, whose one-time launch code in the URL (#launch=<code>) signs in by itself (POST /api/v1/auth/local);
 * - remote (remote access opened in a browser): the dashboard password.
 *
 * The token is kept in this browser (localStorage of this origin): a new visit resumes the same session as long as
 * the daemon recognizes it (a year without use at most on this machine, 30 days remotely).
 *
 * This machine is the first instance of the list (`home`, see @app/lib/instances), the one the dashboard opens on;
 * the others are added from the instance list, like in the mobile app, and reached through their remote access.
 */
interface Config {
  /** API address; empty: the page's origin. */
  api: string
  mode: 'local' | 'remote'
  version: string
}

/** Id of this machine in the instance list. */
export const HOME_ID = 'dashboard'

const KEY = 'fm-dashboard-session'
const read = () => { try { return localStorage.getItem(KEY) ?? '' } catch { return '' } }
const write = (token: string) => {
  try { if (token) localStorage.setItem(KEY, token); else localStorage.removeItem(KEY) } catch { /* storage unavailable */ }
}

export const session = reactive({
  /** launch: no session on this machine, nor a launch code to open one (see the `launch` screen). */
  phase: 'loading' as 'loading' | 'login' | 'launch' | 'ready' | 'error',
  /** The dashboard has a password: the `launch` screen offers it. */
  passwordSet: false,
  /** This machine can show the dialog of POST /api/v1/auth/approval. */
  approval: false,
  mode: 'local' as Config['mode'],
  /** API address. */
  base: '',
  error: '',
})

/**
 * One-time launch code of `frankenmanager dashboard`, in the URL fragment (#launch=<code>, never sent to a server):
 * read once at load, before the router reads the fragment, and removed from the address (history, bookmarks).
 */
let launchCode = (() => {
  const m = /^#launch=([\w-]+)$/.exec(location.hash)
  if (!m) return ''
  history.replaceState(history.state, '', location.pathname + location.search)
  return m[1]
})()

const bearer = (token: string): Record<string, string> => (token ? { Authorization: `Bearer ${token}` } : {})

/** This machine in the instance list, with the token of its session (empty: the cookie, or not signed in). */
function setHome(token: string) {
  setHomeInstance({ id: HOME_ID, name: '', url: session.base || location.origin, token, session: '', added: 0 })
}
// The dashboard opens on this machine.
setHome('')
setCurrent(HOME_ID)

/** Automatic retry of boot() while the daemon does not answer: 2 s, 4 s… 30 s. */
let bootRetry: ReturnType<typeof setTimeout> | undefined
let bootDelay = 0

/** Is the `token` session (or the cookie, without a token) recognized? Also reads how this page may sign in. */
async function recognized(token: string) {
  const r = await fetch(`${session.base}/api/v1/auth`, { headers: bearer(token) })
  if (!r.ok) return false
  const a = (await r.json()) as {
    session_required: boolean
    authenticated: boolean
    password_set: boolean
    local_approval?: boolean
  }
  session.passwordSet = a.password_set
  session.approval = !!a.local_approval
  return !a.session_required || a.authenticated
}

function start(token: string) {
  bootDelay = 0
  setHome(token)
  session.phase = 'ready'
}

// ---------- Connection of the dashboard ----------
/** Instance the dashboard is connected to (DashboardLayout), null on the instance pages. */
let connected: string | null = null

/** Connects the dashboard to an instance: this machine as its page signed in (local or remote), the others remotely. */
export function openInstance(inst: Instance) {
  connected = inst.id
  const mode = inst.home ? session.mode : 'remote'
  connect(inst, { mode, client: mode === 'local' ? t('app.client.local') : t('app.client.remote') })
}

export function closeInstance() {
  connected = null
  disconnect()
}

/**
 * Opens a passwordless session on this machine with the launch code and keeps its token. Otherwise, the screen to
 * show: `login` when the password is required here too (403, DASHBOARD_LOCAL_AUTH), `launch` without a valid code
 * (401: missing, expired or already used).
 */
async function localSession(): Promise<{ token: string } | { phase: 'login' | 'launch' }> {
  const r = await fetch(`${session.base}/api/v1/auth/local`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ code: launchCode }),
  })
  // Answered: the code is used (or refused), never sent again.
  launchCode = ''
  if (r.ok) {
    const { token } = (await r.json()) as { token: string }
    write(token)
    return { token }
  }
  if (r.status === 403) return { phase: 'login' }
  if (r.status === 401) return { phase: 'launch' }
  throw new Error(t('app.errors.localRefused', { status: r.status }))
}

export async function boot() {
  clearTimeout(bootRetry)
  // While retrying, the error screen stays up instead of blinking with the loader.
  if (session.phase !== 'error') session.phase = 'loading'
  try {
    const res = await fetch('config.json', { cache: 'no-store' })
    if (!res.ok) throw new Error(t('app.errors.config', { status: res.status }))
    const cfg = (await res.json()) as Config
    session.mode = cfg.mode
    session.base = (cfg.api || location.origin).replace(/\/$/, '')
    const token = read()
    if (await recognized(token)) return start(token)
    write('')
    let phase: 'login' | 'launch' = 'login'
    if (cfg.mode === 'local') {
      const local = await localSession()
      if ('token' in local) return start(local.token)
      phase = local.phase
    }
    setHome('')
    session.phase = phase
    session.error = ''
  } catch (e) {
    session.phase = 'error'
    session.error = e instanceof Error ? e.message : String(e)
    // The daemon is not there (yet): try again, the page recovers without a reload.
    bootDelay = Math.min(bootDelay ? bootDelay * 2 : 2_000, 30_000)
    bootRetry = setTimeout(() => void boot(), bootDelay)
  }
}

/** The error message of a refused request. */
async function errorOf(r: Response) {
  const body = (await r.json().catch(() => null)) as { error?: string } | null
  return body?.error ?? t('signIn.error', { status: r.status })
}

/**
 * Sign-in of this machine allowed in a dialog of this machine: asks for it, gives the code that the dialog shows too
 * to `onCode`, then waits for the answer until `signal` aborts. Returns the error, null once signed in (or aborted).
 */
export async function signInByApproval(onCode: (code: string) => void, signal: AbortSignal): Promise<string | null> {
  const post = (path: string, body?: unknown) =>
    fetch(`${session.base}/api/v1/auth/${path}`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: body === undefined ? undefined : JSON.stringify(body),
      signal,
    })
  try {
    const r = await post('approval')
    if (!r.ok) return await errorOf(r)
    const { code, token: claim } = (await r.json()) as { code: string; token: string }
    onCode(code)
    for (;;) {
      // Answers when the dialog does, or after a while (202): ask again.
      const c = await post('approval/claim', { token: claim })
      if (c.status === 202) continue
      if (!c.ok) return await errorOf(c)
      const { token } = (await c.json()) as { token: string }
      write(token)
      start(token)
      return null
    }
  } catch (e) {
    if (signal.aborted) return null
    return e instanceof Error ? e.message : String(e)
  }
}

/** Sign-in with the dashboard password; returns the error, null if it succeeded. */
export async function signIn(password: string): Promise<string | null> {
  const r = await fetch(`${session.base}/api/v1/auth/login`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ password, device: navigator.userAgent.slice(0, 200) }),
  })
  if (!r.ok) return errorOf(r)
  const { token } = (await r.json()) as { token: string }
  write(token)
  start(token)
  return null
}

/**
 * Session revoked, expired, or lost by a restarted daemon.
 *
 * - Another instance: it is marked, DashboardLayout then leads to its sign-in, and the list shows it.
 * - This machine: forget the token. On this machine, with a launch code still unused, a new local session is opened
 *   in place, keeping the page as is; otherwise (or when it fails), start over (the `launch` or password screen, or
 *   the error screen).
 */
let resigning = false
setUnauthorizedHandler(async (inst) => {
  if (inst.id !== HOME_ID) {
    void patchInstance(inst.id, { expired: true })
    return
  }
  // Requests and streams sent in parallel fail together: one re-sign-in, and none for an already replaced token.
  if (resigning || inst.token !== homeInstance()?.token) return
  resigning = true
  try {
    write('')
    if (session.mode === 'local' && launchCode) {
      const res = await localSession().catch(() => null)
      if (res && 'token' in res) {
        setHome(res.token)
        if (connected === HOME_ID) reconnect(homeInstance()!)
        return
      }
    }
    setHome('')
    if (connected === HOME_ID) closeInstance()
    await boot()
  } finally {
    resigning = false
  }
})

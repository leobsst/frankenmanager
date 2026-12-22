/**
 * Dashboard store: same exports as the POC's simulated store (frankenmanager-gui-poc), but the state comes from the
 * daemon API of the connected instance (`/api/v1`, see api/openapi.yaml), kept up to date by its event stream, and
 * the actions call it. When the daemon stops answering, the store retries with backoff and reopens its streams once
 * it is back; `state.docker` follows whether the daemon reaches Docker.
 */
import { computed, h, nextTick, reactive, ref, type VNode } from 'vue'
import { ApiError, client, lastMessage, type Instance, type Client, type Container as ApiContainer, type HostInfo, type HostSystem, type Operation, type Stat, type Status, type ApiResponse, type LogLine, type OpEvent, type Schema, type EventStream } from '../lib/api'
import { defaultRoot } from './caddyfile'
import DownloadToast from '../components/downloads/DownloadToast.vue'
import { answerCancelDownload, askCancelDownload, cancelPrompt } from '../lib/downloads'
import { shell } from '../lib/shell'
import { formatNumber, formatTime, setLanguage, t, type LanguagePref } from '../i18n'

export type Php = '8.2' | '8.3' | '8.4' | '8.5'
export const PHP_VERSIONS: Php[] = ['8.5', '8.4', '8.3', '8.2']
/** PHP version of new projects: DEFAULT_PHP_VERSION of the configuration, 8.3 (the daemon's default) otherwise. */
export const defaultPhp = (): Php => {
  const v = state.config.DEFAULT_PHP_VERSION as Php
  return PHP_VERSIONS.includes(v) ? v : '8.3'
}
export const DEPRECATED_PHP: Php[] = ['8.2']
/** Major versions of Node.js of the apps, as the daemon accepts them (DEFAULT_NODE_VERSION). */
export const nodeVersions = () => [...(CONFIG_DEFS.find((d) => d.key === 'DEFAULT_NODE_VERSION')?.options ?? [])].reverse()
/** A daemon older than the Node.js apps does not know their setting. */
export const nodeSupported = () => nodeVersions().length > 0

/** How a Node.js app runs (`Host.node`). */
export type NodeApp = Schema<'NodeHost'>
/** What a form sends of it: an empty version, command, directory or port is read from the project. */
export interface NodeForm { directory: string; version: string; command: string; port: string }

export type DomainStatus = 'online' | 'offline' | 'restarting'
export interface Domain {
  name: string
  kind: 'php' | 'node' | 'proxy' | 'alias' | 'static'
  php?: Php
  root?: string
  spa?: boolean
  target?: string
  aliasOf?: string
  websocket?: boolean
  node?: NodeApp
  archived: boolean
}

/** Certificate of one's own of a host (`GET /api/v1/certificates`); `path` and `keyPath` are empty for an uploaded one. */
export interface OwnCert { issuer: string; expires: number; path: string; keyPath: string }
/** Where a certificate of one's own comes from: uploaded content (PEM), or files of the instance's machine. */
export type CertSource = { cert: string; key: string } | { cert_path: string; key_path: string }

export type ContainerKind = 'php' | 'node' | 'caddy' | 'redis' | 'soketi' | 's3' | 'mariadb' | 'postgres' | 'admin'
export type ContainerStatus = 'running' | 'stopped' | 'restarting'
export interface Container {
  id: string
  label: string
  port: string
  cpu: number
  /** Memory in MB. */
  mem: number
  status: ContainerStatus
  kind: ContainerKind
  php?: Php
}

export type LogLevel = 'INFO' | 'WARN' | 'ERROR'
export interface LogEntry { id: number; time: string; level: LogLevel; source: string; msg: string }

export type ServiceName = 'dns' | 'redis' | 's3' | 'soketi' | 'mail' | 'phpmyadmin' | 'pgadmin'
/** `label` and `desc` are getters: they follow the interface language (a spread copies their current value). */
export const SERVICES: Record<ServiceName, { key: string; readonly label: string; readonly desc: string; icon: string; to: string }> = {
  dns: { key: 'DNS_SERVER', get label() { return t('services.dns.label') }, get desc() { return t('services.dns.desc') }, icon: 'i-lucide-globe', to: '/dns' },
  redis: { key: 'REDIS_ENABLED', get label() { return t('services.redis.label') }, get desc() { return t('services.redis.desc') }, icon: 'i-lucide-zap', to: '/redis' },
  s3: { key: 'S3_ENABLED', get label() { return t('services.s3.label') }, get desc() { return t('services.s3.desc', { url: 'https://s3.frankenmanager.test' }) }, icon: 'i-lucide-hard-drive', to: '/s3' },
  mail: { key: 'MAIL_ENABLED', get label() { return t('services.mail.label') }, get desc() { return t('services.mail.desc', { host: MAIL_DOMAIN }) }, icon: 'i-lucide-mail', to: '/mail' },
  soketi: { key: 'SOKETI_ENABLED', get label() { return t('services.soketi.label') }, get desc() { return t('services.soketi.desc', { url: 'wss://ws.frankenmanager.test' }) }, icon: 'i-lucide-radio', to: '/websocket' },
  // Database admin UIs: they also need their engine in DB_ENGINES, and never run in production.
  phpmyadmin: { key: 'PMA_ENABLED', get label() { return t('services.phpmyadmin.label') }, get desc() { return t('services.phpmyadmin.desc') }, icon: 'i-lucide-database', to: '/bases-de-donnees' },
  pgadmin: { key: 'PGADMIN_ENABLED', get label() { return t('services.pgadmin.label') }, get desc() { return t('services.pgadmin.desc') }, icon: 'i-lucide-database', to: '/bases-de-donnees' },
}
/** Container of the services whose container kind is not their name (the database admin UIs). */
export const SERVICE_CONTAINERS: Partial<Record<ServiceName, string>> = { phpmyadmin: 'franken_phpmyadmin', pgadmin: 'franken_pgadmin' }

export function versionAtLeast(v: string, min: string) {
  const a = v.split('.').map(Number)
  const b = min.split('.').map(Number)
  for (let i = 0; i < 3; i++) if ((a[i] ?? 0) !== (b[i] ?? 0)) return (a[i] ?? 0) > (b[i] ?? 0)
  return true
}

export interface Prefs {
  theme: 'light' | 'dark' | 'system'
  primary: string
  accent: string
  autoRefresh: boolean
  notifications: boolean
  reduceMotion: boolean
  /** Interface language, or the system's (stored per device, like the other preferences). */
  language: LanguagePref
  /** Interface size: `auto` follows the device (see TEXT_SCALES and shell.autoScale). */
  textSize: TextSize
  /** Theme of the interface (themes/): `auto` (the theme of the moment, if any), `none` (the default look) or a theme id. */
  appTheme: string
}
export type TextSize = 'auto' | 'sm' | 'md' | 'lg' | 'xl' | 'xxl'
/** Scale of the whole interface (text, spacing, icons) for each size but `auto`. */
export const TEXT_SCALES: Record<Exclude<TextSize, 'auto'>, number> = { sm: 0.9, md: 1, lg: 1.15, xl: 1.3, xxl: 1.5 }
export const DEFAULT_PREFS: Prefs = {
  theme: 'system', primary: '#2563EB', accent: '#8B5CF6',
  autoRefresh: true, notifications: true, reduceMotion: false, language: 'system', textSize: 'auto', appTheme: 'auto',
}

export const PROJECTS_ROOT = '/projects'
export const S3_DOMAIN = 's3.frankenmanager.test'
export const MAIL_DOMAIN = 'smtp.frankenmanager.test'
export const DOMAIN_RE = /^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)*\.test$/
/** Traffic lines, hidden from recent activity and history. */
export const LIVE_NOISE = /^(GET|POST|PUT|PATCH|DELETE|HEAD|OPTIONS|TLS|A )\b|"(GET|POST|PUT|PATCH|DELETE) /

export type FieldErrors = Partial<Record<string, string>>
export interface NewProject { name: string; type: 'php' | 'node' | 'static'; root: string; php: Php; spa: boolean; alias?: string; ssl: boolean; node: Omit<NodeForm, 'directory'> }

const blank = () => ({
  stack: 'stopped' as 'running' | 'stopped' | 'starting' | 'stopping',
  docker: true,
  /** First load finished. */
  loaded: false,
  /** Last connection error to the instance, empty if it responds. */
  error: '',
  /** Event stream connected. */
  live: false,
  domains: [] as Domain[],
  containers: [] as Container[],
  logs: [] as LogEntry[],
  /** The log stream answered (or has nothing to send): until then the log lists show a loading skeleton. */
  logsReady: false,
  /** Pages whose own data has been read once since connecting (loadPage): their lists show a skeleton until then. */
  pageData: {} as Record<string, boolean>,
  cpuHistory: Array(12).fill(0) as number[],
  memGo: 0,
  memTotalGo: 0,
  /** `ip` is the host's main LAN address, `records` the ones the domains resolve to, `addresses` all its LAN ones. */
  dns: {
    enabled: false, status: 'stopped' as 'running' | 'stopped' | 'restarting', ip: '', port: 53, connected: 0, listen: '0.0.0.0', upstream: '',
    records: [] as string[], addresses: [] as { interface: string; ip: string }[],
  },
  dnsClients: [] as DnsClient[],
  /** caUrl: where the other devices download the root CA while it is shared (daemon's caserver, any path serves it). */
  /** own: the hosts served with a certificate of their own, by name; the others have a mkcert one. */
  ssl: { caShared: false, caPort: 0, caUrl: '', regenerating: null as string | null, own: {} as Record<string, OwnCert> },
  config: {} as Record<string, string>,
  /** Modified keys waiting for a stack restart. */
  configPending: [] as string[],
  redis: { keys: 0, memMB: 0, maxMB: 0, hit: 0, hits: 0, misses: 0, port: 6379, version: '', uptime: 0, clients: 0, sample: [] as RedisKey[] },
  databases: [] as Db[],
  dbUsers: [] as DbUser[],
  /** phpMyAdmin and pgAdmin as this device reaches them, those that run and are in its reach only. */
  adminUrls: {} as Partial<Record<'phpmyadmin' | 'pgadmin', string>>,
  s3: { buckets: [] as S3Bucket[], keys: [] as S3Key[], objects: {} as Record<string, S3Object[]>, folders: {} as Record<string, string[]>, publicFolders: {} as Record<string, S3PublicFolder[]> },
  /**
   * Local mail server (`GET /api/v1/mail`). `info` is read with the page; `running` and `error` with the other
   * services. `changes` counts the `mail` events of the daemon (a message kept, read, deleted…): the lists read again.
   */
  mail: { running: false, error: '', info: null as MailInfo | null, changes: 0 },
  /** Workers of the PHP projects (`GET /api/v1/workers`): `enabled` is PHP_WORKERS, `projects` the PHP domains. */
  workers: { enabled: false, list: [] as Worker[], projects: [] as WorkerProject[] },
  /**
   * Scheduled tasks of the machine (`GET /api/v1/cron`), run by the daemon. `changes` counts its `cron` events (a task
   * saved, started, ended…): an open history reads its runs again. `supported`: false with a daemon older than them.
   */
  cron: { supported: true, list: [] as CronTask[], timezone: '', home: '', changes: 0 },
  /**
   * Secrets of the projects (`GET /api/v1/secrets`), without their values: `projects` are those that have some, and
   * `shared`; `clones` those a value can be kept for. `supported`: false with a daemon older than them.
   */
  secrets: { supported: true, list: [] as Secret[], projects: [] as string[], clones: [] as SecretClone[] },
  access: { sessions: [] as Session[], log: [] as AccessEvent[], passwordSet: false, remoteActive: false, remoteUrl: '', remoteUrls: [] as string[] },
  /** Site Caddyfiles read by the editor (`GET /api/v1/hosts/{name}/caddyfile`). */
  siteFiles: {} as Record<string, { path: string; content: string; template: string; modified: boolean }>,
  connection: { mode: 'remote' as 'local' | 'remote', host: '', address: '', client: '', signedIn: true },
  app: { version: '', latest: null as string | null },
  /** The machine of the instance in detail (`GET /api/v1/host/system`), read by the Machine page. */
  system: null as HostSystem | null,
  prefs: loadPrefs(),
})

function loadPrefs(): Prefs {
  try {
    const p = localStorage.getItem('fm-prefs')
    // `lang` (before the translations, when the choice was only simulated) is dropped: the system language applies.
    const { lang: _lang, ...saved } = p ? JSON.parse(p) : {}
    return { ...DEFAULT_PREFS, ...saved }
  } catch {
    return { ...DEFAULT_PREFS }
  }
}

export const state = reactive(blank())
setLanguage(state.prefs.language)

// ---------- Notifications (wired to Nuxt UI's useToast() in App.vue) ----------
type ToastKind = 'success' | 'error' | 'warning' | 'info'
type Notify = (t: {
  id?: string; title: string; description?: string | (() => VNode); color?: ToastKind | 'neutral'; icon?: string; duration?: number
  ui?: Record<string, string>; progress?: boolean; 'onUpdate:open'?: (open: boolean) => void
}) => void
let notify: Notify = () => {}
let dismiss: (id: string) => void = () => {}
export function bindNotifier(n: Notify, d: (id: string) => void) { notify = n; dismiss = d }

export function toast(color: ToastKind, title: string, description?: string) {
  if (!state.prefs.notifications && color !== 'error') return
  notify({ title, description, color, icon: TOAST_ICON[color], duration: color === 'error' ? 7000 : 4500 })
}

const TOAST_ICON: Record<ToastKind, string> = { success: 'i-lucide-circle-check', error: 'i-lucide-circle-alert', warning: 'i-lucide-triangle-alert', info: 'i-lucide-info' }

let seq = 0
/**
 * Persistent toast following a daemon operation: each step replaces the description, then it turns into the result
 * in place, with its duration. Replacing it with a new toast overlapped two animations (leave and enter) and made the
 * stack jump.
 */
function progressToast(title: string, description: string) {
  const id = `p-${++seq}`
  const show = (d: string) => notify({ id, title, description: d, color: 'neutral', icon: 'i-lucide-loader-circle', duration: 0, ui: { icon: 'animate-spin' } })
  show(description)
  return {
    step: (d: string) => show(d),
    done: (color: ToastKind, title: string, d: string) => {
      // Notifications turned off (Settings): only a failure stays displayed. Nuxt UI ignores removing a toast updated
      // in the same tick: the removal waits for the next one.
      if (!state.prefs.notifications && color !== 'error') { void nextTick(() => dismiss(id)); return }
      notify({ id, title, description: d, color, icon: TOAST_ICON[color], duration: color === 'error' ? 7000 : 4500, ui: { icon: '' } })
    },
  }
}

/**
 * Downloads a file through the app (shell.saveUrl: the S3 objects in the mobile app) under a toast of its progress:
 * received, of how much, the percentage and the time elapsed, until the share sheet opens. Dismissing the toast asks
 * whether to cancel (DownloadCancel.vue): yes stops the download and says so, no shows the toast again and the
 * download goes on.
 */
export async function downloadFile(name: string, url: string) {
  const save = shell.saveUrl
  if (!save) return
  const controller = new AbortController()
  const started = Date.now()
  let received = 0
  let total = 0
  /** Id of the toast shown; empty while dismissed (a new one if the download goes on). */
  let id = ''
  let over = false
  let asking = false
  const show = () => {
    if (over || asking) return
    id ||= `d-${++seq}`
    const elapsed = Date.now() - started
    notify({
      id, title: t('s3Objects.downloading'), color: 'neutral', icon: 'i-lucide-loader-circle', duration: 0, progress: false,
      description: () => h(DownloadToast, { name, received, total, elapsed }), ui: { icon: 'animate-spin' },
      'onUpdate:open': (open) => { if (!open) void dismissed() },
    })
  }
  const dismissed = async () => {
    if (over || asking) return
    id = ''
    asking = true
    const cancel = await askCancelDownload(name)
    asking = false
    if (over) return
    if (cancel) controller.abort()
    else show()
  }
  // The time goes on between two progress events.
  const clock = setInterval(show, 1000)
  const finish = () => {
    if (over) return
    over = true
    clearInterval(clock)
    if (cancelPrompt.open && cancelPrompt.name === name) answerCancelDownload(false)
    const gone = id
    if (gone) void nextTick(() => dismiss(gone))
  }
  show()
  try {
    await save(name, url, {
      signal: controller.signal,
      onProgress: (r, size, done) => {
        received = r
        total = size
        // Downloaded: the toast leaves for the share sheet.
        if (done) finish()
        else show()
      },
    })
    finish()
  } catch (e) {
    finish()
    if (controller.signal.aborted) toast('info', t('s3Objects.downloadCancelled'), name)
    else toast('error', t('s3Objects.downloadFailed'), e instanceof Error ? e.message : String(e))
  }
}

// ---------- Password for destructive actions ----------
/**
 * Remotely, a destructive action asks for the password again (X-FM-Password). ConfirmModal collects it along with the
 * confirmation: it is kept for the next request. Without it, the API client asks for it on the 428 response.
 */
let pendingPassword = ''
export function checkPassword(password: string) {
  pendingPassword = password
  return true
}
const takePassword = () => {
  const p = pendingPassword
  pendingPassword = ''
  return p || undefined
}

// ---------- Derived ----------
export const active = computed(() => state.domains.filter((d) => !d.archived))
export const archived = computed(() => state.domains.filter((d) => d.archived))
export const running = computed(() => state.containers.filter((c) => c.status === 'running'))
export const phpVersions = computed(() => [...new Set(active.value.filter((d) => d.php && d.kind !== 'alias').map((d) => d.php!))].sort())

export const aliasTarget = (d: Domain) => (d.kind === 'alias' ? state.domains.find((x) => x.name === d.aliasOf) : undefined)
export const isProxied = (d: Domain) => d.kind === 'proxy' || aliasTarget(d)?.kind === 'proxy'
/** The Node.js app serving a domain, or the target of an alias. */
export const nodeApp = (d: Domain) => d.node ?? aliasTarget(d)?.node
export const envLabel = (d: Domain) => (nodeApp(d) ? `Node.js ${nodeApp(d)!.version}` : isProxied(d) ? t('labels.env.proxy') : d.kind === 'static' ? t(d.spa ? 'labels.env.staticSpa' : 'labels.env.static') : `PHP ${d.php}`)
export const domainIcon = (d: Domain) => (d.kind === 'node' ? 'i-lucide-hexagon' : d.kind === 'proxy' ? 'i-lucide-arrow-up-right' : d.kind === 'static' ? 'i-lucide-file-code-2' : 'i-lucide-globe')
export const servedPath = (d: Domain) => `${PROJECTS_ROOT}/${d.node?.directory ?? d.root ?? defaultRoot(d.name, d.kind === 'static')}`
/** Only PHP projects and static hosts have their own Caddyfile. */
export const hasSiteCaddyfile = (d: Domain) => d.kind === 'php' || d.kind === 'static'
export const restoreCommand = (d: Domain, php?: Php) => `restore-host ${d.name} ${d.kind === 'static' ? '--static' : `--php ${php ?? d.php}`}`

export function containerFor(d: Domain): Container | undefined {
  const app = nodeApp(d)
  if (app) return state.containers.find((c) => c.id === app.container)
  return isProxied(d) || d.kind === 'static' ? state.containers.find((c) => c.kind === 'caddy') : state.containers.find((c) => c.php === (aliasTarget(d)?.php ?? d.php))
}

export function domainStatus(d: Domain): DomainStatus {
  const caddy = state.containers.find((c) => c.kind === 'caddy')
  const c = containerFor(d)
  if (caddy?.status === 'stopped' || !c || c.status === 'stopped') return 'offline'
  if (caddy?.status === 'restarting' || c.status === 'restarting') return 'restarting'
  return 'online'
}

export const serviceEnabled = (s: ServiceName) => state.config[SERVICES[s].key] === 'true'
const serviceBusy = reactive<Partial<Record<ServiceName, boolean>>>({})
export const isServiceBusy = (s: ServiceName) => !!serviceBusy[s]

// ---------- API response conversion ----------
/** Daemon container → POC row (label, kind, port read from the settings). */
function toContainer(c: ApiContainer, prev?: Container): Container {
  const cfg = state.config
  const base = { id: c.name, cpu: prev?.cpu ?? 0, mem: prev?.mem ?? 0, status: (c.state === 'running' ? 'running' : c.state === 'restarting' ? 'restarting' : 'stopped') as ContainerStatus }
  const php = /^frankenphp-(\d\.\d)$/.exec(c.name)?.[1] as Php | undefined
  if (php) return { ...base, kind: 'php', php, label: 'FrankenPHP', port: '' }
  const domain = /^franken-node-(.+)$/.exec(c.name)?.[1]
  if (domain) return { ...base, kind: 'node', label: domain, port: String(state.domains.find((d) => d.name === domain)?.node?.port ?? '') }
  const known: Record<string, [ContainerKind, string, string]> = {
    'franken-caddy-proxy': ['caddy', 'Reverse proxy', `${cfg.WEB_HTTP_PORT || 80} / :${cfg.WEB_HTTPS_PORT || 443}`],
    franken_redis: ['redis', 'Redis', cfg.REDIS_PORT || '6379'],
    franken_soketi: ['soketi', 'Soketi', cfg.SOKETI_PORT || '6001'],
    franken_s3: ['s3', 'Garage (S3)', cfg.S3_ADMIN_PORT || '3903'],
    franken_s3_gateway: ['s3', t('labels.containers.s3Gateway'), cfg.S3_PORT || '3900'],
    franken_mariadb: ['mariadb', 'MariaDB', cfg.DB_PORT || '3306'],
    franken_mysql: ['mariadb', 'MySQL', cfg.MYSQL_PORT || '3307'],
    franken_postgresql: ['postgres', 'PostgreSQL', cfg.POSTGRES_PORT || '5432'],
    franken_phpmyadmin: ['admin', 'phpMyAdmin', cfg.PMA_PORT || '8080'],
    franken_pgadmin: ['admin', 'pgAdmin', cfg.PGADMIN_PORT || '8081'],
  }
  const [kind, label, port] = known[c.name] ?? ['admin', c.name, '']
  return { ...base, kind, label, port }
}

/** Active (/status) and archived (/hosts/archived) hosts → POC domains. */
function toDomains(hosts: Status['hosts'], archives: { domain: string; kind: string; php?: string }[]): Domain[] {
  const out: Domain[] = hosts.map((h) => ({
    name: h.name, kind: h.kind, php: h.php as Php | undefined, root: h.root || undefined, spa: h.spa,
    target: h.kind === 'proxy' ? h.target : undefined, aliasOf: h.kind === 'alias' ? h.target : undefined,
    websocket: h.websocket, node: h.node, archived: false,
  }))
  // An alias follows the PHP version of its target.
  out.forEach((d) => { if (d.kind === 'alias') d.php = out.find((x) => x.name === d.aliasOf)?.php })
  for (const a of archives) {
    if (out.some((d) => d.name === a.domain)) continue
    out.push({ name: a.domain, kind: a.kind === 'static' ? 'static' : 'php', php: a.php as Php | undefined, archived: true })
  }
  return out
}

/** "52.3MiB" → bytes. */
function bytes(s: string) {
  const m = /([\d.]+)\s*([KMGT]?i?B)/i.exec(s)
  if (!m) return 0
  const unit = m[2]!.toUpperCase()
  const pow = { B: 0, KB: 1, KIB: 1, MB: 2, MIB: 2, GB: 3, GIB: 3, TB: 4, TIB: 4 }[unit] ?? 0
  return parseFloat(m[1]!) * (unit.includes('I') ? 1024 : 1000) ** pow
}

// ---------- Connection to an instance ----------
let api: Client | null = null
let events: EventStream | null = null
let logStream: EventStream | null = null
let timers: ReturnType<typeof setInterval>[] = []
let refreshSoon: ReturnType<typeof setTimeout> | undefined
let mailSoon: ReturnType<typeof setTimeout> | undefined
let cronSoon: ReturnType<typeof setTimeout> | undefined
let secretsSoon: ReturnType<typeof setTimeout> | undefined
/** Retry after a failed refresh (daemon gone): sooner than the 30 s poll, backing off up to RETRY_MAX. */
let retryTimer: ReturnType<typeof setTimeout> | undefined
let retryDelay = 0
const RETRY_MIN = 2_000
const RETRY_MAX = 30_000
let logSeq = 0
/** Last timestamp read per container: a reopened stream sends back its last lines, already displayed. */
let lastLogAt: Record<string, string> = {}

/** Source of a log line: a container, the mail server (`mail`), a worker process (`worker-<id>_<process>`) or a task (`cron-<id>`). */
const sourceOf = (name: string) => {
  if (name === 'mail') return t('logs.sources.mail')
  const worker = /^worker-(\d+)_\d+$/.exec(name)
  if (worker) {
    const w = state.workers.list.find((x) => x.id === Number(worker[1]))
    return w ? `${w.domain} · ${w.name}` : t('logs.sources.worker', { id: worker[1] })
  }
  const task = /^cron-(\d+)$/.exec(name)
  if (task) return t('logs.sources.cron', { name: state.cron.list.find((x) => x.id === Number(task[1]))?.name ?? task[1]! })
  const c = state.containers.find((x) => x.id === name)
  return !c ? name : c.kind === 'php' ? `PHP ${c.php}` : c.kind === 'caddy' ? 'Caddy' : c.label
}

function pushLog(level: LogLevel, source: string, msg: string, at = new Date()) {
  state.logs.unshift({ id: ++logSeq, time: formatTime(at, { hour12: false }), level, source, msg })
  if (state.logs.length > 400) state.logs.length = 400
}

/**
 * ANSI escape sequences (colours, styles) that some services write to their logs even without a terminal (Garage:
 * `ESC[2m…ESC[0m`). The ESC control character is invisible on a desktop but drawn as an empty box on phones.
 */
const ANSI = /\x1b\[[0-?]*[ -/]*[@-~]|\x1b[@-_]/g

/** `docker logs` line → log entry: Caddy JSON, or text whose level is guessed. */
function parseLine(container: string, raw: string, time: string) {
  const line = raw.replace(ANSI, '')
  let level: LogLevel = /\b(error|fatal|panic|exception|critical)\b/i.test(line) ? 'ERROR' : /\bwarn(ing)?\b/i.test(line) ? 'WARN' : 'INFO'
  let msg = line
  if (line.startsWith('{')) {
    try {
      const j = JSON.parse(line) as { level?: string; msg?: string; request?: { method?: string; host?: string; uri?: string }; status?: number }
      level = j.level === 'error' || j.level === 'fatal' ? 'ERROR' : j.level === 'warn' ? 'WARN' : 'INFO'
      msg = j.request ? `${j.request.method} https://${j.request.host}${j.request.uri} ${j.status ?? ''}`.trim() : j.msg ?? line
    } catch { /* line kept as is */ }
  }
  pushLog(level, sourceOf(container), msg, time ? new Date(time) : new Date())
}

export async function refresh() {
  if (!api) return
  try {
    const [host, status, list, archives, settings] = await Promise.all([
      api.get<HostInfo>('/api/v1/host'),
      api.get<Status>('/api/v1/status'),
      api.get<ApiContainer[]>('/api/v1/containers'),
      api.get<ApiResponse<'/api/v1/hosts/archived'>>('/api/v1/hosts/archived'),
      api.get<ApiSetting[]>('/api/v1/settings?show_secrets=true'),
    ])
    // In place: some pages keep a reference to state.config.
    for (const k of Object.keys(state.config)) if (!settings.some((x) => x.key === k)) delete state.config[k]
    for (const x of settings) state.config[x.key] = x.value
    if (!CONFIG_DEFS.length) CONFIG_DEFS.push(...settings.map(toConfigDef))
    if (state.stack !== 'starting' && state.stack !== 'stopping') state.stack = status.running ? 'running' : 'stopped'
    state.domains = toDomains(status.hosts, archives)
    state.containers = list.map((c) => toContainer(c, state.containers.find((x) => x.id === c.name)))
    Object.assign(state.connection, { host: host.hostname, address: host.lan_ip ?? '' })
    state.app.version = host.version
    installSettled(host.version)
    state.dns.ip = host.lan_ip ?? ''
    state.dns.port = Number(state.config.DNS_PORT) || 53
    // A daemon without the field (older release) is assumed to reach Docker.
    state.docker = status.docker !== false
    const recovering = !!state.error || retryDelay > 0
    state.error = ''
    clearTimeout(retryTimer)
    retryTimer = undefined
    retryDelay = 0
    reopenStreams(recovering)
    void refreshExtras()
  } catch (e) {
    // 401: the session is gone, the host signs in again (setUnauthorizedHandler).
    if (e instanceof ApiError && e.status === 401) return
    state.error = e instanceof Error ? e.message : String(e)
    scheduleRetry()
  } finally {
    state.loaded = true
  }
}

/** LAN DNS and CA sharing: secondary, without blocking the display. */
async function refreshExtras() {
  if (!api) return
  const [dns, clients, ca, certs, mail] = await Promise.all([
    api.get<ApiResponse<'/api/v1/dns'>>('/api/v1/dns').catch(() => null),
    api.get<ApiResponse<'/api/v1/dns/clients'>>('/api/v1/dns/clients').catch(() => null),
    api.get<ApiResponse<'/api/v1/ca'>>('/api/v1/ca').catch(() => null),
    // An older daemon has no such route: every certificate is then a mkcert one.
    api.get<ApiResponse<'/api/v1/certificates'>>('/api/v1/certificates').catch(() => null),
    // An older daemon has no mail server.
    api.get<ApiResponse<'/api/v1/mail/server'>>('/api/v1/mail/server').catch(() => null),
  ])
  void loadCron().catch(() => {})
  if (mail) Object.assign(state.mail, { running: mail.running, error: mail.error ?? '' })
  if (certs) state.ssl.own = Object.fromEntries(certs.map((c) => [c.host, { issuer: c.issuer ?? '', expires: c.expires ? Date.parse(c.expires) : 0, path: c.cert_path, keyPath: c.key_path }]))
  if (dns) {
    Object.assign(state.dns, {
      enabled: dns.enabled, status: dns.running ? 'running' : 'stopped',
      // An older daemon gives neither: one address, pinned or detected.
      records: dns.records ?? [state.config.DNS_IP || state.dns.ip].filter(Boolean),
      addresses: dns.addresses ?? (state.dns.ip ? [{ interface: '', ip: state.dns.ip }] : []),
    })
  }
  if (clients) state.dns.connected = clients.connected
  if (ca) {
    // The daemon gives the URL (its LAN address); an older one only the port: same URL, on the host's LAN address.
    const port = ca.port ?? 0
    const url = ca.url || (ca.sharing && port && state.connection.address ? `http://${state.connection.address}:${port}/` : '')
    Object.assign(state.ssl, { caShared: ca.sharing, caPort: port, caUrl: ca.sharing ? url : '' })
  }
  Object.assign(state.dns, { listen: state.config.DNS_LISTEN_IP || '0.0.0.0', upstream: state.config.DNS_UPSTREAM ?? '' })
}

async function refreshStats() {
  if (!api || state.stack !== 'running') {
    state.cpuHistory = [...state.cpuHistory.slice(1), 0]
    return
  }
  const list = await api.get<Stat[] | null>('/api/v1/stats').catch(() => null)
  if (!list) return
  let used = 0
  let total = 0
  for (const s of list) {
    const c = state.containers.find((x) => x.id === s.name)
    const [u, max] = s.mem_usage.split('/')
    const mb = bytes(u ?? '') / 1024 ** 2
    if (c) Object.assign(c, { cpu: Math.round(s.cpu_percent * 10) / 10, mem: Math.round(mb) })
    used += mb
    total = Math.max(total, bytes(max ?? '') / 1024 ** 3)
  }
  const cpu = Math.round(list.reduce((a, s) => a + s.cpu_percent, 0))
  state.cpuHistory = [...state.cpuHistory.slice(1), cpu]
  state.memGo = Math.round((used / 1024) * 10) / 10
  state.memTotalGo = Math.round(total * 10) / 10
}

/** Log stream of all containers: feeds the recent activity and the Logs page. */
let logsReadyTimer: ReturnType<typeof setTimeout> | undefined
function openLogs() {
  logStream?.close()
  clearTimeout(logsReadyTimer)
  // The mail server and the tasks run with the daemon, the stack stopped too
  if (!api || (state.stack !== 'running' && !state.mail.running && !state.cron.list.length)) { state.logsReady = true; return }
  // The names of the workers, for the sources of their lines
  if (state.config.PHP_WORKERS === 'true') void loadWorkers().catch(() => {})
  logStream = api.stream('/api/v1/logs', { tail: '30' })
  // The last lines come at once; a quiet stack sends none: the lists stop waiting after a moment.
  logsReadyTimer = setTimeout(() => { state.logsReady = true }, 2500)
  logStream.addEventListener('log', (e) => {
    state.logsReady = true
    const l = JSON.parse((e as MessageEvent).data) as LogLine
    const last = lastLogAt[l.container]
    if (last && l.time && l.time <= last) return
    if (l.time) lastLogAt[l.container] = l.time
    if (state.prefs.autoRefresh) parseLine(l.container, l.line, l.time)
  })
}

/** The daemon did not answer: refresh again after a growing delay (2 s, 4 s… 30 s). */
function scheduleRetry() {
  if (!api || retryTimer) return
  retryDelay = Math.min(retryDelay ? retryDelay * 2 : RETRY_MIN, RETRY_MAX)
  retryTimer = setTimeout(() => {
    retryTimer = undefined
    void refresh()
  }, retryDelay)
}

/**
 * Reopens the event stream when closed for good; after an outage (daemon restarted, updated), also the streams still
 * reconnecting, and the log stream.
 */
function reopenStreams(recovering: boolean) {
  if (!api) return
  if (!events || events.readyState === EventSource.CLOSED || (recovering && events.readyState !== EventSource.OPEN)) openEvents()
  if (recovering && state.stack === 'running' && logStream?.readyState !== EventSource.OPEN) openLogs()
}

/** Daemon event stream: operations, container and Docker changes. */
function openEvents() {
  events?.close()
  if (!api) return
  const es = api.stream('/api/v1/events')
  events = es
  // Set by an error: messages may have been missed, the state is read again once reconnected.
  let stale = false
  es.onopen = () => {
    state.live = true
    if (stale) {
      void refresh()
      if (installFrom) void loadUpdates()
    }
    stale = false
  }
  es.onerror = () => {
    state.live = false
    stale = true
    // Closed for good (daemon restarted without the session…), or reconnecting: either way, check the daemon.
    if (es.readyState === EventSource.CLOSED && events === es) events = null
    scheduleRetry()
  }
  es.addEventListener('containers', (e) => {
    const list = JSON.parse((e as MessageEvent).data) as ApiContainer[]
    state.containers = list.map((c) => toContainer(c, state.containers.find((x) => x.id === c.name)))
  })
  es.addEventListener('docker', (e) => {
    const { reachable } = JSON.parse((e as MessageEvent).data) as Schema<'DockerState'>
    if (reachable === state.docker) return
    state.docker = reachable
    // Stack state and log stream follow Docker.
    void refresh().then(openLogs)
  })
  es.addEventListener('operation', (e) => {
    const op = JSON.parse((e as MessageEvent).data) as Operation
    if (op.status === 'succeeded' || op.status === 'failed') {
      clearTimeout(refreshSoon)
      refreshSoon = setTimeout(() => { void refresh().then(openLogs) }, 400)
    }
  })
  // A message kept, read or deleted: the mail page reads its lists again (debounced, a burst of messages is one read).
  es.addEventListener('mail', () => {
    clearTimeout(mailSoon)
    mailSoon = setTimeout(() => {
      state.mail.changes++
      if (state.pageData.mail) void loadMail().catch(() => {})
    }, 300)
  })
  // A scheduled task saved, started or ended.
  es.addEventListener('cron', () => {
    clearTimeout(cronSoon)
    cronSoon = setTimeout(() => {
      state.cron.changes++
      void loadCron().catch(() => {})
    }, 200)
  })
  // A secret stored or deleted, from here, another device or the CLI's daemon.
  es.addEventListener('secrets', () => {
    clearTimeout(secretsSoon)
    secretsSoon = setTimeout(() => { if (state.pageData.secrets) void loadSecrets().catch(() => {}) }, 200)
  })
  // An update asked from the dashboard started, or failed (a successful one replaces the daemon).
  es.addEventListener('update', () => void loadUpdates())
  es.addEventListener('paired', (e) => onPaired(JSON.parse((e as MessageEvent).data) as PairedEvent))
  es.addEventListener('event', (e) => {
    const ev = JSON.parse((e as MessageEvent).data) as OpEvent
    if (ev.message && ev.kind !== 'output') pushLog(ev.level === 'error' ? 'ERROR' : ev.level === 'warning' ? 'WARN' : 'INFO', 'FrankenManager', ev.message)
  })
}

/** Opens an instance: state reset, then read, event stream and refreshes. */
export function connect(inst: Instance, opts: { mode?: 'local' | 'remote'; client?: string } = {}) {
  disconnect()
  const prefs = state.prefs
  Object.assign(state, blank(), { prefs })
  lastLogAt = {}
  // Local: destructive actions do not ask for the password again (ConfirmModal does not show its field).
  state.connection.mode = opts.mode ?? 'remote'
  state.connection.client = opts.client ?? t('labels.appClient')
  api = client(inst)
  instanceId = inst.id
  resetUpdates()
  resetPairing()
  resume()
}

/** Resumes the streams (opening, back to the foreground). */
export function resume() {
  if (!api) return
  pause()
  openEvents()
  void refresh().then(() => { openLogs(); void refreshStats() })
  timers = [setInterval(refreshStats, 5_000), setInterval(refresh, 30_000)]
  updateReminder = true
  void loadUpdates()
  timers.push(setInterval(() => void loadUpdates(), UPDATE_POLL_MS))
}

/**
 * Same instance, new session (local re-sign-in after a daemon restart lost it): the state is kept, the requests and
 * streams go on with the new token.
 */
export function reconnect(inst: Instance) {
  api = client(inst)
  resume()
}

/** Suspends the streams (background) without forgetting the instance. */
export function pause() {
  events?.close()
  logStream?.close()
  events = logStream = null
  state.live = false
  timers.forEach(clearInterval)
  timers = []
  clearTimeout(refreshSoon)
  clearTimeout(retryTimer)
  retryTimer = undefined
  retryDelay = 0
}

export function disconnect() {
  pause()
  api = null
}

// ---------- Actions ----------
/**
 * Starts a daemon operation (202 response) and follows it to the end in a progress toast. Returns the operation's
 * error, null if it succeeded.
 */
async function operate(title: string, submit: (c: Client) => Promise<Operation>, success: string): Promise<string | null> {
  if (!api) return t('errors.noInstance')
  const c = api
  const p = progressToast(title, t('store.progress.sending'))
  try {
    const op = await submit(c)
    p.step(t('store.progress.queued'))
    const done = await c.wait(op, (o) => p.step(lastMessage(o) ?? t('store.progress.running')))
    if (done.status === 'failed') {
      const err = done.error || lastMessage(done) || t('errors.failed')
      p.done('error', title, err)
      return err
    }
    p.done('success', title, lastMessage(done) ?? success)
    return null
  } catch (e) {
    const err = e instanceof Error ? e.message : String(e)
    p.done('error', title, e instanceof ApiError && e.status === 403 && /password|passe/i.test(err) ? t('errors.wrongPassword') : err)
    return err
  } finally {
    void refresh()
  }
}

async function startStack() {
  state.stack = 'starting'
  await operate(t('store.stack.start'), (c) => c.post('/api/v1/stack/start', {}), t('store.stack.started'))
  state.stack = 'stopped'
  await refresh()
  openLogs()
}

async function stopStack() {
  state.stack = 'stopping'
  const password = takePassword()
  await operate(t('store.stack.stop'), (c) => c.post('/api/v1/stack/stop', {}, { action: t('store.stack.stopAction'), password }), t('store.stack.stopped'))
  state.stack = 'running'
  await refresh()
}

async function restartStack() {
  state.stack = 'starting'
  await operate(t('store.stack.restart'), (c) => c.post('/api/v1/stack/restart', {}), t('store.stack.restarted'))
  state.stack = 'stopped'
  await refresh()
  openLogs()
}

async function restartContainer(id: string, opts: { rebuild?: boolean; action?: 'restart' | 'stop' | 'start' } = {}) {
  if (opts.rebuild) {
    // `frankenmanager restart --caddy --build`: the images of every active PHP version and Node.js app are rebuilt,
    // their containers recreated, then the FrankenPHP containers and the reverse proxy restart; the other services
    // keep running.
    for (const c of state.containers) if (c.kind === 'php' || c.kind === 'node') c.status = 'restarting'
    await operate(t('store.rebuild.title'), (cl) => cl.post('/api/v1/stack/restart', { targets: ['caddy'], build: true }), t('store.rebuild.done'))
    return
  }
  const action = opts.action ?? 'restart'
  // The POC names the reverse proxy "caddy"; its container is franken-caddy-proxy.
  if (id === 'caddy') id = state.containers.find((x) => x.kind === 'caddy')?.id ?? id
  const c = state.containers.find((x) => x.id === id)
  if (c && action !== 'stop') c.status = 'restarting'
  await operate(t(`store.container.${action}`, { id }), (cl) => cl.post(`/api/v1/containers/${encodeURIComponent(id)}/${action}`, {}, { action: t('store.container.stopAction', { id }) }), t('store.done'))
}

async function addProject(p: NewProject): Promise<FieldErrors | null> {
  if (!DOMAIN_RE.test(p.name)) return { name: t('errors.domain.test', { example: 'blog.test' }) }
  if (state.domains.some((d) => d.name === p.name && !d.archived)) return { name: t('errors.domain.exists') }
  if (p.alias && !DOMAIN_RE.test(p.alias)) return { alias: t('errors.domain.test', { example: 'www.blog.test' }) }
  const isStatic = p.type === 'static'
  const body = p.type === 'node'
    ? { domains: [p.name], node: nodeInput({ ...p.node, directory: p.root }) }
    : { domains: [p.name], root: p.root.trim(), ...(isStatic ? { static: true, spa: p.spa } : { php: p.php }) }
  const done = p.type === 'node' ? t('store.node.added', { name: p.name }) : t('store.project.ready', { name: p.name })
  const err = await operate(t(isStatic ? 'store.project.addStatic' : 'store.project.create'), (c) => c.post('/api/v1/hosts', body), done)
  if (err) return (p.type === 'node' && nodeErrors(err)) || (/root|dossier|folder|director/i.test(err) ? { root: err } : { name: err })
  if (p.alias) {
    const aErr = await addAlias(p.name, p.alias)
    if (aErr) return { alias: aErr }
  }
  return null
}

/** The body of a Node.js app: the empty fields are left out, read from the project or unchanged. */
function nodeInput(f: NodeForm): Schema<'NodeInput'> {
  const directory = f.directory.trim(), command = f.command.trim(), port = Number(f.port)
  return { ...(directory && { directory }), ...(f.version && { version: f.version }), ...(command && { command }), ...(port && { port }) }
}

/** The field of the form an error of the daemon is about, null for none in particular. */
function nodeErrors(err: string): FieldErrors | null {
  if (/command|script|package\.json/i.test(err)) return { command: err }
  return /\bport\b/i.test(err) ? { port: err } : null
}

/** Changes how a Node.js app runs; its container is recreated. */
async function updateNode(name: string, f: NodeForm): Promise<FieldErrors | null> {
  const err = await operate(t('store.node.update'), (c) => c.put(`/api/v1/hosts/${encodeURIComponent(name)}/node`, nodeInput(f)), t('store.node.updated', { name }))
  return err ? nodeErrors(err) ?? { directory: err } : null
}

async function addAlias(target: string, alias: string): Promise<string | null> {
  if (!DOMAIN_RE.test(alias)) return t('errors.domain.test', { example: 'www.blog.test' })
  return operate(t('store.alias.add'), (c) => c.post(`/api/v1/hosts/${encodeURIComponent(target)}/aliases`, { aliases: [alias] }), t('store.alias.added', { alias, target }))
}

async function archiveDomain(name: string) {
  const password = takePassword()
  const d = state.domains.find((x) => x.name === name)
  // A Node.js app has no site file to archive.
  const isNode = d?.kind === 'node'
  await operate(
    t(d?.kind === 'alias' ? 'store.alias.remove' : isNode ? 'store.node.remove' : 'store.domain.archive'),
    (c) => c.post('/api/v1/hosts/remove', { domains: [name] }, { action: t(isNode ? 'store.deleteAction' : 'store.domain.archiveAction', { name }), password }),
    t(isNode ? 'store.node.removed' : 'store.domain.archived', { name }),
  )
}

async function restoreDomain(name: string, php?: Php) {
  const d = state.domains.find((x) => x.name === name)
  const body = d?.kind === 'static' ? { domains: [name], static: true } : { domains: [name], php: php ?? d?.php ?? '' }
  await operate(t('store.domain.restore'), (c) => c.post('/api/v1/hosts/restore', body), t('store.domain.restored', { name }))
}

async function switchPhp(name: string, php: Php) {
  await operate(t('store.php.switch'), (c) => c.put(`/api/v1/hosts/${encodeURIComponent(name)}/php`, { php }), t('store.php.switched', { name, php }))
}

/** One domain (`…/certificate`), or all of them (`restart --force-ssl`). */
async function regenerateCert(name: string | 'all') {
  state.ssl.regenerating = name
  if (name === 'all') await operate(t('store.ssl.regenerate'), (c) => c.post('/api/v1/stack/restart', { force_ssl: true }), t('store.ssl.allRegenerated'))
  else await operate(t('store.ssl.regenerate'), (c) => c.post(`/api/v1/hosts/${encodeURIComponent(name)}/certificate`, {}), t('store.ssl.regenerated', { name }))
  state.ssl.regenerating = null
}

/** Serves a host with a certificate of one's own; the error is returned for the form, null when done. */
async function setCertificate(name: string, source: CertSource): Promise<string | null> {
  const err = await operate(t('store.ssl.own'), (c) => c.put(`/api/v1/hosts/${encodeURIComponent(name)}/certificate`, source), t('store.ssl.ownSet', { name }))
  await refreshExtras()
  return err
}

/** Back to the mkcert certificate. */
async function resetCertificate(name: string) {
  state.ssl.regenerating = name
  await operate(t('store.ssl.ownReset'), (c) => c.del<Operation>(`/api/v1/hosts/${encodeURIComponent(name)}/certificate`), t('store.ssl.regenerated', { name }))
  await refreshExtras()
  state.ssl.regenerating = null
}

async function setService(name: ServiceName, on: boolean): Promise<string | null> {
  serviceBusy[name] = true
  const err = await operate(t(on ? 'store.service.enable' : 'store.service.disable', { service: SERVICES[name].label }), (c) => c.put(`/api/v1/services/${name}`, { enabled: on }), t('store.done'))
  serviceBusy[name] = false
  return err
}

function savePrefs(p: Prefs) {
  state.prefs = { ...p }
  try { localStorage.setItem('fm-prefs', JSON.stringify(p)) } catch { /* storage unavailable */ }
}

// =====================================================================================================================
// Rest of the POC dashboard: DNS, SSL, Redis, databases, S3, Caddyfiles, configuration, remote access.
// =====================================================================================================================

/** LAN DNS device (`/api/v1/dns/clients?all=true`). */
export interface DnsClient { ip: string; name?: string; mac?: string; privateMac?: boolean; lastSeen: number; queries: number }
export const DNS_CLIENT_WINDOW_MS = 5 * 60_000
export const clock = ref(Date.now())
setInterval(() => { clock.value = Date.now() }, 5000)
export const dnsClientsConnected = computed(() => state.dnsClients.filter((c) => clock.value - c.lastSeen < DNS_CLIENT_WINDOW_MS))

export interface RedisKey { key: string; type: string; size: string; ttl: number }
export type DbEngine = 'MariaDB' | 'MySQL' | 'PostgreSQL'
export interface Db { name: string; engine: DbEngine; size: number; user: string }
export interface DbUser { name: string; engine: DbEngine; host: string; database?: string }
export interface S3Bucket { name: string; public: boolean; objects: number; publicObjects: number; policy: boolean; size: number }
export interface S3Key { id: string; name: string; bucket: string; readOnly: boolean; secret: string }
/** `publicVia`: what makes it public (the public bucket, the bucket policy or its ACL). */
export interface S3Object { key: string; size: number; modified: number; public: boolean; publicVia?: 'bucket' | 'policy' | 'acl'; url?: string }
/** A folder everyone reads through the bucket policy: `rule` when it has its own rule (removable), else a broader statement covers it. */
export interface S3PublicFolder { prefix: string; rule: boolean }
export interface Session { id: string; device: string; ip: string; remote: boolean; created: number; lastSeen: number; current?: boolean }
export interface AccessEvent { at: number; ip: string; event: string; device?: string; remote: boolean }

// ---------- Configuration: definitions taken from the daemon registry (`GET /api/v1/settings`) ----------
export type ConfigType = 'bool' | 'port' | 'text' | 'select' | 'secret'
export interface ConfigDef {
  key: string
  /** Section of the Configuration page (CONFIG_SECTIONS), and its name in the interface language. */
  section: ConfigSection
  group: string
  type: ConfigType
  default: string
  help: string
  options?: string[]
  placeholder?: string
  restart?: boolean
  generated?: boolean
  validate?: (v: string) => string | null
}
type ApiSetting = Schema<'Setting'>

/** Sections of the Configuration page, in order, with their icon (name under labels.configGroups). */
export const CONFIG_SECTIONS = [
  { id: 'general', icon: 'i-lucide-sliders-horizontal' },
  { id: 'services', icon: 'i-lucide-power' },
  { id: 'web', icon: 'i-lucide-server' },
  { id: 'phpImages', icon: 'i-lucide-layers' },
  { id: 'databases', icon: 'i-lucide-database' },
  { id: 'redis', icon: 'i-lucide-zap' },
  { id: 'websocket', icon: 'i-lucide-radio' },
  { id: 's3', icon: 'i-lucide-hard-drive' },
  { id: 'mail', icon: 'i-lucide-mail' },
  { id: 'dns', icon: 'i-lucide-globe' },
  { id: 'dashboard', icon: 'i-lucide-layout-dashboard' },
] as const
export type ConfigSection = (typeof CONFIG_SECTIONS)[number]['id']
/** Setting → section. The switches of the optional services come first: they are only turned on and off here. */
const GROUPS: [RegExp, ConfigSection][] = [
  [/^(REDIS_ENABLED|SOKETI_ENABLED|S3_ENABLED|MAIL_ENABLED|DNS_SERVER|PMA_ENABLED|PGADMIN_ENABLED)$/, 'services'],
  [/^(DB_|MARIADB_|MYSQL_|POSTGRES_|PMA_|PGADMIN_)/, 'databases'], [/^REDIS_/, 'redis'], [/^SOKETI_/, 'websocket'],
  [/^S3_/, 's3'], [/^MAIL_/, 'mail'], [/^DNS_/, 'dns'], [/^(DASHBOARD_|DAEMON_)/, 'dashboard'], [/^WEB_/, 'web'],
  [/^(PHP_IMAGE|PHP_WORKERS|INSTALL_|EXTRA_)/, 'phpImages'],
]
/** Settings from the daemon registry: their description and possible values come from it. */
export const CONFIG_DEFS = reactive<ConfigDef[]>([])
/** Values generated at startup are not known to the app: none is flagged as such. */
export const GENERATED_CONFIG: Record<string, string> = {}
function toConfigDef(s: ApiSetting): ConfigDef {
  const bool = !!s.values && s.values.length === 2 && s.values.includes('true') && s.values.includes('false')
  const type: ConfigType = s.secret ? 'secret' : bool ? 'bool' : s.values?.length ? 'select' : /_PORT$/.test(s.key) ? 'port' : 'text'
  const section = GROUPS.find(([re]) => re.test(s.key))?.[1] ?? 'general'
  return {
    // Getter: the group name follows the interface language.
    key: s.key, section, get group() { return t(`labels.configGroups.${section}`) }, type, default: s.default,
    help: `${s.description}${s.applies ? ` · ${s.applies}` : ''}`, options: s.values, restart: !['now', 'live', 'daemon', 'alias'].includes(s.apply),
  }
}
export const displayConfigValue = (def: ConfigDef, v: string) => (!v ? t('labels.emptyValue') : def.type === 'secret' ? '••••••••' : v)

// ---------- Loading when a page opens ----------
/**
 * A page's own data is only read when opening it (DashboardLayout watches the route). When the instance does not
 * answer, the page keeps its skeletons rather than showing empty lists: the instance is marked unreachable (retried),
 * and the layout reads the page again once it answers.
 */
export async function loadPage(name: string) {
  if (!api) return
  const loaders: Record<string, () => Promise<void>> = {
    dns: loadDns, ssl: refreshExtras, redis: loadRedis, databases: loadDatabases, s3: loadS3, access: loadAccess, overview: loadDatabases,
    mail: loadMail,
    machine: loadSystem,
    projects: loadWorkers,
    cron: loadCron,
    secrets: loadSecrets,
  }
  const failed = await loaders[name]?.().then(() => null, (e: unknown) => e)
  if (failed instanceof ApiError && failed.status === 0) {
    state.error ||= failed.message
    scheduleRetry()
    return
  }
  if (failed) toast('error', t('store.loadFailed'), failed instanceof Error ? failed.message : String(failed))
  // Read, or failed otherwise (reported): the lists show what there is rather than loading forever.
  state.pageData[name] = true
}

export async function loadSystem() {
  if (!api) return
  state.system = await api.get<HostSystem>('/api/v1/host/system')
}

async function loadDns() {
  if (!api) return
  const r = await api.get<ApiResponse<'/api/v1/dns/clients'>>('/api/v1/dns/clients?all=true')
  state.dnsClients = r.devices.map((d) => ({ ip: d.ip, name: d.name || undefined, mac: d.mac || undefined, privateMac: d.randomized_mac, lastSeen: Date.parse(d.last_seen), queries: d.queries }))
  Object.assign(state.dns, { listen: state.config.DNS_LISTEN_IP || '0.0.0.0', upstream: state.config.DNS_UPSTREAM ?? '' })
  await refreshExtras()
}

const REDIS_TYPES = ['string', 'hash', 'list', 'set', 'zset', 'stream']
async function loadRedis(pattern = '*', count = 200) {
  if (!api || !serviceEnabled('redis')) return
  const st = await api.get<ApiResponse<'/api/v1/redis'>>('/api/v1/redis')
  const i = st.info
  // In place: RedisPage keeps a reference to state.redis.
  Object.assign(state.redis, {
    port: Number(state.config.REDIS_PORT) || 6379, version: i?.version ?? '', uptime: i?.uptime_seconds ?? 0, clients: i?.connected_clients ?? 0, keys: i?.keys ?? 0,
    memMB: i ? Math.round((bytes(`${i.used_memory}B`) / 1024 ** 2) * 10) / 10 : 0, hits: i?.hits ?? 0, misses: i?.misses ?? 0,
    hit: i && i.hits + i.misses ? Math.round((i.hits / (i.hits + i.misses)) * 100) : 0,
  })
  if (!st.running) { state.redis.sample = []; return }
  const page = await api.get<ApiResponse<'/api/v1/redis/keys'>>(`/api/v1/redis/keys?pattern=${encodeURIComponent(pattern || '*')}&count=${count}`)
  state.redis.sample = page.keys.map((k) => ({ key: k.name, type: k.type, size: REDIS_TYPES.includes(k.type) ? t(`labels.redisTypes.${k.type}`) : k.type, ttl: k.ttl }))
}
/** `SCAN MATCH` pattern: `*` and `?` as glob (local filter of the keys already read). */
export function redisMatch(pattern: string, key: string) {
  const re = new RegExp(`^${(pattern || '*').replace(/[.+^${}()|[\]\\]/g, '\\$&').replaceAll('*', '.*').replaceAll('?', '.')}$`)
  return re.test(key)
}

const ENGINE_LABEL: Record<string, DbEngine> = { mariadb: 'MariaDB', mysql: 'MySQL', postgresql: 'PostgreSQL' }
/** Database engines of the machine (DB_ENGINES), in that order. */
export const dbEngines = computed<DbEngine[]>(() => (state.config.DB_ENGINES || 'mariadb').split(',')
  .map((e) => ENGINE_LABEL[e.trim().toLowerCase()]).filter((e): e is DbEngine => !!e))
const engineId = (e: DbEngine) => ({ MariaDB: 'mariadb', MySQL: 'mysql', PostgreSQL: 'postgresql' })[e]
async function loadDatabases() {
  if (!api) return
  const r = await api.get<ApiResponse<'/api/v1/databases'>>('/api/v1/databases')
  state.databases = (r.servers ?? []).flatMap((s) => (s.databases ?? []).map((name) => ({ name, engine: ENGINE_LABEL[s.engine] ?? 'MariaDB', size: 0, user: '' })))
  state.dbUsers = (r.servers ?? []).flatMap((s) => (s.users ?? []).map((u) => ({ name: u.name, engine: ENGINE_LABEL[s.engine] ?? 'MariaDB', host: u.host ?? '' })))
  state.adminUrls = r.admin_urls ?? {}
}

export const BUCKET_RE = /^[a-z0-9][a-z0-9-]{1,61}[a-z0-9]$/
export const s3Up = () => state.containers.some((c) => c.id === 'franken_s3_gateway' && c.status === 'running')
export function validateBucket(name: string): string | null {
  if (!name) return t('errors.bucket.required')
  if (!BUCKET_RE.test(name)) return t('errors.bucket.invalid')
  if (state.s3.buckets.some((b) => b.name === name)) return t('errors.bucket.exists', { name })
  return null
}
async function loadS3() {
  if (!api || !serviceEnabled('s3') || !s3Up()) return
  const [buckets, keys] = await Promise.all([
    api.get<ApiResponse<'/api/v1/s3/buckets'>>('/api/v1/s3/buckets'),
    api.get<ApiResponse<'/api/v1/s3/keys'>>('/api/v1/s3/keys'),
  ])
  // In place: S3Page keeps a reference to state.s3.
  state.s3.buckets = buckets.map((b) => ({ name: b.name, public: b.public, objects: b.objects, publicObjects: b.public_objects, policy: b.policy, size: Math.round((b.bytes / 1e6) * 10) / 10 }))
  const own = keys.filter((k) => !k.global && k.grants.length)
  const secrets = await Promise.all(own.map((k) => api!.get<ApiResponse<'/api/v1/s3/keys/{id}'>>(`/api/v1/s3/keys/${k.id}`).catch(() => ({ secret: '' }))))
  state.s3.keys = own.map((k, i) => ({ id: k.id, name: k.name, bucket: k.grants[0]!.bucket, readOnly: !k.grants[0]!.write, secret: secrets[i]!.secret ?? '' }))
}

/** A bucket folder (`?prefix=`): its objects, and its subfolders as "folder/" entries. */
export async function loadObjects(bucket: string, prefix: string) {
  if (!api || !bucket) return
  const page = await api.get<ApiResponse<'/api/v1/s3/buckets/{bucket}/objects'>>(
    `/api/v1/s3/buckets/${encodeURIComponent(bucket)}/objects?prefix=${encodeURIComponent(prefix)}`)
  state.s3.objects[bucket] = [
    ...(page.folders ?? []).map((f) => ({ key: f.endsWith('/') ? f : `${f}/`, size: 0, modified: 0, public: false })),
    ...(page.objects ?? []).map((o) => ({ key: o.key, size: o.size, modified: Date.parse(o.last_modified), public: o.public, publicVia: o.public_via, url: o.url })),
  ]
  // The folders of the open one only: the others are read again when opened.
  state.s3.publicFolders[bucket] = page.public_folders ?? []
}
/** The visibility of a folder through the bucket policy, null when the policy does not make it public. */
export const folderPublic = (bucket: string, prefix: string) => (state.s3.publicFolders[bucket] ?? []).find((f) => f.prefix === prefix) ?? null
/** The policy of a bucket as written (`…/policy`), '' when it has none. */
export async function bucketPolicy(bucket: string) {
  if (!api) throw new Error(t('errors.noInstance'))
  return (await api.get<ApiResponse<'/api/v1/s3/buckets/{bucket}/policy'>>(`/api/v1/s3/buckets/${encodeURIComponent(bucket)}/policy`)).policy
}
export const bucketObjects = (bucket: string) => state.s3.objects[bucket] ?? []
export const objectPublic = (bucket: string, o: S3Object) => !!state.s3.buckets.find((b) => b.name === bucket)?.public || o.public
/** Public URL of a public object, otherwise a presigned link valid for `expires` seconds (`…/object/link`). */
export async function objectLink(bucket: string, o: S3Object, expires = 3600) {
  if (!api) throw new Error(t('errors.noInstance'))
  const l = await api.get<ApiResponse<'/api/v1/s3/buckets/{bucket}/object/link'>>(
    `/api/v1/s3/buckets/${encodeURIComponent(bucket)}/object/link?key=${encodeURIComponent(o.key)}&expires=${expires}`)
  return { url: l.url, public: l.public, expiresAt: l.expires_at ? Date.parse(l.expires_at) : null }
}
/** Download streamed by the daemon: the token goes in the URL. */
export const objectDownloadUrl = (bucket: string, key: string) => api?.streamUrl(`/api/v1/s3/buckets/${encodeURIComponent(bucket)}/object`, { key }) ?? ''

async function loadAccess() {
  if (!api) return
  const [auth, sessions, log, host] = await Promise.all([
    api.get<ApiResponse<'/api/v1/auth'>>('/api/v1/auth'),
    api.get<ApiResponse<'/api/v1/auth/sessions'>>('/api/v1/auth/sessions'),
    api.get<ApiResponse<'/api/v1/auth/log'>>('/api/v1/auth/log?limit=100'),
    api.get<HostInfo>('/api/v1/host'),
  ])
  Object.assign(state.access, {
    passwordSet: auth.password_set, remoteActive: auth.remote_active, remoteUrl: host.remote_url ?? '', remoteUrls: host.remote_urls ?? [],
    sessions: sessions.map((x) => ({ id: x.id, device: x.device, ip: x.ip, remote: x.remote, created: Date.parse(x.created), lastSeen: Date.parse(x.last_seen), current: x.current })),
    log: log.map((x) => ({ at: Date.parse(x.at), ip: x.ip, event: x.event, device: x.device, remote: x.remote })),
  })
}
export const accessMode = () => (state.config.DASHBOARD_ACCESS || 'local') as 'local' | 'lan' | 'internet'
export const passwordSet = () => state.access.passwordSet
export const remoteActive = () => state.access.remoteActive
export const remoteUrl = () => state.access.remoteUrl || `https://${state.dns.ip}:${state.config.DASHBOARD_REMOTE_PORT}`
/** Every address of the remote access (one per network interface of the instance), the main one first. */
export const remoteUrls = () => (state.access.remoteUrls.length ? state.access.remoteUrls : [remoteUrl()])
/**
 * This client reaches the instance through its remote access (the mobile app, the installed dashboard on another
 * instance than its own machine): closing that access would cut it off, so the daemon refuses it (409).
 */
export const throughRemote = () => state.connection.mode === 'remote'

// ---------- Site Caddyfiles ----------
export const caddyfilePathOf = (name: string) => state.siteFiles[name]?.path ?? ''
export const siteCaddyfile = (name: string) => state.siteFiles[name]?.content ?? ''
export const defaultCaddyfile = (name: string) => state.siteFiles[name]?.template ?? ''
export const isCaddyfileCustom = (name: string) => !!state.siteFiles[name]?.modified
export async function loadCaddyfile(name: string) {
  if (!api) return
  const f = await api.get<ApiResponse<'/api/v1/hosts/{name}/caddyfile'>>(`/api/v1/hosts/${encodeURIComponent(name)}/caddyfile`)
  state.siteFiles[name] = f
}

// ---------- Actions of the other pages ----------
async function addRoute(r: { source: string; target: string; websocket: boolean }): Promise<FieldErrors | null> {
  if (!DOMAIN_RE.test(r.source)) return { source: t('errors.domain.test', { example: 'app.test' }) }
  const target = r.target.replace(/^https?:\/\//, '')
  if (!/^[\w.-]+:\d{2,5}$/.test(target)) return { target: t('errors.route.target') }
  const err = await operate(t('store.route.add'), (c) => c.post('/api/v1/hosts', { domains: [r.source], target, websocket: r.websocket }), t('store.route.added', { source: r.source }))
  return err ? { source: err } : null
}
async function setWebsocket(name: string, on: boolean) {
  await operate(t(on ? 'store.websocket.allowed' : 'store.websocket.refused'), (c) => c.put(`/api/v1/hosts/${encodeURIComponent(name)}/websocket`, { enabled: on }), t(on ? 'store.websocket.relays' : 'store.websocket.upgradeRefused', { name }))
}

async function checkCaddyfile(name: string, text: string): Promise<{ line: number; message: string } | null> {
  if (!api) return { line: 1, message: t('errors.noInstance') }
  try {
    await api.post<ApiResponse<'/api/v1/hosts/{name}/caddyfile/validate', 'post'>>(`/api/v1/hosts/${encodeURIComponent(name)}/caddyfile/validate`, { content: text })
    return null
  } catch (e) {
    const msg = e instanceof Error ? e.message : String(e)
    return { line: Number(/line (\d+)/i.exec(msg)?.[1] ?? /:(\d+)/.exec(msg)?.[1] ?? 1), message: msg }
  }
}
async function saveCaddyfile(name: string, text: string): Promise<string | null> {
  const err = await operate(t('store.caddyfile.saved'), (c) => c.put(`/api/v1/hosts/${encodeURIComponent(name)}/caddyfile`, { content: text }), t('store.caddyfile.reloaded'))
  if (!err) await loadCaddyfile(name).catch(() => {})
  return err
}
async function resetCaddyfile(name: string) {
  const password = takePassword()
  await operate(t('store.caddyfile.reset'), (c) => c.post(`/api/v1/hosts/${encodeURIComponent(name)}/caddyfile/reset`, {}, { action: t('store.caddyfile.resetAction', { name }), password }), t('store.caddyfile.regenerated'))
  await loadCaddyfile(name).catch(() => {})
}

/** DNS_* settings (`ip` empty: every LAN address): saved one by one, then the DNS server reads them again. */
async function saveDns(dns: { ip: string; listen: string; port: number; upstream: string }) {
  const values: Record<string, string> = {
    DNS_IP: dns.ip, DNS_LISTEN_IP: dns.listen === '0.0.0.0' ? '' : dns.listen,
    DNS_PORT: String(dns.port), DNS_UPSTREAM: dns.upstream,
  }
  let changed = false
  for (const [k, v] of Object.entries(values)) {
    if ((state.config[k] ?? '') === v) continue
    if (await operate(t('store.setting.title', { key: k }), (c) => c.put(`/api/v1/settings/${k}`, { value: v }), t('store.setting.saved', { key: k }))) return
    changed = true
  }
  if (changed && state.dns.enabled) await restartDns()
  else await loadDns()
}
async function restartDns() {
  state.dns.status = 'restarting'
  await operate(t('store.dns.restart'), (c) => c.post('/api/v1/dns/apply', {}), t('store.dns.restarted'))
  await loadDns()
}

async function setCaShared(on: boolean, port: number) {
  await operate(t(on ? 'store.ca.share' : 'store.ca.stopSharing'), (c) => c.put('/api/v1/ca', { enabled: on, port }), t(on ? 'store.ca.shared' : 'store.ca.unshared'))
  await refreshExtras()
}

async function flushRedis() {
  const password = takePassword()
  await operate(t('store.redis.flush'), (c) => c.post('/api/v1/redis/flush', {}, { action: t('store.redis.flushAction'), password }), t('store.redis.flushed'))
  await loadRedis()
}
async function deleteRedisKeys(keys: string[]) {
  const password = takePassword()
  await operate(t('store.redis.deleteKeys'), (c) => c.post('/api/v1/redis/keys/delete', { keys }, { action: t('store.redis.deleteKeysAction'), password }), keys.length === 1 ? keys[0]! : t('store.redis.keysDeleted', { n: formatNumber(keys.length) }))
  await loadRedis()
}
async function scanRedis(pattern: string, count = 200) { await loadRedis(pattern, count) }

const DB_NAME = /^[A-Za-z0-9_]{1,63}$/
async function createDb(d: { engine: DbEngine; name: string; user: string; password: string; grant: boolean }): Promise<FieldErrors | null> {
  if (!DB_NAME.test(d.name)) return { name: t('errors.db.name') }
  if (d.grant) {
    if (!DB_NAME.test(d.user)) return { user: t('errors.db.name') }
    if (!d.password) return { password: t('errors.db.passwordRequired') }
  }
  const err = await operate(t('store.db.create'), (c) => c.post(`/api/v1/databases/${engineId(d.engine)}`, { name: d.name }), t('store.db.created', { name: d.name, engine: d.engine }))
  if (err) { await loadDatabases(); return { name: err } }
  if (d.grant) return createDbUser({ engine: d.engine, name: d.user, password: d.password, database: d.name })
  await loadDatabases()
  return null
}
async function dropDb(name: string, engine: DbEngine) {
  const password = takePassword()
  await operate(t('store.db.drop'), (c) => c.post(`/api/v1/databases/${engineId(engine)}/delete`, { names: [name] }, { action: t('store.deleteAction', { name }), password }), t('store.db.dropped', { name }))
  await loadDatabases()
}
async function createDbUser(u: { engine: DbEngine; name: string; password: string; database: string }): Promise<FieldErrors | null> {
  if (!DB_NAME.test(u.name)) return { user: t('errors.db.name') }
  if (!u.password) return { password: t('errors.db.passwordRequired') }
  const err = await operate(t('store.dbUser.create'), (c) => c.post(`/api/v1/databases/${engineId(u.engine)}/users`, { name: u.name, password: u.password, database: u.database }), u.database ? t('store.dbUser.granted', { name: u.name, database: u.database }) : t('store.dbUser.created', { name: u.name }))
  await loadDatabases()
  return err ? { user: err } : null
}
async function dropDbUser(name: string, engine: DbEngine) {
  const password = takePassword()
  await operate(t('store.dbUser.drop'), (c) => c.post(`/api/v1/databases/${engineId(engine)}/users/delete`, { names: [name] }, { action: t('store.deleteAction', { name }), password }), t('store.dbUser.dropped', { name }))
  await loadDatabases()
}

async function createBucket(name: string, pub: boolean): Promise<string | null> {
  const err = validateBucket(name) ?? await operate(t('store.bucket.create'), (c) => c.post('/api/v1/s3/buckets', { names: [name], public: pub }), t(pub ? 'store.bucket.createdPublic' : 'store.bucket.createdPrivate'))
  await loadS3()
  return err
}
async function setBucketPublic(name: string, pub: boolean) {
  await operate(t(pub ? 'store.bucket.public' : 'store.bucket.private'), (c) => c.post('/api/v1/s3/buckets/public', { names: [name], public: pub }), name)
  await loadS3()
}
async function emptyBucket(name: string) {
  const password = takePassword()
  await operate(t('store.bucket.empty'), (c) => c.post('/api/v1/s3/buckets/empty', { names: [name] }, { action: t('store.bucket.emptyAction', { name }), password }), t('store.bucket.emptied', { name }))
  await loadS3()
}
async function deleteBucket(name: string) {
  const password = takePassword()
  await operate(t('store.bucket.delete'), (c) => c.post('/api/v1/s3/buckets/delete', { names: [name], force: true }, { action: t('store.deleteAction', { name }), password }), t('store.bucket.deleted', { name }))
  await loadS3()
}
async function createS3Key(bucket: string, name: string, readOnly: boolean): Promise<FieldErrors | null> {
  if (!bucket) return { bucket: t('errors.s3Key.bucketRequired') }
  const err = await operate(t('store.s3Key.create'), (c) => c.post('/api/v1/s3/keys', { bucket, name: name.trim(), read_only: readOnly }), t('store.s3Key.created', { bucket }))
  await loadS3()
  return err ? { name: err } : null
}
async function deleteS3Key(id: string) {
  const password = takePassword()
  await operate(t('store.s3Key.delete'), (c) => c.post('/api/v1/s3/keys/delete', { ids: [id] }, { action: t('store.deleteAction', { name: id }), password }), id)
  await loadS3()
}
async function uploadObjects(bucket: string, prefix: string, files: File[], pub: boolean) {
  for (const f of files) {
    const key = `${prefix}${f.name}`
    const err = await operate(t('store.objects.upload'), (c) => c.upload(`/api/v1/s3/buckets/${encodeURIComponent(bucket)}/object?key=${encodeURIComponent(key)}&public=${pub}`, f), key)
    if (err) break
  }
  await Promise.all([loadObjects(bucket, prefix), loadS3()])
}
async function deleteObjects(bucket: string, keys: string[], prefix = '') {
  const password = takePassword()
  await operate(t('store.objects.delete'), (c) => c.post(`/api/v1/s3/buckets/${encodeURIComponent(bucket)}/objects/delete`, { keys }, { action: t('store.objects.deleteAction'), password }), t('store.objects.deleted', { n: formatNumber(keys.length) }, keys.length))
  await Promise.all([loadObjects(bucket, prefix), loadS3()])
}
async function setObjectsPublic(bucket: string, keys: string[], pub: boolean, prefix = '') {
  await operate(t(pub ? 'store.objects.public' : 'store.objects.private', keys.length), (c) => c.post(`/api/v1/s3/buckets/${encodeURIComponent(bucket)}/objects/public`, { keys, public: pub }), pub ? 'public-read' : 'private')
  await Promise.all([loadObjects(bucket, prefix), loadS3()])
}
/** The ACL of every object already under `folder` (its subfolders included); `prefix` is the open folder, reloaded. */
async function setFolderObjectsPublic(bucket: string, folder: string, pub: boolean, prefix = '') {
  await operate(t(pub ? 'store.folder.objectsPublic' : 'store.folder.objectsPrivate'), (c) => c.post(`/api/v1/s3/buckets/${encodeURIComponent(bucket)}/objects/public`, { prefix: folder, public: pub }), pub ? 'public-read' : 'private')
  await Promise.all([loadObjects(bucket, prefix), loadS3()])
}
/** The bucket policy rule that lets everyone read `folder`, the objects stored later included. */
async function setFolderPublic(bucket: string, folder: string, pub: boolean, prefix = '') {
  await operate(t(pub ? 'store.folder.public' : 'store.folder.private'), (c) => c.post(`/api/v1/s3/buckets/${encodeURIComponent(bucket)}/folders/public`, { prefix: folder, public: pub }), `${bucket}/${folder}`)
  await Promise.all([loadObjects(bucket, prefix), loadS3()])
}
/** Replaces the bucket policy ('' deletes it): the error, null once saved. */
async function setBucketPolicy(bucket: string, policy: string): Promise<string | null> {
  const err = await operate(t(policy.trim() ? 'store.bucket.policy' : 'store.bucket.policyDelete'), (c) => c.put(`/api/v1/s3/buckets/${encodeURIComponent(bucket)}/policy`, { policy }), bucket)
  await loadS3()
  return err
}

// ---------- Workers (supervisord in the PHP containers, PHP_WORKERS) ----------
export type Worker = Schema<'Worker'>
export type WorkerProject = Schema<'WorkerProject'>
export type WorkerInput = Schema<'WorkerRequest'>
export type WorkerAction = 'start' | 'stop' | 'restart'
export const WORKER_NAME_RE = /^[a-z0-9][a-z0-9_-]{0,39}$/

async function loadWorkers() {
  if (!api) return
  const r = await api.get<ApiResponse<'/api/v1/workers'>>('/api/v1/workers')
  // In place: the pages keep a reference to state.workers.
  Object.assign(state.workers, { enabled: r.enabled, list: r.workers, projects: r.projects })
}
/** Creates a worker (no id) or replaces one: the PHP container of its domain reloads its workers. */
async function saveWorker(w: WorkerInput, id?: number): Promise<string | null> {
  const err = await operate(t(id ? 'store.worker.save' : 'store.worker.create'),
    (c) => (id ? c.put(`/api/v1/workers/${id}`, w) : c.post('/api/v1/workers', w)), w.name)
  await loadWorkers().catch(() => {})
  return err
}
async function deleteWorker(w: Worker): Promise<string | null> {
  const err = await operate(t('store.worker.delete'), (c) => c.post('/api/v1/workers/delete', { ids: [w.id] }), w.name)
  await loadWorkers().catch(() => {})
  return err
}
async function workerAction(w: Worker, action: WorkerAction): Promise<string | null> {
  const err = await operate(t(`store.worker.${action}`), (c) => c.post(`/api/v1/workers/${w.id}/${action}`, {}), w.name)
  await loadWorkers().catch(() => {})
  return err
}

// ---------- Scheduled tasks (run by the daemon on its machine) ----------
export type CronTask = Schema<'CronTask'>
export type CronTaskInput = Schema<'CronTaskRequest'>
export type CronRun = Schema<'CronRun'>
/** Same rule as the workers: a name the command line takes as it is. */
export const CRON_NAME_RE = WORKER_NAME_RE

async function loadCron() {
  if (!api) return
  try {
    const r = await api.get<ApiResponse<'/api/v1/cron'>>('/api/v1/cron')
    // In place: the page keeps a reference to state.cron.
    Object.assign(state.cron, { supported: true, list: r.tasks, timezone: r.timezone, home: r.home })
  } catch (e) {
    if (!(e instanceof ApiError && e.status === 404)) throw e
    state.cron.supported = false
  }
}
/** The next occurrences of a schedule, checked by the daemon (an ApiError 400 says what is wrong). */
export const previewCron = async (schedule: string) =>
  api ? api.get<ApiResponse<'/api/v1/cron/next'>>(`/api/v1/cron/next?schedule=${encodeURIComponent(schedule)}`) : { next: [], timezone: '' }
/** The last runs of a task, without their output. */
export const fetchCronRuns = async (id: number) => (api ? api.get<CronRun[]>(`/api/v1/cron/${id}/runs`) : [])
/** A run with its output. */
export const fetchCronRun = (task: number, id: number) => api!.get<CronRun>(`/api/v1/cron/${task}/runs/${id}`)

/** Creates a task (no id) or replaces one. Remotely, the daemon asks for the password again: it runs commands. */
async function saveCronTask(task: CronTaskInput, id?: number): Promise<string | null> {
  const err = await operate(t(id ? 'store.cron.save' : 'store.cron.create'), (c) => {
    const opts = { action: t('store.cron.saveAction', { name: task.name }) }
    return id ? c.put(`/api/v1/cron/${id}`, task, opts) : c.post('/api/v1/cron', task, opts)
  }, task.name)
  await loadCron().catch(() => {})
  return err
}
async function deleteCronTask(task: CronTask): Promise<string | null> {
  const password = takePassword()
  const err = await operate(t('store.cron.delete'), (c) => c.post('/api/v1/cron/delete', { ids: [task.id] }, { action: t('store.cron.deleteAction', { name: task.name }), password }), task.name)
  await loadCron().catch(() => {})
  return err
}
async function enableCronTask(task: CronTask, enabled: boolean): Promise<string | null> {
  const err = await operate(t(enabled ? 'store.cron.enable' : 'store.cron.disable'), (c) => c.put(`/api/v1/cron/${task.id}/enabled`, { enabled }), task.name)
  await loadCron().catch(() => {})
  return err
}
/** Runs a task now (the operation ends once it started), or stops its run. */
async function cronAction(task: CronTask, action: 'run' | 'stop'): Promise<string | null> {
  const err = await operate(t(`store.cron.${action}`), (c) => c.post(`/api/v1/cron/${task.id}/${action}`, {}), task.name)
  await loadCron().catch(() => {})
  return err
}

// ---------- Secrets of the projects (written in their .env files by `secrets pull`) ----------
export type Secret = Schema<'Secret'>
export type SecretClone = Schema<'SecretList'>['clones'][number]
export type SecretInput = Schema<'SecretRequest'>
/** As a variable of a .env file; the project as a template names it (`fkm://blog/APP_KEY`). */
export const SECRET_NAME_RE = /^[A-Za-z_][A-Za-z0-9_]*$/
export const SECRET_PROJECT_RE = /^[a-z0-9](?:[a-z0-9._-]*[a-z0-9])?$/
/** The project of the secrets several projects use. */
export const SHARED_PROJECT = 'shared'

async function loadSecrets() {
  if (!api) return
  try {
    const r = await api.get<ApiResponse<'/api/v1/secrets'>>('/api/v1/secrets')
    Object.assign(state.secrets, { supported: true, list: r.secrets, projects: r.projects, clones: r.clones })
  } catch (e) {
    if (!(e instanceof ApiError && e.status === 404)) throw e
    state.secrets.supported = false
  }
}
/** The reference a template gives a secret, with the clone it is only for. */
export const secretRef = (s: { project: string; name: string; clone?: string }) => `fkm://${s.project}/${s.name}${s.clone ? ` (${s.clone})` : ''}`
const secretTarget = (s: { project: string; name: string; clone?: string }) => ({ project: s.project, name: s.name, ...(s.clone ? { clone: s.clone } : {}) })

/** Stores a secret, replacing its value. Remotely, the daemon asks for the password again. */
async function saveSecret(input: SecretInput): Promise<string | null> {
  const err = await operate(t('store.secret.save'), (c) =>
    c.post('/api/v1/secrets', { ...secretTarget(input), value: input.value }, { action: t('store.secret.saveAction', { ref: secretRef(input) }) }), secretRef(input))
  await loadSecrets().catch(() => {})
  return err
}
async function deleteSecret(secret: Secret): Promise<string | null> {
  const password = takePassword()
  const { name: _name, ...target } = secretTarget(secret)
  const err = await operate(t('store.secret.delete'), (c) =>
    c.post('/api/v1/secrets/delete', { ...target, names: [secret.name] }, { action: t('store.secret.deleteAction', { ref: secretRef(secret) }), password }), secretRef(secret))
  await loadSecrets().catch(() => {})
  return err
}
/** The value of a secret (remotely, after the password); an Error says why it cannot be read. */
export async function revealSecret(secret: Secret): Promise<string> {
  if (!api) throw new Error(t('errors.noInstance'))
  const r = await api.post<ApiResponse<'/api/v1/secrets/reveal', 'post'>>('/api/v1/secrets/reveal', secretTarget(secret), { action: t('store.secret.revealAction', { ref: secretRef(secret) }) })
  return r.value
}

/** `PUT /api/v1/settings/{key}`; a service key (REDIS_ENABLED…) acts as service enable|disable. */
async function setConfig(key: string, raw: string): Promise<string | null> {
  const def = CONFIG_DEFS.find((d) => d.key === key)
  if (!def) return t('errors.config.unknownKey')
  const v = raw.trim()
  if (def.type === 'port' && (!/^\d+$/.test(v) || +v < 1 || +v > 65535)) return t('errors.config.invalidPort')
  if (def.type === 'select' && def.options && !def.options.includes(v)) return t('errors.config.allowedValues', { values: def.options.join(', ') })
  const password = key.startsWith('DASHBOARD_') ? takePassword() : undefined
  const err = await operate(t('store.config.saved'), (c) => c.put(`/api/v1/settings/${key}`, { value: v }, { action: t('store.config.editAction', { key }), password }), `${key} = ${displayConfigValue(def, v)}`)
  if (!err && def.restart && !state.configPending.includes(key)) state.configPending.push(key)
  return err
}
async function resetConfig(key: string) {
  const def = CONFIG_DEFS.find((d) => d.key === key)
  const password = key.startsWith('DASHBOARD_') ? takePassword() : undefined
  const err = await operate(t('store.config.reset'), (c) => c.put(`/api/v1/settings/${key}`, { value: null }, { action: t('store.config.resetAction', { key }), password }), key)
  if (!err && def?.restart && !state.configPending.includes(key)) state.configPending.push(key)
}

const ACCESS_KEYS = ['DASHBOARD_ACCESS', 'DASHBOARD_REMOTE_PORT', 'DASHBOARD_ALLOWED_IPS', 'DASHBOARD_LOCAL_AUTH', 'DASHBOARD_TLS_CERT', 'DASHBOARD_TLS_KEY'] as const
/** Modified DASHBOARD_* settings, saved one by one with the password entered once. */
async function setAccess(values: Partial<Record<(typeof ACCESS_KEYS)[number], string>>): Promise<FieldErrors | null> {
  const password = takePassword()
  for (const [k, v] of Object.entries(values)) {
    if ((state.config[k] ?? '') === (v ?? '')) continue
    const err = await operate(t('store.setting.title', { key: k }), (c) => c.put(`/api/v1/settings/${k}`, { value: v ?? '' }, { action: t('store.config.editAction', { key: k }), password }), t('store.setting.saved', { key: k }))
    if (err) return { [k]: err }
  }
  await loadAccess()
  return null
}
/** Uploads the certificate of the remote access: the daemon stores it and names it in DASHBOARD_TLS_CERT / _KEY. */
async function uploadAccessCertificate(cert: string, key: string): Promise<string | null> {
  const err = await operate(t('store.accessCert.title'), (c) => c.put('/api/v1/access/certificate', { cert, key }, { action: t('store.accessCert.action') }), t('store.accessCert.saved'))
  if (!err) {
    await refresh()
    await loadAccess()
  }
  return err
}
async function setPassword(current: string, next: string): Promise<FieldErrors | null> {
  if (next.length < 10) return { password: t('errors.password.tooShort', { n: 10 }) }
  const err = await operate(t('store.password.changed'), (c) => c.put('/api/v1/auth/password', { current, password: next }), t('store.password.signedOut'))
  if (err) return /passe|password/i.test(err) ? { current: err } : { password: err }
  return null
}
async function revokeSession(id: string) {
  if (!api) return
  try {
    await api.del(`/api/v1/auth/sessions/${encodeURIComponent(id)}`)
    toast('success', t('store.session.revoked'), t('store.session.revokedDesc'))
  } catch (e) {
    toast('error', t('store.session.revokeFailed'), e instanceof Error ? e.message : String(e))
  }
  await loadAccess()
}

// ---------- Mail server ----------
// `frankenmanager service enable mail`; the messages are read and sent through `/api/v1/mail/*`.
export type MailInfo = Schema<'MailInfo'>
export type Mailbox = Schema<'Mailbox'>
export type MailSummary = Schema<'MailSummary'>
export type MailDetail = Schema<'MailDetail'>
export type MailPage = Schema<'MailPage'>
export type MailFolder = 'all' | 'inbox' | 'sent' | 'unassigned'
export interface MailQuery {
  folder: MailFolder
  mailbox?: number
  q?: string
  from?: string
  to?: string
  attachments?: boolean
  unread?: boolean
  since?: string
  until?: string
  sort?: 'date' | 'from' | 'to' | 'subject' | 'size'
  order?: 'asc' | 'desc'
  limit?: number
  offset?: number
}

async function loadMail() {
  if (!api || !serviceEnabled('mail')) return
  const info = await api.get<MailInfo>('/api/v1/mail')
  Object.assign(state.mail, { info, running: info.running, error: info.error ?? '' })
}

/** A page of messages, filtered and sorted by the daemon. */
export async function fetchMails(q: MailQuery): Promise<MailPage> {
  if (!api) return { messages: [], total: 0 }
  const params = new URLSearchParams()
  for (const [k, v] of Object.entries(q)) if (v !== undefined && v !== '' && v !== null) params.set(k, String(v))
  return api.get<MailPage>(`/api/v1/mail/messages?${params}`)
}

/** A message as the reader shows it. */
export const fetchMail = (id: string) => api!.get<MailDetail>(`/api/v1/mail/messages/${encodeURIComponent(id)}`)

/** The source of a message, as text. */
export async function fetchMailSource(id: string): Promise<string> {
  const res = await fetch(mailRawUrl(id))
  if (!res.ok) throw new ApiError(res.status, t('errors.http', { status: res.status }))
  return res.text()
}

export const mailRawUrl = (id: string, download = false) =>
  api?.streamUrl(`/api/v1/mail/messages/${encodeURIComponent(id)}/raw`, download ? { download: 'true' } : {}) ?? ''
/** The HTML of a message as a page of its own (a browser tab, the browser of the mobile app); remote content off: false. */
export const mailHtmlUrl = (id: string, remote = true) =>
  api?.streamUrl(`/api/v1/mail/messages/${encodeURIComponent(id)}/html`, remote ? {} : { remote: 'false' }) ?? ''
export const mailFileUrl = (id: string, index: number, inline = false) =>
  api?.streamUrl(`/api/v1/mail/messages/${encodeURIComponent(id)}/attachments/${index}`, inline ? { inline: 'true' } : {}) ?? ''

/** Marks messages read or unread (no operation: the state of the reader). */
export async function setMailSeen(ids: string[], seen: boolean) {
  if (!api || !ids.length) return
  await api.post<{ changed: number }>('/api/v1/mail/messages/seen', { ids, seen }).catch(() => null)
}

/** Creates (no id) or changes an address; returns the error, null once saved. */
async function saveMailbox(m: { id?: number; address: string; name: string; aliases: string[] }): Promise<string | null> {
  const body = { address: m.address.trim(), name: m.name.trim(), aliases: m.aliases.map((a) => a.trim()).filter(Boolean) }
  const err = m.id
    ? await operate(t('store.mail.saveMailbox'), (c) => c.put(`/api/v1/mail/mailboxes/${m.id}`, body), t('store.mail.mailboxSaved', { address: body.address }))
    : await operate(t('store.mail.createMailbox'), (c) => c.post('/api/v1/mail/mailboxes', body), t('store.mail.mailboxCreated', { address: body.address }))
  await loadMail().catch(() => {})
  return err
}

async function deleteMailbox(m: Mailbox) {
  await operate(t('store.mail.deleteMailbox'), (c) => c.post('/api/v1/mail/mailboxes/delete', { ids: [m.id] }), m.address)
  await loadMail().catch(() => {})
}

export interface MailDraft {
  from: string
  to: string[]
  cc: string[]
  bcc: string[]
  subject: string
  text: string
  html: string
  inReplyTo?: string
  files: File[]
}

/** Reads a file as base64 (without the data: prefix). */
function base64Of(f: Blob): Promise<string> {
  return new Promise((resolve, reject) => {
    const r = new FileReader()
    r.onload = () => resolve(String(r.result).replace(/^data:[^,]*,/, ''))
    r.onerror = () => reject(r.error ?? new Error(f instanceof File ? f.name : 'file'))
    r.readAsDataURL(f)
  })
}

/** Writes and sends a message through the server; returns the error, null once sent. */
async function sendMail(d: MailDraft): Promise<string | null> {
  let files: { filename: string; content_type: string; data: string }[]
  try {
    files = await Promise.all(d.files.map(async (f) => ({ filename: f.name, content_type: f.type, data: await base64Of(f) })))
  } catch (e) {
    const err = e instanceof Error ? e.message : String(e)
    toast('error', t('store.mail.send'), err)
    return err
  }
  return operate(t('store.mail.send'), (c) => c.post('/api/v1/mail/send', {
    from: d.from, to: d.to, cc: d.cc, bcc: d.bcc, subject: d.subject, text: d.text, html: d.html, in_reply_to: d.inReplyTo ?? '', files,
  }), t('store.mail.sent', { to: [...d.to, ...d.cc, ...d.bcc].join(', ') }))
}

/** Sends a message again: to its recipients, or to `to`. */
function resendMail(id: string, to: string[] = []) {
  return operate(t('store.mail.resend'), (c) => c.post(`/api/v1/mail/messages/${encodeURIComponent(id)}/resend`, to.length ? { to } : {}), t('store.done'))
}

/** Deletes messages: by ID, or every one of a folder. */
async function deleteMails(target: { ids: string[] } | { all: true; folder: MailFolder; mailbox?: number }) {
  const password = takePassword()
  const n = 'ids' in target ? target.ids.length : 0
  const err = await operate(t('store.mail.delete'), (c) => c.post('/api/v1/mail/messages/delete', target, { action: t('store.mail.deleteAction'), password }),
    'ids' in target ? t('store.mail.deleted', { n: formatNumber(n) }, n) : t('store.mail.emptied'))
  await loadMail().catch(() => {})
  return err
}

export const actions = {
  startStack, stopStack, restartStack, restartContainer, addProject, updateNode, addAlias, archiveDomain, restoreDomain,
  switchPhp, regenerateCert, setCertificate, resetCertificate, setService, savePrefs,
  addRoute, setWebsocket, checkCaddyfile, saveCaddyfile, resetCaddyfile, saveDns, restartDns, setCaShared,
  flushRedis, deleteRedisKeys, scanRedis, createDb, dropDb, createDbUser, dropDbUser,
  createBucket, setBucketPublic, emptyBucket, deleteBucket, createS3Key, deleteS3Key, uploadObjects, deleteObjects, setObjectsPublic, setFolderObjectsPublic, setFolderPublic, setBucketPolicy,
  saveMailbox, deleteMailbox, sendMail, resendMail, deleteMails,
  loadWorkers, saveWorker, deleteWorker, workerAction,
  saveCronTask, deleteCronTask, enableCronTask, cronAction,
  saveSecret, deleteSecret,
  setConfig, resetConfig, setAccess, uploadAccessCertificate, setPassword, revokeSession,
  /** With the app, sign-in happens from the instance list. */
  signIn: async (_password: string): Promise<string | null> => null,
  /** The domain only resolves on a device that uses the instance's LAN DNS. */
  openSite: (name: string) => { window.open(`https://${name}`, '_blank', 'noopener') },
}

// ---------- FrankenManager updates (GET /api/v1/update) ----------
/** A release newer than the instance's daemon, with its GitHub notes (Markdown). */
export type ReleaseNotes = Schema<'ReleaseNotes'>
/** `GET /api/v1/update`: installed and latest versions, notes of the newer releases. */
export type UpdateInfo = ApiResponse<'/api/v1/update'>

/** The daemon caches the lookup (one hour): polling it rarely is enough. */
const UPDATE_POLL_MS = 30 * 60_000
const blankUpdates = () => ({ info: null as UpdateInfo | null, checking: false, error: '' })
/** Lookup of the instance's daemon; `error`: no answer at all (GitHub unreachable, rate limit). */
export const updates = reactive(blankUpdates())
export const updateAvailable = computed(() => !!updates.info?.update_available)

function resetUpdates() {
  installFrom = ''
  Object.assign(updates, blankUpdates())
}

/** Instance opened by connect(): the reminder of its updates is kept per instance. */
let instanceId = ''
/** The instance was opened, or came back to the foreground: its first answered lookup may remind of an update. */
let updateReminder = false
const REMINDER_KEY = 'fm.updateReminder'
/** An update of an instance is reminded at most once in this time. */
const REMINDER_MS = 4 * 3600_000

/**
 * Toast of a newer release when an instance is opened (beside the version of the sidebar), at most once every
 * REMINDER_MS per instance and on this device. An updated daemon has none left to remind of.
 */
function remindUpdate(info: UpdateInfo) {
  if (!info.update_available || !instanceId) return
  let shown: Record<string, number> = {}
  try {
    shown = JSON.parse(localStorage.getItem(REMINDER_KEY) ?? '{}') as Record<string, number>
  } catch {
    // Unreadable or no storage: reminded as if never before.
  }
  const now = Date.now()
  if (now - (shown[instanceId] ?? 0) < REMINDER_MS) return
  shown[instanceId] = now
  try {
    localStorage.setItem(REMINDER_KEY, JSON.stringify(shown))
  } catch {
    // Not remembered: reminded again at the next opening.
  }
  const name = shell.name || state.connection.host
  toast('info', t('store.update.available'), name ? t('store.update.availableOn', { version: info.latest, name }) : t('store.update.availableDesc', { version: info.latest }))
}

/** Reads the lookup; `refresh` bypasses the daemon's cache. Returns the error, null when answered. */
async function loadUpdates(refresh = false): Promise<string | null> {
  if (!api) return t('errors.noInstance')
  const c = api
  updates.checking = true
  try {
    const info = await c.get<UpdateInfo>(`/api/v1/update${refresh ? '?refresh=true' : ''}`)
    if (c !== api) return null
    updates.info = info
    updates.error = ''
    state.app.latest = info.latest
    // Asked from another page of this machine: followed here too.
    if (info.installing) installFrom ||= info.version
    installSettled(info.version, info)
    if (updateReminder && !refresh) remindUpdate(info)
    updateReminder = false
    return null
  } catch (e) {
    const err = e instanceof Error ? e.message : String(e)
    if (c === api) updates.error = err
    return err
  } finally {
    if (c === api) updates.checking = false
  }
}

/** Version being replaced by an update asked from the dashboard, '' when none is. */
let installFrom = ''

/** Tells how the update asked from the dashboard ended, from the version of the daemon that answers. */
function installSettled(version: string, info?: UpdateInfo) {
  if (!installFrom) return
  if (version !== installFrom) {
    installFrom = ''
    toast('success', t('store.update.installed'), t('store.update.version', { version }))
    // The notes and the state of the install are those of the previous daemon.
    if (!info) void loadUpdates()
  } else if (info && !info.installing) {
    installFrom = ''
    if (info.install_error) toast('error', t('store.update.installFailed'), info.install_error)
  }
}

/**
 * `POST /api/v1/update`: the daemon asks for the administrator password in a window of its machine, installs, then is
 * replaced by the new version, which the store reconnects to.
 */
export async function installUpdate() {
  if (!api) return
  const c = api
  try {
    const info = await c.post<UpdateInfo>('/api/v1/update', {})
    if (c !== api) return
    installFrom = info.version
    updates.info = info
  } catch (e) {
    toast('error', t('store.update.installFailed'), e instanceof Error ? e.message : String(e))
  }
}

/** "Vérifier": looks up GitHub again (`frankenmanager update --check`). */
export async function checkUpdate() {
  const err = await loadUpdates(true)
  const info = updates.info
  if (err || !info) toast('error', t('store.update.checkFailed'), err ?? undefined)
  else if (info.error) toast('warning', t('store.update.checkFailed'), info.error)
  else if (info.update_available) toast('info', t('store.update.available'), t('store.update.availableDesc', { version: info.latest }))
  else toast('success', t('store.update.upToDate'), t('store.update.version', { version: info.version }))
}

// ---------- Device pairing (POST /api/v1/auth/pairing, "paired" event) ----------
/** A one-time code for the mobile app: `qr` is the text of the QR code to show. */
export type Pairing = ApiResponse<'/api/v1/auth/pairing', 'post'>
type PairedEvent = Schema<'PairedEvent'>

const blankPairing = () => ({ code: null as Pairing | null, creating: false, error: '', paired: '', needsPassword: false })
/**
 * The code shown by the pairing modal; `paired`: the device that used it. `needsPassword`: the daemon wants the
 * password again (remote access), which the modal asks for itself.
 */
export const pairing = reactive(blankPairing())

function resetPairing() {
  Object.assign(pairing, blankPairing())
}

/**
 * New code (the previous one stays valid until it expires). Remotely, the daemon asks for the password again: the
 * pairing modal collects it in its own form (`password`), not in the password prompt stacked over it.
 */
export async function createPairing(password?: string, url?: string) {
  if (!api) return
  const c = api
  Object.assign(pairing, { creating: true, error: '', paired: '' })
  try {
    // `url`: the address of the remote access the phone will call, among those of the last code (`urls`)
    const code = await c.post<Pairing>('/api/v1/auth/pairing', url ? { url } : {}, { action: t('store.pairing.action'), password, prompt: false })
    if (c === api) Object.assign(pairing, { code, needsPassword: false })
  } catch (e) {
    if (c !== api) return
    if (e instanceof ApiError && e.status === 428) Object.assign(pairing, { code: null, needsPassword: true })
    else Object.assign(pairing, { code: null, error: e instanceof Error ? e.message : String(e) })
  } finally {
    if (c === api) pairing.creating = false
  }
}

/** Modal closed: the code is forgotten here (it expires on the daemon side). */
export const closePairing = resetPairing

/** A device used a code: the modal tells which one if it is the code shown, the sessions are read again. */
function onPaired(ev: PairedEvent) {
  if (pairing.code?.id === ev.id) Object.assign(pairing, { code: null, paired: ev.device })
  toast('success', t('store.pairing.paired'), ev.device)
  loadAccess().catch(() => {})
}

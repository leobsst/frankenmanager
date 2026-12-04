import { computed } from 'vue'
import { serviceEnabled } from './composables/useFm'

/**
 * Dashboard pages, shared by the embedded dashboard (web/embedded) and the mobile app: each application mounts them
 * in its own router. `labelKey` is a translation key, resolved at render time (i18n.ts).
 */
/** `tabs`: the page has PageTabs (the mobile app leaves their room free while the page loads). */
export const NAV = [
  { name: 'overview', labelKey: 'nav.overview', path: '/', icon: 'i-lucide-layout-grid', component: () => import('./pages/OverviewPage.vue') },
  { name: 'projects', labelKey: 'nav.projects', path: '/projets', icon: 'i-lucide-globe', component: () => import('./pages/ProjectsPage.vue'), tabs: true },
  { name: 'containers', labelKey: 'nav.containers', path: '/conteneurs', icon: 'i-lucide-box', component: () => import('./pages/ContainersPage.vue'), tabs: true },
  { name: 'proxy', labelKey: 'nav.proxy', path: '/reverse-proxy', icon: 'i-lucide-arrow-up-right', component: () => import('./pages/ProxyPage.vue'), tabs: true },
  { name: 'dns', labelKey: 'nav.dns', path: '/dns', icon: 'i-lucide-globe', component: () => import('./pages/DnsPage.vue'), tabs: true },
  { name: 'ssl', labelKey: 'nav.ssl', path: '/ssl', icon: 'i-lucide-lock', component: () => import('./pages/SslPage.vue'), tabs: true },
  { name: 'redis', labelKey: 'nav.redis', path: '/redis', icon: 'i-lucide-zap', component: () => import('./pages/RedisPage.vue'), tabs: true },
  { name: 's3', labelKey: 'nav.s3', path: '/s3', icon: 'i-lucide-hard-drive', component: () => import('./pages/S3Page.vue'), tabs: true },
  { name: 'websocket', labelKey: 'nav.websocket', path: '/websocket', icon: 'i-lucide-radio', component: () => import('./pages/WebsocketPage.vue') },
  { name: 'databases', labelKey: 'nav.databases', path: '/bases-de-donnees', icon: 'i-lucide-database', component: () => import('./pages/DatabasesPage.vue'), tabs: true },
  { name: 'configuration', labelKey: 'nav.configuration', path: '/configuration', icon: 'i-lucide-file-cog', component: () => import('./pages/ConfigurationPage.vue') },
  { name: 'access', labelKey: 'nav.access', path: '/acces-distant', icon: 'i-lucide-shield-check', component: () => import('./pages/AccessPage.vue'), tabs: true },
  { name: 'machine', labelKey: 'nav.machine', path: '/machine', icon: 'i-lucide-monitor-cog', component: () => import('./pages/MachinePage.vue') },
  { name: 'logs', labelKey: 'nav.logs', path: '/journaux', icon: 'i-lucide-square-terminal', component: () => import('./pages/LogsPage.vue'), tabs: true },
] as const


/** Pages drawn with an illustration of the project instead of an icon (BrandIcon), by route name. */
export const NAV_BRAND: Record<string, 'cli' | 'servers'> = { logs: 'cli' }

/** Interface preferences page, kept apart in the navigation. */
export const SETTINGS = { name: 'settings', labelKey: 'nav.settings', path: '/parametres', icon: 'i-lucide-sliders-horizontal' } as const

/**
 * Pages of the optional services, which are only turned on and off in Configuration: while the service is off, they
 * leave the menu, the search and their route (the layouts send them to Containers).
 */
const AVAILABLE: Record<string, () => boolean> = {
  dns: () => serviceEnabled('dns'),
  redis: () => serviceEnabled('redis'),
  s3: () => serviceEnabled('s3'),
  websocket: () => serviceEnabled('soketi'),
}
/** The page (route name) can be opened. */
export const pageAvailable = (name: string) => AVAILABLE[name]?.() ?? true
/** The page at `path` can be opened (links of the pages). */
export const pathAvailable = (path: string) => pageAvailable(NAV.find((n) => n.path === path)?.name ?? '')
/** Pages of the menu and of the search. */
export const visibleNav = computed(() => NAV.filter((n) => pageAvailable(n.name)))

import { createRouter, createWebHashHistory, type RouteRecordRaw } from 'vue-router'
import { NAV, SETTINGS } from '@app/nav'
import { ADD_INSTANCE_PATH, APP_SETTINGS_PATH, currentInstance, INSTANCES_PATH, signInPath } from '@app/lib/instances'
// The first screen: in the main bundle, as when App.vue showed it directly.
import DashboardLayout from './components/layout/DashboardLayout.vue'
import { installed } from './pwa'

/** Instance pages (shared with the mobile app): the installed dashboard (PWA) only. */
const instanceRoutes: RouteRecordRaw[] = installed
  ? [
      { name: 'instances', path: INSTANCES_PATH, component: () => import('@app/pages/instances/InstancesPage.vue') },
      { path: ADD_INSTANCE_PATH, component: () => import('@app/pages/instances/InstanceForm.vue') },
      // The settings of the device, opened from the list: no instance needed.
      { name: 'app-settings', path: APP_SETTINGS_PATH, component: () => import('@app/pages/settings/AppSettingsPage.vue') },
      { path: signInPath(':id'), component: () => import('@app/pages/instances/InstanceForm.vue'), props: true },
    ]
  : []

/**
 * The dashboard pages (web/app), in hash mode: the daemon serves a single page, index.html. They show the instance
 * chosen in the instance list (shared with the mobile app, installed dashboard only): this machine by default, and
 * always in a browser tab.
 */
export const router = createRouter({
  history: createWebHashHistory(),
  routes: [
    ...instanceRoutes,
    {
      path: '/',
      component: DashboardLayout,
      meta: { dashboard: true },
      children: [
        ...NAV.map(({ name, path, labelKey, component }) => ({ name, path: path.slice(1), component, meta: { labelKey, dashboard: true } })),
        { name: SETTINGS.name, path: SETTINGS.path.slice(1), component: () => import('@app/pages/settings/SettingsPage.vue'), meta: { labelKey: SETTINGS.labelKey, dashboard: true } },
      ],
    },
    { path: '/:pathMatch(.*)*', redirect: '/' },
  ],
})

// The dashboard drives the chosen instance: without one, back to the list; with an expired session, to its sign-in.
router.beforeEach((to) => {
  if (!to.meta.dashboard) return
  const inst = currentInstance()
  if (!inst) return INSTANCES_PATH
  if (inst.expired) return signInPath(inst.id)
})

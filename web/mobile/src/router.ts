import { createRouter, createWebHashHistory } from 'vue-router'
import { NAV, SETTINGS } from '@app/nav'
import { ADD_INSTANCE_PATH, APP_SETTINGS_PATH, currentInstance, INSTANCES_PATH, signInPath } from '@app/lib/instances'
import { PAIR_PATH } from './lib/pairing'

/** Instance list: the app's home when no instance is open, and the target of « Changer d’instance ». */
export const INSTANCES = { name: 'instances', path: INSTANCES_PATH } as const

export const router = createRouter({
  // Hash: the WebView serves index.html from a local scheme, without URL rewriting.
  history: createWebHashHistory(),
  routes: [
    // The instance pages are shared with the dashboard (web/app).
    { name: INSTANCES.name, path: INSTANCES.path, component: () => import('@app/pages/instances/InstancesPage.vue') },
    { path: ADD_INSTANCE_PATH, component: () => import('@app/pages/instances/InstanceForm.vue') },
    // The settings of the device, opened from the list: no instance needed.
    { name: 'app-settings', path: APP_SETTINGS_PATH, component: () => import('@app/pages/settings/AppSettingsPage.vue'), meta: { backToList: true } },
    { path: signInPath(':id'), component: () => import('@app/pages/instances/InstanceForm.vue'), props: true },
    { path: PAIR_PATH, component: () => import('./pages/instances/PairPage.vue') },
    {
      // The dashboard pages of web/app, on the instance chosen in the list.
      path: '/',
      component: () => import('./components/layout/DashboardLayout.vue'),
      meta: { dashboard: true },
      children: [
        ...NAV.map((page) => ({
          name: page.name, path: page.path.slice(1), component: page.component,
          meta: { labelKey: page.labelKey, dashboard: true, pageTabs: 'tabs' in page },
        })),
        { name: SETTINGS.name, path: SETTINGS.path.slice(1), component: () => import('@app/pages/settings/SettingsPage.vue'), meta: { labelKey: SETTINGS.labelKey, dashboard: true } },
      ],
    },
    { path: '/:pathMatch(.*)*', redirect: '/' },
  ],
  scrollBehavior: () => ({ top: 0 }),
})

// The dashboard drives the chosen instance: without one (or with an expired session), back to the list.
router.beforeEach((to) => {
  if (!to.meta.dashboard) return
  const inst = currentInstance()
  if (!inst) return INSTANCES.path
  if (inst.expired) return signInPath(inst.id)
})

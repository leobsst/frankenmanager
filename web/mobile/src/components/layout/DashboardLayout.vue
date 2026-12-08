<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, useTemplateRef, watch, watchEffect } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { useMediaQuery } from '@vueuse/core'
import type { PluginListenerHandle } from '@capacitor/core'
import { App as CapApp } from '@capacitor/app'
import AppSidebar from '@app/components/layout/AppSidebar.vue'
import ThemePageEnd from '@app/themes/ThemePageEnd.vue'
import AppHeader from '@app/components/layout/AppHeader.vue'
import BottomNav from '@app/components/layout/BottomNav.vue'
import { sidebarCollapsed } from '@app/composables/useSidebar'
import { connect, disconnect, loadPage, pause, refresh, resume, state, toast } from '@app/composables/useFm'
import { shell } from '@app/lib/shell'
import { deviceLabel } from '../../lib/device'
import { currentInstance, displayAddress, displayName, isDemo, noteVersion, signInPath } from '@app/lib/instances'
import { mountNativeTabBar, nativeTabs } from '../../lib/nativeTabBar'
import { holdSegmentsSpace, mountNativeSegments, nativeSegments } from '../../lib/nativeSegments'
import { INSTANCES } from '../../router'
import { pageAvailable } from '@app/nav'

// Dashboard layout (web/app pages), on the instance chosen in the list.
const { t } = useI18n()
const router = useRouter()
const inst = currentInstance()!

// What the shared sidebar shows: this instance, and the way back to the list.
shell.name = displayName(inst)
shell.address = displayAddress(inst)
shell.switchTo = INSTANCES.path

let appState: PluginListenerHandle | undefined
let unmountTabBar: (() => void) | undefined
let unmountSegments: (() => void) | undefined
onMounted(async () => {
  // The demo runs on the phone itself: like the dashboard on its own machine, no password asked again.
  connect(inst, { mode: isDemo(inst) ? 'local' : 'remote', client: deviceLabel() })
  // On iPhone, the native tab bar (Liquid Glass since iOS 26) replaces BottomNav.
  void mountNativeTabBar(router).then((fn) => { unmountTabBar = fn })
  // On iOS, the tabs of the pages are a native segmented control below the header (phone width).
  void mountNativeSegments().then((fn) => { unmountSegments = fn })
  // Streams paused when the app goes to the background, resumed on return.
  appState = await CapApp.addListener('appStateChange', ({ isActive }) => (isActive ? resume() : pause()))
})
onBeforeUnmount(() => {
  disconnect()
  unmountTabBar?.()
  unmountSegments?.()
  void appState?.remove()
  shell.name = ''
  shell.address = ''
  shell.switchTo = null
})

// The native bar standing upright against a side (iOS 27, the folded iPhone Duo): the content leaves its width free on
// that side, on top of its gutter (both variables are 0 while the bar lies at the bottom: the gutters stay as they are).
const SIDE_BAR_PADDING = {
  paddingLeft: 'max(var(--gutter), var(--sal), calc(var(--native-tabbar-left, 0px) + var(--gutter)))',
  paddingRight: 'max(var(--gutter), var(--sar), calc(var(--native-tabbar-right, 0px) + var(--gutter)))',
}

// Page-specific data (Redis, databases, S3, DNS devices, access…): read when opening it, once the instance is loaded.
const route = useRoute()

/** Loading, or the instance not answering before anything was read: skeletons rather than an empty page. */
const skeleton = computed(() => !state.loaded || (!!state.error && !state.containers.length))

// While a page with tabs loads (skeleton), the room of its native tabs stays free: it appears in place, its content
// below them, instead of first under them. Phone width, as PageTabs.
const phone = useMediaQuery('(max-width: 719px)')
watchEffect(() => holdSegmentsSpace(skeleton.value && route.meta.pageTabs === true && phone.value && !!shell.pageTabs))
// The content scrolls in its own container: it is scrolled back to the top on page change.
const scroller = useTemplateRef<HTMLElement>('scroller')
watch(() => route.path, () => scroller.value?.scrollTo({ top: 0 }))
watch([() => route.name, () => state.loaded, () => !state.error], ([name, loaded, answers]) => { if (loaded && answers) void loadPage(String(name ?? '')) }, { immediate: true })

// Page hidden while its service is off (nav.ts): back to Containers, where it is turned on.
watch(() => state.loaded && !pageAvailable(String(route.name ?? '')), (off) => { if (off) void router.replace({ name: 'containers' }) }, { immediate: true })

// Daemon version read with the status (updated daemon): the instance list shows it right away.
watch(() => state.app.version, (version) => void noteVersion(inst.id, version))

// Session revoked or expired (401, marked by main.ts): back to the sign-in.
watch(() => inst.expired, (expired) => {
  if (!expired) return
  toast('error', t('mobile.session.expired'), t('mobile.session.expiredHelp'))
  void router.replace(signInPath(inst.id))
})
</script>

<template>
  <!--
    Only the content scrolls, in its own container: the header stays in place, even when the content bounces at the
    top or bottom (iOS). On a phone, the bottom padding leaves the navigation bar and the home indicator area below
    the content, and the top padding of the scrolling container the native page tabs (the content scrolls under them).
  -->
  <div class="fixed inset-0 flex flex-col overflow-hidden">
    <AppSidebar />
    <div class="flex min-h-0 flex-1 flex-col transition-[margin-left] duration-200 ease-in-out motion-reduce:transition-none" :class="sidebarCollapsed ? 'md:ml-18' : 'md:ml-57'">
      <!-- The area of the native page tabs, below the header: what the page lays over it is measured (overlays.ts). -->
      <div class="relative z-10 shrink-0">
        <AppHeader />
        <div v-if="nativeSegments" data-native-segments-area aria-hidden="true" class="pointer-events-none absolute inset-x-0 top-full h-(--native-segments-height)" />
      </div>
      <div ref="scroller" class="min-h-0 flex-1 overflow-y-auto" :class="nativeSegments && 'pt-(--native-segments-height)'">
        <main
          class="mx-auto w-full max-w-7xl px-gutter pt-6 [--gutter:1.25rem] md:pt-7 md:[--gutter:1.5rem] xl:pt-7.5 xl:[--gutter:2rem]"
          :class="nativeTabs ? 'pb-[calc(var(--native-tabbar-height)+1.5rem)]' : 'pb-[calc(7.5rem+var(--sab))] md:pb-[calc(2.5rem+var(--sab))]'"
          :style="nativeTabs ? SIDE_BAR_PADDING : undefined"
        >
          <UAlert
            v-if="state.error"
            color="error" variant="soft" icon="i-lucide-wifi-off" class="mb-5"
            :title="t('mobile.layout.unreachable', { name: displayName(inst) })" :description="state.error"
            :actions="[{ label: t('common.retry'), color: 'error', variant: 'outline', onClick: () => void refresh() }]"
          />
          <div v-if="skeleton" class="flex flex-col gap-4">
            <USkeleton class="h-16 w-2/3" />
            <div class="grid grid-cols-2 gap-2.5 md:gap-4 xl:grid-cols-4"><USkeleton v-for="i in 4" :key="i" class="h-28" /></div>
            <USkeleton class="h-72" />
          </div>
          <RouterView v-else />
        </main>
        <!-- The end of the page of the active theme (themes/), none for the settings -->
        <ThemePageEnd />
      </div>
    </div>
    <BottomNav v-if="!nativeTabs" />
  </div>
</template>

<script setup lang="ts">
import { computed, ref, useTemplateRef } from 'vue'
import { useResizeObserver, useScroll } from '@vueuse/core'
import type { NavigationMenuItem } from '@nuxt/ui'
import { useRoute, useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { SETTINGS, visibleNav } from '../../nav'
import { state, updateAvailable, updates } from '../../composables/useFm'
import { shell } from '../../lib/shell'
import BrandIcon from '../shared/BrandIcon.vue'
import UpdateModal from './UpdateModal.vue'

// Side navigation content, shared by the sidebar (desktop / tablet)
// and the mobile side menu. `collapsed`: icon-only bar (tablet).
// `toggleable`: the bar can be collapsed and expanded: its last item does it ("toggle").
//
// Every icon sits in the same column (centred in the 72px icon bar) whichever the state of the bar, and the labels fade
// instead of popping in and out: only the width changes while the bar collapses or expands.
const props = defineProps<{ collapsed?: boolean, toggleable?: boolean }>()
const emit = defineEmits<{ toggle: [] }>()
const { t } = useI18n()
const route = useRoute()
const router = useRouter()

const WEBSITE_URL = 'https://frankenmanager.dev'
const DOCS_URL = 'https://docs.frankenmanager.dev'
const GIT_URL = 'https://git.frankenmanager.dev'

// Pages are child routes of "/" (dashboard layout): without `exact`, the overview link
// would stay active on every page.
const main = computed<NavigationMenuItem[]>(() => visibleNav.value.map((n) => ({ label: t(n.labelKey), icon: n.icon, to: n.path, exact: n.path === '/', tooltip: props.collapsed })))

/** Managed instance: its name in the app, or else the machine's name. */
const instName = computed(() => shell.name || state.connection.host)
const instAddress = computed(() => shell.address || state.connection.address)

/** State of the instance's daemon (event stream): the dot of the instance block, or the colour of its icon once collapsed. */
const status = computed(() => {
  if (state.error) return { color: 'text-error', label: t('sidebar.unreachable'), pulse: false }
  if (state.live) return { color: 'text-primary', label: t('sidebar.live'), pulse: false }
  return { color: 'text-muted', label: t('sidebar.connecting'), pulse: true }
})
const instTooltip = computed(() => (props.collapsed ? `${instName.value || '…'} · ${status.value.label}` : t('sidebar.switchInstance')))

const settingsOpen = ref(false)
const settingsActive = computed(() => route.path.startsWith(SETTINGS.path))
const settingsButton = useTemplateRef<HTMLButtonElement>('settingsButton')
/**
 * A tap on the button itself is left to its own toggle. In the side menu of a phone (slideover), the popover took it for
 * an interaction outside: it closed, then the toggle opened it again.
 */
function keepTriggerInside(event: Event) {
  if (settingsButton.value?.contains(event.target as Node)) event.preventDefault()
}
/** Beside the bar; above the button in the side menu of a phone, which has no room on its right. */
const settingsSide = computed(() => ({
  ...(props.toggleable ? { side: 'right' as const, align: 'end' as const, sideOffset: 12 } : { side: 'top' as const, align: 'start' as const }),
  onInteractOutside: keepTriggerInside,
}))

const updateOpen = ref(false)
const updateTooltip = computed(() => {
  if (updateAvailable.value) return t('sidebar.updateAvailable', { version: state.app.latest })
  if (updates.info && !updates.info.error) return t('sidebar.upToDate', { version: state.app.version })
  return t('sidebar.checkUpdate')
})
function openUpdate() {
  settingsOpen.value = false
  updateOpen.value = true
}
function openSettings() {
  settingsOpen.value = false
  void router.push(SETTINGS.path)
}

// Fade at the top / bottom of the page list, only when there is content left to scroll on that side.
const scroller = useTemplateRef<HTMLElement>('scroller')
const { arrivedState, measure } = useScroll(scroller)
useResizeObserver(scroller, () => measure())
const FADE = '28px'
const fadeMask = computed(() => {
  const top = arrivedState.top ? '#000 0' : `transparent 0, #000 ${FADE}`
  const bottom = arrivedState.bottom ? '#000 100%' : `#000 calc(100% - ${FADE}), transparent 100%`
  const mask = `linear-gradient(to bottom, ${top}, ${bottom})`
  return { maskImage: mask, WebkitMaskImage: mask }
})

/** Labels faded rather than hidden once collapsed (Nuxt UI hides them): the icon bar clips them. */
const fade = computed(() => ['transition-opacity duration-200 motion-reduce:transition-none', props.collapsed && 'opacity-0'])
const navUi = computed(() => ({
  list: 'gap-1.5',
  link: 'h-9.5 px-[14.5px] gap-3 text-[13px]',
  linkLeadingIcon: 'size-4.75',
  linkLabel: ['block', ...fade.value].filter(Boolean).join(' '),
}))
/** The items at the foot of the bar, drawn like the links of the menu. */
const footItem = 'relative flex h-9.5 w-full items-center gap-3 overflow-hidden rounded-md px-[14.5px] text-left text-[13px] font-medium whitespace-nowrap transition-colors focus-visible:outline-2 focus-visible:outline-primary'
</script>

<template>
  <!-- Logo, then the trailing control (menu close button). -->
  <div class="flex h-8 shrink-0 items-center px-1.5">
    <RouterLink to="/" class="flex min-w-0 items-center gap-2.5 rounded-lg" :aria-label="t('sidebar.homeLabel')">
      <BrandIcon name="cli" class="size-9 shrink-0" />
      <span class="truncate text-base font-semibold text-highlighted" :class="fade">frankenmanager</span>
    </RouterLink>
    <slot name="header-trailing" />
  </div>

  <!--
    Managed machine and the state of its daemon. Where several can be managed (the mobile app, the installed
    dashboard), it leads back to the instance list.
  -->
  <div class="mt-7 shrink-0">
    <p class="mx-3 mb-2 truncate text-[10px] font-semibold tracking-[1.4px] text-muted" :class="fade" :aria-hidden="collapsed">{{ t('sidebar.hostMachine') }}</p>
    <UTooltip :text="instTooltip" :content="{ side: 'right' }" :disabled="!collapsed && !shell.switchTo">
      <component
        :is="shell.switchTo ? 'button' : 'div'"
        class="flex h-14 w-full items-center gap-2.5 overflow-hidden fm-inset px-3.25 text-left text-muted transition-colors"
        :class="shell.switchTo && 'cursor-pointer hover:border-accented focus-visible:outline-2 focus-visible:outline-primary'"
        @click="shell.switchTo && router.push(shell.switchTo)"
      >
        <UIcon name="i-lucide-server" class="size-5 shrink-0 transition-colors" :class="[collapsed && status.color, collapsed && status.pulse && 'animate-pulse']" />
        <span class="min-w-0 flex-1" :class="fade">
          <span class="block truncate text-[13px] font-medium text-highlighted">{{ instName }}</span>
          <span class="block truncate font-mono text-[11px]">{{ instAddress }}</span>
        </span>
        <span class="size-2 shrink-0 rounded-full bg-current" :class="[status.color, status.pulse && 'animate-pulse', fade]" />
        <span class="sr-only">{{ status.label }}</span>
      </component>
    </UTooltip>
  </div>

  <!-- Only the main pages scroll when height runs short; the header and footer stay visible. -->
  <div ref="scroller" class="mt-5 min-h-0 flex-1 overflow-y-auto scrollbar-thin" :style="fadeMask">
    <UNavigationMenu :items="main" orientation="vertical" :collapsed="collapsed" :highlight="false" :ui="navUi" />
  </div>

  <!-- Settings (its menu: the dashboard's settings, the documentation, the daemon version) and the collapse toggle. -->
  <div class="flex shrink-0 flex-col gap-1.5 py-4">
    <UPopover v-model:open="settingsOpen" :content="settingsSide">
      <button
        ref="settingsButton"
        :class="[footItem, settingsActive || settingsOpen ? 'bg-elevated/50 text-highlighted' : 'text-muted hover:bg-elevated/50 hover:text-highlighted']"
        :aria-label="t('sidebar.settings')"
      >
        <span class="relative shrink-0">
          <UIcon name="i-lucide-settings" class="block size-4.75" />
          <span v-if="updateAvailable" class="absolute -top-0.5 -right-0.5 size-2 rounded-full bg-warning ring-2 ring-default" />
        </span>
        <span class="truncate" :class="fade">{{ t('sidebar.settings') }}</span>
      </button>

      <template #content>
        <div class="flex w-fit flex-col p-1.5">
          <UButton
            :label="t('sidebar.dashboardSettings')" :icon="SETTINGS.icon" color="neutral" :variant="settingsActive ? 'soft' : 'ghost'" class="justify-start text-[13px]" block @click="openSettings"
          />
          <UButton
            :label="t('sidebar.docs')" icon="i-lucide-book-open" trailing-icon="i-lucide-arrow-up-right" color="neutral" variant="ghost"
            :to="DOCS_URL" target="_blank" class="justify-start text-[13px]" :ui="{ trailingIcon: 'ms-auto size-4 text-dimmed' }" block
            @click="settingsOpen = false"
          />
          <UButton
            :label="t('sidebar.website')" icon="i-lucide-globe" trailing-icon="i-lucide-arrow-up-right" color="neutral" variant="ghost"
            :to="WEBSITE_URL" target="_blank" class="justify-start text-[13px]" :ui="{ trailingIcon: 'ms-auto size-4 text-dimmed' }" block
            @click="settingsOpen = false"
          />
          <USeparator class="my-1.5" />
          <!-- Instance daemon version (opens the update modal). -->
          <div class="flex items-center">
            <UTooltip :text="updateTooltip" :content="{ side: 'right' }">
              <button class="flex items-center gap-2 rounded-md w-full px-2.5 py-2 text-left fm-hint hover:bg-elevated/50 hover:text-highlighted" @click="openUpdate">
                <UIcon :name="updateAvailable ? 'i-lucide-download' : 'i-lucide-badge-check'" class="size-4 shrink-0" :class="updateAvailable && 'text-warning'" />
                <span class="min-w-0 truncate">
                  <span class="font-mono">v{{ state.app.version || '…' }}</span>
                  <span v-if="updateAvailable" class="ml-1.5 font-medium text-warning">{{ t('sidebar.latestAvailable', { version: state.app.latest }) }}</span>
                </span>
              </button>
            </UTooltip>
            <UTooltip :text="t('sidebar.git_repo')" :content="{ side: 'right' }">
              <UButton
                icon="i-lucide-github" variant="ghost"
                :to="GIT_URL" target="_blank" class="fm-hint! hover:text-highlighted! justify-start text-[13px] w-fit"  block
                @click="settingsOpen = false"
              />
            </UTooltip>
          </div>
        </div>
      </template>
    </UPopover>

    <UTooltip v-if="toggleable" :text="collapsed ? t('sidebar.expand') : t('sidebar.collapse')" :content="{ side: 'right' }" :disabled="!collapsed">
      <button :class="[footItem, 'text-muted hover:bg-elevated/50 hover:text-highlighted']" :aria-label="collapsed ? t('sidebar.expand') : t('sidebar.collapse')" @click="emit('toggle')">
        <UIcon :name="collapsed ? 'i-lucide-panel-left-open' : 'i-lucide-panel-left-close'" class="size-4.75 shrink-0" />
        <span class="truncate" :class="fade">{{ collapsed ? t('sidebar.expand') : t('sidebar.collapse') }}</span>
      </button>
    </UTooltip>
  </div>
  <UpdateModal v-model:open="updateOpen" />
</template>

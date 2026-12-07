<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, reactive, ref, useTemplateRef, watch } from 'vue'
import { useResizeObserver, useScroll } from '@vueuse/core'
import { useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import type { DropdownMenuItem } from '@nuxt/ui'
import { client, logout, type HostInfo, type Status } from '../lib/api'
import { formatNumber } from '../i18n'
import { toast } from '../composables/useFm'
import {
  addDemoInstance, ADD_INSTANCE_PATH, allTags, current, displayAddress, displayName, findInstance, homeInstance, instancePlatform, instancesFull, isDemo,
  MAX_INSTANCES, noteVersion, removeInstance, setCurrent, signInPath, store, tagFilter, type Instance, APP_SETTINGS_PATH
} from '../lib/instances'
import BrandIcon from '../components/BrandIcon.vue'

// Instance list, shared by the mobile app and the dashboard (PWA): each one opens, is edited or is removed.
const { t } = useI18n()
const router = useRouter()
const platform = instancePlatform()
const web = platform.kind === 'web'

/** State of each instance at the last contact, for the list. */
interface Probe {
  state: 'loading' | 'online' | 'offline' | 'expired' | 'signIn' | 'locked'
  hostname?: string
  running?: boolean
  hosts?: number
  error?: string
}
const probes = reactive<Record<string, Probe>>({})

const sleep = (ms: number) => new Promise((resolve) => setTimeout(resolve, ms))
/**
 * Least time a row shows its skeleton: a quick answer did not always leave it time to show, so that the rows changed
 * from nothing to their badges or through the skeleton depending on the network. Every row now goes through it.
 */
const MIN_LOADING = 500
/** Probe in progress of each instance: an earlier answer arriving late is ignored. */
const runs: Record<string, number> = {}

async function probe(inst: Instance) {
  // The session is tied to the lock of the app and not read yet: asking now would fail for want of it, and look like an
  // unreachable machine. The rows are asked once it is (below).
  if (platform.tokensLocked?.() && !inst.home && !isDemo(inst)) {
    probes[inst.id] = { state: 'locked' }
    return
  }
  if (inst.expired) {
    probes[inst.id] = { state: 'expired' }
    return
  }
  // The dashboard's machine before its page signed in (or while it does): nothing to ask yet.
  const home = inst.home ? platform.homeState?.() ?? 'ready' : 'ready'
  if (home !== 'ready') {
    probes[inst.id] = { state: home }
    return
  }
  const run = (runs[inst.id] = (runs[inst.id] ?? 0) + 1)
  // Back to the skeleton, on a refresh too: every row shows the same states. The host name stays (name of the
  // dashboard's machine).
  const hostname = probes[inst.id]?.hostname
  probes[inst.id] = hostname ? { state: 'loading', hostname } : { state: 'loading' }
  const started = Date.now()
  let result: Probe
  try {
    const api = client(inst)
    const [host, status] = await Promise.all([api.get<HostInfo>('/api/v1/host'), api.get<Status>('/api/v1/status')])
    result = { state: 'online', hostname: host.hostname, running: status.running, hosts: status.hosts.length }
    void noteVersion(inst.id, host.version)
  } catch (e) {
    result = { state: 'offline', error: e instanceof Error ? e.message : String(e) }
  }
  await sleep(MIN_LOADING - (Date.now() - started))
  if (runs[inst.id] !== run) return
  probes[inst.id] = inst.expired ? { state: 'expired' } : result
}

/**
 * Every instance asked again; the icon of the button turns meanwhile, whole turns (animate-spin: 1 s each). Asked while
 * a refresh is under way, another one follows it: what changed meanwhile (the sessions unlocked during the refresh of
 * the launch, which had marked the rows Locked) is not lost.
 */
const refreshing = ref(false)
let again = false
async function refresh() {
  if (refreshing.value) {
    again = true
    return
  }
  refreshing.value = true
  const started = Date.now()
  do {
    again = false
    await Promise.allSettled(store.list.map(probe))
  } while (again)
  const elapsed = Date.now() - started
  await sleep(Math.max(1, Math.ceil(elapsed / 1000)) * 1000 - elapsed)
  refreshing.value = false
}
onMounted(refresh)
// The sessions were read (the owner authenticated, behind the lock of the app): every instance is asked again, instead of
// keeping the answer of the time they were not there.
watch(() => platform.tokensLocked?.() ?? false, (locked, was) => { if (was && !locked) void refresh() })
/** The sessions are tied to the lock of the app and were not read: authenticate again (the watch above asks every instance again). */
async function unlockTokens() {
  await platform.unlockTokens?.()
}
// An instance added while the list is shown (pairing link, the demo of the screenshot builds): asked in turn, instead
// of staying on its skeleton.
watch(() => store.list.map((i) => i.id), (ids, previous) => {
  for (const id of ids) {
    const inst = store.list.find((i) => i.id === id)
    if (inst && !previous.includes(id) && !probes[id]) void probe(inst)
  }
})
// The dashboard's machine signed in, or lost its session: asked again.
watch(() => platform.homeState?.(), () => {
  const home = homeInstance()
  if (home) void probe(home)
})

/** Name of an instance in the list: the dashboard's machine takes its host name once known. */
const nameOf = (inst: Instance) => (inst.home && probes[inst.id]?.hostname) || displayName(inst)

/**
 * Opens the dashboard on this instance, or its sign-in again if the session expired. An instance that did not answer
 * (or is still being asked) is asked again first, its row back on its skeleton: it opens only if it answers now,
 * otherwise a toast says so and the list stays. The check of a slow instance never holds the others back: another row
 * can be tapped meanwhile, and the first instance to answer is the one that opens (the others stop waiting).
 */
const opening = new Set<string>()
/** Counts the instances opened: a check that ends after another instance opened (or the page was left) gives up. */
let opened = 0
onBeforeUnmount(() => { opened++ })
async function open(inst: Instance) {
  if (inst.expired) return router.push(signInPath(inst.id))
  if (opening.has(inst.id)) return
  // The sessions are not read yet (the lock of the app): authenticate first, then open the instance as it now is, with its token
  if (platform.tokensLocked?.()) {
    await unlockTokens()
    if (platform.tokensLocked?.()) return
    inst = findInstance(inst.id) ?? inst
    if (inst.expired) return router.push(signInPath(inst.id))
  }
  const known = probes[inst.id]?.state
  if (known === 'offline' || known === 'loading' || !known) {
    const turn = opened
    opening.add(inst.id)
    try {
      await probe(inst)
    } finally {
      opening.delete(inst.id)
    }
    if (turn !== opened) return
    const p = probes[inst.id]
    if (p?.state === 'expired') return router.push(signInPath(inst.id))
    if (p?.state === 'offline') {
      toast('error', t('mobile.layout.unreachable', { name: nameOf(inst) }), p.error)
      return
    }
  }
  opened++
  setCurrent(inst.id)
  await router.push('/')
}

/** Demo mode: a simulated instance, to try the app without a machine running FrankenManager. */
async function tryDemo() {
  await open(await addDemoInstance())
}

/** Pairing with the QR code of the dashboard (the mobile app). */
const scanError = ref('')
async function scan() {
  scanError.value = ''
  try {
    await platform.scan?.(router)
  } catch (e) {
    scanError.value = e instanceof Error ? e.message : String(e)
  }
}

/** The dashboard's machine stays in the list: its session is the one of the page. */
const removable = (inst: Instance) => !inst.home

/** Actions of an instance: in a native list where the platform has one (the mobile app), in an HTML menu otherwise. */
interface Action { label: string; icon: string; destructive?: boolean; run: () => void }
const actions = (inst: Instance): Action[] => (removable(inst) ? [
  // Name, tags, address and sign-in of the instance (the demo has none).
  ...(isDemo(inst) ? [] : [{ label: t('mobile.instances.edit'), icon: 'i-lucide-pencil', run: () => void router.push(signInPath(inst.id)) }]),
  { label: web ? t('instances.remove') : t('mobile.instances.remove'), icon: 'i-lucide-trash-2', destructive: true, run: () => { removing.value = inst } },
] : [])
const menu = (inst: Instance): DropdownMenuItem[] =>
  actions(inst).map((a) => ({ label: a.label, icon: a.icon, onSelect: a.run, ...(a.destructive ? { color: 'error' as const } : {}) }))

/** Floating button to the settings of the device (see the template). */
const settingsButton = computed(() => platform.settingsButton?.() ?? false)

/** The list is full (MAX_INSTANCES): adding is replaced by a note. */
const full = computed(instancesFull)

/**
 * Tag chips: « Toutes » stays in place, the others scroll beside it, faded out at the edge where more of them are
 * hidden (the left one next to « Toutes », as if they slid under it).
 */
const tagScroller = useTemplateRef<HTMLElement>('tagScroller')
const { arrivedState, measure } = useScroll(tagScroller)
useResizeObserver(tagScroller, () => measure())
const tagMask = computed(() => {
  const left = arrivedState.left ? '0px' : '1.5rem'
  const right = arrivedState.right ? '0px' : '1.5rem'
  const gradient = `linear-gradient(to right, transparent, #000 ${left}, #000 calc(100% - ${right}), transparent)`
  return { maskImage: gradient, WebkitMaskImage: gradient }
})

/** Tags of the list, and the instances shown: those carrying the chosen tag, or all of them. */
const tags = computed(allTags)
const activeTag = computed(() => tags.value.find((tag) => tag.toLowerCase() === tagFilter.value.toLowerCase()) ?? '')
// New or removed tags: the fades follow.
watch(tags, () => void nextTick(measure))
const shown = computed(() => {
  const tag = activeTag.value.toLowerCase()
  return tag ? store.list.filter((i) => i.tags?.some((x) => x.toLowerCase() === tag)) : store.list
})

// Removal, from the menu or a swipe: always confirmed first.
const removing = ref<Instance | null>(null)
const removingName = computed(() => (removing.value ? displayName(removing.value) : ''))
const removeHelp = computed(() => {
  if (removing.value && isDemo(removing.value)) return t('mobile.instances.removeDemoHelp')
  return web ? t('instances.removeHelp') : t('mobile.instances.removeHelp')
})
async function confirmRemove() {
  const inst = removing.value
  removing.value = null
  if (!inst) return
  if (!isDemo(inst)) await logout(inst)
  await removeInstance(inst.id)
  if (current.id === inst.id) setCurrent(null)
}

/** Instance whose HTML actions menu is open: from its button, a long press or a right click on its row. */
const menuOpen = ref('')
async function showMenu(inst: Instance) {
  if (!removable(inst)) return
  if (!platform.actions) {
    menuOpen.value = inst.id
    return
  }
  const list = actions(inst)
  const items = list.map((a) => ({ label: a.label, destructive: !!a.destructive }))
  const chosen = await platform.actions({ title: nameOf(inst), message: displayAddress(inst), items }).catch(() => null)
  if (chosen !== null) list[chosen]?.run()
}

/**
 * Swipe of a row to the left: asks to remove the instance, once released past SWIPE. The direction is decided after a
 * few pixels: a vertical move stays a scroll of the list (touch-action: pan-y). A press held still for LONG_PRESS
 * opens the actions menu (iOS fires no contextmenu event on a long press; Android does, handled the same way).
 */
const SWIPE = 96
const LONG_PRESS = 500
const swipe = reactive({ id: '', dx: 0, dragging: false })
let gesture: { id: string; x: number; y: number; axis: '' | 'x' | 'y' } | null = null
let pressTimer: ReturnType<typeof setTimeout> | undefined
/** A swipe or a long press just ended: the click that follows it does not open the instance. */
let handled = false
function down(e: PointerEvent, inst: Instance) {
  if (e.pointerType === 'mouse' && e.button !== 0) return
  gesture = { id: inst.id, x: e.clientX, y: e.clientY, axis: '' }
  handled = false
  clearTimeout(pressTimer)
  if (e.pointerType !== 'mouse' && removable(inst)) {
    pressTimer = setTimeout(() => longPress(inst), LONG_PRESS)
  }
}
function move(e: PointerEvent, inst: Instance) {
  if (!gesture) return
  // Only to the left (removal), and only for an instance that can be removed.
  const dx = Math.min(0, e.clientX - gesture.x)
  const dy = e.clientY - gesture.y
  if (!gesture.axis) {
    if (Math.abs(e.clientX - gesture.x) < 8 && Math.abs(dy) < 8) return
    clearTimeout(pressTimer)
    gesture.axis = removable(inst) && Math.abs(e.clientX - gesture.x) > Math.abs(dy) ? 'x' : 'y'
    if (gesture.axis === 'x') (e.currentTarget as HTMLElement).setPointerCapture(e.pointerId)
  }
  if (gesture.axis !== 'x') return
  handled = true
  // Past the threshold the row follows the finger less: the action is armed.
  const past = Math.max(0, -dx - SWIPE)
  Object.assign(swipe, { id: gesture.id, dx: -(Math.min(-dx, SWIPE) + past * 0.3), dragging: true })
}
function up(inst: Instance) {
  clearTimeout(pressTimer)
  if (!gesture) return
  const dx = swipe.id === inst.id ? swipe.dx : 0
  gesture = null
  Object.assign(swipe, { dx: 0, dragging: false })
  if (dx <= -SWIPE) removing.value = inst
}
const dxOf = (inst: Instance) => (swipe.id === inst.id ? swipe.dx : 0)
function click(inst: Instance) {
  if (handled) { handled = false; return }
  void open(inst)
}
/** Long press (or Android's contextmenu, whichever comes first): a haptic click, as on a link, then the actions. */
function longPress(inst: Instance) {
  clearTimeout(pressTimer)
  gesture = null
  handled = true
  platform.pressFeedback?.()
  void showMenu(inst)
}
function contextMenu(e: Event, inst: Instance) {
  if (!removable(inst)) return
  e.preventDefault()
  // The long press already opened the menu.
  if (handled && !gesture) return
  if (e instanceof PointerEvent && e.pointerType === 'mouse') {
    handled = true
    void showMenu(inst)
  } else longPress(inst)
}

/** Badges not known yet (probe in progress, MIN_LOADING at least): skeletons of their size, so that the row does not jump. */
const probing = (inst: Instance) => {
  const p = probes[inst.id]
  return !inst.expired && (!p || p.state === 'loading')
}

const dot: Record<Probe['state'], string> = {
  loading: 'bg-dimmed animate-pulse',
  online: 'bg-primary',
  offline: 'bg-error',
  expired: 'bg-warning',
  signIn: 'bg-warning',
  locked: 'bg-warning',
}
</script>

<template>
  <!-- No text selection nor iOS callout: the rows react to long presses (actions menu). -->
  <div
    class="fixed inset-0 overflow-y-auto pt-safe select-none [-webkit-touch-callout:none]"
    :class="settingsButton ? 'pb-[calc(var(--sab,0px)+5.5rem)]' : 'pb-[calc(var(--sab,0px)+var(--native-tabbar-height,0px))]'"
  >
    <div class="mx-auto w-full max-w-2xl">
      <header class="px-safe flex items-center justify-between gap-3 pt-4 pb-2">
        <div class="flex items-center gap-2">
          <BrandIcon name="servers" class="size-10" />
          <div>
            <h1 class="text-lg font-semibold text-highlighted leading-tight">FrankenManager</h1>
            <p class="text-xs text-muted">{{ t('mobile.instances.title') }}</p>
          </div>
        </div>
        <UButton
          icon="i-lucide-refresh-cw" color="neutral" variant="ghost" size="lg" :aria-label="t('mobile.instances.refresh')"
          :aria-busy="refreshing" :ui="{ leadingIcon: refreshing ? 'animate-spin' : '' }" @click="refresh"
        />
      </header>

      <!-- Filter on a tag: all the instances by default. -->
      <nav v-if="tags.length" class="px-safe flex items-center gap-2 pt-1 pb-2" :aria-label="t('mobile.instances.filter')">
        <UButton
          :label="t('mobile.instances.allTags')" size="sm" class="shrink-0 rounded-full"
          :color="activeTag ? 'neutral' : 'primary'" :variant="activeTag ? 'outline' : 'solid'" :aria-pressed="!activeTag"
          @click="tagFilter = ''"
        />
        <div ref="tagScroller" class="-my-1 flex min-w-0 flex-1 gap-2 overflow-x-auto py-1 scrollbar-none" :style="tagMask">
          <UButton
            v-for="tag in tags" :key="tag" :label="tag" icon="i-lucide-tag" size="sm" class="shrink-0 rounded-full"
            :color="tag === activeTag ? 'primary' : 'neutral'" :variant="tag === activeTag ? 'solid' : 'outline'" :aria-pressed="tag === activeTag"
            @click="tagFilter = tag === activeTag ? '' : tag"
          />
        </div>
      </nav>

      <main class="px-safe space-y-3 py-3">
        <UAlert
          v-if="platform.tokensLocked?.()" color="warning" variant="subtle" icon="i-lucide-lock-keyhole"
          :description="t('mobile.instances.tokensLocked')"
          :actions="[{ label: t('mobile.instances.unlockTokens'), color: 'warning', variant: 'solid', onClick: unlockTokens }]"
        />
        <UAlert v-if="scanError" color="error" variant="subtle" icon="i-lucide-circle-alert" :description="scanError" />

        <div v-if="!store.list.length" class="rounded-lg border border-dashed border-accented bg-default p-6 text-center space-y-3">
          <UIcon name="i-lucide-smartphone" class="size-10 text-primary mx-auto" />
          <h2 class="font-semibold text-highlighted">{{ t('mobile.instances.empty') }}</h2>
          <i18n-t keypath="mobile.instances.emptyHelp" tag="p" scope="global" class="text-sm text-muted">
            <template #env><code>DASHBOARD_ACCESS=lan</code></template>
          </i18n-t>
          <UButton v-if="platform.scan" icon="i-lucide-scan-qr-code" :label="t('mobile.pair.scan')" size="lg" block @click="scan" />
          <UButton :to="ADD_INSTANCE_PATH" icon="i-lucide-plus" :label="t('mobile.instances.addWithPassword')" color="neutral" variant="outline" size="lg" block />
          <div v-if="platform.demo" class="pt-2 border-t border-default space-y-2">
            <p class="text-sm text-muted">{{ t('mobile.demo.help') }}</p>
            <UButton icon="i-lucide-play" :label="t('mobile.demo.try')" color="primary" variant="soft" size="lg" block @click="tryDemo" />
          </div>
        </div>

        <div v-for="inst in shown" :key="inst.id" class="relative overflow-hidden rounded-lg border border-default">
          <!-- Action revealed under the row by a swipe to the left: remove. -->
          <div
            v-if="dxOf(inst)" aria-hidden="true"
            class="absolute inset-0 flex items-center justify-end bg-error px-5 text-sm font-semibold text-inverted"
          >
            <span class="flex items-center gap-2" :class="-dxOf(inst) < SWIPE && 'opacity-60'">
              {{ t('mobile.instances.swipeRemove') }}<UIcon name="i-lucide-trash-2" class="size-5" />
            </span>
          </div>
          <!-- No iOS callout on a long press (it opens the actions menu). -->
          <div
            class="relative flex items-stretch bg-default touch-pan-y select-none [-webkit-touch-callout:none] active:bg-elevated"
            :style="{ transform: `translateX(${dxOf(inst)}px)`, transition: swipe.dragging && swipe.id === inst.id ? 'none' : 'transform 200ms ease' }"
            @pointerdown="down($event, inst)" @pointermove="move($event, inst)" @pointerup="up(inst)" @pointercancel="up(inst)"
            @contextmenu="contextMenu($event, inst)"
          >
            <button type="button" class="flex-1 min-w-0 text-left p-4 flex gap-3 items-start" @click="click(inst)">
              <span class="mt-1.5 size-2.5 shrink-0 rounded-full" :class="dot[probes[inst.id]?.state ?? 'loading']" />
              <span class="min-w-0 flex-1 space-y-1">
                <span class="block font-semibold text-highlighted truncate">{{ nameOf(inst) }}</span>
                <span class="block text-xs text-muted truncate">{{ displayAddress(inst) }}<template v-if="inst.version"> · v{{ inst.version }}</template></span>
                <span class="flex flex-wrap gap-1.5 pt-1">
                  <UBadge v-if="isDemo(inst)" color="primary" variant="solid" icon="i-lucide-flask-conical" :label="t('mobile.demo.badge')" />
                  <UBadge v-if="inst.home && probes[inst.id]?.hostname" color="neutral" variant="soft" icon="i-lucide-house" :label="t('instances.homeBadge')" />
                  <!-- The badges to come, invisible: each skeleton takes their exact size (height, padding, text). -->
                  <template v-if="probing(inst)">
                    <USkeleton as="span" class="flex rounded-md"><UBadge class="invisible" variant="subtle" :label="t('mobile.instances.stackOnline')" /></USkeleton>
                    <USkeleton as="span" class="flex rounded-md">
                      <UBadge class="invisible" variant="outline" :label="t('mobile.instances.domains', { n: formatNumber(10) }, 10)" />
                    </USkeleton>
                  </template>
                  <template v-else-if="probes[inst.id]?.state === 'online'">
                    <UBadge :color="probes[inst.id]?.running ? 'success' : 'neutral'" variant="subtle" :label="probes[inst.id]?.running ? t('mobile.instances.stackOnline') : t('mobile.instances.stackStopped')" />
                    <UBadge color="neutral" variant="outline" :label="t('mobile.instances.domains', { n: formatNumber(probes[inst.id]?.hosts ?? 0) }, probes[inst.id]?.hosts ?? 0)" />
                  </template>
                  <UBadge v-else-if="probes[inst.id]?.state === 'expired'" color="warning" variant="subtle" :label="t('mobile.instances.expired')" />
                  <UBadge v-else-if="probes[inst.id]?.state === 'locked'" color="warning" variant="subtle" icon="i-lucide-lock-keyhole" :label="t('mobile.instances.locked')" />
                  <UBadge v-else-if="probes[inst.id]?.state === 'signIn'" color="warning" variant="subtle" :label="t('instances.signInRequired')" />
                  <UBadge v-else-if="probes[inst.id]?.state === 'offline'" color="error" variant="subtle" :label="t('mobile.instances.unreachable')" />
                  <UBadge v-for="tag in inst.tags" :key="tag" color="neutral" variant="soft" icon="i-lucide-tag" :label="tag" />
                </span>
              </span>
            </button>
            <UButton
              v-if="removable(inst) && platform.actions" icon="i-lucide-ellipsis-vertical" color="neutral" variant="ghost" class="rounded-none px-3"
              :aria-label="t('common.actions')" @click="showMenu(inst)"
            />
            <UDropdownMenu
              v-else-if="removable(inst)" :items="menu(inst)" :content="{ align: 'end' }"
              :open="menuOpen === inst.id" @update:open="(v: boolean) => { menuOpen = v ? inst.id : '' }"
            >
              <UButton icon="i-lucide-ellipsis-vertical" color="neutral" variant="ghost" class="rounded-none px-3" :aria-label="t('common.actions')" />
            </UDropdownMenu>
          </div>
        </div>

        <p v-if="full" class="px-2 pt-1 text-center text-sm text-muted">{{ t('mobile.instances.full', { n: MAX_INSTANCES }) }}</p>
        <template v-else-if="store.list.length">
          <UButton v-if="platform.scan" icon="i-lucide-scan-qr-code" :label="t('mobile.pair.scan')" size="lg" block @click="scan" />
          <UButton
            :to="ADD_INSTANCE_PATH" icon="i-lucide-plus" :label="platform.scan ? t('mobile.instances.addWithPassword') : t('mobile.form.add')"
            :color="platform.scan ? 'neutral' : 'primary'" :variant="platform.scan ? 'outline' : 'solid'" size="lg" block
          />
          <UButton v-if="platform.demo && !store.list.some(isDemo)" icon="i-lucide-play" :label="t('mobile.demo.try')" color="primary" variant="soft" size="lg" block @click="tryDemo" />
        </template>

        <p v-if="platform.footer" class="pt-4 text-center text-xs text-dimmed">{{ platform.footer() }}</p>
      </main>
    </div>

    <!--
      The settings of the device, outside any instance: a floating button, glass-like, at the bottom corner (the
      mobile app on iOS 26 and later shows a native one instead, platform.settingsButton).
    -->
    <UButton
      v-if="settingsButton" :to="APP_SETTINGS_PATH" icon="i-lucide-sliders-horizontal" color="neutral" variant="ghost"
      size="xl" square :aria-label="t('tabs.settings')"
      class="fixed end-[max(1rem,var(--sar,0px))] bottom-[calc(max(1rem,var(--sab,0px))+0.25rem)] z-20 size-14 justify-center rounded-full
        bg-default/70 shadow-lg ring ring-default backdrop-blur-xl hover:bg-elevated/80"
    />

    <UModal
      :open="!!removing" :title="web ? t('instances.removeTitle', { name: removingName }) : t('mobile.instances.removeTitle', { name: removingName })"
      :description="removeHelp"
      :ui="{ footer: 'justify-end gap-2' }" @update:open="(v: boolean) => { if (!v) removing = null }"
    >
      <template #footer>
        <UButton color="neutral" variant="outline" :label="t('common.cancel')" @click="removing = null" />
        <UButton color="error" icon="i-lucide-trash-2" :label="web ? t('instances.remove') : t('mobile.instances.remove')" @click="confirmRemove" />
      </template>
    </UModal>
  </div>
</template>

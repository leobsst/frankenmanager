<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import { useMediaQuery, watchDebounced } from '@vueuse/core'
import { useI18n } from 'vue-i18n'
import TablePagination from '../shared/TablePagination.vue'
import ConfirmModal from '../shared/ConfirmModal.vue'
import MailReader from './MailReader.vue'
import { PAGE_SIZES } from '../../composables/usePagination'
import { usePopoverOpen } from '../../composables/usePopoverOpen'
import {
  actions, fetchMails, setMailSeen, state, toast,
  type MailDetail, type MailFolder, type MailQuery, type MailSummary, type Mailbox,
} from '../../composables/useFm'
import { formatBytes, formatDate, formatDateTime, formatNumber, formatTime } from '../../i18n'

/**
 * Messages tab of the mail page: a folder (every message, those sent to no address, the inbox or sent messages of an
 * address), filters and an order read by the daemon, a page of the list, and the reader of the message opened. Side
 * by side on a wide screen; on a narrow one, the reader replaces the list.
 */
const props = defineProps<{ mailboxes: Mailbox[]; canSend: boolean }>()
const emit = defineEmits<{ reply: [m: MailDetail] }>()
const folder = defineModel<MailFolder>('folder', { required: true })
const mailbox = defineModel<number | undefined>('mailbox')
const { t } = useI18n()
const wide = useMediaQuery('(min-width: 1280px)')

// ---------- Folder ----------
const folderValue = computed({
  get: () => (folder.value === 'inbox' || folder.value === 'sent' ? `${folder.value}:${mailbox.value}` : folder.value),
  set: (v: string) => {
    const [f, id] = v.split(':')
    folder.value = f as MailFolder
    mailbox.value = id ? Number(id) : undefined
  },
})
const folderItems = computed(() => {
  const counts = state.mail.info?.counts
  const groups: { type?: 'label'; label: string; value?: string; icon?: string }[][] = [[
    { label: t('mail.folders.all', { n: formatNumber(counts?.total ?? 0) }), value: 'all', icon: 'i-lucide-mails' },
    { label: t('mail.folders.unassigned', { n: formatNumber(counts?.unassigned ?? 0) }), value: 'unassigned', icon: 'i-lucide-mail-question' },
  ]]
  for (const m of props.mailboxes) {
    groups.push([
      { type: 'label', label: m.name ? `${m.name} · ${m.address}` : m.address },
      {
        label: m.unread ? t('mail.folders.inboxUnread', { n: formatNumber(m.inbox), unread: formatNumber(m.unread) }) : t('mail.folders.inbox', { n: formatNumber(m.inbox) }),
        value: `inbox:${m.id}`, icon: 'i-lucide-inbox',
      },
      { label: t('mail.folders.sent', { n: formatNumber(m.sent) }), value: `sent:${m.id}`, icon: 'i-lucide-send' },
    ])
  }
  return groups
})
// An address deleted while its folder is shown: every message instead.
watch(() => props.mailboxes.map((m) => m.id), (ids) => {
  if (mailbox.value !== undefined && !ids.includes(mailbox.value) && state.pageData.mail) folderValue.value = 'all'
})

// ---------- Filters and order ----------
const filters = reactive({
  q: '', from: '', to: '', unread: 'any' as 'any' | 'unread' | 'read', attachments: 'any' as 'any' | 'with' | 'without',
  since: '', until: '', sort: 'date' as NonNullable<MailQuery['sort']>, order: 'desc' as 'asc' | 'desc',
})
// A tap on the button of the open filters closes them (mobile app: they closed, then opened again).
const filtersOpen = usePopoverOpen()
const activeFilters = computed(() => [filters.from, filters.to, filters.since, filters.until].filter(Boolean).length
  + (filters.unread !== 'any' ? 1 : 0) + (filters.attachments !== 'any' ? 1 : 0))
function clearFilters() {
  Object.assign(filters, { from: '', to: '', unread: 'any', attachments: 'any', since: '', until: '' })
}
const sortItems = computed(() => (['date', 'from', 'to', 'subject', 'size'] as const).map((s) => ({ label: t(`mail.sort.${s}`), value: s })))
const unreadItems = computed(() => [
  { label: t('mail.filters.any'), value: 'any' }, { label: t('mail.filters.unread'), value: 'unread' }, { label: t('mail.filters.read'), value: 'read' },
])
const attachmentItems = computed(() => [
  { label: t('mail.filters.any'), value: 'any' }, { label: t('mail.filters.withFiles'), value: 'with' }, { label: t('mail.filters.withoutFiles'), value: 'without' },
])

// ---------- Page ----------
const page = ref(1)
const pageSize = ref(25)
const list = ref<MailSummary[]>([])
const total = ref(0)
const loading = ref(true)
const from = computed(() => (total.value ? (page.value - 1) * pageSize.value + 1 : 0))
const to = computed(() => Math.min(page.value * pageSize.value, total.value))

/** Dates of the filters (days, local time) as the instants the daemon compares. */
const dayStart = (d: string, next = false) => {
  if (!d) return undefined
  const x = new Date(`${d}T00:00:00`)
  if (next) x.setDate(x.getDate() + 1)
  return x.toISOString()
}
const query = computed<MailQuery>(() => ({
  folder: folder.value, mailbox: folder.value === 'inbox' || folder.value === 'sent' ? mailbox.value : undefined,
  q: filters.q.trim() || undefined, from: filters.from.trim() || undefined, to: filters.to.trim() || undefined,
  unread: filters.unread === 'any' ? undefined : filters.unread === 'unread',
  attachments: filters.attachments === 'any' ? undefined : filters.attachments === 'with',
  since: dayStart(filters.since), until: dayStart(filters.until, true),
  sort: filters.sort, order: filters.order, limit: pageSize.value, offset: (page.value - 1) * pageSize.value,
}))

let seq = 0
async function load() {
  const n = ++seq
  try {
    const res = await fetchMails(query.value)
    if (n !== seq) return
    list.value = res.messages
    total.value = res.total
    // The last page emptied (deleted messages): the one before.
    if (!res.messages.length && page.value > 1 && res.total) page.value = Math.ceil(res.total / pageSize.value)
    selected.value = selected.value.filter((id) => res.messages.some((m) => m.id === id))
  } catch (e) {
    if (n === seq) toast('error', t('store.loadFailed'), e instanceof Error ? e.message : String(e))
  } finally {
    if (n === seq) loading.value = false
  }
}
// The search waits for the typing to stop; the rest reads at once. Back to page 1 when the selection changes.
watchDebounced(() => [filters.q, filters.from, filters.to], () => { page.value = 1; void load() }, { debounce: 300 })
watch(() => [folder.value, mailbox.value, filters.unread, filters.attachments, filters.since, filters.until, filters.sort, filters.order, pageSize.value], () => {
  if (page.value !== 1) page.value = 1
  else void load()
})
watch(page, () => void load())
/** The refresh button: its spinner stays long enough to be seen, the list of a local daemon comes back at once. */
const refreshing = ref(false)
async function refresh() {
  refreshing.value = true
  await Promise.all([load(), new Promise((r) => setTimeout(r, 500))])
  refreshing.value = false
}
// A message kept, read or deleted (event of the daemon).
watch(() => state.mail.changes, () => void load())
void load()

// ---------- Selection ----------
const selected = ref<string[]>([])
const allSelected = computed(() => list.value.length > 0 && list.value.every((m) => selected.value.includes(m.id)))
function toggleAll(on: boolean) {
  selected.value = on ? list.value.map((m) => m.id) : []
}
function toggle(id: string, on: boolean) {
  selected.value = on ? [...selected.value, id] : selected.value.filter((x) => x !== id)
}
async function markSelected(seen: boolean) {
  await setMailSeen(selected.value, seen)
  for (const m of list.value) if (selected.value.includes(m.id)) m.seen = seen
}

// ---------- Reader ----------
const openId = ref('')
function open(m: MailSummary) {
  openId.value = m.id
  m.seen = true
}
/** The message opened, also read in a dialog covering almost the whole screen. */
const expanded = ref(false)
watch(openId, (id) => { if (!id) expanded.value = false })
function reply(m: MailDetail) {
  expanded.value = false
  emit('reply', m)
}

// ---------- Delete ----------
const confirm = reactive({ open: false, kind: 'selected' as 'selected' | 'folder' | 'one', id: '' })
const folderLabel = computed(() => folderItems.value.flat().find((i) => i.value === folderValue.value)?.label ?? '')
const confirmText = computed(() => {
  const n = confirm.kind === 'one' ? 1 : confirm.kind === 'selected' ? selected.value.length : total.value
  return confirm.kind === 'folder'
    ? { title: t('mail.confirm.emptyTitle'), description: t('mail.confirm.emptyDescription', { folder: folderLabel.value, n: formatNumber(n) }, n), confirm: t('mail.confirm.empty') }
    : { title: t('mail.confirm.deleteTitle', n), description: t('mail.confirm.deleteDescription', { n: formatNumber(n) }, n), confirm: t('common.delete') }
})
async function onConfirm() {
  if (confirm.kind === 'folder') {
    await actions.deleteMails({ all: true, folder: folder.value, mailbox: query.value.mailbox })
    openId.value = ''
  } else {
    const ids = confirm.kind === 'one' ? [confirm.id] : selected.value
    await actions.deleteMails({ ids })
    if (ids.includes(openId.value)) openId.value = ''
    selected.value = []
  }
  await load()
}

// ---------- Display ----------
const sameDay = (a: Date, b: Date) => a.toDateString() === b.toDateString()
function when(iso: string) {
  const d = new Date(iso)
  return sameDay(d, new Date()) ? formatTime(d, { hour: '2-digit', minute: '2-digit' }) : formatDate(d, { day: 'numeric', month: 'short' })
}
const sender = (m: MailSummary) => m.from.name || m.from.address || m.mail_from || t('mail.unknownSender')
const recipient = (m: MailSummary) => m.to || m.recipients.join(', ')
const showSent = computed(() => folder.value === 'sent')
const showList = computed(() => wide.value || !openId.value)
</script>

<template>
  <div class="mt-6 grid items-start gap-6" :class="wide ? 'grid-cols-[minmax(0,5fr)_minmax(0,7fr)]' : ''">
    <!-- List -->
    <UCard v-if="showList" :ui="{ header: 'flex flex-col gap-3 px-4 py-3.5 sm:px-4', body: 'p-0 sm:p-0' }">
      <template #header>
        <div class="flex flex-wrap items-center gap-2">
          <USelect v-model="folderValue" :items="folderItems" size="sm" class="min-w-48 flex-1" :aria-label="t('mail.folders.label')" />
          <UInput v-model="filters.q" size="sm" icon="i-lucide-search" :placeholder="t('mail.filters.search')" class="min-w-48 flex-1" />
        </div>
        <!-- Filters and order, kept together on their own line: the search has the line above. -->
        <div class="flex items-center gap-2">
          <UPopover v-model:open="filtersOpen" :content="{ align: 'start' }">
            <UButton color="neutral" variant="outline" size="sm" icon="i-lucide-list-filter" :label="t('mail.filters.title')">
              <template v-if="activeFilters" #trailing><UBadge :label="String(activeFilters)" size="sm" variant="soft" /></template>
            </UButton>
            <template #content>
              <div class="flex w-72 flex-col gap-3 p-4">
                <UFormField :label="t('mail.filters.from')"><UInput v-model="filters.from" size="sm" class="w-full" /></UFormField>
                <UFormField :label="t('mail.filters.to')"><UInput v-model="filters.to" size="sm" class="w-full" /></UFormField>
                <div class="grid grid-cols-2 gap-2">
                  <UFormField :label="t('mail.filters.since')"><UInput v-model="filters.since" type="date" size="sm" class="w-full" /></UFormField>
                  <UFormField :label="t('mail.filters.until')"><UInput v-model="filters.until" type="date" size="sm" class="w-full" /></UFormField>
                </div>
                <UFormField :label="t('mail.filters.state')"><USelect v-model="filters.unread" :items="unreadItems" size="sm" class="w-full" /></UFormField>
                <UFormField :label="t('mail.filters.files')"><USelect v-model="filters.attachments" :items="attachmentItems" size="sm" class="w-full" /></UFormField>
                <UButton color="neutral" variant="ghost" size="sm" :label="t('mail.filters.clear')" :disabled="!activeFilters" @click="clearFilters" />
              </div>
            </template>
          </UPopover>
          <div class="ml-auto flex items-center">
            <USelect v-model="filters.sort" :items="sortItems" size="sm" class="w-32" :aria-label="t('mail.sort.label')" />
            <UButton
              color="neutral" variant="ghost" size="sm" :icon="filters.order === 'desc' ? 'i-lucide-arrow-down-wide-narrow' : 'i-lucide-arrow-up-narrow-wide'"
              :aria-label="filters.order === 'desc' ? t('mail.sort.desc') : t('mail.sort.asc')" @click="filters.order = filters.order === 'desc' ? 'asc' : 'desc'"
            />
          </div>
        </div>
        <div class="flex min-h-8 flex-wrap items-center gap-2">
          <UCheckbox :model-value="allSelected" :disabled="!list.length" :aria-label="t('mail.selectAll')" @update:model-value="toggleAll(!!$event)" />
          <template v-if="selected.length">
            <span class="fm-caption">{{ t('mail.selected', { n: formatNumber(selected.length) }, selected.length) }}</span>
            <UButton color="neutral" variant="ghost" size="xs" icon="i-lucide-mail-open" :label="t('mail.actions.markRead')" @click="markSelected(true)" />
            <UButton color="neutral" variant="ghost" size="xs" icon="i-lucide-mail" :label="t('mail.actions.markUnread')" @click="markSelected(false)" />
            <UButton color="error" variant="ghost" size="xs" icon="i-lucide-trash-2" :label="t('common.delete')" @click="Object.assign(confirm, { open: true, kind: 'selected' })" />
          </template>
          <span v-else class="fm-caption">{{ t('mail.count', { n: formatNumber(total) }, total) }}</span>
          <div class="ml-auto flex items-center gap-1">
            <UButton color="neutral" variant="ghost" size="xs" icon="i-lucide-refresh-cw" :loading="refreshing" :aria-label="t('mail.actions.refresh')" @click="refresh" />
            <UButton
              color="error" variant="ghost" size="xs" icon="i-lucide-eraser" :label="t('mail.actions.empty')" :disabled="!total"
              @click="Object.assign(confirm, { open: true, kind: 'folder' })"
            />
          </div>
        </div>
      </template>

      <div v-if="loading" class="flex flex-col gap-3 p-4" aria-busy="true">
        <USkeleton v-for="i in 6" :key="i" class="h-12 w-full" />
      </div>
      <p v-else-if="!list.length" class="px-4 py-10 text-center text-xs text-muted">
        {{ activeFilters || filters.q ? t('mail.empty.filtered') : t('mail.empty.messages') }}
      </p>
      <ul v-else class="divide-y divide-default">
        <li
          v-for="m in list" :key="m.id"
          class="group flex cursor-pointer items-start gap-3 px-4 py-3 transition-colors hover:bg-elevated/60"
          :class="{ 'bg-primary/5': m.id === openId }"
          role="button" tabindex="0" :aria-current="m.id === openId || undefined"
          @click="open(m)" @keydown.enter="open(m)"
        >
          <UCheckbox :model-value="selected.includes(m.id)" class="mt-0.5" :aria-label="t('mail.select')" @click.stop @update:model-value="toggle(m.id, !!$event)" />
          <span class="mt-1.5 size-2 shrink-0 rounded-full" :class="m.seen ? 'bg-transparent' : 'bg-primary'" :aria-label="m.seen ? undefined : t('mail.filters.unread')" />
          <div class="min-w-0 flex-1">
            <div class="flex items-baseline gap-2">
              <p class="min-w-0 flex-1 truncate text-[13px]" :class="m.seen ? 'text-default' : 'font-semibold text-highlighted'">
                <span v-if="showSent" class="text-muted">{{ t('mail.toPrefix') }} </span>{{ showSent ? recipient(m) : sender(m) }}
              </p>
              <UIcon v-if="m.attachments" name="i-lucide-paperclip" class="size-3.5 shrink-0 text-muted" :aria-label="t('mail.files', { n: m.attachments }, m.attachments)" />
              <time class="shrink-0 text-[11px] text-muted" :datetime="m.received_at" :title="formatDateTime(m.received_at)">{{ when(m.received_at) }}</time>
            </div>
            <p class="truncate text-xs" :class="m.seen ? 'text-muted' : 'font-medium text-default'">{{ m.subject || t('mail.noSubject') }}</p>
            <p class="truncate text-[11px] text-dimmed">{{ m.snippet || '—' }}</p>
          </div>
          <span class="hidden shrink-0 text-[10px] text-dimmed sm:inline">{{ formatBytes(m.size) }}</span>
        </li>
      </ul>
      <div class="px-4 pb-3">
        <TablePagination v-model:page="page" :total="total" :from="from" :to="to" :page-size="pageSize" @update:page-size="pageSize = PAGE_SIZES.includes($event) ? $event : 25" />
      </div>
    </UCard>

    <!-- Reader -->
    <MailReader
      v-if="openId" :id="openId" :can-send="canSend" :closable="!wide" @close="openId = ''" @reply="reply" @expand="expanded = true"
      @delete="Object.assign(confirm, { open: true, kind: 'one', id: openId })"
    />
    <UCard v-else-if="wide">
      <div class="flex flex-col items-center gap-2 py-16 text-center text-muted">
        <UIcon name="i-lucide-mail-open" class="size-8" />
        <p class="text-xs">{{ t('mail.pick') }}</p>
      </div>
    </UCard>
  </div>

  <!-- The message opened, almost full screen. -->
  <UModal
    v-model:open="expanded" :title="t('mail.reader.expandedTitle')" :description="t('mail.reader.expandedDescription')"
    :ui="{ content: 'h-full max-w-none sm:max-w-none' }"
  >
    <template #content>
      <MailReader
        v-if="openId" :id="openId" :can-send="canSend" :closable="false" expanded @close="expanded = false" @reply="reply"
        @delete="Object.assign(confirm, { open: true, kind: 'one', id: openId })"
      />
    </template>
  </UModal>

  <ConfirmModal
    v-model:open="confirm.open" :eyebrow="t('mail.confirm.destructive')" :title="confirmText.title" :description="confirmText.description"
    :confirm="confirmText.confirm" @confirm="onConfirm"
  />
</template>

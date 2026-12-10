<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import { useLocalStorage, useMediaQuery } from '@vueuse/core'
import { useI18n } from 'vue-i18n'
import {
  actions, downloadFile, fetchMail, fetchMailSource, mailFileUrl, mailHtmlUrl, mailRawUrl, setMailSeen, toast,
  type MailDetail,
} from '../../composables/useFm'
import { shell } from '../../lib/shell'
import { formatBytes, formatDateTime } from '../../i18n'

/**
 * Reader of a message: its addresses and envelope, then its HTML (in a sandboxed frame, at the width of a desktop,
 * a tablet or a phone, or in a page of its own), its text, its source and its headers, and its files. Opening it marks
 * it read. `expanded`: shown in the dialog covering almost the whole screen, which `close` closes.
 */
const props = defineProps<{ id: string; canSend: boolean; closable: boolean; expanded?: boolean }>()
const emit = defineEmits<{ close: []; reply: [m: MailDetail]; delete: []; expand: [] }>()
const { t } = useI18n()

const msg = ref<MailDetail | null>(null)
const error = ref('')
const view = ref('html')
const source = ref<string | null>(null)

async function load(id: string) {
  msg.value = null
  error.value = ''
  source.value = null
  try {
    const m = await fetchMail(id)
    if (id !== props.id) return
    msg.value = m
    if (view.value === 'html' && !m.html) view.value = 'text'
    if (!m.seen) void setMailSeen([id], true)
  } catch (e) {
    error.value = e instanceof Error ? e.message : String(e)
  }
}
watch(() => props.id, (id) => void load(id), { immediate: true })
watch([view, () => props.id], async ([v]) => {
  if (v !== 'source' || source.value !== null) return
  try {
    source.value = await fetchMailSource(props.id)
  } catch (e) {
    source.value = ''
    toast('error', t('store.loadFailed'), e instanceof Error ? e.message : String(e))
  }
})

const views = computed(() => [
  { label: 'HTML', value: 'html', disabled: !msg.value?.html },
  { label: t('mail.reader.text'), value: 'text' },
  { label: t('mail.reader.source'), value: 'source' },
  { label: t('mail.reader.headers', { n: msg.value?.headers.length ?? 0 }), value: 'headers' },
])

// ---------- HTML preview ----------
/** Width of the preview: that of a desktop, a tablet or a phone (remembered on this device). */
const width = useLocalStorage<'desktop' | 'tablet' | 'phone'>('fm-mail-width', 'desktop')
const WIDTHS = { desktop: '100%', tablet: '768px', phone: '375px' }
/** The widths are offered from a tablet up; a phone shows the message at its own width, that of a phone. */
const pickWidth = useMediaQuery('(min-width: 768px)')
const frameWidth = computed(() => (pickWidth.value ? WIDTHS[width.value] : '100%'))
/** Remote images (and fonts, styles) of the HTML, loaded unless blocked (remembered on this device). */
const blockRemote = useLocalStorage('fm-mail-block-remote', false)
/**
 * The frame runs no script and reaches nothing of the dashboard (sandbox without allow-same-origin or allow-scripts);
 * its links open in a new tab. The cid: images were inlined by the daemon.
 */
const srcdoc = computed(() => {
  const html = msg.value?.html ?? ''
  const remote = blockRemote.value ? '' : ' https: http:'
  const csp = `default-src 'none'; img-src data:${remote}; style-src 'unsafe-inline'${remote}; font-src data:${remote}; media-src data:${remote}`
  return `<!doctype html><html><head><meta charset="utf-8"><meta http-equiv="Content-Security-Policy" content="${csp}">`
    + '<meta name="viewport" content="width=device-width, initial-scale=1"><base target="_blank">'
    + `<style>html{color-scheme:light}body{margin:0;padding:12px;background:#fff}</style></head><body>${html}</body></html>`
})

// ---------- Addresses ----------
const fmt = (list: { name: string; address: string }[]) => list.map((a) => (a.name ? `${a.name} <${a.address}>` : a.address)).join(', ')
const rows = computed(() => {
  const m = msg.value
  if (!m) return []
  return [
    { label: t('mail.reader.from'), value: fmt(m.from_list) || m.mail_from },
    { label: t('mail.reader.to'), value: fmt(m.to_list) },
    { label: 'Cc', value: fmt(m.cc_list) },
    { label: t('mail.reader.bcc'), value: fmt(m.bcc_list), hint: t('mail.reader.bccHint') },
    { label: t('mail.reader.replyTo'), value: fmt(m.reply_to) },
    { label: t('mail.reader.date'), value: m.date ? formatDateTime(m.date) : '' },
  ].filter((r) => r.value)
})
const envelope = computed(() => {
  const m = msg.value
  if (!m) return ''
  const e = m.envelope
  return [
    t('mail.reader.received', { date: formatDateTime(m.received_at) }), `MAIL FROM <${m.mail_from}>`,
    e.helo && `HELO ${e.helo}`, e.remote, e.auth_user && t('mail.reader.auth', { user: e.auth_user }), e.tls ? 'STARTTLS' : '', formatBytes(m.size),
  ].filter(Boolean).join(' · ')
})

// ---------- Actions ----------
/** The HTML in a page of its own: a browser tab, or the browser built into the mobile app. */
function openHtml() {
  window.open(mailHtmlUrl(props.id, !blockRemote.value), '_blank', 'noopener')
}
function save(name: string, url: string) {
  if (!shell.saveUrl) { window.open(url, '_blank'); return }
  void downloadFile(name, url)
}
const resend = reactive({ open: false, to: '' })
watch(() => resend.open, (o) => { if (o) resend.to = msg.value?.recipients.join(', ') ?? '' })
async function submitResend() {
  const to = resend.to.split(/[\s,;]+/).filter(Boolean)
  if (!to.length) return
  resend.open = false
  await actions.resendMail(props.id, to)
}
async function markUnread() {
  await setMailSeen([props.id], false)
  emit('close')
}
function copy(v: string) {
  navigator.clipboard?.writeText(v)
  toast('info', t('mail.reader.copied'))
}
const headersText = computed(() => msg.value?.headers.map((h) => `${h.name}: ${h.value}`).join('\n') ?? '')
const visibleFiles = computed(() => msg.value?.files ?? [])
</script>

<template>
  <UCard
    :class="expanded && 'flex h-full min-h-0 flex-col rounded-none bg-transparent ring-0'"
    :ui="{ header: 'px-4 py-3.5 sm:px-5', body: ['p-4 sm:p-5', expanded && 'min-h-0 flex-1 overflow-y-auto'] }"
  >
    <template #header>
      <div class="flex items-start gap-2">
        <UButton v-if="closable" color="neutral" variant="ghost" size="sm" icon="i-lucide-arrow-left" :aria-label="t('common.back')" @click="emit('close')" />
        <h2 class="min-w-0 flex-1 text-base font-semibold break-words text-highlighted">
          <USkeleton v-if="!msg && !error" class="h-5 w-2/3" />
          <template v-else>{{ msg?.subject || t('mail.noSubject') }}</template>
        </h2>
        <UButton
          v-if="!expanded" color="neutral" variant="ghost" size="sm" icon="i-lucide-maximize-2" :aria-label="t('mail.reader.expand')"
          @click="emit('expand')"
        />
        <UButton
          v-if="!closable" color="neutral" variant="ghost" size="sm" :icon="expanded ? 'i-lucide-minimize-2' : 'i-lucide-x'"
          :aria-label="expanded ? t('mail.reader.collapse') : t('common.close')" @click="emit('close')"
        />
      </div>
      <div v-if="msg" class="mt-3 flex flex-wrap items-center gap-1">
        <UButton color="neutral" variant="outline" size="xs" icon="i-lucide-reply" :label="t('mail.reader.reply')" :disabled="!canSend" @click="emit('reply', msg)" />
        <UPopover v-model:open="resend.open">
          <UButton color="neutral" variant="outline" size="xs" icon="i-lucide-forward" :label="t('mail.reader.resend')" :disabled="!canSend" />
          <template #content>
            <form class="flex w-80 flex-col gap-3 p-4" @submit.prevent="submitResend">
              <UFormField :label="t('mail.reader.resendTo')" :help="t('mail.reader.resendHelp')">
                <UTextarea v-model="resend.to" :rows="2" autoresize class="w-full" />
              </UFormField>
              <UButton type="submit" :label="t('mail.reader.resend')" size="sm" block :disabled="!resend.to.trim()" />
            </form>
          </template>
        </UPopover>
        <UButton color="neutral" variant="ghost" size="xs" icon="i-lucide-mail" :label="t('mail.actions.markUnread')" @click="markUnread" />
        <UButton color="neutral" variant="ghost" size="xs" icon="i-lucide-download" label=".eml" :aria-label="t('mail.reader.downloadEml')" @click="save(`${id}.eml`, mailRawUrl(id, true))" />
        <UButton color="error" variant="ghost" size="xs" icon="i-lucide-trash-2" :label="t('common.delete')" class="ml-auto" @click="emit('delete')" />
      </div>
    </template>

    <UAlert v-if="error" color="error" variant="soft" icon="i-lucide-circle-alert" :description="error" />
    <div v-else-if="!msg" class="flex flex-col gap-2" aria-busy="true">
      <USkeleton v-for="i in 4" :key="i" class="h-4 w-full" />
      <USkeleton class="mt-3 h-64 w-full" />
    </div>
    <template v-else>
      <dl class="grid grid-cols-[auto_minmax(0,1fr)] gap-x-3 gap-y-1 text-xs">
        <template v-for="r in rows" :key="r.label">
          <dt class="text-muted">{{ r.label }}</dt>
          <dd class="break-words text-highlighted" :title="r.hint">{{ r.value }}</dd>
        </template>
      </dl>
      <p class="mt-2 text-[10px] leading-3.75 break-words text-dimmed">{{ envelope }}</p>

      <!-- Files -->
      <div v-if="visibleFiles.length" class="mt-4 flex flex-wrap gap-2">
        <div
          v-for="f in visibleFiles" :key="f.index"
          class="flex max-w-full min-w-0 items-center gap-2 rounded-md border border-default px-2.5 py-1.5"
        >
          <UIcon :name="f.content_type.startsWith('image/') ? 'i-lucide-image' : 'i-lucide-paperclip'" class="size-4 shrink-0 text-muted" />
          <div class="min-w-0">
            <p class="max-w-56 truncate text-xs text-highlighted" :title="f.filename">{{ f.filename }}</p>
            <p class="truncate text-[10px] text-muted">{{ f.content_type }} · {{ formatBytes(f.size) }}<template v-if="f.inline"> · {{ t('mail.reader.inline') }}</template></p>
          </div>
          <UButton color="neutral" variant="ghost" size="xs" icon="i-lucide-eye" :aria-label="t('mail.reader.openFile')" @click="save(f.filename, mailFileUrl(id, f.index, true))" />
          <UButton color="neutral" variant="ghost" size="xs" icon="i-lucide-download" :aria-label="t('mail.reader.downloadFile')" @click="save(f.filename, mailFileUrl(id, f.index))" />
        </div>
      </div>

      <!-- Views -->
      <div class="mt-4 flex flex-wrap items-center gap-2">
        <UTabs v-model="view" :items="views" :content="false" size="xs" variant="pill" class="min-w-0" />
        <template v-if="view === 'html'">
          <UFieldGroup v-if="pickWidth" class="ml-auto">
            <UButton
              v-for="(w, k) in { desktop: 'i-lucide-monitor', tablet: 'i-lucide-tablet', phone: 'i-lucide-smartphone' }" :key="k"
              :icon="w" size="xs" :color="width === k ? 'primary' : 'neutral'" :variant="width === k ? 'soft' : 'outline'"
              :aria-label="t(`mail.reader.width.${k}`)" :aria-pressed="width === k" @click="width = k"
            />
          </UFieldGroup>
          <USwitch v-model="blockRemote" size="xs" :label="t('mail.reader.blockRemote')" :class="!pickWidth && 'ml-auto'" />
          <UButton color="neutral" variant="outline" size="xs" icon="i-lucide-external-link" :label="t('mail.reader.openHtml')" @click="openHtml" />
        </template>
        <UButton v-else-if="view === 'source'" color="neutral" variant="ghost" size="xs" icon="i-lucide-copy" :label="t('common.copy')" class="ml-auto" :disabled="!source" @click="copy(source ?? '')" />
        <UButton v-else-if="view === 'headers'" color="neutral" variant="ghost" size="xs" icon="i-lucide-copy" :label="t('common.copy')" class="ml-auto" @click="copy(headersText)" />
      </div>

      <div class="mt-3">
        <div v-if="view === 'html'" class="overflow-x-auto rounded-lg border border-default bg-elevated/40 p-2">
          <iframe
            :key="`${id}-${blockRemote}`" :srcdoc="srcdoc" sandbox="allow-popups allow-popups-to-escape-sandbox" referrerpolicy="no-referrer"
            :title="msg.subject" class="mx-auto block resize-y rounded bg-white transition-[width]"
            :class="expanded ? 'h-[calc(100dvh-20rem)] min-h-96' : 'h-[70vh]'" :style="{ width: frameWidth, maxWidth: '100%' }"
          />
        </div>
        <pre v-else-if="view === 'text'" class="max-h-[70vh] overflow-auto rounded-lg bg-elevated/50 p-4 font-mono text-xs leading-5 whitespace-pre-wrap break-words text-highlighted">{{ msg.text || t('mail.reader.noText') }}</pre>
        <template v-else-if="view === 'source'">
          <USkeleton v-if="source === null" class="h-64 w-full" />
          <pre v-else class="max-h-[70vh] overflow-auto rounded-lg bg-sage-950 p-4 font-mono text-[11px] leading-4.5 whitespace-pre-wrap break-all text-sage-200">{{ source }}</pre>
        </template>
        <div v-else class="max-h-[70vh] overflow-auto rounded-lg border border-default">
          <table class="w-full text-left text-[11px]">
            <tbody class="divide-y divide-default">
              <tr v-for="(h, i) in msg.headers" :key="i" class="align-top">
                <th class="w-40 px-3 py-1.5 font-mono font-medium whitespace-nowrap text-muted">{{ h.name }}</th>
                <td class="px-3 py-1.5 font-mono break-all text-highlighted">{{ h.value }}</td>
              </tr>
            </tbody>
          </table>
        </div>
      </div>
    </template>
  </UCard>
</template>

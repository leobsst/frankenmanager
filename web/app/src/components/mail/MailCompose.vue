<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { actions, type MailDraft, type Mailbox } from '../../composables/useFm'
import { formatBytes } from '../../i18n'

/**
 * Writes a message and sends it through the local server, as an application would: to local addresses or any other
 * (kept too, never relayed), with a text body, an HTML one or both (multipart/alternative), and files.
 */
const props = defineProps<{ draft: MailDraft; mailboxes: Mailbox[]; maxSizeMb: number }>()
const open = defineModel<boolean>('open', { default: false })
const { t } = useI18n()

const form = reactive({ from: '', to: '', cc: '', bcc: '', subject: '', text: '', html: '', inReplyTo: '' })
const files = ref<File[]>([])
const body = ref('text')
const showCopies = ref(false)
const sending = ref(false)
const error = ref('')

const join = (l: string[]) => l.join(', ')
watch(open, (o) => {
  if (!o) return
  const d = props.draft
  Object.assign(form, { from: d.from, to: join(d.to), cc: join(d.cc), bcc: join(d.bcc), subject: d.subject, text: d.text, html: d.html, inReplyTo: d.inReplyTo ?? '' })
  files.value = [...d.files]
  body.value = d.html && !d.text ? 'html' : 'text'
  showCopies.value = !!(d.cc.length || d.bcc.length)
  error.value = ''
})

const split = (v: string) => v.split(/[,;\n]+/).map((x) => x.trim()).filter(Boolean)
const locals = computed(() => props.mailboxes.map((m) => (m.name ? `${m.name} <${m.address}>` : m.address)))
const bodies = computed(() => [
  { label: t('mail.compose.text'), value: 'text' },
  { label: 'HTML', value: 'html' },
])

// ---------- Files ----------
const picker = ref<HTMLInputElement>()
const size = computed(() => files.value.reduce((n, f) => n + f.size, 0))
// base64 and the rest of the message: about a third more than the files.
const tooLarge = computed(() => size.value * 1.37 > props.maxSizeMb * 1024 * 1024)
function addFiles(e: Event) {
  const input = e.target as HTMLInputElement
  files.value = [...files.value, ...Array.from(input.files ?? [])]
  input.value = ''
}
const removeFile = (i: number) => { files.value = files.value.filter((_, j) => j !== i) }

const valid = computed(() => !!form.from.trim() && split(form.to).length + split(form.cc).length + split(form.bcc).length > 0 && !tooLarge.value)
async function send() {
  if (!valid.value || sending.value) return
  sending.value = true
  error.value = (await actions.sendMail({
    from: form.from.trim(), to: split(form.to), cc: split(form.cc), bcc: split(form.bcc), subject: form.subject,
    text: form.text, html: form.html, inReplyTo: form.inReplyTo || undefined, files: files.value,
  })) ?? ''
  sending.value = false
  if (!error.value) open.value = false
}
</script>

<template>
  <UModal v-model:open="open" :title="t('mail.compose.title')" :description="t('mail.compose.description')" :ui="{ content: 'sm:max-w-180', footer: 'justify-end gap-2' }">
    <template #body>
      <form id="mail-compose" class="flex flex-col gap-3" @submit.prevent="send">
        <UFormField :label="t('mail.compose.from')" required>
          <UInput v-model="form.from" list="mail-compose-locals" placeholder="Alice <alice@app.test>" class="w-full" autocomplete="off" />
          <datalist id="mail-compose-locals">
            <option v-for="a in locals" :key="a" :value="a" />
          </datalist>
        </UFormField>
        <UFormField :label="t('mail.compose.to')" :help="t('mail.compose.toHelp')">
          <template #hint>
            <UButton v-if="!showCopies" color="neutral" variant="link" size="xs" :label="t('mail.compose.copies')" class="p-0" @click="showCopies = true" />
          </template>
          <UInput v-model="form.to" list="mail-compose-locals" placeholder="bob@app.test, carol@example.test" class="w-full" autocomplete="off" />
        </UFormField>
        <div v-if="showCopies" class="grid gap-3 sm:grid-cols-2">
          <UFormField label="Cc"><UInput v-model="form.cc" class="w-full" autocomplete="off" /></UFormField>
          <UFormField :label="t('mail.reader.bcc')"><UInput v-model="form.bcc" class="w-full" autocomplete="off" /></UFormField>
        </div>
        <UFormField :label="t('mail.compose.subject')">
          <UInput v-model="form.subject" class="w-full" />
        </UFormField>
        <div>
          <div class="mb-2 flex items-center gap-2">
            <UTabs v-model="body" :items="bodies" :content="false" size="xs" variant="pill" />
            <span class="fm-caption">{{ t('mail.compose.bodiesHelp') }}</span>
          </div>
          <UTextarea v-if="body === 'text'" v-model="form.text" :rows="10" class="w-full" :placeholder="t('mail.compose.textPlaceholder')" />
          <UTextarea v-else v-model="form.html" :rows="10" class="w-full font-mono" :ui="{ base: 'font-mono text-xs' }" placeholder="<h1>Hello</h1>" />
        </div>
        <div>
          <input ref="picker" type="file" multiple class="hidden" @change="addFiles">
          <UButton color="neutral" variant="outline" size="sm" icon="i-lucide-paperclip" :label="t('mail.compose.attach')" @click="picker?.click()" />
          <span class="ml-2 fm-caption" :class="{ 'text-error': tooLarge }">
            {{ t('mail.compose.size', { size: formatBytes(size), max: maxSizeMb }) }}
          </span>
          <ul v-if="files.length" class="mt-2 flex flex-wrap gap-2">
            <li v-for="(f, i) in files" :key="`${f.name}-${i}`" class="flex items-center gap-1.5 rounded-md border border-default py-1 pr-1 pl-2.5 text-xs">
              <span class="max-w-48 truncate" :title="f.name">{{ f.name }}</span>
              <span class="text-[10px] text-muted">{{ formatBytes(f.size) }}</span>
              <UButton color="neutral" variant="ghost" size="xs" icon="i-lucide-x" :aria-label="t('common.delete')" @click="removeFile(i)" />
            </li>
          </ul>
        </div>
        <UAlert v-if="error" color="error" variant="soft" icon="i-lucide-circle-alert" :description="error" />
      </form>
    </template>
    <template #footer>
      <UButton color="neutral" variant="outline" :label="t('common.cancel')" @click="open = false" />
      <UButton type="submit" form="mail-compose" icon="i-lucide-send" :label="t('mail.compose.send')" :loading="sending" :disabled="!valid" />
    </template>
  </UModal>
</template>

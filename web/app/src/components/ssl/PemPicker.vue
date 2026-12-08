<script setup lang="ts">
import { ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'

// One PEM file (a certificate with its chain, or a private key), read in the browser: only its text is kept, to be
// sent to the daemon. No `accept` filter: the usual extensions (.pem, .crt, .key) have no MIME type the mobile
// pickers know, which would grey the files out.
defineProps<{ label: string }>()
const content = defineModel<string>({ default: '' })
const { t } = useI18n()

/** The daemon refuses more (ssl.MaxPEMSize). */
const MAX_SIZE = 256 * 1024
const input = ref<HTMLInputElement>()
const name = ref('')
const error = ref('')
// Emptied by the form once sent.
watch(content, (v) => { if (!v) name.value = '' })

async function onFile(e: Event) {
  const el = e.target as HTMLInputElement
  const picked = el.files?.[0]
  el.value = ''
  if (!picked) return
  error.value = ''
  if (picked.size > MAX_SIZE) { error.value = t('ssl.own.errors.tooBig'); return }
  const text = await picked.text()
  if (!text.includes('-----BEGIN ')) { error.value = t('ssl.own.errors.notPem'); return }
  name.value = picked.name
  content.value = text
}
</script>

<template>
  <UFormField :label="label" :error="error || undefined">
    <UButton
      block color="neutral" variant="outline" size="lg" class="justify-start font-normal"
      :icon="content ? 'i-lucide-file-check' : 'i-lucide-file-up'" :label="name || t('ssl.own.chooseFile')" @click="input?.click()"
    />
    <input ref="input" type="file" class="hidden" @change="onFile">
  </UFormField>
</template>

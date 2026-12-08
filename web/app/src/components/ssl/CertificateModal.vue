<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { actions, state, type CertSource } from '../../composables/useFm'
import PemPicker from './PemPicker.vue'

// Serves a host with a certificate of one's own (`PUT /api/v1/hosts/{name}/certificate`): uploaded from this
// device, or read by the daemon from files of its machine, which it then reads again on every start.
const props = defineProps<{ host: string }>()
const open = defineModel<boolean>('open', { default: false })
const { t } = useI18n()

const source = ref<'upload' | 'path'>('upload')
const sources = computed(() => [
  { value: 'upload', label: t('ssl.own.upload.label'), description: t('ssl.own.upload.description') },
  { value: 'path', label: t('ssl.own.path.label'), description: t('ssl.own.path.description') },
])
const form = reactive({ cert: '', key: '', certPath: '', keyPath: '' })
const error = ref('')
const busy = ref(false)
watch(open, (o) => {
  if (!o) return
  // The files of a certificate given by its path are offered again, to replace it.
  const own = state.ssl.own[props.host]
  Object.assign(form, { cert: '', key: '', certPath: own?.path ?? '', keyPath: own?.keyPath ?? '' })
  source.value = own?.path ? 'path' : 'upload'
  error.value = ''
})

const body = computed<CertSource | null>(() => {
  if (source.value === 'upload') return form.cert && form.key ? { cert: form.cert, key: form.key } : null
  const [cert, key] = [form.certPath.trim(), form.keyPath.trim()]
  return cert && key ? { cert_path: cert, key_path: key } : null
})

async function submit() {
  if (!body.value || busy.value) return
  busy.value = true
  error.value = (await actions.setCertificate(props.host, body.value)) ?? ''
  busy.value = false
  if (!error.value) open.value = false
}
</script>

<template>
  <UModal v-model:open="open" :title="t('ssl.own.title')" :description="t('ssl.own.description', { host })" :ui="{ content: 'sm:max-w-120', footer: 'justify-end gap-2' }">
    <template #body>
      <form class="flex flex-col gap-4" @submit.prevent="submit">
        <URadioGroup v-model="source" :items="sources" variant="card" indicator="end" :ui="{ fieldset: 'gap-2', label: 'text-[13px]', description: 'text-[11px]' }" />
        <div v-if="source === 'upload'" class="grid gap-4 sm:grid-cols-2">
          <PemPicker v-model="form.cert" :label="t('ssl.own.cert')" />
          <PemPicker v-model="form.key" :label="t('ssl.own.key')" />
        </div>
        <template v-else>
          <UFormField :label="t('ssl.own.cert')"><UInput v-model="form.certPath" placeholder="/etc/ssl/app.pem" size="lg" class="w-full font-mono" /></UFormField>
          <UFormField :label="t('ssl.own.key')"><UInput v-model="form.keyPath" placeholder="/etc/ssl/app-key.pem" size="lg" class="w-full font-mono" /></UFormField>
        </template>
        <p class="fm-hint">{{ t('ssl.own.hint') }}</p>
        <UAlert v-if="error" color="error" variant="soft" :description="error" />
      </form>
    </template>
    <template #footer="{ close }">
      <UButton color="neutral" variant="ghost" :label="t('common.cancel')" @click="close" />
      <UButton :label="t('ssl.own.submit')" :loading="busy" :disabled="!body" @click="submit" />
    </template>
  </UModal>
</template>

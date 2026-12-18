<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { PROJECTS_ROOT, actions, nodeVersions, type FieldErrors, type NodeApp, type NodeForm } from '../../composables/useFm'

// How a Node.js app runs (`PUT /api/v1/hosts/{name}/node`).
const props = defineProps<{ name: string; app: NodeApp }>()
const { t } = useI18n()
const open = defineModel<boolean>('open', { default: false })

const form = reactive<NodeForm>({ directory: '', version: '', command: '', port: '' })
const errors = ref<FieldErrors>({})
const busy = ref(false)
const versions = computed(() => nodeVersions().map((v) => ({ label: `Node.js ${v}`, value: v })))
const complete = computed(() => Object.values(form).every((v) => `${v}`.trim()))

watch(open, (o) => {
  if (!o) return
  const { directory, version, command, port } = props.app
  Object.assign(form, { directory, version, command, port: String(port) })
  errors.value = {}
})

async function submit() {
  busy.value = true
  const err = await actions.updateNode(props.name, form)
  busy.value = false
  errors.value = err ?? {}
  if (!err) open.value = false
}
</script>

<template>
  <UModal v-model:open="open" :description="t('nodeApp.description')" :ui="{ content: 'sm:max-w-105', footer: 'justify-end gap-2' }">
    <template #title>
      <span class="block text-[10px] font-semibold tracking-wide text-muted uppercase">{{ t('nodeApp.eyebrow') }}</span>
      <span class="mt-4 block text-lg">{{ name }}</span>
    </template>
    <template #body>
      <form id="node-form" class="flex flex-col gap-4" @submit.prevent="submit">
        <UFormField :label="t('nodeApp.version')">
          <USelect v-model="form.version" :items="versions" class="w-full" />
        </UFormField>
        <UFormField :label="t('nodeApp.command')" :help="t('nodeApp.commandHelp')" :error="errors.command">
          <UInput v-model="form.command" autocapitalize="off" autocorrect="off" spellcheck="false" class="w-full" :ui="{ base: 'font-mono' }" @update:model-value="errors = {}" />
        </UFormField>
        <UFormField :label="t('nodeApp.directory')" :help="t('nodeApp.directoryHelp', { root: PROJECTS_ROOT })" :error="errors.directory">
          <UInput v-model="form.directory" autocapitalize="off" autocorrect="off" spellcheck="false" class="w-full" @update:model-value="errors = {}" />
        </UFormField>
        <UFormField :label="t('nodeApp.port')" :help="t('nodeApp.portHelp', { variable: 'PORT' })" :error="errors.port">
          <UInput v-model="form.port" inputmode="numeric" class="w-full" @update:model-value="errors = {}" />
        </UFormField>
      </form>
    </template>
    <template #footer="{ close }">
      <UButton color="neutral" variant="outline" :label="t('common.cancel')" @click="close" />
      <UButton type="submit" form="node-form" :label="t('nodeApp.submit')" :loading="busy" :disabled="!complete" />
    </template>
  </UModal>
</template>

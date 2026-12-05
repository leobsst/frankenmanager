<script lang="ts">
/** One way to use a service: a framework, a language, a tool. `code` gets the function that hides a secret. */
export interface IntegrationExample {
  id: string
  label: string
  /** Heading of the selector the example is listed under (frameworks, plain PHP, other languages…). */
  group: string
  /** Where the code goes (the file, or the command), shown above it and named when it is copied. */
  file: string
  code: (secret: (v: string) => string) => string
}
</script>

<script setup lang="ts" generic="E extends IntegrationExample">
import { computed, ref } from 'vue'
import { useLocalStorage } from '@vueuse/core'
import { useI18n } from 'vue-i18n'
import { toast } from '../composables/useFm'

/**
 * "Integration" card of the pages of the services (S3, databases, Redis, WebSocket): the configuration of the service
 * written for the way it is used, picked in a selector (the choice is remembered on this device, under `storageKey`).
 * Secrets are hidden until revealed: with the eye of the card, or, when `mask` is given, with the page's own switch.
 * Slots: `toolbar` (more controls before Copy: a bucket, an engine) and `notes` (text under the code, for the example).
 */
const props = defineProps<{
  title: string
  subtitle: string
  storageKey: string
  examples: E[]
  /** Chosen by the caller (it shares its own reveal switch); without it the card hides secrets itself. */
  mask?: (v: string) => string
  useLabel: string
  copiedTitle: string
  copiedHelp: (file: string) => string
}>()
const { t } = useI18n()

const chosen = useLocalStorage(props.storageKey, '')
const example = computed(() => props.examples.find((e) => e.id === chosen.value) ?? props.examples[0])

/** The examples in the selector, one block per group. */
const items = computed(() => {
  const groups: { type?: 'label'; label: string; value?: string }[][] = []
  for (const e of props.examples) {
    let group = groups.find((g) => g[0]?.label === e.group)
    if (!group) groups.push((group = [{ type: 'label', label: e.group }]))
    group.push({ label: e.label, value: e.id })
  }
  return groups
})

const reveal = ref(false)
const mask = (v: string) => (props.mask ? props.mask(v) : reveal.value ? v : '••••••••')
function copy() {
  if (!example.value) return
  navigator.clipboard?.writeText(example.value.code((v) => v))
  toast('info', props.copiedTitle, props.copiedHelp(example.value.file))
}
</script>

<template>
  <UCard :ui="{ body: 'p-5 sm:p-5' }">
    <div class="flex flex-wrap items-center gap-3">
      <div class="min-w-0">
        <h2 class="text-[15px] font-semibold text-highlighted">{{ title }}</h2>
        <p class="mt-1 text-[11px] text-muted">{{ subtitle }}</p>
      </div>
      <div class="ml-auto flex flex-wrap items-center gap-2">
        <USelect :model-value="example?.id" :items="items" size="sm" class="w-44" :aria-label="useLabel" @update:model-value="chosen = String($event)" />
        <slot name="toolbar" />
        <UButton
          v-if="!props.mask" color="neutral" variant="ghost" size="sm" :icon="reveal ? 'i-lucide-eye-off' : 'i-lucide-eye'"
          :label="reveal ? t('common.hide') : t('common.show')" :aria-pressed="reveal" @click="reveal = !reveal"
        />
        <UButton color="neutral" variant="outline" icon="i-lucide-copy" :label="t('common.copy')" size="sm" @click="copy" />
      </div>
    </div>
    <template v-if="example">
      <p class="mt-3.5 truncate font-mono text-[10px] text-dimmed">{{ example.file }}</p>
      <pre class="mt-1.5 max-h-[420px] overflow-auto rounded-lg bg-sage-950 p-4 font-mono text-xs leading-[19px] text-sage-200">{{ example.code(mask) }}</pre>
      <slot name="notes" :example="example" />
    </template>
  </UCard>
</template>

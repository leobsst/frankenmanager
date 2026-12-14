<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import CronStatus from './CronStatus.vue'
import { fetchCronRun, fetchCronRuns, state, type CronRun, type CronTask } from '../../composables/useFm'
import { formatDateTime, formatNumber } from '../../i18n'

// The last runs of a scheduled task, and the output of the one picked: the latest at first.
const props = defineProps<{ task: CronTask | null }>()
const open = defineModel<boolean>('open', { default: false })
const { t } = useI18n()

const runs = ref<CronRun[]>([])
const picked = ref<CronRun | null>(null)
const loading = ref(false)
const error = ref('')

/** Answers of an earlier task or run, arrived late, are dropped. */
let asked = 0
async function pick(run: CronRun) {
  const ask = ++asked
  if (picked.value?.id !== run.id) picked.value = run
  try {
    const full = await fetchCronRun(run.task_id, run.id)
    if (ask === asked) { picked.value = full; error.value = '' }
  } catch (e) {
    if (ask === asked) error.value = e instanceof Error ? e.message : String(e)
  }
}
async function load() {
  const id = props.task?.id
  if (!id) return
  try {
    const list = await fetchCronRuns(id)
    if (props.task?.id !== id) return
    runs.value = list
    const run = list.find((r) => r.id === picked.value?.id) ?? list[0]
    if (run) await pick(run)
    error.value = ''
  } catch (e) {
    error.value = e instanceof Error ? e.message : String(e)
  } finally {
    loading.value = false
  }
}
watch(open, (on) => {
  if (!on) return
  runs.value = []
  picked.value = null
  error.value = ''
  loading.value = true
  void load()
})
// A run that starts or ends while the history is open.
watch(() => state.cron.changes, () => { if (open.value) void load() })

const date = (r: CronRun) => formatDateTime(r.started, { dateStyle: 'short', timeStyle: 'medium' })
/** Time a run took, empty while it runs. */
function duration(r: CronRun) {
  if (!r.finished) return ''
  const s = (Date.parse(r.finished) - Date.parse(r.started)) / 1000
  if (s < 60) return t('cron.history.seconds', { n: formatNumber(s, { maximumFractionDigits: 1 }) })
  return t('cron.history.minutes', { m: formatNumber(Math.floor(s / 60)), s: Math.floor(s % 60) })
}
const details = computed(() => {
  const r = picked.value
  if (!r) return ''
  return [t(`cron.causes.${r.cause}`), duration(r), r.exit_code === undefined ? '' : t('cron.history.exitCode', { code: r.exit_code })].filter(Boolean).join(' · ')
})
</script>

<template>
  <UModal v-model:open="open" :title="t('cron.history.title', { name: task?.name ?? '' })" :description="t('cron.history.description')" :ui="{ content: 'sm:max-w-200' }">
    <template #body>
      <UAlert v-if="error" color="error" variant="soft" icon="i-lucide-circle-alert" :description="error" class="mb-3" />
      <div v-if="loading" class="flex flex-col gap-2" :aria-label="t('common.loading')"><USkeleton v-for="i in 4" :key="i" class="h-9" /></div>
      <UEmpty v-else-if="!runs.length" icon="i-lucide-calendar-clock" :description="t('cron.history.empty')" variant="naked" />
      <div v-else class="grid gap-4 md:grid-cols-[15rem_minmax(0,1fr)]">
        <ul class="flex max-h-40 flex-col gap-0.5 overflow-y-auto md:max-h-105">
          <li v-for="r in runs" :key="r.id">
            <button
              type="button" class="flex w-full items-center justify-between gap-2 rounded-md px-2 py-1.5 text-left text-xs hover:bg-elevated"
              :class="{ 'bg-elevated text-highlighted': r.id === picked?.id }" :aria-pressed="r.id === picked?.id" @click="pick(r)"
            >
              <span class="truncate">{{ date(r) }}</span>
              <CronStatus :status="r.status" />
            </button>
          </li>
        </ul>
        <div v-if="picked" class="min-w-0">
          <p class="fm-caption">{{ details }}</p>
          <p v-if="picked.error" class="mt-2 text-xs text-error">{{ picked.error }}</p>
          <pre v-if="picked.output" class="mt-2 max-h-95 overflow-auto rounded-lg bg-sage-950 p-4 font-mono text-[11px] leading-4.5 break-all whitespace-pre-wrap text-sage-200">{{ picked.output }}</pre>
          <p v-else class="mt-2 text-xs text-muted">{{ picked.status === 'running' ? t('cron.history.outputLater') : t('cron.history.noOutput') }}</p>
        </div>
      </div>
    </template>
  </UModal>
</template>

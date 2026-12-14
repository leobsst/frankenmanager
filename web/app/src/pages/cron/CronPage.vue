<script setup lang="ts">
import { computed, onBeforeUnmount, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import type { DropdownMenuItem, TableColumn } from '@nuxt/ui'
import PageHeader from '../../components/shared/PageHeader.vue'
import MiniStats from '../../components/shared/MiniStats.vue'
import TwoColumns from '../../components/shared/TwoColumns.vue'
import ResourceTable from '../../components/shared/ResourceTable.vue'
import NameCell from '../../components/shared/NameCell.vue'
import SideForm from '../../components/shared/SideForm.vue'
import InfoBanner from '../../components/shared/InfoBanner.vue'
import ConfirmModal from '../../components/shared/ConfirmModal.vue'
import CronHistory from '../../components/cron/CronHistory.vue'
import CronStatus from '../../components/cron/CronStatus.vue'
import { focusField } from '../../composables/focus'
import { FREQUENCIES, MINUTE_STEPS, blankPlan, describeSchedule, toExpression, toPlan, weekdayName, type Frequency } from '../../composables/cron'
import { CRON_NAME_RE, actions, previewCron, state, type CronTask, type FieldErrors } from '../../composables/useFm'
import { formatDateTime, formatNumber } from '../../i18n'

// The scheduled tasks of the machine (`/api/v1/cron`): commands its daemon runs on a schedule, with or without Docker and
// the stack. The long-running commands of the PHP projects are the workers (Projects page).
const { t } = useI18n()

const date = (d: string) => formatDateTime(d, { dateStyle: 'short', timeStyle: 'short' })

// ---------- Form ----------
const blankForm = () => ({ name: '', command: '', directory: '', catchUp: false, timeout: 0 })
const form = reactive(blankForm())
const plan = reactive(blankPlan())
/** The task being edited, null when creating one. */
const editing = ref<CronTask | null>(null)
const errors = ref<FieldErrors>({})
const busy = ref(false)

const frequencyItems = computed(() => FREQUENCIES.map((f) => ({ label: t(`cron.frequencies.${f}`), value: f })))
const everyItems = computed(() => MINUTE_STEPS.map((n) => ({ label: t('cron.schedule.minutes', { n }, n), value: n })))
// Monday first
const weekdayItems = computed(() => [1, 2, 3, 4, 5, 6, 0].map((d) => ({ label: weekdayName(d), value: d })))
const timed = computed(() => ['daily', 'weekly', 'monthly'].includes(plan.frequency))
/** Another frequency; the expression starts from the schedule chosen so far. */
function setFrequency(f: Frequency) {
  if (f === 'custom') plan.custom = toExpression(plan)
  plan.frequency = f
}

const schedule = computed(() => toExpression(plan))
const preview = ref<string[]>([])
let previewTimer: ReturnType<typeof setTimeout> | undefined
/** The next occurrences, or what is wrong, once the schedule stays the same for a moment. */
watch(schedule, (expression) => {
  clearTimeout(previewTimer)
  previewTimer = setTimeout(async () => {
    if (!expression) { preview.value = []; return }
    const answer = await previewCron(expression).catch((e: unknown) => (e instanceof Error ? e.message : String(e)))
    if (expression !== schedule.value) return
    preview.value = typeof answer === 'string' ? [] : answer.next.slice(0, 3)
    if (typeof answer === 'string') errors.value = { ...errors.value, schedule: answer }
    else delete errors.value.schedule
  }, 300)
}, { immediate: true })
onBeforeUnmount(() => clearTimeout(previewTimer))

function edit(task: CronTask) {
  editing.value = task
  errors.value = {}
  Object.assign(form, { name: task.name, command: task.command, directory: task.directory, catchUp: task.catch_up, timeout: task.timeout / 60 })
  Object.assign(plan, toPlan(task.schedule))
  focusField('cron-name')
}
function cancel() {
  editing.value = null
  errors.value = {}
  Object.assign(form, blankForm())
  Object.assign(plan, blankPlan())
}

async function submit() {
  const e: FieldErrors = {}
  if (!CRON_NAME_RE.test(form.name.trim())) e.name = t('cron.errors.name')
  if (!form.command.trim()) e.command = t('cron.errors.command')
  if (!schedule.value || /NaN|undefined/.test(schedule.value)) e.schedule = t('cron.errors.schedule')
  errors.value = e
  if (Object.keys(e).length) return
  busy.value = true
  const err = await actions.saveCronTask({
    name: form.name.trim(), schedule: schedule.value, command: form.command.trim(), directory: form.directory.trim(),
    enabled: editing.value ? state.cron.list.find((x) => x.id === editing.value!.id)?.enabled ?? true : true,
    catch_up: form.catchUp, timeout: Math.round((form.timeout || 0) * 60),
  }, editing.value?.id)
  busy.value = false
  if (err) { errors.value = { form: err }; return }
  cancel()
}

const command = computed(() => {
  const flags = [
    form.directory.trim() ? ` --dir ${form.directory.trim()}` : '', form.catchUp ? ' --catch-up' : '', form.timeout ? ` --timeout ${form.timeout}m` : '',
  ].join('')
  return `cron add ${form.name.trim() || t('cron.form.nameArg')} "${schedule.value}"${flags} -- ${form.command.trim() || '…'}`
})

// ---------- List ----------
const isRunning = (task: CronTask) => task.last?.status === 'running'
const enabledCount = computed(() => state.cron.list.filter((x) => x.enabled).length)
const nextTask = computed(() => state.cron.list.filter((x) => x.next).sort((a, b) => Date.parse(a.next!) - Date.parse(b.next!))[0])
const failed = computed(() => state.cron.list.filter((x) => x.last && ['failed', 'timeout'].includes(x.last.status)))
const stats = computed(() => [
  { label: t('cron.stats.tasks'), value: formatNumber(state.cron.list.length), sub: t('cron.stats.enabled', { n: formatNumber(enabledCount.value) }, enabledCount.value) },
  { label: t('cron.stats.next'), value: nextTask.value ? date(nextTask.value.next!) : '—', sub: nextTask.value?.name ?? t('cron.stats.noNext') },
  { label: t('cron.stats.failed'), value: formatNumber(failed.value.length), sub: failed.value.map((x) => x.name).join(', ') || t('cron.stats.noFailed') },
])

/** Tasks whose switch was just used: it waits for the daemon. */
const toggling = reactive(new Set<number>())
async function toggle(task: CronTask, on: boolean) {
  toggling.add(task.id)
  await actions.enableCronTask(task, on)
  toggling.delete(task.id)
}

const history = ref<CronTask | null>(null)
const historyOpen = ref(false)
function showHistory(task: CronTask) {
  history.value = task
  historyOpen.value = true
}
const removing = ref<CronTask | null>(null)
const removeOpen = computed({ get: () => !!removing.value, set: (v) => { if (!v) removing.value = null } })
async function remove(task: CronTask) {
  const err = await actions.deleteCronTask(task)
  if (!err && editing.value?.id === task.id) cancel()
}

function menu(task: CronTask): DropdownMenuItem[][] {
  return [
    [
      isRunning(task)
        ? { label: t('cron.actions.stop'), icon: 'i-lucide-square', onSelect: () => { void actions.cronAction(task, 'stop') } }
        : { label: t('cron.actions.run'), icon: 'i-lucide-play', onSelect: () => { void actions.cronAction(task, 'run') } },
      { label: t('cron.actions.history'), icon: 'i-lucide-history', onSelect: () => showHistory(task) },
    ],
    [{ label: t('common.edit'), icon: 'i-lucide-pencil', onSelect: () => edit(task) }],
    [{ label: t('common.delete'), icon: 'i-lucide-trash-2', color: 'error', onSelect: () => { removing.value = task } }],
  ]
}

const columns = computed<TableColumn<CronTask>[]>(() => [
  { accessorKey: 'name', header: t('cron.columns.name') },
  { id: 'schedule', header: t('cron.columns.schedule'), meta: { class: { th: 'w-44 max-md:hidden', td: 'max-md:hidden' } } },
  { id: 'last', header: t('cron.columns.last'), meta: { class: { th: 'w-28' } } },
  { id: 'enabled', header: t('cron.columns.enabled'), meta: { class: { th: 'w-16' } } },
  { id: 'actions', header: '', meta: { class: { th: 'w-10', td: 'pr-0' } } },
])
</script>

<template>
  <PageHeader :title="t('nav.cron')" :subtitle="t('cron.subtitle')">
    <UButton icon="i-lucide-plus" :label="t('cron.add')" size="lg" @click="cancel(); focusField('cron-name')" />
  </PageHeader>
  <MiniStats :items="stats" />

  <TwoColumns class="mt-5">
    <ResourceTable
      storage-key="cron"
      :title="t('cron.table.title')"
      :data="state.cron.list"
      :columns="columns"
      search-key="name"
      :loading="!state.pageData.cron"
      :empty="t('cron.table.empty')"
    >
      <template #name-cell="{ row }">
        <NameCell icon="i-lucide-calendar-clock" :name="row.original.name" :sub="row.original.command" />
      </template>
      <template #schedule-cell="{ row }">
        <div :title="row.original.schedule">
          <p>{{ describeSchedule(row.original.schedule) }}</p>
          <p class="text-[10px] text-dimmed">{{ row.original.next ? t('cron.nextAt', { date: date(row.original.next) }) : t('cron.off') }}</p>
        </div>
      </template>
      <template #last-cell="{ row }">
        <button v-if="row.original.last" type="button" class="cursor-pointer" :title="date(row.original.last.started)" :aria-label="t('cron.actions.history')" @click="showHistory(row.original)">
          <CronStatus :status="row.original.last.status" />
        </button>
        <span v-else>—</span>
      </template>
      <template #enabled-cell="{ row }">
        <USwitch
          :model-value="row.original.enabled" size="sm" :loading="toggling.has(row.original.id)" :aria-label="t('cron.enable', { name: row.original.name })"
          @update:model-value="(on: boolean) => toggle(row.original, on)"
        />
      </template>
      <template #actions-cell="{ row }">
        <UDropdownMenu :items="menu(row.original)" :content="{ align: 'end' }">
          <UButton color="neutral" variant="ghost" icon="i-lucide-ellipsis" :aria-label="t('common.actions')" />
        </UDropdownMenu>
      </template>
    </ResourceTable>

    <SideForm
      :title="editing ? t('cron.form.titleEdit', { name: editing.name }) : t('cron.form.title')"
      :description="t('cron.form.description')"
      :hint="t('cron.form.hint')"
      @submit="submit"
    >
      <UAlert v-if="errors.form" color="error" variant="soft" icon="i-lucide-circle-alert" :description="errors.form" />
      <UFormField :label="t('common.name')" :help="t('cron.form.nameHelp')" :error="errors.name">
        <UInput id="cron-name" v-model="form.name" placeholder="backup" size="lg" class="w-full" @update:model-value="delete errors.name" />
      </UFormField>
      <UFormField :label="t('cron.form.command')" :error="errors.command">
        <UInput v-model="form.command" placeholder="~/bin/backup.sh" size="lg" class="w-full font-mono" @update:model-value="delete errors.command" />
      </UFormField>
      <UFormField :label="t('cron.form.frequency')">
        <USelect :model-value="plan.frequency" :items="frequencyItems" size="lg" class="w-full" @update:model-value="(f: Frequency) => setFrequency(f)" />
      </UFormField>
      <UFormField v-if="plan.frequency === 'minutes'" :label="t('cron.form.every')">
        <USelect v-model="plan.every" :items="everyItems" size="lg" class="w-full" />
      </UFormField>
      <UFormField v-if="plan.frequency === 'hourly'" :label="t('cron.form.minute')">
        <UInputNumber v-model="plan.minute" :min="0" :max="59" size="lg" class="w-full" />
      </UFormField>
      <UFormField v-if="plan.frequency === 'weekly'" :label="t('cron.form.weekday')">
        <USelect v-model="plan.weekday" :items="weekdayItems" size="lg" class="w-full" />
      </UFormField>
      <UFormField v-if="plan.frequency === 'monthly'" :label="t('cron.form.day')" :help="plan.day > 28 ? t('cron.form.dayHelp') : undefined">
        <UInputNumber v-model="plan.day" :min="1" :max="31" size="lg" class="w-full" />
      </UFormField>
      <UFormField v-if="timed" :label="t('cron.form.time')">
        <UInput v-model="plan.time" type="time" required size="lg" class="w-full" />
      </UFormField>
      <UFormField v-if="plan.frequency === 'custom'" :label="t('cron.form.expression')" :help="t('cron.form.expressionHelp')">
        <UInput v-model="plan.custom" placeholder="*/15 9-18 * * 1-5" size="lg" class="w-full font-mono" />
      </UFormField>
      <p v-if="errors.schedule" class="text-xs text-error" role="alert">{{ errors.schedule }}</p>
      <p v-else-if="preview.length" class="text-[11px] leading-4 text-muted">{{ t('cron.form.preview', { dates: preview.map(date).join(' · ') }) }}</p>
      <UFormField :label="t('cron.form.directory')" :help="t('cron.form.directoryHelp')">
        <UInput v-model="form.directory" :placeholder="state.cron.home || '~'" size="lg" class="w-full font-mono" />
      </UFormField>
      <UFormField :label="t('cron.form.timeout')" :help="t('cron.form.timeoutHelp')">
        <UInputNumber v-model="form.timeout" :min="0" :max="10080" size="lg" class="w-full" />
      </UFormField>
      <USwitch v-model="form.catchUp" :label="t('cron.form.catchUp')" :description="t('cron.form.catchUpHelp')" />
      <code class="truncate font-mono text-[10px] text-dimmed">$ frankenmanager {{ command }}</code>
      <div class="flex gap-2">
        <UButton v-if="editing" color="neutral" variant="outline" size="lg" :label="t('common.cancel')" @click="cancel" />
        <UButton type="submit" size="lg" block :loading="busy" :label="editing ? t('common.save') : t('cron.form.create')" />
      </div>
    </SideForm>
  </TwoColumns>

  <InfoBanner>{{ t('cron.banner', { timezone: state.cron.timezone || '…' }) }}</InfoBanner>

  <CronHistory v-model:open="historyOpen" :task="history" />
  <ConfirmModal
    v-model:open="removeOpen"
    :eyebrow="t('cron.delete.eyebrow')"
    :title="t('cron.delete.title', { name: removing?.name ?? '' })"
    :description="t('cron.delete.description')"
    :confirm="t('common.delete')"
    @confirm="removing && remove(removing)"
  />
</template>

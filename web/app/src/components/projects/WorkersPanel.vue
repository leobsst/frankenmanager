<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import type { DropdownMenuItem, TableColumn } from '@nuxt/ui'
import TwoColumns from '../shared/TwoColumns.vue'
import ResourceTable from '../shared/ResourceTable.vue'
import NameCell from '../shared/NameCell.vue'
import SideForm from '../shared/SideForm.vue'
import InfoBanner from '../shared/InfoBanner.vue'
import ConfirmModal from '../shared/ConfirmModal.vue'
import { PROJECTS_ROOT, WORKER_NAME_RE, actions, state, type FieldErrors, type Worker, type WorkerAction } from '../../composables/useFm'

// The workers of the PHP projects: long-running commands (queues, schedulers…) that supervisord runs in the PHP
// container of their domain (`/api/v1/workers`). PHP_WORKERS off, they can be configured but do not run.
const { t } = useI18n()

const blankForm = () => ({ domain: '', name: '', command: '', directory: '', processes: 1, autostart: true, autorestart: true })
const form = reactive(blankForm())
/** The worker being edited, null when creating one. */
const editing = ref<Worker | null>(null)
const errors = ref<FieldErrors>({})
const busy = ref(false)
const removing = ref<Worker | null>(null)
const removeOpen = computed({ get: () => !!removing.value, set: (v) => { if (!v) removing.value = null } })

const projects = computed(() => state.workers.projects)
const projectItems = computed(() => projects.value.map((p) => ({ label: p.domain, value: p.domain, description: `PHP ${p.php}` })))
// The first project by default: a worker always belongs to one.
watch(projects, (list) => { if (!form.domain && list[0]) form.domain = list[0].domain }, { immediate: true })
const directoryPlaceholder = computed(() => {
  const dir = projects.value.find((p) => p.domain === form.domain)?.directory
  return dir === undefined ? 'my-app' : dir || t('workers.form.projectsRoot')
})

function edit(w: Worker) {
  editing.value = w
  errors.value = {}
  Object.assign(form, { domain: w.domain, name: w.name, command: w.command, directory: w.directory, processes: w.processes, autostart: w.autostart, autorestart: w.autorestart })
}
function cancel() {
  editing.value = null
  errors.value = {}
  Object.assign(form, blankForm(), { domain: projects.value[0]?.domain ?? '' })
}

function validate(): FieldErrors {
  const e: FieldErrors = {}
  if (!form.domain) e.domain = t('workers.errors.domain')
  if (!WORKER_NAME_RE.test(form.name.trim())) e.name = t('workers.errors.name')
  if (!form.command.trim()) e.command = t('workers.errors.command')
  if (!(form.processes >= 1 && form.processes <= 32)) e.processes = t('workers.errors.processes', { max: 32 })
  return e
}

async function submit() {
  errors.value = validate()
  if (Object.keys(errors.value).length) return
  busy.value = true
  const err = await actions.saveWorker({ ...form, name: form.name.trim(), command: form.command.trim(), directory: form.directory.trim() }, editing.value?.id)
  busy.value = false
  if (err) { errors.value = { form: err }; return }
  cancel()
}

/** The state of a worker, as a badge. */
const STATES: Record<Worker['state'], { color: 'primary' | 'warning' | 'error' | 'neutral'; pulse?: boolean }> = {
  running: { color: 'primary' }, partial: { color: 'warning' }, starting: { color: 'warning', pulse: true }, stopped: { color: 'neutral' },
  error: { color: 'error' }, pending: { color: 'neutral' }, unavailable: { color: 'neutral' }, disabled: { color: 'neutral' },
}
const badge = (w: Worker) => STATES[w.state]
const running = (w: Worker) => w.procs.filter((p) => p.state === 'RUNNING').length
/** The processes in a tooltip: name, state and what supervisord says (pid and uptime, or the error). */
const procsTitle = (w: Worker) => w.procs.map((p) => `${p.name}  ${p.state}  ${p.detail}`.trim()).join('\n') || undefined

function menu(w: Worker): DropdownMenuItem[][] {
  const off = !state.workers.enabled || ['pending', 'unavailable', 'disabled'].includes(w.state)
  const act = (action: WorkerAction) => () => { void actions.workerAction(w, action) }
  return [
    [
      { label: t('workers.actions.start'), icon: 'i-lucide-play', disabled: off || w.state === 'running', onSelect: act('start') },
      { label: t('workers.actions.stop'), icon: 'i-lucide-square', disabled: off || w.state === 'stopped', onSelect: act('stop') },
      { label: t('workers.actions.restart'), icon: 'i-lucide-refresh-cw', disabled: off, onSelect: act('restart') },
    ],
    [{ label: t('workers.actions.edit'), icon: 'i-lucide-pencil', onSelect: () => edit(w) }],
    [{ label: t('workers.actions.delete'), icon: 'i-lucide-trash-2', color: 'error', onSelect: () => { removing.value = w } }],
  ]
}

const columns = computed<TableColumn<Worker>[]>(() => [
  { accessorKey: 'name', header: t('workers.columns.name') },
  { id: 'procs', header: t('workers.columns.processes'), meta: { class: { th: 'w-28 max-md:hidden', td: 'max-md:hidden' } } },
  { id: 'state', header: t('common.status'), meta: { class: { th: 'w-32' } } },
  { id: 'actions', header: '', meta: { class: { th: 'w-10', td: 'pr-0' } } },
])

const command = computed(() => {
  const flags = [
    form.directory.trim() ? ` --dir ${form.directory.trim()}` : '', form.processes > 1 ? ` --processes ${form.processes}` : '',
    form.autostart ? '' : ' --no-autostart', form.autorestart ? '' : ' --no-autorestart',
  ].join('')
  return `worker add ${form.domain || t('workers.form.domainArg')} ${form.name.trim() || t('workers.form.nameArg')}${flags} -- ${form.command.trim() || '…'}`
})
</script>

<template>
  <TwoColumns>
    <ResourceTable
      storage-key="workers"
      :title="t('workers.table.title')"
      :data="state.workers.list"
      :columns="columns"
      search-key="name"
      :loading="!state.pageData.projects"
      :empty="projects.length ? t('workers.table.empty') : t('workers.table.noProject')"
    >
      <template #name-cell="{ row }">
        <NameCell icon="i-lucide-cog" :name="`${row.original.domain} · ${row.original.name}`" :sub="row.original.command" />
      </template>
      <template #procs-cell="{ row }">
        <span :title="procsTitle(row.original)">{{ t('workers.processesCount', { running: running(row.original), n: row.original.processes }) }}</span>
      </template>
      <template #state-cell="{ row }">
        <UBadge
          :color="badge(row.original).color" variant="soft" size="md" class="min-w-14.25 justify-center"
          :class="{ 'animate-pulse': badge(row.original).pulse }" :label="t(`workers.states.${row.original.state}`)" :title="procsTitle(row.original)"
        />
      </template>
      <template #actions-cell="{ row }">
        <UDropdownMenu :items="menu(row.original)" :content="{ align: 'end' }">
          <UButton color="neutral" variant="ghost" icon="i-lucide-ellipsis" :aria-label="t('common.actions')" />
        </UDropdownMenu>
      </template>
    </ResourceTable>

    <SideForm
      :title="editing ? t('workers.form.titleEdit', { name: editing.name }) : t('workers.form.title')"
      :description="t('workers.form.description')"
      :hint="t('workers.form.hint', { dir: 'caddy/log/workers/' })"
      @submit="submit"
    >
      <UAlert v-if="errors.form" color="error" variant="soft" icon="i-lucide-circle-alert" :description="errors.form" />
      <UFormField :label="t('workers.form.project')" :error="errors.domain">
        <USelect v-model="form.domain" :items="projectItems" :placeholder="t('workers.form.projectPlaceholder')" size="lg" class="w-full" @update:model-value="errors = {}" />
      </UFormField>
      <UFormField :label="t('workers.form.name')" :help="t('workers.form.nameHelp')" :error="errors.name">
        <UInput v-model="form.name" placeholder="queue" size="lg" class="w-full" @update:model-value="errors = {}" />
      </UFormField>
      <UFormField :label="t('workers.form.command')" :error="errors.command">
        <UInput v-model="form.command" placeholder="php artisan queue:work --tries=3" size="lg" class="w-full font-mono" @update:model-value="errors = {}" />
      </UFormField>
      <UFormField :label="t('workers.form.directory')" :help="t('workers.form.directoryHelp', { root: PROJECTS_ROOT })">
        <UInput v-model="form.directory" :placeholder="directoryPlaceholder" size="lg" class="w-full font-mono" />
      </UFormField>
      <UFormField :label="t('workers.form.processes')" :error="errors.processes">
        <UInputNumber v-model="form.processes" :min="1" :max="32" size="lg" class="w-full" />
      </UFormField>
      <USwitch v-model="form.autostart" :label="t('workers.form.autostart')" :description="t('workers.form.autostartHelp')" />
      <USwitch v-model="form.autorestart" :label="t('workers.form.autorestart')" :description="t('workers.form.autorestartHelp')" />
      <code class="truncate font-mono text-[10px] text-dimmed">$ frankenmanager {{ command }}</code>
      <div class="flex gap-2">
        <UButton v-if="editing" color="neutral" variant="outline" size="lg" :label="t('common.cancel')" @click="cancel" />
        <UButton
          type="submit" size="lg" block :loading="busy" :disabled="!projects.length"
          :label="editing ? t('workers.form.save') : t('workers.form.create')"
        />
      </div>
    </SideForm>
  </TwoColumns>

  <InfoBanner v-if="!state.workers.enabled" tone="warning">
    <i18n-t keypath="workers.banner.disabled" tag="span" scope="global">
      <template #key><span class="font-mono">PHP_WORKERS</span></template>
    </i18n-t>
  </InfoBanner>
  <InfoBanner v-else>{{ t('workers.banner.enabled') }}</InfoBanner>

  <ConfirmModal
    v-model:open="removeOpen"
    :eyebrow="t('workers.delete.eyebrow')"
    :title="t('workers.delete.title', { name: removing ? `${removing.domain} · ${removing.name}` : '' })"
    :description="t('workers.delete.description')"
    :confirm="t('workers.actions.delete')"
    @confirm="removing && actions.deleteWorker(removing)"
  />
</template>

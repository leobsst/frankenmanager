<script setup lang="ts">
import { computed, reactive, ref } from 'vue'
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
import { focusField } from '../../composables/focus'
import {
  SECRET_NAME_RE, SECRET_PROJECT_RE, SHARED_PROJECT, actions, revealSecret, secretRef, state, toast, type FieldErrors, type Secret,
} from '../../composables/useFm'
import { formatDateTime, formatNumber } from '../../i18n'

// The secrets of the projects (`/api/v1/secrets`), kept encrypted by the daemon. A project names them in its template,
// .env.fkm (`APP_KEY=fkm://blog/APP_KEY`), from which `frankenmanager secrets pull` writes its .env file: the values are
// only read here, one at a time.
const { t } = useI18n()

const date = (d: string) => formatDateTime(d, { dateStyle: 'short', timeStyle: 'short' })

/** The value of the clone select meaning "the project and its clones" (a select item cannot be ''). */
const ALL = '*'

// ---------- Form ----------
const blankForm = () => ({ project: '', name: '', value: '', clone: ALL })
const form = reactive(blankForm())
/** The secret whose value is being replaced, null when storing a new one. */
const editing = ref<Secret | null>(null)
const errors = ref<FieldErrors>({})
const busy = ref(false)

const projectItems = computed(() => state.secrets.projects)
const cloneItems = computed(() => [
  { label: t('secrets.form.allClones'), value: ALL },
  ...state.secrets.clones.map((c) => ({ label: t('secrets.form.cloneItem', { host: c.host, branch: c.branch }), value: c.host })),
])
/** A project typed rather than picked. */
function createProject(name: string) {
  form.project = name.trim().toLowerCase()
  delete errors.value.project
}

const target = computed(() => ({ project: form.project.trim(), name: form.name.trim(), clone: form.clone === ALL ? undefined : form.clone }))
const exists = computed(() => !editing.value && state.secrets.list.some((s) =>
  s.project === target.value.project && s.name === target.value.name && (s.clone ?? undefined) === target.value.clone))
/** The line of the template that names it. */
const templateLine = computed(() => `${target.value.name || 'NAME'}=fkm://${target.value.project || t('secrets.form.projectArg')}/${target.value.name || 'NAME'}`)

function edit(secret: Secret) {
  editing.value = secret
  errors.value = {}
  Object.assign(form, { project: secret.project, name: secret.name, value: '', clone: secret.clone || ALL })
  focusField('secret-value')
}
function cancel() {
  editing.value = null
  errors.value = {}
  Object.assign(form, blankForm())
}

async function submit() {
  const e: FieldErrors = {}
  if (!SECRET_PROJECT_RE.test(target.value.project)) e.project = t('secrets.errors.project')
  if (!SECRET_NAME_RE.test(target.value.name)) e.name = t('secrets.errors.name')
  if (!form.value) e.value = t('secrets.errors.value')
  errors.value = e
  if (Object.keys(e).length) return
  busy.value = true
  const err = await actions.saveSecret({ ...target.value, value: form.value })
  busy.value = false
  if (err) { errors.value = { form: err }; return }
  cancel()
}

// ---------- List ----------
/** The rows, with what the search looks into: the project, the name and the clone. */
const rows = computed(() => state.secrets.list.map((s) => ({ ...s, ref: `${secretRef(s)} ${s.clone ?? ''}` })))
type Row = (typeof rows.value)[number]

const projects = computed(() => new Set(state.secrets.list.map((s) => s.project)).size)
const shared = computed(() => state.secrets.list.filter((s) => s.project === SHARED_PROJECT).length)
const cloneOnly = computed(() => state.secrets.list.filter((s) => s.clone).length)
const stats = computed(() => [
  { label: t('secrets.stats.secrets'), value: formatNumber(state.secrets.list.length), sub: t('secrets.stats.projects', { n: formatNumber(projects.value) }, projects.value) },
  { label: t('secrets.stats.shared'), value: formatNumber(shared.value), sub: t('secrets.stats.sharedSub') },
  { label: t('secrets.stats.cloneOnly'), value: formatNumber(cloneOnly.value), sub: t('secrets.stats.clones', { n: formatNumber(state.secrets.clones.length) }, state.secrets.clones.length) },
])

// The value shown, read from the daemon when asked (remotely, after the password) and forgotten when closed.
const shown = reactive({ open: false, secret: null as Secret | null, value: '', loading: false, error: '' })
async function show(secret: Secret) {
  Object.assign(shown, { open: true, secret, value: '', loading: true, error: '' })
  try {
    const value = await revealSecret(secret)
    if (shown.secret === secret) shown.value = value
  } catch (e) {
    if (shown.secret === secret) shown.error = e instanceof Error ? e.message : String(e)
  } finally {
    if (shown.secret === secret) shown.loading = false
  }
}
function hide(open: boolean) {
  if (!open) Object.assign(shown, { open: false, secret: null, value: '', error: '' })
}
async function copyValue() {
  try {
    await navigator.clipboard.writeText(shown.value)
    toast('info', t('secrets.copied'), shown.secret ? secretRef(shown.secret) : undefined)
  } catch {
    toast('error', t('secrets.copyFailed'))
  }
}

const removing = ref<Secret | null>(null)
const removeOpen = computed({ get: () => !!removing.value, set: (v) => { if (!v) removing.value = null } })
async function remove(secret: Secret) {
  const err = await actions.deleteSecret(secret)
  if (!err && editing.value && secretRef(editing.value) === secretRef(secret)) cancel()
}

function menu(secret: Secret): DropdownMenuItem[][] {
  return [
    [{ label: t('secrets.actions.show'), icon: 'i-lucide-eye', onSelect: () => { void show(secret) } }],
    [{ label: t('secrets.actions.replace'), icon: 'i-lucide-pencil', onSelect: () => edit(secret) }],
    [{ label: t('common.delete'), icon: 'i-lucide-trash-2', color: 'error', onSelect: () => { removing.value = secret } }],
  ]
}

const columns = computed<TableColumn<Row>[]>(() => [
  { accessorKey: 'name', header: t('secrets.columns.name') },
  { id: 'project', header: t('secrets.columns.project'), meta: { class: { th: 'w-40 max-md:hidden', td: 'max-md:hidden' } } },
  { id: 'updated', header: t('secrets.columns.updated'), meta: { class: { th: 'w-32 max-sm:hidden', td: 'max-sm:hidden' } } },
  { id: 'actions', header: '', meta: { class: { th: 'w-10', td: 'pr-0' } } },
])
</script>

<template>
  <PageHeader :title="t('nav.secrets')" :subtitle="t('secrets.subtitle')">
    <UButton icon="i-lucide-plus" :label="t('secrets.add')" size="lg" @click="cancel(); focusField('secret-name')" />
  </PageHeader>
  <MiniStats :items="stats" />

  <TwoColumns class="mt-5">
    <ResourceTable
      storage-key="secrets"
      :title="t('secrets.table.title')"
      :data="rows"
      :columns="columns"
      search-key="ref"
      :loading="!state.pageData.secrets"
      :empty="t('secrets.table.empty')"
      :row-action="show"
    >
      <template #name-cell="{ row }">
        <NameCell icon="i-lucide-key-round" :name="row.original.name" :sub="`fkm://${row.original.project}/${row.original.name}`" />
      </template>
      <template #project-cell="{ row }">
        <div class="flex flex-wrap items-center gap-1">
          <UBadge :color="row.original.project === SHARED_PROJECT ? 'primary' : 'neutral'" variant="subtle" size="sm" :label="row.original.project" />
          <UBadge v-if="row.original.clone" color="warning" variant="subtle" size="sm" icon="i-lucide-git-branch" :label="row.original.clone" :title="t('secrets.cloneOnly', { host: row.original.clone })" />
        </div>
      </template>
      <template #updated-cell="{ row }">{{ date(row.original.updated) }}</template>
      <template #actions-cell="{ row }">
        <UDropdownMenu :items="menu(row.original)" :content="{ align: 'end' }">
          <UButton color="neutral" variant="ghost" icon="i-lucide-ellipsis" :aria-label="t('common.actions')" />
        </UDropdownMenu>
      </template>
    </ResourceTable>

    <SideForm
      :title="editing ? t('secrets.form.titleEdit', { name: editing.name }) : t('secrets.form.title')"
      :description="editing ? t('secrets.form.descriptionEdit', { ref: secretRef(editing) }) : t('secrets.form.description')"
      :hint="t('secrets.form.hint')"
      @submit="submit"
    >
      <UAlert v-if="errors.form" color="error" variant="soft" icon="i-lucide-circle-alert" :description="errors.form" />
      <UFormField :label="t('secrets.form.project')" :help="t('secrets.form.projectHelp')" :error="errors.project">
        <UInputMenu
          v-model="form.project" :items="projectItems" create-item :disabled="!!editing" placeholder="blog" size="lg" class="w-full font-mono"
          @create="createProject" @update:model-value="delete errors.project"
        />
      </UFormField>
      <UFormField :label="t('common.name')" :help="t('secrets.form.nameHelp')" :error="errors.name">
        <UInput id="secret-name" v-model="form.name" :disabled="!!editing" placeholder="APP_KEY" size="lg" class="w-full font-mono" autocomplete="off" @update:model-value="delete errors.name" />
      </UFormField>
      <UFormField v-if="state.secrets.clones.length" :label="t('secrets.form.clone')" :help="t('secrets.form.cloneHelp')">
        <USelect v-model="form.clone" :items="cloneItems" :disabled="!!editing" size="lg" class="w-full" />
      </UFormField>
      <UFormField :label="t('secrets.form.value')" :help="t('secrets.form.valueHelp')" :error="errors.value">
        <UTextarea
          id="secret-value" v-model="form.value" :rows="3" autoresize :maxrows="10" autocomplete="off" spellcheck="false" class="w-full"
          :ui="{ base: 'font-mono text-xs' }" :placeholder="editing ? t('secrets.form.valueNew') : undefined" @update:model-value="delete errors.value"
        />
      </UFormField>
      <UAlert v-if="exists" color="warning" variant="soft" icon="i-lucide-triangle-alert" :description="t('secrets.form.exists')" />
      <div class="flex flex-col gap-1">
        <span class="text-[10px] text-muted">{{ t('secrets.form.templateLine') }}</span>
        <code class="truncate font-mono text-[11px] text-highlighted">{{ templateLine }}</code>
      </div>
      <div class="flex gap-2">
        <UButton v-if="editing" color="neutral" variant="outline" size="lg" :label="t('common.cancel')" @click="cancel" />
        <UButton type="submit" size="lg" block :loading="busy" :label="editing ? t('secrets.form.replace') : t('secrets.form.store')" />
      </div>
    </SideForm>
  </TwoColumns>

  <InfoBanner>{{ t('secrets.banner') }}</InfoBanner>

  <UModal :open="shown.open" :title="shown.secret ? secretRef(shown.secret) : ''" :description="t('secrets.reveal.description')" :ui="{ footer: 'justify-end gap-2' }" @update:open="hide">
    <template #body>
      <USkeleton v-if="shown.loading" class="h-16 w-full" />
      <UAlert v-else-if="shown.error" color="error" variant="soft" icon="i-lucide-circle-alert" :description="shown.error" />
      <pre v-else class="max-h-80 overflow-auto rounded-md bg-elevated p-3 font-mono text-xs break-all whitespace-pre-wrap text-highlighted">{{ shown.value }}</pre>
    </template>
    <template #footer>
      <UButton color="neutral" variant="outline" :label="t('common.close')" @click="hide(false)" />
      <UButton icon="i-lucide-copy" :label="t('common.copy')" :disabled="shown.loading || !!shown.error" @click="copyValue" />
    </template>
  </UModal>
  <ConfirmModal
    v-model:open="removeOpen"
    :eyebrow="t('secrets.delete.eyebrow')"
    :title="t('secrets.delete.title', { ref: removing ? secretRef(removing) : '' })"
    :description="removing?.clone ? t('secrets.delete.descriptionClone', { host: removing.clone }) : t('secrets.delete.description')"
    :confirm="t('common.delete')"
    @confirm="removing && remove(removing)"
  />
</template>

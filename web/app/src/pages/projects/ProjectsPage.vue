<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import type { TableColumn } from '@nuxt/ui'
import PageHeader from '../../components/shared/PageHeader.vue'
import MiniStats from '../../components/shared/MiniStats.vue'
import PageTabs from '../../components/shared/PageTabs.vue'
import TwoColumns from '../../components/shared/TwoColumns.vue'
import ResourceTable from '../../components/shared/ResourceTable.vue'
import NameCell from '../../components/shared/NameCell.vue'
import StateBadge from '../../components/shared/StateBadge.vue'
import SideForm from '../../components/shared/SideForm.vue'
import InfoBanner from '../../components/shared/InfoBanner.vue'
import DomainActions from '../../components/projects/DomainActions.vue'
import WorkersPanel from '../../components/projects/WorkersPanel.vue'
import { focusField } from '../../composables/focus'
import { defaultRoot } from '../../composables/caddyfile'
import type { DropdownMenuItem } from '@nuxt/ui'
import { DEPRECATED_PHP, PHP_VERSIONS, PROJECTS_ROOT, defaultPhp, actions, active, archived, domainIcon, domainStatus, envLabel, isProxied, nodeSupported, nodeVersions, phpVersions, restoreCommand, servedPath, type Domain, type FieldErrors, type NewProject, type Php } from '../../composables/useFm'
import { formatNumber } from '../../i18n'
import { useI18n } from 'vue-i18n'

const { t } = useI18n()
/** Plural count message, the number formatted in the active language. */
const plural = (key: string, n: number) => t(key, { n: formatNumber(n) }, n)

const tab = ref('active')
const tabs = computed(() => [
  { label: t('projects.tabs.active'), value: 'active' }, { label: t('projects.tabs.archived'), value: 'archived' }, { label: t('projects.tabs.workers'), value: 'workers' },
])

/** Version of a Node.js app: the one its project asks. */
const AUTO = 'auto'
// Nothing filled in in advance (examples as placeholders), except the PHP version: the one of the configuration.
/** Read from the project when left as it is. */
const blankNode = () => ({ version: AUTO, command: '', port: '' })
const form = reactive({ name: '', type: 'php' as NewProject['type'], root: '', php: defaultPhp(), spa: false, alias: '', ssl: true, node: blankNode() })
watch(defaultPhp, (v) => { form.php = v })
const isStatic = computed(() => form.type === 'static')
const isNode = computed(() => form.type === 'node')
const typeItems = computed(() => [{ label: t('projects.types.php'), value: 'php' }, ...(nodeSupported() ? [{ label: t('projects.types.node'), value: 'node' }] : []), { label: t('projects.types.static'), value: 'static' }])
// Default served folder, shown as placeholder: `--root` is optional.
const rootPlaceholder = computed(() => defaultRoot(form.name.trim().toLowerCase() || 'blog.test', isStatic.value || isNode.value))
const command = computed(() => {
  const name = form.name.trim().toLowerCase() || t('projects.form.domainArg')
  const root = form.root.trim() ? ` --root ${form.root.trim()}` : ''
  if (isNode.value) {
    const { version, command: start, port } = form.node
    return `add-host ${name} --node${root}${version === AUTO ? '' : ` --node-version ${version}`}${start.trim() ? ` --command "${start.trim()}"` : ''}${port.trim() ? ` --port ${port.trim()}` : ''}`
  }
  return isStatic.value ? `add-host ${name} --static${root}${form.spa ? ' --spa' : ''}` : `add-host ${name} --php ${form.php}${root}`
})
const errors = ref<FieldErrors>({})
const busy = ref(false)
/** The texts of the form, by type of site. */
const formKey = computed(() => ({ php: 'phpSite', static: 'staticSite', node: 'nodeSite' })[form.type])
/** PHP version label, flagged when deprecated. */
const phpLabel = (v: Php) => (DEPRECATED_PHP.includes(v) ? t('projects.phpDeprecated', { version: v }) : `PHP ${v}`)
const nodeItems = computed(() => [{ label: t('projects.form.nodeAuto'), value: AUTO }, ...nodeVersions().map((v) => ({ label: `Node.js ${v}`, value: v }))])
const phpItems = computed(() => PHP_VERSIONS.map((v) => ({ label: phpLabel(v), value: v })))

async function submit() {
  busy.value = true
  const err = await actions.addProject({
    ...form, node: { ...form.node, version: form.node.version === AUTO ? '' : form.node.version }, name: form.name.trim().toLowerCase(),
    alias: isStatic.value ? undefined : form.alias.trim().toLowerCase() || undefined,
  })
  busy.value = false
  errors.value = err ?? {}
  if (!err) Object.assign(form, { name: '', root: '', php: defaultPhp(), alias: '', spa: false, node: blankNode() })
}

const count = (k: Domain['kind']) => active.value.filter((d) => d.kind === k).length
const stats = computed(() => [
  {
    label: t('projects.stats.domains'), value: active.value.length,
    sub: [
      plural('projects.stats.php', count('php')), ...(count('node') ? [plural('projects.stats.node', count('node'))] : []), plural('projects.stats.static', count('static')), plural('projects.stats.proxy', count('proxy')),
      ...(count('alias') ? [plural('projects.stats.alias', count('alias'))] : []),
    ].join(' · '),
  },
  { label: t('projects.stats.phpVersions'), value: phpVersions.value.length, sub: phpVersions.value.join(' / ') },
  { label: 'HTTPS', value: `${active.value.length} / ${active.value.length}`, sub: t('projects.stats.validCertificates') },
])
const deprecated = computed(() => active.value.filter((d) => d.kind === 'php' && DEPRECATED_PHP.includes(d.php!)))
const isDeprecated = (d: Domain) => !isProxied(d) && !!d.php && DEPRECATED_PHP.includes(d.php!)
const sub = (d: Domain) => (d.kind === 'proxy' ? d.target : d.kind === 'alias' ? t('projects.aliasOf', { name: d.aliasOf }) : servedPath(d))
/** Archive folder (v0.11.0): sites/archive/php-<version>/ or sites/archive/static/. */
const archiveDir = (d: Domain) => (d.kind === 'static' ? 'archive/static/' : `archive/php-${d.php}/`)

/** `restore-host --php <version>` (any version, not necessarily the original one) or `restore-host --static`. */
function restoreMenu(d: Domain): DropdownMenuItem[][] {
  if (d.kind === 'static') return [[{ label: t('projects.restore.static'), icon: 'i-lucide-archive-restore', onSelect: () => actions.restoreDomain(d.name) }]]
  return [[
    { label: t('projects.restore.samePhp', { version: d.php }), icon: 'i-lucide-archive-restore', onSelect: () => actions.restoreDomain(d.name, d.php) },
    {
      label: t('projects.restore.otherVersion'), icon: 'i-lucide-git-branch',
      children: PHP_VERSIONS.filter((v) => v !== d.php).map((v) => ({ label: phpLabel(v), onSelect: () => actions.restoreDomain(d.name, v) })),
    },
  ]]
}

const columns = computed<TableColumn<Domain>[]>(() => [
  { accessorKey: 'name', header: t('projects.columns.name') },
  { id: 'env', header: t('projects.columns.env'), meta: { class: { th: 'w-36 max-md:hidden', td: 'max-md:hidden' } } },
  { id: 'state', header: t('common.status'), meta: { class: { th: 'w-28' } } },
  { id: 'actions', header: '', meta: { class: { th: 'w-10', td: 'pr-0' } } },
])
</script>

<template>
  <PageHeader :title="t('nav.projects')" :subtitle="t('projects.subtitle')">
    <UButton icon="i-lucide-plus" :label="t('projects.add')" size="lg" @click="focusField('project-name')" />
  </PageHeader>
  <MiniStats :items="stats" />
  <PageTabs v-model="tab" :items="tabs" />

  <WorkersPanel v-if="tab === 'workers'" />
  <TwoColumns v-else>
    <ResourceTable
      storage-key="projects"
      :title="tab === 'active' ? t('projects.table.active') : t('projects.table.archived')"
      :data="tab === 'active' ? active : archived"
      :columns="columns"
      search-key="name"
      :empty="tab === 'active' ? t('projects.table.empty') : t('projects.table.emptyArchived')"
    >
      <template #name-cell="{ row }">
        <NameCell :icon="domainIcon(row.original)" :name="row.original.name" :sub="tab === 'archived' ? `caddy/sites/${archiveDir(row.original)}` : sub(row.original)" />
      </template>
      <template #env-cell="{ row }">
        <span :class="isDeprecated(row.original) ? 'text-warning' : ''">{{ envLabel(row.original) }}</span>
      </template>
      <template #state-cell="{ row }">
        <StateBadge v-if="tab === 'archived'" value="archived" />
        <StateBadge v-else :value="domainStatus(row.original) === 'online' && isDeprecated(row.original) ? 'warn' : domainStatus(row.original)" />
      </template>
      <template #actions-cell="{ row }">
        <DomainActions v-if="tab === 'active'" :domain="row.original" />
        <UDropdownMenu v-else :items="restoreMenu(row.original)" :content="{ align: 'end' }">
          <UButton color="neutral" variant="ghost" icon="i-lucide-ellipsis" :aria-label="t('common.actions')" />
        </UDropdownMenu>
      </template>
    </ResourceTable>

    <SideForm
      :title="t(`projects.form.${formKey}.title`)"
      :description="t(`projects.form.${formKey}.description`)"
      :hint="t(`projects.form.${formKey}.hint`, { path: 'caddy/sites/static/' })"
      @submit="submit"
    >
      <UFormField :label="t('projects.form.type')">
        <USelect v-model="form.type" :items="typeItems" size="lg" class="w-full" @update:model-value="errors = {}" />
      </UFormField>
      <UFormField :label="t('projects.form.name')" :error="errors.name">
        <UInput id="project-name" v-model="form.name" placeholder="blog.test" size="lg" class="w-full" @update:model-value="errors = {}" />
      </UFormField>
      <UFormField :label="isNode ? t('projects.form.directory') : t('projects.form.root')" :help="t(isNode ? 'projects.form.directoryHelp' : 'projects.form.rootHelp', { root: PROJECTS_ROOT })" :error="errors.root">
        <UInput v-model="form.root" :placeholder="rootPlaceholder" size="lg" class="w-full" @update:model-value="errors = {}" />
      </UFormField>
      <UFormField v-if="form.type === 'php'" :label="t('projects.form.php')">
        <USelect v-model="form.php" :items="phpItems" size="lg" class="w-full" />
      </UFormField>
      <template v-if="isNode">
        <UFormField :label="t('projects.form.nodeVersion')" :help="t('projects.form.nodeVersionHelp', { files: '.nvmrc, .node-version, package.json' })">
          <USelect v-model="form.node.version" :items="nodeItems" size="lg" class="w-full" />
        </UFormField>
        <UFormField :label="t('projects.form.command')" :help="t('projects.form.commandHelp')" :error="errors.command">
          <UInput v-model="form.node.command" placeholder="npm run dev" autocapitalize="off" autocorrect="off" spellcheck="false" size="lg" class="w-full" @update:model-value="errors = {}" />
        </UFormField>
        <UFormField :label="t('projects.form.port')" :help="t('projects.form.portHelp', { variable: 'PORT' })" :error="errors.port">
          <UInput v-model="form.node.port" inputmode="numeric" size="lg" class="w-full" @update:model-value="errors = {}" />
        </UFormField>
      </template>
      <UFormField v-if="!isStatic" :label="t('projects.form.alias')" :error="errors.alias">
        <UInput v-model="form.alias" :placeholder="`www.${form.name.trim().toLowerCase() || 'blog.test'}`" size="lg" class="w-full" @update:model-value="errors = {}" />
      </UFormField>
      <USwitch v-if="isStatic" v-model="form.spa" :label="t('projects.form.spa')" :description="t('projects.form.spaHelp', { index: '/index.html' })" />
      <USwitch v-else-if="!isNode" v-model="form.ssl" :label="t('projects.form.ssl')" />
      <code class="truncate font-mono text-[10px] text-dimmed">$ frankenmanager {{ command }}</code>
      <UButton type="submit" :label="t(`projects.form.${formKey}.submit`)" size="lg" block :loading="busy" :disabled="!form.name" />
    </SideForm>
  </TwoColumns>

  <template v-if="tab === 'workers'" />
  <InfoBanner v-else-if="tab === 'archived'">
    <i18n-t keypath="projects.banner.archived" tag="span" scope="global">
      <template #command>{{ archived[0] ? `frankenmanager ${restoreCommand(archived[0])}` : 'restore-host --php <version>' }}</template>
      <template #flag><span class="font-mono">--static</span></template>
    </i18n-t>
  </InfoBanner>
  <InfoBanner v-else-if="deprecated.length">
    {{ t('projects.banner.deprecated', { versions: DEPRECATED_PHP.join(', '), domains: deprecated.map((d) => d.name).join(', ') }) }}
  </InfoBanner>
  <InfoBanner v-else>{{ t('projects.banner.upToDate') }}</InfoBanner>
</template>

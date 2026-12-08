<script setup lang="ts">
import { computed, reactive, ref } from 'vue'
import { httpUrl } from '../../lib/safeUrl'
import type { DropdownMenuItem, TableColumn } from '@nuxt/ui'
import PageHeader from '../../components/shared/PageHeader.vue'
import MiniStats from '../../components/shared/MiniStats.vue'
import PasswordInput from '../../components/shared/PasswordInput.vue'
import PageTabs from '../../components/shared/PageTabs.vue'
import TwoColumns from '../../components/shared/TwoColumns.vue'
import ResourceTable from '../../components/shared/ResourceTable.vue'
import NameCell from '../../components/shared/NameCell.vue'
import StateBadge from '../../components/shared/StateBadge.vue'
import SideForm from '../../components/shared/SideForm.vue'
import InfoBanner from '../../components/shared/InfoBanner.vue'
import ConfirmModal from '../../components/shared/ConfirmModal.vue'
import IntegrationExamples, { type IntegrationExample } from '../../components/shared/IntegrationExamples.vue'
import { focusField } from '../../composables/focus'
import { actions, dbEngines, state, toast, type Db, type DbUser, type FieldErrors } from '../../composables/useFm'
import { formatMegabytes } from '../../i18n'
import { shell } from '../../lib/shell'
import { useI18n } from 'vue-i18n'

const { t } = useI18n()

// `/api/v1/databases`: MariaDB, MySQL and PostgreSQL (DB_ENGINES) databases and users, system accounts excluded.
// Passwords and queries go through the environment then the client's stdin, never on the command line.
const tab = ref('local')
const tabs = computed(() => [{ label: t('databases.tabs.databases'), value: 'local' }, { label: t('databases.tabs.users'), value: 'users' }, { label: t('databases.tabs.connections'), value: 'conn' }])
// Nothing chosen or filled in in advance (examples as placeholders); the user of a new database is not created by default.
const form = reactive({ engine: undefined as Db['engine'] | undefined, name: '', user: '', password: '', grant: false })
const userForm = reactive({ engine: undefined as Db['engine'] | undefined, name: '', password: '', database: '' })
const errors = ref<FieldErrors>({})
const busy = ref(false)
const drop = ref<Db | null>(null)
const dropUser = ref<DbUser | null>(null)

// Container and port of each engine (the daemon's defaults when unset).
const CONTAINERS: Record<Db['engine'], string> = { MariaDB: 'franken_mariadb', MySQL: 'franken_mysql', PostgreSQL: 'franken_postgresql' }
const port = (e: Db['engine']) => ({ MariaDB: state.config.DB_PORT || '3306', MySQL: state.config.MYSQL_PORT || '3307', PostgreSQL: state.config.POSTGRES_PORT || '5432' })[e]
/** Administration app of an engine: phpMyAdmin (MariaDB, MySQL), pgAdmin (PostgreSQL). */
const adminService = (e: Db['engine']) => (e === 'PostgreSQL' ? 'pgadmin' : 'phpmyadmin')
const ADMIN_APPS = { phpmyadmin: 'phpMyAdmin', pgadmin: 'pgAdmin' } as const
/**
 * Its URL provided by the daemon (dev only, when it runs: PMA_ENABLED, PGADMIN_ENABLED), empty: no admin interface to
 * open. Never in the mobile app (shell.dbAdmin), even when the daemon publishes its port (EXPOSE_SERVICES).
 */
const adminUrl = (e: Db['engine']) => (shell.dbAdmin ? state.adminUrls[adminService(e)] ?? '' : '')
/** Administration apps of the engines of the machine, with their URL. */
const admins = computed(() => [...new Set(dbEngines.value.map(adminService))]
  .map((s) => ({ app: ADMIN_APPS[s], url: shell.dbAdmin ? state.adminUrls[s] ?? '' : '' }))
  .filter((a) => a.url))
const up = (e?: Db['engine']) => !!e && state.containers.find((c) => c.id === CONTAINERS[e])?.status === 'running'
/** Databases per engine of the machine: « 3 MariaDB · 1 PostgreSQL » (MySQL counted as such, not as PostgreSQL). */
const perEngine = computed(() => dbEngines.value.map((e) => `${state.databases.filter((d) => d.engine === e).length} ${e}`).join(' · '))
const engines = computed(() => dbEngines.value.filter(up).length)
const stats = computed(() => [
  { label: t('databases.tabs.databases'), value: state.databases.length, sub: perEngine.value },
  { label: t('databases.tabs.users'), value: state.dbUsers.length, sub: t('databases.stats.usersSub') },
  { label: t('databases.stats.engines'), value: engines.value, sub: engines.value === dbEngines.value.length ? t('databases.stats.allUp') : t('databases.stats.oneDown') },
])
const dbItems = computed(() => [{ label: t('databases.userForm.noDatabase'), value: '' }, ...state.databases.filter((d) => d.engine === userForm.engine).map((d) => ({ label: d.name, value: d.name }))])

async function submit() {
  busy.value = true
  const err = tab.value === 'users'
    ? await actions.createDbUser({ ...userForm, engine: userForm.engine as Db['engine'] })
    : await actions.createDb({ ...form, engine: form.engine as Db['engine'] })
  busy.value = false
  errors.value = err ?? {}
  if (!err && tab.value === 'users') Object.assign(userForm, { name: '', password: '' })
  else if (!err) Object.assign(form, { name: '', user: '', password: '' })
}

// Examples of connection to an engine: the projects share the host's network, so a database is at 127.0.0.1 on its published
// port. The account is the engine's administrator (root, or POSTGRES_USER), as in the passwords of the configuration.
const exampleEngine = ref<Db['engine']>()
const engine = computed(() => (exampleEngine.value && dbEngines.value.includes(exampleEngine.value) ? exampleEngine.value : dbEngines.value[0]))
const EXAMPLES = computed<IntegrationExample[]>(() => {
  const e = engine.value
  if (!e) return []
  const c = state.config
  const pg = e === 'PostgreSQL'
  const user = pg ? c.POSTGRES_USER || 'postgres' : 'root'
  const password = (pg ? c.POSTGRES_PASSWORD : e === 'MariaDB' ? c.MARIADB_ROOT_PASSWORD : c.MYSQL_ROOT_PASSWORD) ?? ''
  const host = '127.0.0.1'
  const p = port(e)
  const db = 'app'
  const frameworks = t('integration.groups.frameworks')
  const php = t('integration.groups.php')
  const other = t('integration.groups.other')
  const url = (secret: (v: string) => string) => {
    const credentials = `${encodeURIComponent(user)}:${secret(encodeURIComponent(password))}`
    if (pg) return `postgresql://${credentials}@${host}:${p}/${db}?serverVersion=${c.POSTGRES_VERSION || '16'}&charset=utf8`
    const version = e === 'MariaDB' ? `mariadb-${c.MARIADB_VERSION || '10.11.9'}` : c.MYSQL_VERSION || '8.0'
    return `mysql://${credentials}@${host}:${p}/${db}?serverVersion=${version}&charset=utf8mb4`
  }
  return [
    {
      id: 'laravel', label: 'Laravel', group: frameworks, file: '.env',
      code: (secret) => [
        `DB_CONNECTION=${pg ? 'pgsql' : e === 'MariaDB' ? 'mariadb' : 'mysql'}`,
        `DB_HOST=${host}`,
        `DB_PORT=${p}`,
        `DB_DATABASE=${db}`,
        `DB_USERNAME=${user}`,
        `DB_PASSWORD=${secret(password)}`,
      ].join('\n'),
    },
    {
      id: 'symfony', label: 'Symfony', group: frameworks, file: '.env',
      code: (secret) => [`# ${pg ? 'composer require symfony/orm-pack (doctrine/dbal, pdo_pgsql)' : 'composer require symfony/orm-pack (doctrine/dbal, pdo_mysql)'}`, `DATABASE_URL="${url(secret)}"`].join('\n'),
    },
    {
      id: 'pdo', label: 'PDO', group: php, file: 'db.php',
      code: (secret) => [
        '<?php',
        `$pdo = new PDO('${pg ? 'pgsql' : 'mysql'}:host=${host};port=${p};dbname=${db}${pg ? '' : ';charset=utf8mb4'}', '${user}', '${secret(password)}', [`,
        '    PDO::ATTR_ERRMODE => PDO::ERRMODE_EXCEPTION,',
        ']);',
        '',
        "echo $pdo->query('SELECT VERSION()')->fetchColumn();",
      ].join('\n'),
    },
    {
      id: 'node', label: 'Node.js', group: other, file: 'db.mjs',
      code: (secret) => pg
        ? [
            '// npm install pg',
            "import pg from 'pg'",
            '',
            `const client = new pg.Client({ host: '${host}', port: ${p}, user: '${user}', password: '${secret(password)}', database: '${db}' })`,
            'await client.connect()',
            "console.log((await client.query('SELECT version()')).rows[0])",
            'await client.end()',
          ].join('\n')
        : [
            '// npm install mysql2',
            "import mysql from 'mysql2/promise'",
            '',
            `const db = await mysql.createConnection({ host: '${host}', port: ${p}, user: '${user}', password: '${secret(password)}', database: '${db}' })`,
            "console.log((await db.query('SELECT VERSION()'))[0])",
            'await db.end()',
          ].join('\n'),
    },
    {
      id: 'python', label: 'Python', group: other, file: 'db.py',
      code: (secret) => pg
        ? [
            '# pip install "psycopg[binary]"',
            'import psycopg',
            '',
            `with psycopg.connect(host='${host}', port=${p}, user='${user}', password='${secret(password)}', dbname='${db}') as conn:`,
            "    print(conn.execute('SELECT version()').fetchone())",
          ].join('\n')
        : [
            '# pip install pymysql',
            'import pymysql',
            '',
            `conn = pymysql.connect(host='${host}', port=${p}, user='${user}', password='${secret(password)}', database='${db}')`,
            'with conn.cursor() as cur:',
            "    cur.execute('SELECT VERSION()')",
            '    print(cur.fetchone())',
          ].join('\n'),
    },
    {
      id: 'url', label: t('databases.integration.url'), group: t('integration.groups.tools'), file: 'DATABASE_URL',
      code: (secret) => `DATABASE_URL="${url(secret)}"`,
    },
    {
      id: 'cli', label: pg ? 'psql' : 'mysql', group: t('integration.groups.tools'), file: pg ? 'psql' : 'mysql',
      code: () => pg
        ? [`psql -h ${host} -p ${p} -U ${user} ${db}`, '', `# ${t('databases.integration.container')}`, `docker exec -it franken_postgresql psql -U ${user}`].join('\n')
        : [`mysql -h ${host} -P ${p} -u ${user} -p ${db}`, '', `# ${t('databases.integration.container')}`, `docker exec -it ${CONTAINERS[e]} mysql -u ${user} -p`].join('\n'),
    },
  ]
})

const openAdmin = (e: Db['engine']) => { const url = httpUrl(adminUrl(e)); if (url) window.open(url, '_blank', 'noopener') }

function menuFor(d: Db): DropdownMenuItem[][] {
  const user = d.user || 'root'
  const url = `${d.engine === 'PostgreSQL' ? 'pgsql' : 'mysql'}://${user}@127.0.0.1:${port(d.engine)}/${d.name}`
  return [
    [
      ...(adminUrl(d.engine) ? [{ label: t('databases.menu.openAdmin', { app: ADMIN_APPS[adminService(d.engine)] }), icon: 'i-lucide-external-link', onSelect: () => openAdmin(d.engine) }] : []),
      { label: t('databases.menu.copyUrl'), icon: 'i-lucide-copy', onSelect: () => { navigator.clipboard?.writeText(url); toast('info', t('databases.copied'), url) } },
    ],
    [{ label: t('databases.dropDb.confirm'), icon: 'i-lucide-trash-2', color: 'error', onSelect: () => { drop.value = d } }],
  ]
}

const columns = computed<TableColumn<Db>[]>(() => [
  { accessorKey: 'name', header: t('databases.columns.database') },
  { id: 'size', header: t('databases.columns.size'), meta: { class: { th: 'w-36 max-md:hidden', td: 'max-md:hidden' } } },
  { id: 'state', header: t('common.status'), meta: { class: { th: 'w-28' } } },
  { id: 'actions', header: '', meta: { class: { th: 'w-10', td: 'pr-0' } } },
])
const userColumns = computed<TableColumn<DbUser>[]>(() => [
  { accessorKey: 'name', header: t('databases.columns.user') },
  { id: 'db', header: t('databases.columns.permissions'), meta: { class: { th: 'w-40 max-md:hidden', td: 'max-md:hidden' } } },
  { id: 'actions', header: '', meta: { class: { th: 'w-10', td: 'pr-0' } } },
])
</script>

<template>
  <PageHeader :title="t('nav.databases')" :subtitle="t('databases.subtitle')">
    <UButton
      icon="i-lucide-plus" :label="tab === 'users' ? t('databases.userForm.title') : t('databases.dbForm.title')" size="lg"
      @click="focusField(tab === 'users' ? 'db-user' : 'db-name')"
    />
  </PageHeader>
  <MiniStats :items="stats" />
  <PageTabs v-model="tab" :items="tabs" @update:model-value="errors = {}" />

  <TwoColumns>
    <ResourceTable v-if="tab === 'local'" :loading="!state.pageData.databases" storage-key="databases" :title="t('nav.databases')" :data="state.databases" :columns="columns" search-key="name">
      <template #name-cell="{ row }"><NameCell icon="i-lucide-database" :name="row.original.name" :sub="`${row.original.engine} · :${port(row.original.engine)}`" /></template>
      <template #size-cell="{ row }">{{ row.original.size ? formatMegabytes(row.original.size) : t('common.none') }}</template>
      <template #state-cell="{ row }"><StateBadge :value="up(row.original.engine) ? 'online' : 'offline'" /></template>
      <template #actions-cell="{ row }">
        <UDropdownMenu :items="menuFor(row.original)" :content="{ align: 'end' }">
          <UButton color="neutral" variant="ghost" icon="i-lucide-ellipsis" :aria-label="t('common.actions')" />
        </UDropdownMenu>
      </template>
    </ResourceTable>
    <ResourceTable v-else-if="tab === 'users'" :loading="!state.pageData.databases" storage-key="db-users" :title="t('databases.tabs.users')" :data="state.dbUsers" :columns="userColumns" search-key="name" :empty="t('databases.empty.users')">
      <template #name-cell="{ row }">
        <NameCell icon="i-lucide-user-round" :name="row.original.host ? `${row.original.name}@'${row.original.host}'` : row.original.name" :sub="row.original.engine" />
      </template>
      <template #db-cell="{ row }">
        <span :class="row.original.database ? '' : 'text-muted'">{{ row.original.database ? t('databases.allOn', { database: row.original.database }) : t('databases.noDatabase') }}</span>
      </template>
      <template #actions-cell="{ row }">
        <UDropdownMenu
          :content="{ align: 'end' }"
          :items="[[{ label: t('databases.dropUser.confirm'), icon: 'i-lucide-trash-2', color: 'error', onSelect: () => { dropUser = row.original } }]]"
        >
          <UButton color="neutral" variant="ghost" icon="i-lucide-ellipsis" :aria-label="t('common.actions')" />
        </UDropdownMenu>
      </template>
    </ResourceTable>
    <div v-else class="flex flex-col gap-6">
      <UCard :ui="{ body: 'flex flex-col gap-3 text-xs text-muted' }">
        <h2 class="fm-card-title">{{ t('databases.tabs.connections') }}</h2>
        <!-- The engines of the machine only (DB_ENGINES), as in the forms. -->
        <div v-for="e in dbEngines" :key="e" class="flex flex-col gap-0.5">
          <p class="font-medium text-highlighted">{{ e }}</p>
          <p>{{ t('databases.conn.host') }} · <span class="font-mono">127.0.0.1:{{ port(e) }}</span></p>
        </div>
        <p v-for="a in admins" :key="a.app">{{ t('databases.conn.admin', { apps: a.app, url: a.url }) }}</p>
      </UCard>
      <IntegrationExamples
        v-if="EXAMPLES.length" :title="t('databases.integration.title')" :subtitle="t('databases.integration.subtitle')"
        storage-key="fm-databases-integration" :examples="EXAMPLES" :use-label="t('integration.use')" :copied-title="t('integration.copied')"
        :copied-help="(file) => t('integration.copiedHelp', { file })"
      >
        <template #toolbar>
          <USelect :model-value="engine" :items="dbEngines" size="sm" class="w-36" :aria-label="t('databases.form.engine')" @update:model-value="exampleEngine = $event as Db['engine']" />
        </template>
        <template #notes>
          <p class="mt-3 text-[11px] leading-4 text-muted">{{ t('databases.integration.note') }}</p>
        </template>
      </IntegrationExamples>
    </div>

    <SideForm
      v-if="tab === 'users'"
      :title="t('databases.userForm.title')"
      :description="t('databases.userForm.description')"
      :hint="t('databases.userForm.hint')"
      @submit="submit"
    >
      <UFormField :label="t('databases.form.engine')">
        <USelect v-model="userForm.engine" :items="dbEngines" :placeholder="t('databases.form.chooseEngine')" size="lg" class="w-full" @update:model-value="userForm.database = ''" />
      </UFormField>
      <UFormField :label="t('common.username')" :error="errors.user">
        <UInput id="db-user" v-model="userForm.name" placeholder="analytics" size="lg" class="w-full" @update:model-value="errors = {}" />
      </UFormField>
      <UFormField :label="t('common.password')" :error="errors.password">
        <PasswordInput v-model="userForm.password" autocomplete="new-password" size="lg" class="w-full" @update:model-value="errors = {}" />
      </UFormField>
      <UFormField :label="t('databases.userForm.database')">
        <USelect v-model="userForm.database" :items="dbItems" size="lg" class="w-full" />
      </UFormField>
      <UButton type="submit" :label="t('databases.userForm.submit')" size="lg" block :loading="busy" :disabled="!userForm.engine || !userForm.name || !up(userForm.engine)" />
    </SideForm>
    <SideForm
      v-else
      :title="t('databases.dbForm.title')"
      :description="t('databases.dbForm.description')"
      :hint="t('databases.dbForm.hint')"
      @submit="submit"
    >
      <UFormField :label="t('databases.form.engine')">
        <USelect v-model="form.engine" :items="dbEngines" :placeholder="t('databases.form.chooseEngine')" size="lg" class="w-full" />
      </UFormField>
      <UFormField :label="t('databases.dbForm.name')" :error="errors.name">
        <UInput id="db-name" v-model="form.name" placeholder="blog" size="lg" class="w-full" @update:model-value="errors = {}" />
      </UFormField>
      <USwitch v-model="form.grant" :label="t('databases.dbForm.grant')" :description="t('databases.dbForm.grantHelp')" />
      <template v-if="form.grant">
        <UFormField :label="t('common.username')" :error="errors.user"><UInput v-model="form.user" placeholder="blog_app" size="lg" class="w-full" @update:model-value="errors = {}" /></UFormField>
        <UFormField :label="t('common.password')" :error="errors.password">
          <PasswordInput v-model="form.password" autocomplete="new-password" size="lg" class="w-full" @update:model-value="errors = {}" />
        </UFormField>
      </template>
      <UButton type="submit" :label="t('databases.dbForm.submit')" size="lg" block :loading="busy" :disabled="!form.engine || !form.name || !up(form.engine)" />
    </SideForm>
  </TwoColumns>

  <InfoBanner>{{ t('databases.banner.system') }}<template v-if="admins.length"> {{ t('databases.banner.admin', { admins: admins.map((a) => `${a.app} (${a.url})`).join(' · ') }) }}</template></InfoBanner>
  <ConfirmModal
    :open="!!drop"
    :eyebrow="t('databases.destructive')"
    :title="t('databases.dropDb.title', { name: drop?.name })"
    :description="t('databases.dropDb.description', { engine: drop?.engine })"
    :type-to-confirm="t('databases.dropDb.typeToConfirm')"
    :confirm="t('databases.dropDb.confirm')"
    @update:open="(v: boolean) => { if (!v) drop = null }"
    @confirm="actions.dropDb(drop!.name, drop!.engine)"
  />
  <ConfirmModal
    :open="!!dropUser"
    :eyebrow="t('databases.destructive')"
    :title="t('databases.dropUser.title', { name: dropUser?.name })"
    :description="dropUser?.engine === 'PostgreSQL' ? t('databases.dropUser.descriptionPostgres', { engine: dropUser?.engine }) : t('databases.dropUser.description', { engine: dropUser?.engine })"
    :confirm="t('databases.dropUser.confirm')"
    @update:open="(v: boolean) => { if (!v) dropUser = null }"
    @confirm="actions.dropDbUser(dropUser!.name, dropUser!.engine)"
  />
</template>

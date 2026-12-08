<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import type { TableColumn } from '@nuxt/ui'
import PageHeader from '../../components/shared/PageHeader.vue'
import MiniStats from '../../components/shared/MiniStats.vue'
import PageTabs from '../../components/shared/PageTabs.vue'
import TwoColumns from '../../components/shared/TwoColumns.vue'
import ResourceTable from '../../components/shared/ResourceTable.vue'
import NameCell from '../../components/shared/NameCell.vue'
import SideForm from '../../components/shared/SideForm.vue'
import InfoBanner from '../../components/shared/InfoBanner.vue'
import ConfirmModal from '../../components/shared/ConfirmModal.vue'
import PasswordInput from '../../components/shared/PasswordInput.vue'
import IntegrationExamples, { type IntegrationExample } from '../../components/shared/IntegrationExamples.vue'
import { actions, redisMatch, state, toast, type RedisKey } from '../../composables/useFm'
import { formatMegabytes, formatNumber, formatPercent } from '../../i18n'
import { useI18n } from 'vue-i18n'

const { t } = useI18n()

// Redis cache: `/api/v1/redis` (INFO), `/redis/keys` (SCAN MATCH then TYPE and TTL), `/redis/keys/delete` (DEL),
// `/redis/flush` (FLUSHALL). The daemon speaks the Redis protocol directly on REDIS_PORT, without redis-cli.
const r = state.redis
const tab = ref('keys')
const tabs = computed(() => [{ label: t('redis.tabs.keys'), value: 'keys' }, { label: t('redis.tabs.server'), value: 'stats' }, { label: t('redis.tabs.integration'), value: 'integration' }])
const flushOpen = ref(false)
const drop = ref<string | null>(null)
const copy = (key: string) => { navigator.clipboard?.writeText(key); toast('info', t('redis.copied'), key) }

const pattern = ref('*')
const applied = ref('*')
const count = ref(100)
const shown = computed(() => r.sample.filter((k) => redisMatch(applied.value, k.key)))
// Server-side SCAN MATCH: the pattern and key count are sent to the daemon.
const scan = async () => { applied.value = pattern.value.trim() || '*'; await actions.scanRedis(applied.value, count.value) }

const up = computed(() => state.containers.find((c) => c.kind === 'redis')?.status === 'running')
const hits = computed(() => r.hits)
const misses = computed(() => r.misses)
const stats = computed(() => [
  { label: t('redis.stats.memory'), value: formatMegabytes(r.memMB), sub: 'used_memory' },
  {
    label: t('redis.stats.hitRate'), value: hits.value + misses.value ? formatPercent(Math.round((hits.value / (hits.value + misses.value)) * 1000) / 10) : '—',
    sub: t('redis.stats.hitsMisses', { hits: formatNumber(hits.value), misses: formatNumber(misses.value) }),
  },
  { label: t('redis.stats.keys'), value: formatNumber(r.keys), sub: t('redis.stats.allDatabases') },
])

/** Readable TTL: -1 means no expiration. */
function ttl(s: number) {
  if (s < 0) return t('redis.ttl.none')
  if (s < 60) return t('redis.ttl.seconds', { n: formatNumber(s) })
  if (s < 3600) return t('redis.ttl.minutes', { n: formatNumber(Math.round(s / 60)) })
  return t('units.hours', { n: formatNumber(Math.round(s / 360) / 10) })
}

const columns = computed<TableColumn<RedisKey>[]>(() => [
  { accessorKey: 'key', header: t('redis.columns.key') },
  { id: 'ttl', header: 'TTL', meta: { class: { th: 'w-36 max-md:hidden', td: 'max-md:hidden' } } },
  { id: 'actions', header: '', meta: { class: { th: 'w-10', td: 'pr-0' } } },
])
/** Uptime shown on the server card (INFO uptime_in_seconds). */
const uptime = computed(() => {
  const s = r.uptime
  if (s < 3600) return t('redis.ttl.minutes', { n: formatNumber(Math.floor(s / 60)) })
  if (s < 86400) return t('units.hours', { n: formatNumber(Math.round(s / 360) / 10) })
  return t('units.days', { n: formatNumber(Math.round(s / 8640) / 10) })
})

// Password (REDIS_PASSWORD, as in Configuration): without it Redis has no authentication and stays on 127.0.0.1,
// even with EXPOSE_SERVICES. It applies when Redis is recreated (stack restart).
const saved = computed(() => state.config.REDIS_PASSWORD ?? '')
const password = ref(saved.value)
const passwordError = ref('')
// Follows the saved value (another tab, a refresh) unless being edited.
watch(saved, (v, old) => { if (password.value === old) password.value = v })
const exposed = computed(() => state.config.EXPOSE_SERVICES === 'true' && !!saved.value)
const pending = computed(() => state.configPending.includes('REDIS_PASSWORD'))
/** 24 random bytes in URL-safe base64: nothing to quote in a .env file. */
function generate() {
  const b = crypto.getRandomValues(new Uint8Array(24))
  password.value = btoa(String.fromCharCode(...b)).replaceAll('+', '-').replaceAll('/', '_')
  passwordError.value = ''
}
async function savePassword() {
  passwordError.value = (await actions.setConfig('REDIS_PASSWORD', password.value)) ?? ''
}
/**
 * How to connect an application: the projects share the host's network, so Redis is at 127.0.0.1 on REDIS_PORT, with the
 * password when there is one.
 */
const EXAMPLES = computed<IntegrationExample[]>(() => {
  const port = state.config.REDIS_PORT || '6379'
  const pw = saved.value
  const frameworks = t('integration.groups.frameworks')
  const php = t('integration.groups.php')
  const other = t('integration.groups.other')
  return [
    {
      id: 'laravel', label: 'Laravel', group: frameworks, file: '.env',
      code: (secret) => [
        'REDIS_CLIENT=phpredis',
        'REDIS_HOST=127.0.0.1',
        `REDIS_PASSWORD=${pw ? secret(pw) : 'null'}`,
        `REDIS_PORT=${port}`,
        '',
        'CACHE_STORE=redis',
        'SESSION_DRIVER=redis',
        'QUEUE_CONNECTION=redis',
      ].join('\n'),
    },
    {
      id: 'symfony', label: 'Symfony', group: frameworks, file: '.env · config/packages/cache.yaml',
      code: (secret) => [
        '# composer require symfony/cache predis/predis (or the redis extension)',
        '',
        '# .env',
        `REDIS_URL=redis://${pw ? `:${secret(encodeURIComponent(pw))}@` : ''}127.0.0.1:${port}`,
        '',
        '# config/packages/cache.yaml',
        'framework:',
        '    cache:',
        '        app: cache.adapter.redis',
        "        default_redis_provider: '%env(REDIS_URL)%'",
      ].join('\n'),
    },
    {
      id: 'phpredis', label: 'phpredis', group: php, file: 'cache.php',
      code: (secret) => [
        '<?php',
        '// the redis extension',
        '$redis = new Redis();',
        `$redis->connect('127.0.0.1', ${port});`,
        ...(pw ? [`$redis->auth('${secret(pw)}');`] : []),
        '',
        "$redis->set('hello', 'world');",
        "echo $redis->get('hello');",
      ].join('\n'),
    },
    {
      id: 'predis', label: 'Predis', group: php, file: 'cache.php',
      code: (secret) => [
        '<?php',
        '// composer require predis/predis',
        "require __DIR__ . '/vendor/autoload.php';",
        '',
        '$redis = new Predis\\Client([',
        "    'scheme' => 'tcp',",
        "    'host' => '127.0.0.1',",
        `    'port' => ${port},`,
        ...(pw ? [`    'password' => '${secret(pw)}',`] : []),
        ']);',
        '',
        "$redis->set('hello', 'world');",
        "echo $redis->get('hello');",
      ].join('\n'),
    },
    {
      id: 'node', label: 'Node.js', group: other, file: 'cache.mjs',
      code: (secret) => [
        '// npm install ioredis',
        "import Redis from 'ioredis'",
        '',
        `const redis = new Redis({ host: '127.0.0.1', port: ${port}${pw ? `, password: '${secret(pw)}'` : ''} })`,
        '',
        "await redis.set('hello', 'world')",
        "console.log(await redis.get('hello'))",
      ].join('\n'),
    },
    {
      id: 'python', label: 'Python', group: other, file: 'cache.py',
      code: (secret) => [
        '# pip install redis',
        'import redis',
        '',
        `r = redis.Redis(host='127.0.0.1', port=${port}${pw ? `, password='${secret(pw)}'` : ''}, decode_responses=True)`,
        '',
        "r.set('hello', 'world')",
        "print(r.get('hello'))",
      ].join('\n'),
    },
    {
      id: 'cli', label: 'redis-cli', group: t('integration.groups.tools'), file: 'redis-cli',
      code: (secret) => [
        `redis-cli -h 127.0.0.1 -p ${port}${pw ? ` -a '${secret(pw)}'` : ''}`,
        '',
        `# ${t('redis.integration.container')}`,
        `docker exec -it franken_redis redis-cli${pw ? ` -a '${secret(pw)}'` : ''}`,
      ].join('\n'),
    },
  ]
})
async function removePassword() {
  await actions.resetConfig('REDIS_PASSWORD')
  password.value = saved.value
  passwordError.value = ''
}
</script>

<template>
  <PageHeader :title="t('nav.redis')" :subtitle="t('redis.subtitle')">
    <!-- Turned on and off in Configuration only: the page is hidden while Redis is off (nav.ts). -->
    <UButton icon="i-lucide-eraser" :label="t('redis.flush.button')" size="lg" :disabled="!up || r.keys === 0" @click="flushOpen = true" />
  </PageHeader>
  <MiniStats :items="stats" />
  <PageTabs v-model="tab" :items="tabs" />

  <TwoColumns>
    <ResourceTable v-if="tab === 'keys'" :loading="!state.pageData.redis" storage-key="redis-keys" :title="applied === '*' ? t('redis.tabs.keys') : t('redis.keysMatching', { pattern: applied })" :data="shown" :columns="columns" search-key="key" :empty="t('redis.empty')">
      <template #key-cell="{ row }"><NameCell icon="i-lucide-key-round" :name="row.original.key" :sub="`${row.original.type} · ${row.original.size}`" /></template>
      <template #ttl-cell="{ row }"><span :class="row.original.ttl >= 0 && row.original.ttl < 60 ? 'text-warning' : ''">{{ ttl(row.original.ttl) }}</span></template>
      <template #actions-cell="{ row }">
        <UDropdownMenu
          :content="{ align: 'end' }"
          :items="[
            [{ label: t('redis.menu.copy'), icon: 'i-lucide-copy', onSelect: () => copy(row.original.key) }],
            [{ label: t('redis.menu.delete'), icon: 'i-lucide-trash-2', color: 'error', onSelect: () => { drop = row.original.key } }],
          ]"
        >
          <UButton color="neutral" variant="ghost" icon="i-lucide-ellipsis" :aria-label="t('common.actions')" />
        </UDropdownMenu>
      </template>
    </ResourceTable>
    <IntegrationExamples
      v-else-if="tab === 'integration'" class="xl:col-span-2" :title="t('redis.integration.title')" :subtitle="t('redis.integration.subtitle')"
      storage-key="fm-redis-integration" :examples="EXAMPLES" :use-label="t('integration.use')" :copied-title="t('integration.copied')"
      :copied-help="(file) => t('integration.copiedHelp', { file })"
    >
      <template #notes>
        <p class="mt-3 text-[11px] leading-4 text-muted">{{ t('redis.integration.note', { port: state.config.REDIS_PORT || '6379' }) }}</p>
      </template>
    </IntegrationExamples>
    <UCard v-else :ui="{ body: 'flex flex-col gap-3 text-xs text-muted' }">
      <h2 class="fm-card-title">{{ t('redis.server.title') }}</h2>
      <p>{{ t('redis.server.version', { version: r.version ? `Redis ${r.version}` : '—', uptime }) }}</p>
      <p>{{ t('redis.server.clients', { clients: formatNumber(r.clients), memory: formatMegabytes(r.memMB) }) }}</p>
      <p>{{ t('redis.server.hits', { hits: formatNumber(hits), misses: formatNumber(misses) }) }}</p>
      <i18n-t keypath="redis.server.listen" tag="p" scope="global">
        <template #address><span class="font-mono">{{ exposed ? '0.0.0.0' : '127.0.0.1' }}:{{ state.config.REDIS_PORT }}</span></template>
        <template #variable>REDIS_PORT</template>
        <template #container>franken_redis</template>
      </i18n-t>
      <p class="flex items-center gap-1.5">
        <UIcon :name="saved ? 'i-lucide-lock' : 'i-lucide-lock-open'" class="size-3.5 shrink-0" />
        {{ saved ? t('redis.server.authOn') : t('redis.server.authOff') }}
      </p>
    </UCard>

    <SideForm v-if="tab === 'stats'" :title="t('redis.password.title')" :description="t('redis.password.description')" :hint="t('redis.password.hint')" @submit="savePassword">
      <UFormField :label="t('redis.password.label')" :error="passwordError || undefined">
        <PasswordInput
          v-model="password" size="lg" class="w-full font-mono" autocomplete="new-password" :placeholder="t('redis.password.placeholder')"
          @update:model-value="passwordError = ''"
        />
      </UFormField>
      <UButton :label="t('redis.password.generate')" icon="i-lucide-dices" size="lg" color="neutral" variant="outline" block @click="generate" />
      <UButton type="submit" :label="t('common.save')" icon="i-lucide-save" size="lg" block :disabled="!password || password === saved" />
      <UButton v-if="saved" :label="t('redis.password.remove')" icon="i-lucide-lock-open" size="lg" color="neutral" variant="ghost" block @click="removePassword" />
      <UAlert
        v-if="pending" color="warning" variant="soft" icon="i-lucide-triangle-alert" :description="t('redis.password.pending')"
        :actions="[{ label: t('configuration.restartStack'), icon: 'i-lucide-rotate-cw', size: 'xs', disabled: state.stack !== 'running' || !state.docker, onClick: () => actions.restartStack() }]"
      />
    </SideForm>
    <SideForm
      v-else-if="tab === 'keys'"
      :title="t('redis.form.title')"
      :description="t('redis.form.description')"
      :hint="t('redis.form.hint', { any: '*', one: '?' })"
      @submit="scan"
    >
      <UFormField :label="t('redis.form.pattern')">
        <UInput v-model="pattern" placeholder="laravel_*" size="lg" class="w-full font-mono" />
      </UFormField>
      <UFormField :label="t('redis.form.count')">
        <USelect v-model="count" size="lg" class="w-full" :items="[100, 500, 1000]" />
      </UFormField>
      <UButton type="submit" :label="t('common.search')" icon="i-lucide-search" size="lg" block :disabled="!up" />
    </SideForm>
  </TwoColumns>

  <InfoBanner>{{ t('redis.banner.confirm') }}</InfoBanner>
  <ConfirmModal
    v-model:open="flushOpen"
    :eyebrow="t('redis.destructive')"
    :title="t('redis.flush.title')"
    :description="t('redis.flush.description', { n: formatNumber(r.keys) }, r.keys)"
    :type-to-confirm="t('redis.flush.word')"
    :hint="t('redis.flush.hint')"
    :confirm="t('redis.flush.button')"
    @confirm="actions.flushRedis()"
  />
  <ConfirmModal
    :open="!!drop"
    :eyebrow="t('redis.destructive')"
    :title="t('redis.drop.title', { key: drop })"
    :description="t('redis.drop.description')"
    :confirm="t('redis.menu.delete')"
    @update:open="(v: boolean) => { if (!v) drop = null }"
    @confirm="actions.deleteRedisKeys([drop!])"
  />
</template>

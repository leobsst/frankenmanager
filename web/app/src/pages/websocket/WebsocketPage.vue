<script setup lang="ts">
import { computed, ref } from 'vue'
import PageHeader from '../../components/shared/PageHeader.vue'
import MiniStats from '../../components/shared/MiniStats.vue'
import IntegrationExamples, { type IntegrationExample } from '../../components/shared/IntegrationExamples.vue'
import TwoColumns from '../../components/shared/TwoColumns.vue'
import InfoBanner from '../../components/shared/InfoBanner.vue'
import { useI18n } from 'vue-i18n'
import { serviceEnabled, state } from '../../composables/useFm'

const { t } = useI18n()

// Soketi (Pusher protocol): `frankenmanager service enable|disable soketi`.
const reveal = ref(false)
const enabled = computed(() => serviceEnabled('soketi'))
const container = computed(() => state.containers.find((c) => c.kind === 'soketi'))
const up = computed(() => container.value?.status === 'running')
const c = state.config

const stats = computed(() => [
  {
    label: t('common.status'),
    value: up.value ? t('websocket.stats.online') : enabled.value ? t('websocket.stats.stopped') : t('websocket.stats.disabled'),
    sub: up.value ? 'franken_soketi' : enabled.value ? t('websocket.stats.stoppedSub') : 'service enable soketi',
  },
  { label: t('websocket.stats.browsers'), value: 'ws.frankenmanager.test', sub: t('websocket.stats.browsersSub') },
  { label: t('websocket.stats.apps'), value: `127.0.0.1:${c.SOKETI_PORT}`, sub: t('websocket.stats.appsSub') },
])

const mask = (v: string) => (reveal.value ? v : '••••••••')
const credentials = computed(() => [
  { key: 'SOKETI_DEFAULT_APP_ID', label: 'App ID', value: c.SOKETI_DEFAULT_APP_ID, secret: false },
  { key: 'SOKETI_DEFAULT_APP_KEY', label: 'App key', value: c.SOKETI_DEFAULT_APP_KEY, secret: false },
  { key: 'SOKETI_DEFAULT_APP_SECRET', label: 'App secret', value: c.SOKETI_DEFAULT_APP_SECRET, secret: true },
])

// The app of Soketi, which every project shares. Servers publish to Soketi's HTTP API (the projects share the host's
// network: 127.0.0.1); browsers connect through the reverse proxy over wss:// on port 443.
const BROWSER_HOST = 'ws.frankenmanager.test'
const groups = computed(() => ({
  frameworks: t('integration.groups.frameworks'), php: t('integration.groups.php'), other: t('integration.groups.other'),
}))
const EXAMPLES = computed<IntegrationExample[]>(() => {
  const appId = c.SOKETI_DEFAULT_APP_ID
  const key = c.SOKETI_DEFAULT_APP_KEY
  const port = c.SOKETI_PORT
  const browser = ["  cluster: 'mt1',", `  wsHost: '${BROWSER_HOST}',`, '  wsPort: 443,', '  wssPort: 443,', '  forceTLS: true,', "  enabledTransports: ['ws', 'wss'],"]
  return [
    {
      id: 'laravel', label: 'Laravel', group: groups.value.frameworks, file: '.env',
      code: (secret) => [
        'BROADCAST_CONNECTION=pusher',
        `PUSHER_APP_ID=${appId}`,
        `PUSHER_APP_KEY=${key}`,
        `PUSHER_APP_SECRET=${secret(c.SOKETI_DEFAULT_APP_SECRET)}`,
        `# ${t('websocket.env.serverSide')}`,
        'PUSHER_HOST=127.0.0.1',
        `PUSHER_PORT=${port}`,
        'PUSHER_SCHEME=http',
        'PUSHER_APP_CLUSTER=mt1',
        '',
        `# ${t('websocket.env.browserSide')}`,
        'VITE_PUSHER_APP_KEY="${PUSHER_APP_KEY}"',
        `VITE_PUSHER_HOST=${BROWSER_HOST}`,
        'VITE_PUSHER_PORT=443',
        'VITE_PUSHER_SCHEME=https',
        'VITE_PUSHER_APP_CLUSTER="${PUSHER_APP_CLUSTER}"',
      ].join('\n'),
    },
    {
      id: 'echo', label: 'Laravel Echo', group: groups.value.frameworks, file: 'resources/js/echo.js',
      code: () => [
        '// npm install laravel-echo pusher-js',
        "import Echo from 'laravel-echo'",
        "import Pusher from 'pusher-js'",
        '',
        'window.Pusher = Pusher',
        'window.Echo = new Echo({',
        "  broadcaster: 'pusher',",
        `  key: '${key}',`,
        ...browser,
        '})',
        '',
        "window.Echo.channel('orders').listen('OrderShipped', (e) => console.log(e))",
      ].join('\n'),
    },
    {
      id: 'php', label: t('websocket.integration.php'), group: groups.value.php, file: 'broadcast.php',
      code: (secret) => [
        '<?php',
        '// composer require pusher/pusher-php-server',
        "require __DIR__ . '/vendor/autoload.php';",
        '',
        `$pusher = new Pusher\\Pusher('${key}', '${secret(c.SOKETI_DEFAULT_APP_SECRET)}', '${appId}', [`,
        "    'host' => '127.0.0.1',",
        `    'port' => ${port},`,
        "    'scheme' => 'http',",
        "    'useTLS' => false,",
        "    'cluster' => 'mt1',",
        ']);',
        '',
        "$pusher->trigger('orders', 'shipped', ['id' => 1]);",
      ].join('\n'),
    },
    {
      id: 'browser', label: t('websocket.integration.browser'), group: groups.value.other, file: 'app.js',
      code: () => [
        '// npm install pusher-js',
        "import Pusher from 'pusher-js'",
        '',
        `const pusher = new Pusher('${key}', {`,
        ...browser,
        '})',
        '',
        "pusher.subscribe('orders').bind('shipped', (data) => console.log(data))",
      ].join('\n'),
    },
    {
      id: 'node', label: 'Node.js', group: groups.value.other, file: 'broadcast.mjs',
      code: (secret) => [
        '// npm install pusher',
        "import Pusher from 'pusher'",
        '',
        'const pusher = new Pusher({',
        `  appId: '${appId}',`,
        `  key: '${key}',`,
        `  secret: '${secret(c.SOKETI_DEFAULT_APP_SECRET)}',`,
        "  host: '127.0.0.1',",
        `  port: '${port}',`,
        '  useTLS: false,',
        "  cluster: 'mt1',",
        '})',
        '',
        "await pusher.trigger('orders', 'shipped', { id: 1 })",
      ].join('\n'),
    },
    {
      id: 'python', label: 'Python', group: groups.value.other, file: 'broadcast.py',
      code: (secret) => [
        '# pip install pusher',
        'import pusher',
        '',
        'client = pusher.Pusher(',
        `    app_id='${appId}',`,
        `    key='${key}',`,
        `    secret='${secret(c.SOKETI_DEFAULT_APP_SECRET)}',`,
        "    host='127.0.0.1',",
        `    port=${port},`,
        '    ssl=False,',
        "    cluster='mt1',",
        ')',
        '',
        "client.trigger('orders', 'shipped', {'id': 1})",
      ].join('\n'),
    },
  ]
})
</script>

<template>
  <!-- Turned on and off in Configuration only: the page is hidden while Soketi is off (nav.ts). -->
  <PageHeader title="WebSocket (Soketi)" :subtitle="t('websocket.subtitle')" />
  <MiniStats :items="stats" />

  <TwoColumns class="mt-6">
    <IntegrationExamples
      :title="t('websocket.integration.title')" :subtitle="t('websocket.integration.subtitle')" storage-key="fm-websocket-integration"
      :examples="EXAMPLES" :mask="mask" :use-label="t('integration.use')" :copied-title="t('integration.copied')"
      :copied-help="(file) => t('integration.copiedHelp', { file })"
    />

    <UCard>
      <div class="flex items-center gap-3">
        <h2 class="text-base font-semibold text-highlighted">{{ t('websocket.defaultApp.title') }}</h2>
        <UButton
          color="neutral" variant="ghost" size="sm" class="ml-auto" :icon="reveal ? 'i-lucide-eye-off' : 'i-lucide-eye'"
          :label="reveal ? t('common.hide') : t('common.show')" :aria-pressed="reveal" @click="reveal = !reveal"
        />
      </div>
      <p class="mt-1.5 fm-hint">{{ t('websocket.defaultApp.subtitle') }}</p>
      <dl class="mt-5 flex flex-col gap-3 text-xs">
        <div v-for="cr in credentials" :key="cr.key">
          <dt class="text-muted">{{ cr.label }}</dt>
          <dd class="mt-0.5 truncate font-mono text-highlighted">{{ cr.secret ? mask(cr.value) : cr.value }}</dd>
        </div>
      </dl>
      <UButton color="neutral" variant="outline" :label="t('websocket.defaultApp.edit')" to="/configuration" block class="mt-5" />
      <p class="mt-3 text-[10px] leading-3.75 text-muted">{{ t('websocket.defaultApp.note') }}</p>
    </UCard>
  </TwoColumns>

  <InfoBanner>{{ t('websocket.banner.enabled', { address: `127.0.0.1:${c.SOKETI_PORT}` }) }}</InfoBanner>
</template>

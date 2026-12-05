<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import type { DropdownMenuItem, TableColumn } from '@nuxt/ui'
import { useI18n } from 'vue-i18n'
import { useLocalStorage } from '@vueuse/core'
import PageHeader from '../components/PageHeader.vue'
import MiniStats from '../components/MiniStats.vue'
import PageTabs from '../components/PageTabs.vue'
import TwoColumns from '../components/TwoColumns.vue'
import ResourceTable from '../components/ResourceTable.vue'
import NameCell from '../components/NameCell.vue'
import SideForm from '../components/SideForm.vue'
import InfoBanner from '../components/InfoBanner.vue'
import ConfirmModal from '../components/ConfirmModal.vue'
import S3Objects from '../components/S3Objects.vue'
import {
  S3_DOMAIN, actions, s3Up, serviceEnabled, state, toast, validateBucket,
  type FieldErrors, type S3Bucket, type S3Key,
} from '../composables/useFm'
import { formatMegabytes, formatNumber } from '../i18n'

const { t } = useI18n()

// Garage S3 server: `frankenmanager service enable|disable s3`, `s3 bucket …`, `s3 key …`, `s3 info`.
const s3 = state.s3
const c = state.config
const tab = ref('buckets')
const tabs = computed(() => [
  { label: t('s3.tabs.buckets'), value: 'buckets' }, { label: t('s3.tabs.objects'), value: 'objects' },
  { label: t('s3.tabs.keys'), value: 'keys' }, { label: t('s3.tabs.integration'), value: 'integration' },
])
// Bucket browsed in the Objects tab: none until one is chosen (in the tab, or Browse in the menu of a bucket).
const browsing = ref('')
watch(() => s3.buckets.map((b) => b.name), (names) => { if (!names.includes(browsing.value)) browsing.value = '' })

const enabled = computed(() => serviceEnabled('s3'))
const up = computed(() => s3Up())

const totalSize = computed(() => s3.buckets.reduce((a, b) => a + b.size, 0))
const stats = computed(() => [
  {
    label: t('common.status'),
    value: up.value ? t('s3.stats.online') : enabled.value ? t('s3.stats.stopped') : t('s3.stats.disabled'),
    sub: up.value ? t('s3.stats.onlineSub') : enabled.value ? t('s3.stats.stoppedSub') : 'service enable s3',
  },
  { label: t('s3.tabs.buckets'), value: s3.buckets.length, sub: t('s3.stats.bucketsSub', { size: formatMegabytes(totalSize.value), dir: c.S3_DIR }) },
  // Last: on a phone, the card of the endpoint (the longest value) takes the full width.
  { label: t('s3.stats.endpoint'), value: S3_DOMAIN, sub: t('s3.stats.endpointSub', { port: c.S3_PORT, region: c.S3_REGION }) },
])

const keysOf = (b: string) => s3.keys.filter((k) => k.bucket === b).length
const bucketUrl = (b: string) => `https://${S3_DOMAIN}/${b}`
const copy = (title: string, v: string) => { navigator.clipboard?.writeText(v); toast('info', title, v) }

// ---------- Buckets ----------
const bucketColumns = computed<TableColumn<S3Bucket>[]>(() => [
  { accessorKey: 'name', header: t('s3.columns.bucket') },
  { id: 'visibility', header: t('s3.columns.visibility'), meta: { class: { th: 'w-44 max-md:hidden', td: 'max-md:hidden' } } },
  { id: 'keys', header: t('s3.columns.keys'), meta: { class: { th: 'w-16 max-md:hidden', td: 'max-md:hidden' } } },
  { id: 'actions', header: '', meta: { class: { th: 'w-10', td: 'pr-0' } } },
])
const confirm = reactive({ open: false, kind: 'empty' as 'empty' | 'delete' | 'public', bucket: '' })
const ask = (kind: typeof confirm.kind, bucket: string) => Object.assign(confirm, { open: true, kind, bucket })
const confirmed = computed(() => s3.buckets.find((b) => b.name === confirm.bucket))
const confirmText = computed(() => {
  const count = confirmed.value?.objects ?? 0
  const params = { bucket: confirm.bucket, n: formatNumber(count), keys: keysOf(confirm.bucket) }
  if (confirm.kind === 'public') return {
    eyebrow: t('s3.confirm.public.eyebrow'), title: t('s3.confirm.public.title', params), confirm: t('s3.confirm.public.confirm'),
    description: t('s3.confirm.public.description', params),
    hint: t('s3.confirm.public.hint'),
  }
  if (confirm.kind === 'delete') return {
    eyebrow: t('s3.confirm.destructive'), title: t('s3.confirm.delete.title', params), confirm: t('s3.confirm.delete.confirm'),
    description: count ? t('s3.confirm.delete.description', params, count) : t('s3.confirm.delete.descriptionEmpty', params),
    hint: t('s3.confirm.delete.hint'),
  }
  return {
    eyebrow: t('s3.confirm.destructive'), title: t('s3.confirm.empty.title', params), confirm: t('s3.confirm.empty.confirm'),
    description: t('s3.confirm.empty.description', params, count),
    hint: t('s3.confirm.empty.hint'),
  }
})
function onConfirm() {
  if (confirm.kind === 'public') actions.setBucketPublic(confirm.bucket, true)
  else if (confirm.kind === 'delete') actions.deleteBucket(confirm.bucket)
  else actions.emptyBucket(confirm.bucket)
}

/** The objects of a bucket, in the explorer: from a click on the bucket, or Browse in its menu. */
function browse(b: S3Bucket) {
  browsing.value = b.name
  tab.value = 'objects'
}

function bucketMenu(b: S3Bucket): DropdownMenuItem[][] {
  return [
    [
      { label: t('s3.menu.browse'), icon: 'i-lucide-folder-open', onSelect: () => browse(b) },
      { label: t('s3.menu.copyUrl'), icon: 'i-lucide-copy', onSelect: () => copy(t('s3.copied.url'), bucketUrl(b.name)) },
      b.public
        ? { label: t('s3.menu.makePrivate'), icon: 'i-lucide-lock', onSelect: () => actions.setBucketPublic(b.name, false) }
        : { label: t('s3.menu.makePublic'), icon: 'i-lucide-globe', onSelect: () => ask('public', b.name) },
      { label: t('s3.keyForm.title'), icon: 'i-lucide-key-round', onSelect: () => { tab.value = 'keys'; keyForm.bucket = b.name } },
    ],
    [
      { label: t('s3.menu.empty'), icon: 'i-lucide-eraser', color: 'error', disabled: !b.objects, onSelect: () => ask('empty', b.name) },
      { label: t('common.delete'), icon: 'i-lucide-trash-2', color: 'error', onSelect: () => ask('delete', b.name) },
    ],
  ]
}

const bucketForm = reactive({ name: '', public: false })
const bucketError = ref<string>()
const bucketLive = computed(() => (bucketForm.name ? validateBucket(bucketForm.name) : null))
async function submitBucket() {
  bucketError.value = (await actions.createBucket(bucketForm.name.trim(), bucketForm.public)) ?? undefined
  if (!bucketError.value) Object.assign(bucketForm, { name: '', public: false })
}

// ---------- Access keys ----------
const revealed = ref<string | null>(null)
const keyColumns = computed<TableColumn<S3Key>[]>(() => [
  { accessorKey: 'name', header: t('s3.columns.key') },
  { id: 'perm', header: t('s3.columns.permissions'), meta: { class: { th: 'w-36 max-md:hidden', td: 'max-md:hidden' } } },
  { id: 'actions', header: '', meta: { class: { th: 'w-10', td: 'pr-0' } } },
])
function keyMenu(k: S3Key): DropdownMenuItem[][] {
  return [
    [
      { label: revealed.value === k.id ? t('s3.menu.hideSecret') : t('s3.menu.showSecret'), icon: revealed.value === k.id ? 'i-lucide-eye-off' : 'i-lucide-eye', onSelect: () => { revealed.value = revealed.value === k.id ? null : k.id } },
      { label: t('s3.menu.copyId'), icon: 'i-lucide-copy', onSelect: () => copy(t('s3.copied.id'), k.id) },
      { label: t('s3.menu.copySecret'), icon: 'i-lucide-copy', onSelect: () => copy(t('s3.copied.secret'), k.secret) },
    ],
    [{ label: t('common.delete'), icon: 'i-lucide-trash-2', color: 'error', onSelect: () => actions.deleteS3Key(k.id) }],
  ]
}
const keyForm = reactive({ bucket: s3.buckets[0]?.name ?? '', name: '', readOnly: false })
watch(() => s3.buckets.map((b) => b.name), (names) => { if (!names.includes(keyForm.bucket)) keyForm.bucket = names[0] ?? '' })
const keyErrors = ref<FieldErrors>({})
async function submitKey() {
  keyErrors.value = (await actions.createS3Key(keyForm.bucket, keyForm.name, keyForm.readOnly)) ?? {}
  if (!Object.keys(keyErrors.value).length) keyForm.name = ''
}

// ---------- Integration: the configuration of the most common uses (`frankenmanager s3 info` for Laravel) ----------
const reveal = ref(false)
const mask = (v: string) => (reveal.value ? v : '••••••••')
const envBucket = ref(s3.buckets[0]?.name ?? 'media')
watch(() => s3.buckets.map((b) => b.name), (names) => { if (!names.includes(envBucket.value)) envBucket.value = names[0] ?? 'media' })

/**
 * A use of the S3: where its configuration goes (`file`) and the configuration itself, with the global key (`secret`
 * masks its secret until revealed). `php`: run by the projects of the stack, which resolve the S3 domain and trust the
 * mkcert CA; the others may run outside it (see the note).
 */
interface Integration { id: string; label: string; group: string; file: string; php: boolean; code: (secret: (v: string) => string) => string }
const endpoint = `https://${S3_DOMAIN}`
const INTEGRATIONS = computed<Integration[]>(() => {
  const bucket = envBucket.value
  const key = c.S3_ACCESS_KEY_ID
  const region = c.S3_REGION
  const frameworks = t('s3.integration.groups.frameworks')
  return [
    {
      id: 'laravel', label: 'Laravel', group: frameworks, file: '.env', php: true,
      code: (secret) => [
        'FILESYSTEM_DISK=s3',
        `AWS_ACCESS_KEY_ID=${key}`,
        `AWS_SECRET_ACCESS_KEY=${secret(c.S3_SECRET_ACCESS_KEY)}`,
        `AWS_DEFAULT_REGION=${region}`,
        `AWS_BUCKET=${bucket}`,
        `AWS_ENDPOINT=${endpoint}`,
        '# Storage::url()',
        `AWS_URL=${endpoint}/${bucket}`,
        'AWS_USE_PATH_STYLE_ENDPOINT=true',
      ].join('\n'),
    },
    {
      id: 'symfony', label: 'Symfony', group: frameworks, file: '.env · config/packages/flysystem.yaml · config/services.yaml', php: true,
      code: (secret) => [
        '# composer require league/flysystem-bundle league/flysystem-aws-s3-v3',
        '',
        '# .env',
        `S3_KEY=${key}`,
        `S3_SECRET=${secret(c.S3_SECRET_ACCESS_KEY)}`,
        `S3_REGION=${region}`,
        `S3_BUCKET=${bucket}`,
        `S3_ENDPOINT=${endpoint}`,
        '',
        '# config/packages/flysystem.yaml',
        'flysystem:',
        '    storages:',
        '        default.storage:',
        '            adapter: aws',
        '            options:',
        '                client: app.s3_client',
        "                bucket: '%env(S3_BUCKET)%'",
        '',
        '# config/services.yaml',
        'services:',
        '    app.s3_client:',
        '        class: Aws\\S3\\S3Client',
        '        arguments:',
        "            - version: 'latest'",
        "              region: '%env(S3_REGION)%'",
        "              endpoint: '%env(S3_ENDPOINT)%'",
        '              use_path_style_endpoint: true',
        '              credentials:',
        "                  key: '%env(S3_KEY)%'",
        "                  secret: '%env(S3_SECRET)%'",
      ].join('\n'),
    },
    {
      id: 'php', label: t('s3.integration.php'), group: 'PHP', file: 'storage.php', php: true,
      code: (secret) => [
        '<?php',
        '// composer require aws/aws-sdk-php',
        "require __DIR__ . '/vendor/autoload.php';",
        '',
        'use Aws\\S3\\S3Client;',
        '',
        '$s3 = new S3Client([',
        "    'version' => 'latest',",
        `    'region' => '${region}',`,
        `    'endpoint' => '${endpoint}',`,
        "    'use_path_style_endpoint' => true,",
        "    'credentials' => [",
        `        'key' => '${key}',`,
        `        'secret' => '${secret(c.S3_SECRET_ACCESS_KEY)}',`,
        '    ],',
        ']);',
        '',
        `$s3->putObject(['Bucket' => '${bucket}', 'Key' => 'hello.txt', 'Body' => 'Hello']);`,
      ].join('\n'),
    },
    {
      id: 'node', label: 'Node.js', group: t('s3.integration.groups.other'), file: 'storage.mjs', php: false,
      code: (secret) => [
        '// npm install @aws-sdk/client-s3',
        "import { PutObjectCommand, S3Client } from '@aws-sdk/client-s3'",
        '',
        'const s3 = new S3Client({',
        `  region: '${region}',`,
        `  endpoint: '${endpoint}',`,
        '  forcePathStyle: true,',
        `  credentials: { accessKeyId: '${key}', secretAccessKey: '${secret(c.S3_SECRET_ACCESS_KEY)}' },`,
        '})',
        '',
        `await s3.send(new PutObjectCommand({ Bucket: '${bucket}', Key: 'hello.txt', Body: 'Hello' }))`,
      ].join('\n'),
    },
    {
      id: 'python', label: 'Python', group: t('s3.integration.groups.other'), file: 'storage.py', php: false,
      code: (secret) => [
        '# pip install boto3',
        'import boto3',
        'from botocore.config import Config',
        '',
        's3 = boto3.client(',
        "    's3',",
        `    endpoint_url='${endpoint}',`,
        `    region_name='${region}',`,
        `    aws_access_key_id='${key}',`,
        `    aws_secret_access_key='${secret(c.S3_SECRET_ACCESS_KEY)}',`,
        "    config=Config(s3={'addressing_style': 'path'}),",
        ')',
        '',
        `s3.put_object(Bucket='${bucket}', Key='hello.txt', Body=b'Hello')`,
      ].join('\n'),
    },
    {
      id: 'env', label: t('s3.integration.env'), group: t('s3.integration.groups.other'), file: '.env', php: false,
      code: (secret) => [
        `# ${t('s3.integration.envComment')}`,
        `AWS_ACCESS_KEY_ID=${key}`,
        `AWS_SECRET_ACCESS_KEY=${secret(c.S3_SECRET_ACCESS_KEY)}`,
        `AWS_REGION=${region}`,
        `AWS_ENDPOINT_URL=${endpoint}`,
        `# aws s3 ls s3://${bucket}`,
      ].join('\n'),
    },
  ]
})
/** The use shown, remembered on this device. */
const integrationId = useLocalStorage('fm-s3-integration', 'laravel')
const integration = computed(() => INTEGRATIONS.value.find((i) => i.id === integrationId.value) ?? INTEGRATIONS.value[0]!)
/** The uses, grouped in the selector: frameworks, plain PHP, other languages. */
const integrationItems = computed(() => {
  const groups: { type?: 'label'; label: string; value?: string }[][] = []
  for (const i of INTEGRATIONS.value) {
    let group = groups.find((g) => g[0]?.label === i.group)
    if (!group) groups.push((group = [{ type: 'label', label: i.group }]))
    group.push({ label: i.label, value: i.id })
  }
  return groups
})
function copyIntegration() {
  navigator.clipboard?.writeText(integration.value.code((v) => v))
  toast('info', t('s3.integration.copied'), t('s3.integration.copiedHelp', { file: integration.value.file }))
}
</script>

<template>
  <!-- Turned on and off in Configuration only: the page is hidden while S3 is off (nav.ts). -->
  <PageHeader :title="t('nav.s3')" :subtitle="t('s3.subtitle')" />
  <MiniStats :items="stats" />
  <PageTabs v-model="tab" :items="tabs" />

  <TwoColumns>
    <!-- Buckets -->
    <template v-if="tab === 'buckets'">
      <ResourceTable :title="t('s3.tabs.buckets')" :loading="!state.pageData.s3" storage-key="s3-buckets" :data="s3.buckets" :columns="bucketColumns" search-key="name" :empty="t('s3.empty.buckets')" :row-action="browse">
        <template #name-cell="{ row }">
          <NameCell
            icon="i-lucide-folder" :name="row.original.name"
            :sub="t('s3.bucketSub', { n: formatNumber(row.original.objects), size: formatMegabytes(row.original.size) }, row.original.objects)"
          />
        </template>
        <template #visibility-cell="{ row }">
          <UBadge v-if="row.original.public" :label="t('s3.badges.public')" color="warning" variant="soft" />
          <span v-else class="inline-flex flex-wrap items-center gap-1.5">
            <UBadge :label="t('s3.badges.private')" color="neutral" variant="soft" />
            <span v-if="row.original.publicObjects" class="text-[11px]">{{ t('s3.publicObjects', { n: formatNumber(row.original.publicObjects) }, row.original.publicObjects) }}</span>
          </span>
        </template>
        <template #keys-cell="{ row }">{{ keysOf(row.original.name) }}</template>
        <template #actions-cell="{ row }">
          <UDropdownMenu :items="bucketMenu(row.original)" :content="{ align: 'end' }">
            <UButton color="neutral" variant="ghost" icon="i-lucide-ellipsis" :aria-label="t('common.actions')" />
          </UDropdownMenu>
        </template>
      </ResourceTable>

      <SideForm
        :title="t('s3.bucketForm.title')"
        :description="t('s3.bucketForm.description')"
        :hint="t('s3.bucketForm.hint', { domain: S3_DOMAIN })"
        @submit="submitBucket"
      >
        <UFormField :label="t('s3.bucketForm.name')" :error="bucketError ?? bucketLive ?? undefined" :help="t('s3.bucketForm.nameHelp')">
          <UInput v-model="bucketForm.name" placeholder="media" size="lg" class="w-full" :disabled="!enabled" @update:model-value="bucketError = undefined" />
        </UFormField>
        <USwitch
          v-model="bucketForm.public" :label="t('s3.bucketForm.public')" :disabled="!enabled"
          :description="t('s3.bucketForm.publicHelp')"
        />
        <UButton type="submit" :label="t('s3.bucketForm.submit')" size="lg" block :disabled="!enabled || !bucketForm.name || !!bucketLive" />
      </SideForm>
    </template>

    <!-- Access keys -->
    <template v-else-if="tab === 'keys'">
      <ResourceTable :title="t('s3.keysTitle')" :loading="!state.pageData.s3" storage-key="s3-keys" :data="s3.keys" :columns="keyColumns" search-key="name" :empty="t('s3.empty.keys')">
        <template #name-cell="{ row }">
          <NameCell icon="i-lucide-key-round" :name="row.original.name" :sub="revealed === row.original.id ? `${row.original.id} · ${row.original.secret}` : row.original.id" />
        </template>
        <template #perm-cell="{ row }">
          <UBadge :label="row.original.readOnly ? t('s3.badges.readOnly') : t('s3.badges.readWrite')" :color="row.original.readOnly ? 'neutral' : 'primary'" variant="soft" />
        </template>
        <template #actions-cell="{ row }">
          <UDropdownMenu :items="keyMenu(row.original)" :content="{ align: 'end' }">
            <UButton color="neutral" variant="ghost" icon="i-lucide-ellipsis" :aria-label="t('common.actions')" />
          </UDropdownMenu>
        </template>
      </ResourceTable>

      <SideForm
        :title="t('s3.keyForm.title')"
        :description="t('s3.keyForm.description')"
        :hint="t('s3.keyForm.hint')"
        @submit="submitKey"
      >
        <UFormField :label="t('s3.keyForm.bucket')" :error="keyErrors.bucket">
          <USelect v-model="keyForm.bucket" :items="s3.buckets.map((b) => b.name)" size="lg" class="w-full" :disabled="!enabled || !s3.buckets.length" />
        </UFormField>
        <UFormField :label="t('common.name')" :error="keyErrors.name" :help="t('s3.keyForm.nameHelp', { path: `${keyForm.bucket || '<bucket>'}/${keyForm.name || 'app'}` })">
          <UInput v-model="keyForm.name" placeholder="app" size="lg" class="w-full" :disabled="!enabled" />
        </UFormField>
        <USwitch v-model="keyForm.readOnly" :label="t('s3.badges.readOnly')" :description="t('s3.keyForm.readOnlyHelp')" :disabled="!enabled" />
        <UButton type="submit" :label="t('s3.keyForm.submit')" size="lg" block :disabled="!enabled || !keyForm.bucket" />
      </SideForm>
    </template>

    <!-- Objects -->
    <S3Objects v-else-if="tab === 'objects'" v-model:bucket="browsing" />

    <!-- Integration -->
    <template v-else>
      <UCard :ui="{ body: 'p-5 sm:p-5' }">
        <div class="flex flex-wrap items-center gap-3">
          <div class="min-w-0">
            <h2 class="text-[15px] font-semibold text-highlighted">{{ t('s3.integration.title') }}</h2>
            <p class="mt-1 text-[11px] text-muted">{{ t('s3.integration.subtitle') }}</p>
          </div>
          <div class="ml-auto flex flex-wrap items-center gap-2">
            <USelect v-model="integrationId" :items="integrationItems" size="sm" class="w-40" :aria-label="t('s3.integration.use')" />
            <USelect v-model="envBucket" :items="s3.buckets.map((b) => b.name)" size="sm" class="w-32" :aria-label="t('s3.keyForm.bucket')" />
            <UButton color="neutral" variant="outline" icon="i-lucide-copy" :label="t('common.copy')" size="sm" @click="copyIntegration" />
          </div>
        </div>
        <p class="mt-3.5 truncate font-mono text-[10px] text-dimmed">{{ integration.file }}</p>
        <pre class="mt-1.5 max-h-[420px] overflow-auto rounded-lg bg-sage-950 p-4 font-mono text-xs leading-[19px] text-sage-200">{{ integration.code(mask) }}</pre>
        <i18n-t v-if="integration.php" keypath="s3.integration.notePhp" tag="p" scope="global" class="mt-3 text-[11px] leading-4 text-muted">
          <template #domain>{{ S3_DOMAIN }}</template>
          <template #method><code class="font-mono">temporaryUrl()</code></template>
        </i18n-t>
        <i18n-t v-else keypath="s3.integration.noteOther" tag="p" scope="global" class="mt-3 text-[11px] leading-4 text-muted">
          <template #domain>{{ S3_DOMAIN }}</template>
          <template #node><code class="font-mono">NODE_EXTRA_CA_CERTS</code></template>
          <template #python><code class="font-mono">AWS_CA_BUNDLE</code></template>
          <template #plain><code class="font-mono">http://127.0.0.1:{{ c.S3_PORT }}</code></template>
        </i18n-t>
      </UCard>

      <UCard :ui="{ body: 'p-5 sm:p-5' }">
        <div class="flex items-center gap-3">
          <h2 class="text-base font-semibold text-highlighted">{{ t('s3.globalKey.title') }}</h2>
          <UButton
            color="neutral" variant="ghost" size="sm" class="ml-auto" :icon="reveal ? 'i-lucide-eye-off' : 'i-lucide-eye'"
            :label="reveal ? t('common.hide') : t('common.show')" :aria-pressed="reveal" @click="reveal = !reveal"
          />
        </div>
        <p class="mt-1.5 text-[11px] text-muted">{{ t('s3.globalKey.subtitle') }}</p>
        <dl class="mt-5 flex flex-col gap-3 text-xs">
          <div><dt class="text-muted">Access key ID</dt><dd class="mt-0.5 truncate font-mono text-highlighted">{{ c.S3_ACCESS_KEY_ID }}</dd></div>
          <div><dt class="text-muted">Secret access key</dt><dd class="mt-0.5 truncate font-mono text-highlighted">{{ mask(c.S3_SECRET_ACCESS_KEY) }}</dd></div>
          <div><dt class="text-muted">{{ t('s3.globalKey.region') }}</dt><dd class="mt-0.5 font-mono text-highlighted">{{ c.S3_REGION }}</dd></div>
          <div><dt class="text-muted">{{ t('s3.globalKey.production') }}</dt><dd class="mt-0.5 font-mono text-highlighted">http://127.0.0.1:{{ c.S3_PORT }}</dd></div>
        </dl>
        <UButton color="neutral" variant="outline" :label="t('s3.globalKey.edit')" to="/configuration" block class="mt-5" />
        <i18n-t keypath="s3.globalKey.note" tag="p" scope="global" class="mt-3 text-[10px] leading-[15px] text-muted">
          <template #aws><code class="font-mono">s3 aws</code></template>
          <template #garage><code class="font-mono">s3 garage</code></template>
        </i18n-t>
      </UCard>
    </template>
  </TwoColumns>

  <InfoBanner>{{ t('s3.banner.enabled') }}</InfoBanner>

  <ConfirmModal
    v-model:open="confirm.open"
    :eyebrow="confirmText.eyebrow"
    :title="confirmText.title"
    :description="confirmText.description"
    :type-to-confirm="confirm.kind === 'public' ? undefined : confirm.bucket.toUpperCase()"
    :hint="confirmText.hint"
    :confirm="confirmText.confirm"
    @confirm="onConfirm"
  />
</template>

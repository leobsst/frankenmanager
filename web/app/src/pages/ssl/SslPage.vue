<script setup lang="ts">
import { computed, ref } from 'vue'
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
import CertificateModal from '../../components/ssl/CertificateModal.vue'
import { actions, active, state, type Domain } from '../../composables/useFm'
import { localeTag } from '../../i18n'
import { useI18n } from 'vue-i18n'

const { t } = useI18n()

const tab = ref('certs')
const tabs = computed(() => [{ label: t('ssl.tabs.certs'), value: 'certs' }, { label: t('ssl.tabs.ca'), value: 'ca' }])
// Domain to regenerate: none until one is chosen.
const domain = ref('')
const method = ref('force')
const port = ref(String(state.ssl.caPort))

const regenerating = computed(() => state.ssl.regenerating)
const domains = computed(() => active.value.map((d) => d.name))
const stats = computed(() => [
  { label: t('ssl.stats.trusted'), value: `${active.value.length} / ${active.value.length}`, sub: t('ssl.stats.authority') },
  { label: t('ssl.stats.expiry'), value: t('ssl.stats.overOneYear'), sub: t('ssl.stats.noRenewal') },
  {
    label: t('ssl.stats.caSharing'), value: state.ssl.caShared ? t('ssl.stats.active') : t('ssl.stats.inactive'),
    sub: state.ssl.caShared ? state.ssl.caUrl || t('ssl.stats.port', { port: state.ssl.caPort }) : t('ssl.stats.offByDefault'),
  },
])
const share = (on: boolean) => actions.setCaShared(on, Number(port.value) || 9080)

// A host served with a certificate of one's own shows what that certificate is; the others have a mkcert one.
const own = (name: string) => state.ssl.own[name]
const issuerOf = (name: string) => (own(name) ? t('ssl.own.issuer', { issuer: own(name)!.issuer || t('ssl.own.unknown') }) : t('ssl.table.issuer'))
const validityOf = (name: string) => {
  const cert = own(name)
  if (!cert) return t('ssl.table.validity')
  if (!cert.expires) return t('ssl.own.unknown')
  return t('ssl.own.until', { date: new Date(cert.expires).toLocaleDateString(localeTag.value, { dateStyle: 'medium' }) })
}
// Host whose certificate is being provided: the dialog opens on it.
const providing = ref('')
const providingOpen = ref(false)
function provide(name: string) {
  providing.value = name
  providingOpen.value = true
}
/** Row menu: a certificate given by its files is read again, an uploaded one is only replaced. */
const rowActions = (name: string) => {
  const cert = own(name)
  const busy = !!regenerating.value
  if (!cert) {
    return [
      { label: t('ssl.table.regenerate'), icon: 'i-lucide-rotate-cw', disabled: busy, onSelect: () => actions.regenerateCert(name) },
      { label: t('ssl.own.provide'), icon: 'i-lucide-file-up', disabled: busy, onSelect: () => provide(name) },
    ]
  }
  return [
    ...(cert.path ? [{ label: t('ssl.own.reread'), icon: 'i-lucide-rotate-cw', disabled: busy, onSelect: () => actions.regenerateCert(name) }] : []),
    { label: t('ssl.own.replace'), icon: 'i-lucide-file-up', disabled: busy, onSelect: () => provide(name) },
    { label: t('ssl.own.reset'), icon: 'i-lucide-undo-2', disabled: busy, onSelect: () => actions.resetCertificate(name) },
  ]
}

const columns = computed<TableColumn<Domain>[]>(() => [
  { accessorKey: 'name', header: t('ssl.columns.domain') },
  { id: 'validity', header: t('ssl.columns.validity'), meta: { class: { th: 'w-36 max-md:hidden', td: 'max-md:hidden' } } },
  { id: 'state', header: t('common.status'), meta: { class: { th: 'w-28' } } },
  { id: 'actions', header: '', meta: { class: { th: 'w-10', td: 'pr-0' } } },
])
</script>

<template>
  <PageHeader :title="t('nav.ssl')" :subtitle="t('ssl.subtitle')">
    <UButton icon="i-lucide-rotate-cw" :label="t('ssl.regenerateAll')" size="lg" :loading="regenerating === 'all'" :disabled="!!regenerating" @click="actions.regenerateCert('all')" />
  </PageHeader>
  <MiniStats :items="stats" />
  <PageTabs v-model="tab" :items="tabs" />

  <TwoColumns>
    <ResourceTable v-if="tab === 'certs'" storage-key="ssl-certs" :title="t('ssl.table.title')" :data="active" :columns="columns" search-key="name">
      <template #name-cell="{ row }"><NameCell icon="i-lucide-globe" :name="row.original.name" :sub="issuerOf(row.original.name)" /></template>
      <template #validity-cell="{ row }">{{ validityOf(row.original.name) }}</template>
      <template #state-cell="{ row }">
        <StateBadge :value="regenerating === row.original.name || regenerating === 'all' ? 'restarting' : 'online'" :ok="own(row.original.name) ? t('ssl.own.badge') : t('ssl.table.trusted')" />
      </template>
      <template #actions-cell="{ row }">
        <UDropdownMenu :items="rowActions(row.original.name)" :content="{ align: 'end' }">
          <UButton color="neutral" variant="ghost" icon="i-lucide-ellipsis" :aria-label="t('common.actions')" />
        </UDropdownMenu>
      </template>
    </ResourceTable>
    <UCard v-else :ui="{ body: 'flex flex-col gap-3 text-xs text-muted' }">
      <h2 class="fm-card-title">{{ t('ssl.tabs.ca') }}</h2>
      <p>{{ t('ssl.ca.issuer', { name: 'mkcert development CA' }) }}</p>
      <p>{{ t('ssl.ca.installed') }}</p>
      <i18n-t keypath="ssl.ca.fingerprint" tag="p" scope="global">
        <template #value><span class="font-mono">3F:9A:…:C2:71</span></template>
      </i18n-t>
      <USwitch :model-value="state.ssl.caShared" :label="t('ssl.share')" @update:model-value="share" />
    </UCard>

    <SideForm
      :title="t('ssl.form.title')"
      :description="t('ssl.form.description')"
      :hint="t('ssl.form.hint')"
      @submit="actions.regenerateCert(domain)"
    >
      <UFormField :label="t('ssl.form.domain')"><USelect v-model="domain" :items="domains" :placeholder="t('ssl.form.chooseDomain')" size="lg" class="w-full" /></UFormField>
      <UFormField :label="t('ssl.form.authority')"><USelect model-value="mkcert" :items="[{ label: t('ssl.form.mkcert'), value: 'mkcert' }]" size="lg" class="w-full" disabled /></UFormField>
      <UFormField :label="t('ssl.form.method')">
        <USelect v-model="method" size="lg" class="w-full" :items="[{ label: t('ssl.form.force'), value: 'force' }, { label: t('ssl.form.expired'), value: 'expired' }]" />
      </UFormField>
      <UFormField :label="t('ssl.form.port')"><UInput v-model="port" inputmode="numeric" size="lg" class="w-full" /></UFormField>
      <USwitch :model-value="state.ssl.caShared" :label="t('ssl.share')" @update:model-value="share" />
      <UButton type="submit" :label="t('ssl.form.submit')" size="lg" block :loading="!!regenerating && regenerating !== 'all'" :disabled="!!regenerating || !domain" />
    </SideForm>
  </TwoColumns>

  <CertificateModal v-model:open="providingOpen" :host="providing" />

  <InfoBanner v-if="state.ssl.caShared" tone="warning">
    {{ state.ssl.caUrl ? t('ssl.banner.sharedUrl', { url: state.ssl.caUrl }) : t('ssl.banner.sharedPort', { port: state.ssl.caPort }) }}
  </InfoBanner>
  <InfoBanner v-else>{{ t('ssl.banner.notShared') }}</InfoBanner>
</template>

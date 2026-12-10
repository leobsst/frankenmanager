<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { actions, bucketPolicy, toast } from '../../composables/useFm'
import { ARN_PREFIX, POLICY_ACTIONS, fromRules, presetRule, toRules, type PolicyRules } from '../../composables/s3policy'

// Bucket policy editor: the JSON of AWS as text, or as a list of rules for the ones who don't write it by hand.
// `GET|PUT /api/v1/s3/buckets/{bucket}/policy`; an empty policy deletes it.
const props = defineProps<{ bucket: string }>()
const open = defineModel<boolean>('open', { default: false })
const { t } = useI18n()

const mode = ref<'list' | 'json'>('list')
const modes = computed(() => [{ label: t('s3Policy.modeList'), value: 'list', icon: 'i-lucide-list' }, { label: t('s3Policy.modeJson'), value: 'json', icon: 'i-lucide-braces' }])
const saved = ref('')
const text = ref('')
const doc = ref<PolicyRules>({ version: '2012-10-17', id: '', rules: [] })
const loading = ref(false)
const saving = ref(false)
const error = ref<string | null>(null)
const confirmDelete = ref(false)

watch(open, async (o) => {
  if (!o) return
  Object.assign(doc.value, { version: '2012-10-17', id: '', rules: [] })
  text.value = saved.value = ''
  error.value = null
  confirmDelete.value = false
  loading.value = true
  try { saved.value = await bucketPolicy(props.bucket) } catch (e) { toast('error', t('s3Policy.readFailed'), e instanceof Error ? e.message : String(e)) }
  loading.value = false
  text.value = saved.value
  // The list when it can show the policy, the text otherwise.
  const rules = toRules(saved.value)
  if (rules) doc.value = rules
  mode.value = rules ? 'list' : 'json'
})

/** The policy as it would be saved, from the open editor. */
const current = computed(() => (mode.value === 'list' ? fromRules(doc.value) : text.value))
const dirty = computed(() => current.value.trim() !== saved.value.trim())

function setMode(next: string | number) {
  if (next === mode.value) return
  error.value = null
  if (next === 'json') {
    text.value = fromRules(doc.value)
    mode.value = 'json'
    return
  }
  const rules = toRules(text.value)
  if (!rules) { error.value = t('s3Policy.notAList'); return }
  doc.value = rules
  mode.value = 'list'
}

function addRule(kind: 'blank' | 'publicFolder' | 'listing' | 'denyFolder') {
  doc.value.rules.push(kind === 'blank'
    ? { sid: '', effect: 'Allow', actions: ['s3:GetObject'], resources: [`${props.bucket}/*`] }
    : presetRule(kind, props.bucket))
}
const presets = computed(() => [[
  { label: t('s3Policy.presetPublicFolder'), icon: 'i-lucide-globe', onSelect: () => addRule('publicFolder') },
  { label: t('s3Policy.presetListing'), icon: 'i-lucide-list-tree', onSelect: () => addRule('listing') },
  { label: t('s3Policy.presetDenyFolder'), icon: 'i-lucide-shield-ban', onSelect: () => addRule('denyFolder') },
]])
const effects = [{ label: 'Allow', value: 'Allow' }, { label: 'Deny', value: 'Deny' }]

/** A rule the daemon would refuse at once: no action, or no resource. */
const incomplete = computed(() => mode.value === 'list' && doc.value.rules.some((r) => !r.actions.length || !r.resources.length))

function format() {
  try { text.value = JSON.stringify(JSON.parse(text.value), null, 2); error.value = null } catch (e) { error.value = e instanceof Error ? e.message : String(e) }
}

async function save(policy = current.value) {
  saving.value = true
  error.value = await actions.setBucketPolicy(props.bucket, policy)
  saving.value = false
  if (!error.value) open.value = false
}
function remove() {
  if (!confirmDelete.value) { confirmDelete.value = true; return }
  void save('')
}
</script>

<template>
  <USlideover
    v-model:open="open" side="right" :title="t('s3Policy.title', { bucket })" :description="t('s3Policy.description')"
    :ui="{ content: 'w-full sm:max-w-190', body: 'flex flex-col gap-4 sm:p-5', footer: 'flex-wrap gap-2' }"
  >
    <template #body>
      <div class="flex shrink-0 flex-wrap items-center gap-2">
        <UTabs :model-value="mode" :items="modes" :content="false" size="sm" @update:model-value="setMode" />
        <UBadge v-if="dirty" :label="t('s3Policy.unsaved')" color="warning" variant="soft" />
        <UBadge v-else-if="saved" :label="t('s3Policy.active')" variant="soft" />
        <UBadge v-else :label="t('s3Policy.none')" color="neutral" variant="soft" />
      </div>

      <UAlert v-if="error" class="shrink-0" color="error" variant="soft" icon="i-lucide-circle-alert" :description="error" />

      <div v-if="loading" class="flex flex-col gap-3">
        <USkeleton class="h-24 w-full" />
        <USkeleton class="h-24 w-full" />
      </div>

      <!-- List: one card per statement. -->
      <template v-else-if="mode === 'list'">
        <p v-if="!doc.rules.length" class="rounded-lg border border-dashed border-default p-6 text-center fm-hint">{{ t('s3Policy.empty') }}</p>
        <UCard v-for="(rule, i) in doc.rules" :key="i" :ui="{ body: 'flex flex-col gap-3 sm:p-4' }">
          <div class="flex items-center gap-2">
            <USelect v-model="rule.effect" :items="effects" size="sm" class="w-24" :aria-label="t('s3Policy.effect')" />
            <UInput v-model="rule.sid" size="sm" class="min-w-0 flex-1" :placeholder="t('s3Policy.sidPlaceholder')" :aria-label="t('s3Policy.sid')" />
            <UButton color="error" variant="ghost" size="sm" icon="i-lucide-trash-2" :aria-label="t('s3Policy.removeRule')" @click="doc.rules.splice(i, 1)" />
          </div>
          <UFormField :label="t('s3Policy.actions')" :help="t('s3Policy.actionsHelp', { actions: POLICY_ACTIONS.join(', ') })" :error="rule.actions.length ? undefined : t('s3Policy.required')">
            <UInputTags v-model="rule.actions" size="sm" class="w-full font-mono" :placeholder="POLICY_ACTIONS[0]" />
          </UFormField>
          <UFormField :label="t('s3Policy.resources')" :help="t('s3Policy.resourcesHelp', { prefix: ARN_PREFIX, bucket })" :error="rule.resources.length ? undefined : t('s3Policy.required')">
            <UInputTags v-model="rule.resources" size="sm" class="w-full font-mono" :placeholder="`${bucket}/*`" />
          </UFormField>
        </UCard>
        <div class="flex flex-wrap gap-2">
          <UButton color="neutral" variant="outline" icon="i-lucide-plus" :label="t('s3Policy.addRule')" @click="addRule('blank')" />
          <UDropdownMenu :items="presets">
            <UButton color="neutral" variant="ghost" icon="i-lucide-sparkles" trailing-icon="i-lucide-chevron-down" :label="t('s3Policy.presets')" />
          </UDropdownMenu>
        </div>
      </template>

      <!-- Text: the JSON of AWS, as written. -->
      <div v-else class="relative min-h-105 flex-1 overflow-hidden rounded-lg bg-sage-950 ring-1 ring-default">
        <textarea
          v-model="text" spellcheck="false" autocapitalize="off" autocomplete="off" wrap="off" :aria-label="t('s3Policy.modeJson')"
          :placeholder="fromRules({ version: '2012-10-17', id: '', rules: [presetRule('publicFolder', bucket)] })"
          class="absolute inset-0 size-full resize-none bg-transparent p-4 font-mono text-xs leading-4.75 text-sage-200 outline-none placeholder:text-sage-200/30"
          @input="error = null" @keydown.meta.s.prevent="save()" @keydown.ctrl.s.prevent="save()"
        />
      </div>

      <p class="shrink-0 fm-hint">{{ t('s3Policy.help') }}</p>
    </template>

    <template #footer="{ close }">
      <UButton
        v-if="saved" :color="confirmDelete ? 'error' : 'neutral'" variant="ghost" icon="i-lucide-trash-2"
        :label="confirmDelete ? t('s3Policy.confirmDelete') : t('s3Policy.delete')" :loading="saving && confirmDelete" @click="remove"
      />
      <UButton v-if="mode === 'json'" color="neutral" variant="ghost" icon="i-lucide-wand-sparkles" :label="t('s3Policy.format')" :disabled="!text.trim()" @click="format" />
      <code class="hidden truncate font-mono text-[10px] text-dimmed lg:block">$ frankenmanager s3 bucket policy set {{ bucket }} policy.json</code>
      <div class="ml-auto flex flex-wrap justify-end gap-2 max-sm:w-full">
        <UButton color="neutral" variant="outline" :label="t('common.cancel')" @click="close" />
        <UButton icon="i-lucide-save" :label="t('s3Policy.save')" class="max-sm:w-full max-sm:justify-center" :loading="saving" :disabled="!dirty || incomplete" @click="save()" />
      </div>
    </template>
  </USlideover>
</template>

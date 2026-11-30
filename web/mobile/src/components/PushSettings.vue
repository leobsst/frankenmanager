<script setup lang="ts">
import { ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { toast } from '@app/composables/useFm'
import { push, setPush } from '../lib/push'

// Settings card of the mobile app: the update notifications (src/lib/push.ts). Applied right away, like the lock.
const { t } = useI18n()
const busy = ref(false)

async function toggle(on: boolean) {
  busy.value = true
  try {
    if (await setPush(on)) toast('success', on ? t('mobile.push.enabled') : t('mobile.push.disabled'))
    else if (on && push.blocked) toast('warning', t('mobile.push.blocked'))
  } catch (e) {
    toast('error', t('mobile.push.error'), e instanceof Error ? e.message : String(e))
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <UCard v-if="push.available" :ui="{ body: 'p-5 sm:p-5' }">
    <h2 class="text-[17px] font-semibold text-highlighted">{{ t('mobile.push.settingsTitle') }}</h2>
    <div class="mt-5 flex items-center gap-4">
      <div class="flex-1">
        <p class="text-xs font-medium text-highlighted">{{ t('mobile.push.toggle') }}</p>
        <p class="mt-1 text-[11px] text-muted">{{ t('mobile.push.toggleHelp') }}</p>
      </div>
      <USwitch
        :model-value="push.enabled" :disabled="busy" :loading="busy" :aria-label="t('mobile.push.toggle')"
        @update:model-value="toggle"
      />
    </div>
    <p v-if="push.blocked" class="mt-3.5 flex gap-1.5 text-[11px] text-muted">
      <UIcon name="i-lucide-info" class="mt-px size-3.5 shrink-0" />
      <span>{{ t('mobile.push.blocked') }}</span>
    </p>
    <p class="mt-4 text-[10px] text-muted">{{ t('mobile.push.privacy') }}</p>
  </UCard>
</template>

<script setup lang="ts">
import { ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { push, togglePush } from '../../push'

// Settings card of the installed dashboard: the update notifications (src/push.ts), like the mobile app's.
const { t } = useI18n()
const busy = ref(false)

async function toggle(on: boolean) {
  busy.value = true
  try {
    await togglePush(on)
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <UCard v-if="push.available">
    <h2 class="fm-section-title">{{ t('app.push.settingsTitle') }}</h2>
    <div class="mt-5 flex items-center gap-4">
      <div class="flex-1">
        <p class="fm-label">{{ t('app.push.toggle') }}</p>
        <p class="mt-1 fm-hint">{{ t('app.push.toggleHelp') }}</p>
      </div>
      <USwitch
        :model-value="push.enabled" :disabled="busy" :loading="busy" :aria-label="t('app.push.toggle')"
        @update:model-value="toggle"
      />
    </div>
    <p v-if="push.blocked" class="mt-3.5 flex gap-1.5 fm-hint">
      <UIcon name="i-lucide-info" class="mt-px size-3.5 shrink-0" />
      <span>{{ t('app.push.blocked') }}</span>
    </p>
    <p class="mt-4 text-[10px] text-muted">{{ t('app.push.privacy') }}</p>
  </UCard>
</template>

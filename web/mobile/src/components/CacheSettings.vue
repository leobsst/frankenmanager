<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { Capacitor } from '@capacitor/core'
import { toast } from '@app/composables/useFm'
import { formatNumber } from '@app/i18n'
import { cacheSize, clearCache } from '../lib/share'

// Settings card of the mobile app: the cache. The logs exports and S3 downloads are files handed to the share sheet,
// deleted on their own (at launch, and ten minutes after being shared); the web view keeps its own HTTP cache. Both
// can be emptied here, the instances, their sessions and the preferences staying.
const { t } = useI18n()
const native = Capacitor.isNativePlatform()
const bytes = ref<number | null>(null)
const busy = ref(false)

/** Size in KB, MB or GB, in the interface language. */
function human(n: number) {
  const units = ['KB', 'MB', 'GB']
  let value = n / 1024
  let unit = 0
  while (value >= 1024 && unit < units.length - 1) { value /= 1024; unit++ }
  return `${formatNumber(Math.round(value * 10) / 10)} ${units[unit]}`
}

async function measure() {
  bytes.value = await cacheSize().catch(() => null)
}

async function clear() {
  busy.value = true
  try {
    await clearCache()
    toast('success', t('mobile.cache.cleared'))
  } catch (e) {
    toast('error', t('mobile.cache.error'), e instanceof Error ? e.message : String(e))
  } finally {
    busy.value = false
    void measure()
  }
}

onMounted(() => { if (native) void measure() })
</script>

<template>
  <UCard v-if="native" :ui="{ body: 'p-5 sm:p-5' }">
    <h2 class="text-[17px] font-semibold text-highlighted">{{ t('mobile.cache.title') }}</h2>
    <div class="mt-5 flex items-center gap-4">
      <div class="min-w-0 flex-1">
        <p class="text-xs font-medium text-highlighted">
          {{ t('mobile.cache.size') }}
          <USkeleton v-if="bytes === null" as="span" class="ms-1 inline-block h-3 w-12 align-middle" />
          <span v-else class="ms-1 tabular-nums text-muted">{{ human(bytes) }}</span>
        </p>
        <p class="mt-1 text-[11px] text-muted">{{ t('mobile.cache.help') }}</p>
      </div>
      <UButton
        icon="i-lucide-trash-2" color="neutral" variant="outline" :label="t('mobile.cache.clear')"
        :loading="busy" :disabled="busy" @click="clear"
      />
    </div>
  </UCard>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { formatBytes, formatNumber } from '../../i18n'

// Description of the toast of a download (useFm: downloadFile): what is received, of how much, for how long.
const props = defineProps<{ name: string; received: number; total: number; elapsed: number }>()
const { t } = useI18n()

const percent = computed(() => (props.total ? Math.min(100, Math.floor((props.received / props.total) * 100)) : null))
/** m:ss */
const elapsed = computed(() => {
  const s = Math.floor(props.elapsed / 1000)
  return `${Math.floor(s / 60)}:${String(s % 60).padStart(2, '0')}`
})
</script>

<template>
  <span class="flex flex-col gap-1.5">
    <span class="truncate">{{ name }}</span>
    <span class="tabular-nums">
      <template v-if="percent !== null">{{ t('s3Objects.downloadProgress', { received: formatBytes(received), total: formatBytes(total), percent: formatNumber(percent) }) }}</template>
      <template v-else>{{ t('s3Objects.downloadReceived', { received: formatBytes(received) }) }}</template>
      · {{ elapsed }}
    </span>
    <!--
      Its own bar, filled by its width: UProgress moves its fill with a transform, clipped by overflow, which WebKit
      did not clip while the toast slid in (the fill showed out of the bar up to the edge of the toast). Without a known
      size, a third of the bar slides back and forth.
    -->
    <span class="relative block h-1 w-full overflow-hidden rounded-full bg-accented" aria-hidden="true">
      <span v-if="percent !== null || !received" class="block h-full rounded-full bg-primary transition-[width] duration-300" :style="{ width: `${percent ?? 0}%` }" />
      <span v-else class="fm-download-indeterminate absolute inset-y-0 block w-1/3 rounded-full bg-primary" />
    </span>
  </span>
</template>

<style>
@keyframes fm-download-slide {
  from { left: -33%; }
  to { left: 100%; }
}
.fm-download-indeterminate { animation: fm-download-slide 1.2s ease-in-out infinite; }
</style>

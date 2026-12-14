<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import type { CronRun } from '../../composables/useFm'

/** Status of a run of a scheduled task. */
defineProps<{ status: CronRun['status'] }>()
const { t } = useI18n()
const COLORS: Record<CronRun['status'], 'primary' | 'warning' | 'error' | 'neutral'> = {
  running: 'warning', succeeded: 'primary', failed: 'error', timeout: 'error', stopped: 'neutral', interrupted: 'neutral',
}
</script>

<template>
  <UBadge
    :color="COLORS[status]" variant="soft" size="md" class="min-w-14.25 justify-center"
    :class="{ 'animate-pulse motion-reduce:animate-none': status === 'running' }" :label="t(`cron.statuses.${status}`)"
  />
</template>

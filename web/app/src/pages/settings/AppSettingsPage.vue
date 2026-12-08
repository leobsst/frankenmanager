<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import SettingsPage from './SettingsPage.vue'
import { INSTANCES_PATH } from '../../lib/instances'

// The settings of the device (Settings page of the dashboard), opened from the instance list: they belong to the
// device, not to an instance, so no instance is opened. The way back is the list.
const { t } = useI18n()
</script>

<template>
  <div class="fixed inset-0 overflow-y-auto pt-safe">
    <div
      class="mx-auto w-full max-w-7xl px-gutter [--gutter:1.25rem] md:[--gutter:1.5rem] xl:[--gutter:2rem]
        pb-[calc(var(--native-tabbar-height,0px)+var(--sab,0px)+1.5rem)]"
    >
      <header class="flex items-center pt-3 pb-1">
        <UButton
          :to="INSTANCES_PATH" icon="i-lucide-chevron-left" :label="t('mobile.instances.title')" color="neutral" variant="ghost"
          size="lg" class="-ms-2.5"
        />
      </header>
      <SettingsPage />
    </div>
  </div>
</template>

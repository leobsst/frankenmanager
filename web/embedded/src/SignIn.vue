<script setup lang="ts">
import { shell } from '@app/lib/shell'
import BrandIcon from '@app/components/BrandIcon.vue'
import PasswordInput from '@app/components/PasswordInput.vue'
import { ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { INSTANCES_PATH } from '@app/lib/instances'
import { session, signIn } from './session'
import { installed } from './pwa'

const { t } = useI18n()

// Dashboard password: remote access opened in a browser, or DASHBOARD_LOCAL_AUTH on this machine.
const password = ref('')
const error = ref('')
const busy = ref(false)

async function submit() {
  busy.value = true
  error.value = (await signIn(password.value)) ?? ''
  busy.value = false
  if (error.value) password.value = ''
}
</script>

<template>
  <div class="grid min-h-dvh place-items-center bg-muted p-6">
    <UCard class="w-full max-w-sm" :ui="{ body: 'p-6 sm:p-6' }">
      <form class="flex flex-col gap-5" @submit.prevent="submit">
        <div class="flex items-center gap-3">
          <img v-if="shell.logo" :src="shell.logo" alt="" class="size-9 rounded-lg">
          <span v-else class="grid size-9 place-items-center rounded-lg bg-primary text-inverted"><UIcon name="i-lucide-square-terminal" class="size-5" /></span>
          <div>
            <h1 class="text-base font-semibold text-highlighted">frankenmanager</h1>
            <p class="text-xs text-muted">{{ session.mode === 'local' ? t('signIn.localHint', { env: 'DASHBOARD_LOCAL_AUTH' }) : t('signIn.remoteAccess') }}</p>
          </div>
        </div>
        <UFormField :label="t('signIn.password')" :error="error || undefined">
          <PasswordInput v-model="password" autocomplete="current-password" autofocus size="lg" class="w-full" @update:model-value="error = ''" />
        </UFormField>
        <UButton type="submit" :label="t('common.signIn')" size="lg" block :loading="busy" :disabled="!password" />
        <!-- The other instances (installed dashboard) do not need this machine's password. -->
        <UButton v-if="installed" :label="t('sidebar.switchInstance')" color="neutral" variant="ghost" size="lg" block :to="INSTANCES_PATH">
          <template #leading><BrandIcon name="servers" class="size-5" /></template>
        </UButton>
      </form>
    </UCard>
  </div>
</template>

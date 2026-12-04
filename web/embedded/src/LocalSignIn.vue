<script setup lang="ts">
import { shell } from '@app/lib/shell'
import BrandIcon from '@app/components/BrandIcon.vue'
import PasswordInput from '@app/components/PasswordInput.vue'
import { onBeforeUnmount, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { INSTANCES_PATH } from '@app/lib/instances'
import { session, signIn, signInByApproval } from './session'
import { installed } from './pwa'

const { t } = useI18n()

// This machine without a session (first visit, browser data cleared): a click in a dialog of this machine, the
// dashboard password, or `frankenmanager dashboard`, as the daemon allows.

const code = ref('')
const waiting = ref(false)
const approvalError = ref('')
let abort: AbortController | null = null

async function ask() {
  abort = new AbortController()
  approvalError.value = ''
  waiting.value = true
  approvalError.value = (await signInByApproval((c) => (code.value = c), abort.signal)) ?? ''
  waiting.value = false
  code.value = ''
}
// Signed in another way (password) while the dialog waits: stop waiting for it.
onBeforeUnmount(() => abort?.abort())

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
      <div class="flex flex-col gap-5">
        <div class="flex items-center gap-3">
          <img v-if="shell.logo" :src="shell.logo" alt="" class="size-9 rounded-lg">
          <span v-else class="grid size-9 place-items-center rounded-lg bg-primary text-inverted"><UIcon name="i-lucide-square-terminal" class="size-5" /></span>
          <div>
            <h1 class="text-base font-semibold text-highlighted">frankenmanager</h1>
            <p class="text-xs text-muted">{{ t('app.launch.title') }}</p>
          </div>
        </div>

        <template v-if="session.approval">
          <!-- The code is shown in the dialog too: the user allows the request of this page, not another one. -->
          <div v-if="code" class="space-y-3 text-center" role="status">
            <p class="text-sm text-muted">{{ t('app.launch.approval.waiting') }}</p>
            <p class="font-mono text-4xl font-semibold tracking-[0.3em] text-highlighted">{{ code }}</p>
            <UIcon name="i-lucide-loader-circle" class="size-5 animate-spin text-muted" :aria-label="t('common.loading')" />
          </div>
          <template v-else>
            <p class="text-sm text-muted">{{ t('app.launch.approval.help') }}</p>
            <UButton icon="i-lucide-shield-check" :label="t('app.launch.approval.ask')" size="lg" block :loading="waiting" @click="ask" />
          </template>
          <UAlert v-if="approvalError" color="error" variant="soft" :description="approvalError" />
        </template>

        <form v-if="session.passwordSet" class="flex flex-col gap-4" @submit.prevent="submit">
          <USeparator v-if="session.approval" :label="t('app.launch.or')" />
          <UFormField :label="t('signIn.password')" :error="error || undefined">
            <PasswordInput v-model="password" autocomplete="current-password" :autofocus="!session.approval" size="lg" class="w-full" @update:model-value="error = ''" />
          </UFormField>
          <UButton type="submit" :label="t('common.signIn')" size="lg" block :loading="busy" :disabled="!password"
            :color="session.approval ? 'neutral' : 'primary'" :variant="session.approval ? 'outline' : 'solid'" />
        </form>

        <i18n-t keypath="app.launch.cli" tag="p" scope="global" class="text-xs text-muted">
          <template #cmd><code class="font-mono">frankenmanager dashboard</code></template>
        </i18n-t>
        <!-- The other instances (installed dashboard) do not need this machine's session. -->
        <UButton v-if="installed" :label="t('sidebar.switchInstance')" color="neutral" variant="ghost" size="lg" block :to="INSTANCES_PATH">
          <template #leading><BrandIcon name="servers" class="size-5" /></template>
        </UButton>
      </div>
    </UCard>
  </div>
</template>

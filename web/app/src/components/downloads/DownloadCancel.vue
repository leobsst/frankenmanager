<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import { answerCancelDownload, cancelPrompt } from '../../lib/downloads'

// Asked when the toast of a download is dismissed (useFm: downloadFile): cancel it, or let it go on under its toast.
const { t } = useI18n()
</script>

<template>
  <UModal
    :open="cancelPrompt.open" :title="t('s3Objects.cancelDownload.title')"
    :description="t('s3Objects.cancelDownload.description', { name: cancelPrompt.name })"
    :ui="{ footer: 'justify-end gap-2' }" @update:open="(v: boolean) => { if (!v) answerCancelDownload(false) }"
  >
    <template #footer>
      <UButton color="neutral" variant="outline" :label="t('s3Objects.cancelDownload.keep')" @click="answerCancelDownload(false)" />
      <UButton color="error" icon="i-lucide-x" :label="t('s3Objects.cancelDownload.confirm')" @click="answerCancelDownload(true)" />
    </template>
  </UModal>
</template>

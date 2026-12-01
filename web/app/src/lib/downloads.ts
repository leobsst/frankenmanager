import { reactive } from 'vue'

/**
 * The question asked when the toast of a download is dismissed (DownloadCancel.vue): cancel it, or let it go on.
 * One at a time: a new question answers the previous one with « go on ».
 */
export const cancelPrompt = reactive({
  open: false,
  name: '',
  resolve: null as ((cancel: boolean) => void) | null,
})

/** Asks whether to cancel the download of `name`; resolves true to cancel it. */
export function askCancelDownload(name: string): Promise<boolean> {
  answerCancelDownload(false)
  return new Promise((resolve) => Object.assign(cancelPrompt, { open: true, name, resolve }))
}

export function answerCancelDownload(cancel: boolean) {
  const resolve = cancelPrompt.resolve
  cancelPrompt.resolve = null
  cancelPrompt.open = false
  resolve?.(cancel)
}

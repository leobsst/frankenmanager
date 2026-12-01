import { registerPlugin, type PluginListenerHandle } from '@capacitor/core'
import type { SaveOptions } from '@app/lib/shell'

/**
 * Share sheet of a file (ios/App/App/FileSharePlugin.swift, android/…/FileSharePlugin.java): the WebView of the app
 * ignores the downloads of the page, so the logs export (shell.saveText) and the S3 object downloads (shell.saveUrl)
 * go through it, both set by main.ts.
 */
interface FileSharePlugin {
  shareText(options: { name: string; text: string }): Promise<{ completed?: boolean }>
  /**
   * Downloads `url` natively into a temporary file, then shares it: no file content through the bridge. With an `id`,
   * `downloadProgress` events follow it and cancelDownload stops it (rejected with the code CANCELLED).
   */
  shareUrl(options: { name: string; url: string; id?: string }): Promise<{ completed?: boolean }>
  cancelDownload(options: { id: string }): Promise<void>
  addListener(event: 'downloadProgress', fn: (data: { id: string; received: number; total: number; done?: boolean }) => void): Promise<PluginListenerHandle>
  /** Size of the app's cache (shared files, the web view's cache), in bytes. */
  cacheSize(): Promise<{ bytes: number }>
  /** Deletes the shared files and the web view's caches (not its storage, not the instances). */
  clearCache(): Promise<void>
}
const FileShare = registerPlugin<FileSharePlugin>('FileShare')

/** Resolves true once shared, false when cancelled, null when the system does not tell (Android). */
export async function shareText(name: string, text: string): Promise<boolean | null> {
  const { completed } = await FileShare.shareText({ name, text })
  return completed ?? null
}

let downloads = 0
/**
 * Downloads the file at `url` and opens the share sheet; resolves like shareText. `onProgress` follows the bytes
 * received (total 0: unknown; done: downloaded, the share sheet opens), `signal` cancels it.
 */
export async function shareUrl(name: string, url: string, opts: SaveOptions = {}): Promise<boolean | null> {
  // The demo's downloads are data: URLs (src/demo): a text, shared as such.
  if (url.startsWith('data:')) {
    const text = decodeURIComponent(url.slice(url.indexOf(',') + 1))
    return shareText(name, text)
  }
  const id = `${Date.now()}-${++downloads}`
  const { onProgress, signal } = opts
  const listener = onProgress
    ? await FileShare.addListener('downloadProgress', (d) => { if (d.id === id) onProgress(d.received, d.total, !!d.done) })
    : null
  const cancel = () => void FileShare.cancelDownload({ id }).catch(() => {})
  signal?.addEventListener('abort', cancel)
  try {
    const { completed } = await FileShare.shareUrl({ name, url, id })
    return completed ?? null
  } finally {
    signal?.removeEventListener('abort', cancel)
    void listener?.remove()
  }
}

/** Size of the app's cache in bytes: the files shared (logs, S3 objects) and the web view's cache. */
export async function cacheSize(): Promise<number> {
  return (await FileShare.cacheSize()).bytes
}

/** Empties the app's cache; the instances, their sessions and the preferences stay. */
export async function clearCache(): Promise<void> {
  await FileShare.clearCache()
}

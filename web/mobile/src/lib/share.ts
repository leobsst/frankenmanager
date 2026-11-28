import { registerPlugin } from '@capacitor/core'

/**
 * Share sheet of a file (ios/App/App/FileSharePlugin.swift, android/…/FileSharePlugin.java): the WebView of the app
 * ignores the downloads of the page, so the logs export (shell.saveText) and the S3 object downloads (shell.saveUrl)
 * go through it, both set by main.ts.
 */
interface FileSharePlugin {
  shareText(options: { name: string; text: string }): Promise<{ completed?: boolean }>
  /** Downloads `url` natively into a temporary file, then shares it: no file content through the bridge. */
  shareUrl(options: { name: string; url: string }): Promise<{ completed?: boolean }>
}
const FileShare = registerPlugin<FileSharePlugin>('FileShare')

/** Resolves true once shared, false when cancelled, null when the system does not tell (Android). */
export async function shareText(name: string, text: string): Promise<boolean | null> {
  const { completed } = await FileShare.shareText({ name, text })
  return completed ?? null
}

/** Downloads the file at `url` and opens the share sheet; resolves like shareText. */
export async function shareUrl(name: string, url: string): Promise<boolean | null> {
  // The demo's downloads are data: URLs (src/demo): a text, shared as such.
  if (url.startsWith('data:')) {
    const text = decodeURIComponent(url.slice(url.indexOf(',') + 1))
    return shareText(name, text)
  }
  const { completed } = await FileShare.shareUrl({ name, url })
  return completed ?? null
}

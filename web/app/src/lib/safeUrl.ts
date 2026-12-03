/**
 * The address to open for a URL taken from an instance's answer (admin URL, object link, release page), or '' when
 * it is not an http(s) one. The multi-instance clients keep the tokens of every instance in the same origin: a
 * `javascript:` or `data:` URL sent by one instance must never reach `window.open` or an `<a href>`.
 */
export function httpUrl(url: string | null | undefined): string {
  if (!url) return ''
  try {
    const u = new URL(url)
    return u.protocol === 'https:' || u.protocol === 'http:' ? u.href : ''
  } catch {
    return ''
  }
}

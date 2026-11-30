/** A canvas pixel: resolves any CSS colour (oklch, color-mix…) to sRGB. */
let pixel: CanvasRenderingContext2D | null = null

/** A computed CSS colour as #RRGGBBAA, for the native views; null when unreadable. */
export function hexColor(value: string): string | null {
  pixel ??= Object.assign(document.createElement('canvas'), { width: 1, height: 1 }).getContext('2d', { willReadFrequently: true })
  if (!pixel || !value) return null
  pixel.clearRect(0, 0, 1, 1)
  pixel.fillStyle = value
  pixel.fillRect(0, 0, 1, 1)
  return `#${[...pixel.getImageData(0, 0, 1, 1).data].map((x) => x.toString(16).padStart(2, '0')).join('')}`
}

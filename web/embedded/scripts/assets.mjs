/**
 * Generates the icons of the dashboard (public/icons/, not tracked) from the sources of the mobile app
 * (web/mobile/assets/), the only copies of the logo.
 *
 * Run by `pnpm dev` and `pnpm build`, or alone by `pnpm --dir web dashboard:assets`.
 */
import { mkdirSync } from 'node:fs'
import { fileURLToPath } from 'node:url'
import sharp from 'sharp'

const source = (name) => fileURLToPath(new URL(`../../mobile/assets/${name}.png`, import.meta.url))
const out = fileURLToPath(new URL('../public/icons/', import.meta.url))
mkdirSync(out, { recursive: true })

for (const [name, size] of [['favicon-32', 32], ['apple-touch-icon', 180], ['icon-192', 192], ['icon-512', 512]]) {
  await sharp(source('icon-only')).resize(size, size).png().toFile(`${out}${name}.png`)
}

// Maskable icons: the system cuts them to its own shape, the logo stays within the safe circle (80% of the width).
const SIZE = 1024
const LOGO_SCALE = 1.25
const big = SIZE * LOGO_SCALE
const offset = (big - SIZE) / 2
const logo = await sharp(await sharp(source('icon-foreground')).resize(big, big).png().toBuffer())
  .extract({ left: offset, top: offset, width: SIZE, height: SIZE }).png().toBuffer()
const maskable = await sharp(source('icon-background')).composite([{ input: logo }]).removeAlpha().png().toBuffer()
for (const size of [192, 512]) {
  await sharp(maskable).resize(size, size).png().toFile(`${out}icon-maskable-${size}.png`)
}

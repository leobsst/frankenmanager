// Hero image of each device and language (first store image): hero.html rendered at the size of the device, with the
// overview (02) in light and the containers (03) in dark taken by capture.sh / capture-android.sh.
// Usage: node hero.mjs <raw dir> <screenshots dir>
// Writes <screenshots dir>/<locale>/<lang>_<device>_00_hero.png for each device of the raw dir (iOS or Android). Needs
// Chromium: `pnpm exec playwright install chromium`.
import { chromium } from 'playwright'
import { fileURLToPath, pathToFileURL } from 'node:url'
import { existsSync, mkdirSync } from 'node:fs'
import { join, resolve } from 'node:path'

const [raw, out] = process.argv.slice(2).map((p) => resolve(p))
const here = fileURLToPath(new URL('.', import.meta.url))
const icon = resolve(here, '../../ios/App/App/Assets.xcassets/AppIcon.appiconset/AppIcon-512@2x.png')
const DEVICES = {
  iphone63: { w: 1206, h: 2622, kind: 'phone' },
  iphone69: { w: 1320, h: 2868, kind: 'phone' },
  ipad13: { w: 2064, h: 2752, kind: 'tablet' },
  androidphone: { w: 1080, h: 1920, kind: 'phone' },
  androidtab7: { w: 1152, h: 2048, kind: 'phone' },
  androidtab10: { w: 2560, h: 1440, kind: 'landscape' },
}
const LOCALES = { en: 'en-US', fr: 'fr-FR' }

const browser = await chromium.launch()
for (const [key, d] of Object.entries(DEVICES)) {
  // Devices of the other platform (or not captured this time): no shots in this raw dir.
  if (!existsSync(join(raw, `en_${key}_02_overview_light.png`))) continue
  const page = await browser.newPage({ viewport: { width: d.w, height: d.h }, deviceScaleFactor: 1 })
  for (const [lang, locale] of Object.entries(LOCALES)) {
    const shot = (n, theme) => pathToFileURL(join(raw, `${lang}_${key}_${n}_${theme}.png`)).href
    const q = new URLSearchParams({
      w: d.w, h: d.h, lang, kind: d.kind, ratio: d.w / d.h, icon: pathToFileURL(icon).href,
      light: shot('02_overview', 'light'), dark: shot('03_containers', 'dark'),
    })
    await page.goto(`${pathToFileURL(join(here, 'hero.html')).href}?${q}`)
    await page.waitForLoadState('networkidle')
    mkdirSync(join(out, locale), { recursive: true })
    await page.screenshot({ path: join(out, locale, `${lang}_${key}_00_hero.png`) })
    console.log(`${lang}_${key}_00_hero.png`)
  }
  await page.close()
}
await browser.close()

// iPhone Duo store images (duo.html rendered at 2853 × 2007, the inner landscape size App Store Connect takes): for
// each screen, the unfolded device (inner screen) and the folded one (outer screen), each cut light/dark by mix.sh;
// the hero first, with the headline, the overview in light unfolded and the containers in dark folded. Without the
// folded shots (no one to fold the simulator), the unfolded device alone.
// Usage: node duo.mjs <mixed dir> <raw dir> <screenshots dir>
//   mixed dir   <locale>/<lang>_iphoneduoinner_<NN>_<name>.png and the iphoneduoouter ones (mix.sh of the raw dir)
//   raw dir     <lang>_iphoneduoinner_<NN>_<name>_<theme>.png and the iphoneduoouter ones (capture.sh)
// Writes <screenshots dir>/<locale>/<lang>_iphoneduo_<NN>_<name>.png. Needs Chromium (Playwright).
import { chromium } from 'playwright'
import { existsSync, mkdirSync, readdirSync, readFileSync } from 'node:fs'
import { fileURLToPath, pathToFileURL } from 'node:url'
import { join, resolve } from 'node:path'

const [mixed, raw, out] = process.argv.slice(2).map((p) => resolve(p))
const here = fileURLToPath(new URL('.', import.meta.url))
const icon = resolve(here, '../../ios/App/App/Assets.xcassets/AppIcon.appiconset/AppIcon-512@2x.png')
const W = 2853, H = 2007
const LOCALES = { en: 'en-US', fr: 'fr-FR' }

/** Width / height of a PNG (its IHDR chunk). */
const ratio = (file) => {
  const png = readFileSync(file)
  return png.readUInt32BE(16) / png.readUInt32BE(20)
}
const url = (file) => pathToFileURL(file).href

const browser = await chromium.launch()
const page = await browser.newPage({ viewport: { width: W, height: H }, deviceScaleFactor: 1 })
async function render(params, file) {
  const q = new URLSearchParams({ w: W, h: H, icon: url(icon), ...params })
  await page.goto(`${url(join(here, 'duo.html'))}?${q}`)
  await page.waitForLoadState('networkidle')
  await page.screenshot({ path: file })
  console.log(file.split('/').slice(-1)[0])
}
const both = (inner, outer) => ({
  inner: url(inner), innerRatio: ratio(inner),
  ...(outer && existsSync(outer) ? { outer: url(outer), outerRatio: ratio(outer) } : {}),
})

for (const [lang, locale] of Object.entries(LOCALES)) {
  const dir = join(mixed, locale)
  if (!existsSync(dir)) continue
  const target = join(out, locale)
  mkdirSync(target, { recursive: true })
  const shot = (key, n, theme) => join(raw, `${lang}_${key}_${n}_${theme}.png`)
  const heroInner = shot('iphoneduoinner', '02_overview', 'light')
  if (existsSync(heroInner)) {
    await render({ mode: 'hero', lang, ...both(heroInner, shot('iphoneduoouter', '03_containers', 'dark')) },
      join(target, `${lang}_iphoneduo_00_hero.png`))
  }
  for (const file of readdirSync(dir).filter((f) => f.startsWith(`${lang}_iphoneduoinner_`)).sort()) {
    const rest = file.slice(`${lang}_iphoneduoinner_`.length)
    await render({ mode: 'screen', lang, ...both(join(dir, file), join(dir, `${lang}_iphoneduoouter_${rest}`)) },
      join(target, `${lang}_iphoneduo_${rest}`))
  }
}
await browser.close()

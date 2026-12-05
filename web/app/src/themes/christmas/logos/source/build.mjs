#!/usr/bin/env node
/**
 * Builds the logo of the application for the Christmas theme: the toolbox in the snow, in front of a forest of pines, in a
 * light (day) and a dark (night) version, and writes every file made from it:
 *
 *   logos/app-light.webp, logos/app-dark.webp                              the logo of the dashboard and of the app (256 px)
 *   web/mobile/ios/…/AppIconChristmas.appiconset/                         the iOS icon: light, dark and tinted (grey)
 *   web/mobile/android/…/res/mipmap-<density>/ic_launcher_christmas…              the Android icon: legacy, round, adaptive layers
 *
 * Run it from anywhere: `node web/app/src/themes/christmas/logos/source/build.mjs` (needs the dependencies of web/mobile: sharp
 * and Playwright with its Chromium). The toolbox is taken from web/mobile/assets/icon-foreground.png. The scene is always the
 * same: the random numbers are those of a fixed seed (the generator of Python's `random`, so that it matches the first version
 * of this script).
 */
import { mkdirSync, writeFileSync } from 'node:fs'
import { createRequire } from 'node:module'
import { dirname, join } from 'node:path'
import { fileURLToPath } from 'node:url'

const here = dirname(fileURLToPath(import.meta.url))
const logos = join(here, '..')
const mobile = join(here, '../../../../../../mobile')
const require = createRequire(join(mobile, 'package.json'))
const sharp = require('sharp')
const { chromium } = require('playwright')

// ---------- Random numbers: MT19937 seeded like Python's random.seed(int), random() and uniform() ----------
function mersenne(seed) {
  const mt = new Uint32Array(624)
  let index = 624
  const mul = (a, b) => Number((BigInt(a) * BigInt(b)) & 0xffffffffn)
  const initGenrand = (s) => {
    mt[0] = s >>> 0
    for (let i = 1; i < 624; i++) mt[i] = (mul(1812433253, (mt[i - 1] ^ (mt[i - 1] >>> 30)) >>> 0) + i) >>> 0
  }
  initGenrand(19650218)
  const key = [seed >>> 0]
  let i = 1
  let j = 0
  for (let k = Math.max(624, key.length); k > 0; k--) {
    mt[i] = ((mt[i] ^ mul((mt[i - 1] ^ (mt[i - 1] >>> 30)) >>> 0, 1664525)) + key[j] + j) >>> 0
    i++; j++
    if (i >= 624) { mt[0] = mt[623]; i = 1 }
    if (j >= key.length) j = 0
  }
  for (let k = 623; k > 0; k--) {
    mt[i] = ((mt[i] ^ mul((mt[i - 1] ^ (mt[i - 1] >>> 30)) >>> 0, 1566083941)) - i) >>> 0
    i++
    if (i >= 624) { mt[0] = mt[623]; i = 1 }
  }
  mt[0] = 0x80000000
  const next = () => {
    if (index >= 624) {
      for (let k = 0; k < 624; k++) {
        const y = (mt[k] & 0x80000000) | (mt[(k + 1) % 624] & 0x7fffffff)
        mt[k] = mt[(k + 397) % 624] ^ (y >>> 1) ^ (y & 1 ? 0x9908b0df : 0)
      }
      index = 0
    }
    let y = mt[index++]
    y ^= y >>> 11
    y ^= (y << 7) & 0x9d2c5680
    y ^= (y << 15) & 0xefc60000
    y ^= y >>> 18
    return y >>> 0
  }
  const random = () => ((next() >>> 5) * 67108864 + (next() >>> 6)) / 9007199254740992
  return { random, uniform: (a, b) => a + (b - a) * random() }
}
let rng = mersenne(5)
const uniform = (a, b) => rng.uniform(a, b)
const randint = (a, b) => a + Math.floor(rng.random() * (b - a + 1))

// ---------- The scene ----------
const f1 = (n) => n.toFixed(1)

/** A pine: tiers of triangles with snow on each, and a short trunk. */
function pine(cx, base, h, w, fill, shade, snow, tiers) {
  const parts = []
  const trunk = w * 0.16
  parts.push(`<rect x="${f1(cx - trunk / 2)}" y="${f1(base - h * 0.1)}" width="${f1(trunk)}" height="${f1(h * 0.12)}" fill="${shade}"/>`)
  const step = (h * 0.78) / tiers
  for (let t = 0; t < tiers; t++) {
    const top = base - h + t * step * 0.82
    const bot = top + step * 1.45
    const bw = (w * (0.42 + (0.58 * (t + 1)) / tiers)) / 2
    parts.push(`<path d="M${f1(cx)} ${f1(top)} L${f1(cx + bw)} ${f1(bot)} Q${f1(cx)} ${f1(bot + step * 0.18)} ${f1(cx - bw)} ${f1(bot)} Z" fill="${fill}"/>`)
    parts.push(`<path d="M${f1(cx)} ${f1(top)} L${f1(cx + bw)} ${f1(bot)} Q${f1(cx + bw * 0.45)} ${f1(bot + step * 0.12)} ${f1(cx)} ${f1(bot)} Z" fill="${shade}" opacity="0.35"/>`)
    const sx = bw * 0.5
    const sy = top + (bot - top) * 0.62
    parts.push(
      `<path d="M${f1(cx)} ${f1(top - 1)} L${f1(cx + sx)} ${f1(sy)} Q${f1(cx + sx * 0.7)} ${f1(sy + step * 0.16)} ${f1(cx + sx * 0.42)} ${f1(sy + step * 0.04)} ` +
      `Q${f1(cx + sx * 0.2)} ${f1(sy + step * 0.2)} ${f1(cx)} ${f1(sy + step * 0.06)} Q${f1(cx - sx * 0.25)} ${f1(sy + step * 0.22)} ${f1(cx - sx * 0.45)} ${f1(sy + step * 0.05)} ` +
      `Q${f1(cx - sx * 0.72)} ${f1(sy + step * 0.17)} ${f1(cx - sx)} ${f1(sy)} Z" fill="${snow}"/>`,
    )
  }
  return parts.join('\n')
}

function stars(n, [x0, y0, x1, y1], color, rmin, rmax) {
  const out = []
  for (let i = 0; i < n; i++) {
    const x = uniform(x0, x1)
    const y = uniform(y0, y1)
    const r = uniform(rmin, rmax)
    out.push(`<circle cx="${Math.round(x)}" cy="${Math.round(y)}" r="${f1(r)}" fill="${color}" opacity="${uniform(0.5, 0.95).toFixed(2)}"/>`)
  }
  return out.join('\n')
}

const PAL = {
  light: { sky: ['#7f5fe0', '#c7b8ff'], far: '#8fb8d9', farShade: '#6f98bf', mid: '#2d9272', midShade: '#1b6b52', near: '#1e7a58', nearShade: '#115240', snow: '#ffffff', snowShade: '#cfe0f2', groundTop: '#ffffff', groundBot: '#d6e5f4', star: '#ffffff', moon: null },
  dark: { sky: ['#150c3d', '#3f2090'], far: '#2b4b7c', farShade: '#1f3a63', mid: '#13604d', midShade: '#0b4034', near: '#0f5441', nearShade: '#08352a', snow: '#e6f0fc', snowShade: '#a9c0dc', groundTop: '#e6f0fc', groundBot: '#9db6d4', star: '#ffffff', moon: '#fff3c4' },
}

/** Sky, stars, the forest and the ground: everything behind the toolbox. */
function background(mode) {
  const p = PAL[mode]
  rng = mersenne(mode === 'light' ? 5 : 6)
  const o = []
  o.push(
    `<defs><linearGradient id="sky" x1="0" y1="0" x2="0" y2="1"><stop offset="0" stop-color="${p.sky[0]}"/><stop offset="1" stop-color="${p.sky[1]}"/></linearGradient>` +
    `<linearGradient id="gr" x1="0" y1="0" x2="0" y2="1"><stop offset="0" stop-color="${p.groundTop}"/><stop offset="1" stop-color="${p.groundBot}"/></linearGradient></defs>`,
  )
  o.push('<rect width="1024" height="1024" fill="url(#sky)"/>')
  o.push(stars(mode === 'light' ? 26 : 46, [20, 20, 1004, 430], p.star, 1.2, 3.4))
  if (p.moon) o.push(`<circle cx="800" cy="170" r="56" fill="${p.moon}"/><circle cx="824" cy="156" r="50" fill="${p.sky[0]}"/>`)
  for (let cx = -20; cx < 1100; cx += 72) {
    const h = uniform(250, 330)
    o.push(pine(cx + uniform(-14, 14), 742, h, h * 0.5, p.far, p.farShade, p.snow, 4))
  }
  o.push('<path d="M-20 742 C150 702 330 732 512 714 C700 696 880 726 1044 702 V1044 H-20Z" fill="url(#gr)"/>')
  for (const cx of [40, 130, 235, 330, 700, 795, 890, 985]) {
    const h = uniform(380, 470)
    o.push(pine(cx + uniform(-10, 10), 852 + uniform(0, 10), h, h * 0.56, p.mid, p.midShade, p.snow, 5))
  }
  for (const [cx, h] of [[-10, 520], [1040, 500]]) o.push(pine(cx, 860, h, h * 0.62, p.near, p.nearShade, p.snow, 5))
  o.push('<path d="M-20 838 C130 790 300 822 470 800 C620 784 780 822 1044 790 V1044 H-20Z" fill="url(#gr)"/>')
  return `<svg xmlns="http://www.w3.org/2000/svg" width="1024" height="1024" viewBox="0 0 1024 1024">${o.join('\n')}</svg>`
}

/** The snow on the toolbox (drawn in the coordinates of its image, 425 × 461) and the drift it sits in. */
function foreground(mode) {
  const p = PAL[mode]
  return `<svg xmlns="http://www.w3.org/2000/svg" width="1024" height="1024" viewBox="0 0 1024 1024" style="position:absolute;left:0;top:0">
<defs><linearGradient id="sg" x1="0" y1="0" x2="0" y2="1"><stop offset="0" stop-color="${p.snow}"/><stop offset="1" stop-color="${p.snowShade}"/></linearGradient></defs>
<g transform="translate(225 215) scale(1.35)" stroke="#390075" stroke-width="7" stroke-linejoin="round" fill="url(#sg)">
<path d="M60 150 C50 128 70 116 92 120 C120 108 150 124 188 116 C226 108 262 124 300 116 C336 110 370 120 388 134 C398 142 396 152 388 156 C384 150 376 152 372 158 C366 148 356 150 352 160 C348 152 338 152 334 158 C326 150 306 156 292 150 C284 166 276 166 270 150 C250 158 226 152 214 160 C208 150 194 150 188 158 C174 150 150 156 138 152 C130 168 120 168 114 152 C100 156 86 152 78 158 C72 150 66 156 60 150 Z"/>
<path d="M142 74 C138 50 156 38 180 40 L268 40 C292 38 310 50 304 74 C296 66 288 70 284 64 C276 70 266 66 258 62 C246 68 232 62 222 64 C210 68 198 62 190 64 C180 68 170 64 160 66 C154 70 148 66 142 74 Z"/>
</g>
<path d="M-20 842 C120 772 250 802 360 772 C440 750 480 738 520 738 C570 738 600 752 690 772 C800 792 910 768 1044 828 V1044 H-20Z" fill="url(#sg)" stroke="#390075" stroke-width="8" stroke-linejoin="round"/>
<path d="M300 800 C340 786 372 790 400 798" fill="none" stroke="#fff" stroke-width="5" stroke-linecap="round" opacity="0.8"/>
<path d="M610 790 C650 784 690 790 720 800" fill="none" stroke="#fff" stroke-width="5" stroke-linecap="round" opacity="0.8"/>
</svg>`
}

// ---------- Render ----------
const toolbox = await sharp(join(mobile, 'assets/icon-foreground.png')).trim({ background: { r: 0, g: 0, b: 0, alpha: 0 }, threshold: 1 }).png().toBuffer()
const boxUri = `data:image/png;base64,${toolbox.toString('base64')}`

const browser = await chromium.launch()
const page = await browser.newPage({ viewport: { width: 1024, height: 1024 } })
const scenes = {}
for (const mode of ['light', 'dark']) {
  await page.setContent(
    `<body style="margin:0;background:transparent"><div id="c" style="position:relative;width:1024px;height:1024px;overflow:hidden">` +
    `<div id="bg" style="position:absolute;inset:0">${background(mode)}</div>` +
    `<img id="box" src="${boxUri}" style="position:absolute;left:225px;top:215px;width:574px">` +
    `<div id="fg" style="position:absolute;inset:0">${foreground(mode)}</div></div></body>`,
  )
  await page.waitForFunction(() => document.getElementById('box').complete)
  const shot = (omitBackground) => page.locator('#c').screenshot({ omitBackground })
  const hide = (ids, hidden) => page.evaluate(([list, value]) => list.forEach((id) => { document.getElementById(id).style.visibility = value ? 'hidden' : 'visible' }), [ids, hidden])
  const full = await shot(false)
  await hide(['box', 'fg'], true)
  const bg = await shot(false)
  await hide(['bg'], true)
  await hide(['box', 'fg'], false)
  const fg = await shot(true)
  scenes[mode] = { full, bg, fg }
}
await browser.close()

// ---------- Write the files ----------
const out = (path, pipeline) => pipeline.toFile(path)

// The logo of the dashboard and of the app
await out(join(logos, 'app-light.webp'), sharp(scenes.light.full).resize(256, 256).webp({ quality: 88 }))
await out(join(logos, 'app-dark.webp'), sharp(scenes.dark.full).resize(256, 256).webp({ quality: 88 }))

// iOS: the alternate icon of the asset catalog (the grey one is the tinted variant)
const ios = join(mobile, 'ios/App/App/Assets.xcassets/AppIconChristmas.appiconset')
mkdirSync(ios, { recursive: true })
await out(join(ios, 'AppIcon-512@2x.png'), sharp(scenes.light.full).flatten())
await out(join(ios, 'AppIcon-dark.png'), sharp(scenes.dark.full).flatten())
await out(join(ios, 'AppIcon-tinted.png'), sharp(scenes.dark.full).grayscale().flatten())

// Android: the legacy and round icons (48 to 192 px), the layers of the adaptive one (108 dp)
const res = join(mobile, 'android/app/src/main/res')
const LEGACY = { mdpi: 48, hdpi: 72, xhdpi: 96, xxhdpi: 144, xxxhdpi: 192 }
const LAYER = { mdpi: 108, hdpi: 162, xhdpi: 216, xxhdpi: 324, xxxhdpi: 432 }
for (const [density, size] of Object.entries(LEGACY)) {
  const dir = join(res, `mipmap-${density}`)
  mkdirSync(dir, { recursive: true })
  await out(join(dir, 'ic_launcher_christmas.png'), sharp(scenes.light.full).resize(size, size))
  const circle = Buffer.from(`<svg xmlns="http://www.w3.org/2000/svg" width="${size}" height="${size}"><circle cx="${size / 2}" cy="${size / 2}" r="${size / 2}"/></svg>`)
  await out(join(dir, 'ic_launcher_christmas_round.png'), sharp(scenes.light.full).resize(size, size).ensureAlpha().composite([{ input: circle, blend: 'dest-in' }]))
  const layer = LAYER[density]
  await out(join(dir, 'ic_launcher_christmas_background.png'), sharp(scenes.light.bg).resize(layer, layer))
  await out(join(dir, 'ic_launcher_christmas_foreground.png'), sharp(scenes.light.fg).resize(layer, layer))
}
// The adaptive icons: the new layers, none inset (the toolbox is inside the safe zone); the monochrome one stays the usual one
const adaptive = `<?xml version="1.0" encoding="utf-8"?>
<adaptive-icon xmlns:android="http://schemas.android.com/apk/res/android">
    <background android:drawable="@mipmap/ic_launcher_christmas_background" />
    <foreground android:drawable="@mipmap/ic_launcher_christmas_foreground" />
    <monochrome>
        <inset android:drawable="@mipmap/ic_launcher_monochrome" android:inset="16.7%" />
    </monochrome>
</adaptive-icon>
`
mkdirSync(join(res, 'mipmap-anydpi-v26'), { recursive: true })
writeFileSync(join(res, 'mipmap-anydpi-v26/ic_launcher_christmas.xml'), adaptive)
writeFileSync(join(res, 'mipmap-anydpi-v26/ic_launcher_christmas_round.xml'), adaptive)
console.log('Christmas logos written.')

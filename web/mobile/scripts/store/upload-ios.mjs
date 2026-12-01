// Publishes the iOS store screenshots (store/screenshots/ios/<locale>/, made by `pnpm store:screenshots ios`) to App
// Store Connect, through its API: for each language of the app version being prepared, the screenshots of each screen
// size are replaced by those of the folder, in their order (the hero first). Usage, from web/mobile:
//
//   pnpm store:upload             replaces the screenshots
//   pnpm store:upload --dry-run   only says what it would do (reads App Store Connect, changes nothing)
//
// An App Store Connect API key with the App Manager role (Users and Access › Integrations), in .env.local (not
// committed) or the environment: ASC_ISSUER_ID, ASC_KEY_ID, ASC_KEY_PATH (its .p8 file; *.p8 is git-ignored). The app
// is found by its bundle id (IOS_BUNDLE_ID, otherwise dev.frankenmanager.mobile), or ASC_APP_ID. The version must be
// editable (prepared for submission, or rejected).
//
// The iPhone Duo has no screenshot type in the App Store Connect API yet (4.6): its screenshots are left out, to add by
// hand in App Store Connect.
import { createHash, createPrivateKey, sign } from 'node:crypto'
import { existsSync, readdirSync, readFileSync } from 'node:fs'
import { join, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'

const root = resolve(fileURLToPath(new URL('.', import.meta.url)), '../..')
const envFile = join(root, '.env.local')
if (existsSync(envFile)) process.loadEnvFile(envFile)
const dryRun = process.argv.includes('--dry-run')
const SHOTS = join(root, 'store', 'screenshots', 'ios')
const API = 'https://api.appstoreconnect.apple.com'

/** Device key of the file names (capture.sh) → screen size of App Store Connect. */
const DISPLAY_TYPES = {
  iphone69: 'APP_IPHONE_67', // 1320×2868: Dynamic Island (large)
  iphone63: 'APP_IPHONE_61', // 1206×2622: Dynamic Island (medium), the one required
  ipad13: 'APP_IPAD_PRO_3GEN_129', // 2064×2752: iPad 13", required on iPad
}
const EDITABLE = ['PREPARE_FOR_SUBMISSION', 'DEVELOPER_REJECTED', 'REJECTED', 'METADATA_REJECTED', 'INVALID_BINARY']

const env = (name) => {
  const value = process.env[name]?.trim()
  if (!value) throw new Error(`${name} is missing (.env.local or the environment, see the top of this script).`)
  return value
}

// --- Authentication: a JWT signed with the API key (ES256), valid 20 minutes, renewed before it expires.
const keyId = env('ASC_KEY_ID')
const issuer = env('ASC_ISSUER_ID')
const privateKey = createPrivateKey(readFileSync(resolve(root, env('ASC_KEY_PATH'))))
let token = { value: '', expires: 0 }
function bearer() {
  const now = Math.floor(Date.now() / 1000)
  if (token.expires - now > 60) return token.value
  const part = (o) => Buffer.from(JSON.stringify(o)).toString('base64url')
  const body = `${part({ alg: 'ES256', kid: keyId, typ: 'JWT' })}.${part({ iss: issuer, iat: now, exp: now + 1200, aud: 'appstoreconnect-v1' })}`
  const signature = sign('sha256', Buffer.from(body), { key: privateKey, dsaEncoding: 'ieee-p1363' }).toString('base64url')
  token = { value: `${body}.${signature}`, expires: now + 1200 }
  return token.value
}

/** Calls the API; resolves the JSON answer (null when empty), throws its errors. */
async function api(method, path, body) {
  const response = await fetch(`${API}${path}`, {
    method,
    headers: { Authorization: `Bearer ${bearer()}`, ...(body ? { 'Content-Type': 'application/json' } : {}) },
    body: body ? JSON.stringify(body) : undefined,
  })
  const text = await response.text()
  const json = text ? JSON.parse(text) : null
  if (!response.ok) {
    const detail = json?.errors?.map((e) => `${e.title}: ${e.detail}`).join('; ') ?? text
    throw new Error(`${method} ${path}: HTTP ${response.status} ${detail}`)
  }
  return json
}
/** Every item of a list, following its pages. */
async function all(path) {
  const items = []
  for (let next = path; next; ) {
    const page = await api('GET', next)
    items.push(...page.data)
    next = page.links?.next ? page.links.next.replace(API, '') : null
  }
  return items
}
const sleep = (ms) => new Promise((r) => setTimeout(r, ms))

// --- The screenshots of the folder: <locale>/<lang>_<device>_<NN>_<name>.png, by locale and display type, in order.
const local = {}
for (const locale of existsSync(SHOTS) ? readdirSync(SHOTS) : []) {
  for (const file of readdirSync(join(SHOTS, locale)).filter((f) => f.endsWith('.png')).sort()) {
    const device = file.split('_')[1]
    const type = DISPLAY_TYPES[device]
    if (!type) continue
    ;((local[locale] ??= {})[type] ??= []).push(join(SHOTS, locale, file))
  }
}
if (!Object.keys(local).length) throw new Error(`No screenshots in ${SHOTS}: run pnpm store:screenshots ios first.`)

// --- The app, and its editable iOS version.
const bundleId = process.env.IOS_BUNDLE_ID?.trim() || 'dev.frankenmanager.mobile'
const appId = process.env.ASC_APP_ID?.trim()
  || (await api('GET', `/v1/apps?filter[bundleId]=${encodeURIComponent(bundleId)}&limit=1`)).data[0]?.id
if (!appId) throw new Error(`No app with the bundle id ${bundleId} in App Store Connect (or set ASC_APP_ID).`)
const versions = await api('GET',
  `/v1/apps/${appId}/appStoreVersions?filter[platform]=IOS&filter[appVersionState]=${EDITABLE.join(',')}&limit=1`)
const version = versions.data[0]
if (!version) throw new Error('No editable iOS version: create the next version in App Store Connect first.')
console.log(`Version ${version.attributes.versionString} (${version.attributes.appVersionState ?? version.attributes.appStoreState})${dryRun ? ', dry run' : ''}`)

// --- For each language of the version: each screen size replaced by the folder's screenshots.
const localizations = await all(`/v1/appStoreVersions/${version.id}/appStoreVersionLocalizations`)
for (const [locale, types] of Object.entries(local)) {
  const localization = localizations.find((l) => l.attributes.locale === locale)
  if (!localization) {
    console.warn(`${locale}: not a language of this version in App Store Connect, skipped.`)
    continue
  }
  const sets = await all(`/v1/appStoreVersionLocalizations/${localization.id}/appScreenshotSets`)
  for (const [type, files] of Object.entries(types)) {
    let set = sets.find((s) => s.attributes.screenshotDisplayType === type)
    const old = set ? await all(`/v1/appScreenshotSets/${set.id}/appScreenshots`) : []
    console.log(`${locale} ${type}: ${old.length} screenshot(s) replaced by ${files.length}`)
    if (dryRun) continue

    set ??= (await api('POST', '/v1/appScreenshotSets', { data: {
      type: 'appScreenshotSets',
      attributes: { screenshotDisplayType: type },
      relationships: { appStoreVersionLocalization: { data: { type: 'appStoreVersionLocalizations', id: localization.id } } },
    } })).data
    for (const shot of old) await api('DELETE', `/v1/appScreenshots/${shot.id}`)

    const ids = []
    for (const file of files) ids.push(await upload(set.id, file))
    // The order of the folder (hero first), whatever the order Apple processed them in.
    await api('PATCH', `/v1/appScreenshotSets/${set.id}/relationships/appScreenshots`,
      { data: ids.map((id) => ({ type: 'appScreenshots', id })) })
    await processed(ids, `${locale} ${type}`)
  }
}
console.log(dryRun ? 'Dry run: nothing changed.' : 'Done. The iPhone Duo screenshots, if any, are to add by hand.')

/** Reserves the screenshot, sends its parts where Apple says, then commits it with its MD5. Resolves its id. */
async function upload(setId, file) {
  const data = readFileSync(file)
  const name = file.split('/').pop()
  const reserved = (await api('POST', '/v1/appScreenshots', { data: {
    type: 'appScreenshots',
    attributes: { fileName: name, fileSize: data.length },
    relationships: { appScreenshotSet: { data: { type: 'appScreenshotSets', id: setId } } },
  } })).data
  for (const op of reserved.attributes.uploadOperations) {
    const headers = Object.fromEntries((op.requestHeaders ?? []).map((h) => [h.name, h.value]))
    const response = await fetch(op.url, { method: op.method, headers, body: data.subarray(op.offset, op.offset + op.length) })
    if (!response.ok) throw new Error(`${name}: upload of a part failed (HTTP ${response.status}).`)
  }
  await api('PATCH', `/v1/appScreenshots/${reserved.id}`, { data: {
    type: 'appScreenshots', id: reserved.id,
    attributes: { uploaded: true, sourceFileChecksum: createHash('md5').update(data).digest('hex') },
  } })
  console.log(`  ${name}`)
  return reserved.id
}

/** Waits until Apple has processed the screenshots (COMPLETE), 3 minutes at most; throws on a failed one. */
async function processed(ids, label) {
  for (let i = 0; i < 60; i++) {
    const states = await Promise.all(ids.map(async (id) => (await api('GET', `/v1/appScreenshots/${id}`)).data.attributes.assetDeliveryState))
    const failed = states.find((s) => s?.state === 'FAILED')
    if (failed) throw new Error(`${label}: Apple refused a screenshot (${failed.errors?.map((e) => e.description).join('; ') ?? 'no detail'}).`)
    if (states.every((s) => s?.state === 'COMPLETE')) return
    await sleep(3000)
  }
  console.warn(`${label}: still being processed by Apple, check App Store Connect in a few minutes.`)
}

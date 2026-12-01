// Android SDK Command-line Tools (avdmanager, sdkmanager, apkanalyzer) for the store screenshots: installed into the
// SDK when missing (cmdline-tools/latest), from Google's SDK index (stable channel), the archive of this Mac checked
// against the SHA-1 the index gives. Usage: node android-tools.mjs <sdk dir>. Prints the bin directory of the tools.
import { execFileSync } from 'node:child_process'
import { createHash } from 'node:crypto'
import { existsSync, mkdirSync, mkdtempSync, renameSync, rmSync, writeFileSync } from 'node:fs'
import { arch, platform, tmpdir } from 'node:os'
import { join } from 'node:path'

const sdk = process.argv[2]
if (!sdk || !existsSync(sdk)) throw new Error(`Android SDK not found: ${sdk ?? '(none)'}`)
const bin = join(sdk, 'cmdline-tools', 'latest', 'bin')
if (existsSync(join(bin, 'avdmanager'))) {
  console.log(bin)
  process.exit(0)
}
if (platform() !== 'darwin') throw new Error('The store screenshots are taken on macOS.')

const INDEX = 'https://dl.google.com/android/repository/repository2-3.xml'
const index = await fetch(INDEX)
if (!index.ok) throw new Error(`${INDEX}: HTTP ${index.status}`)
const xml = await index.text()
const blocks = (source, tag) => [...source.matchAll(new RegExp(`<${tag}[^>]*>([\\s\\S]*?)</${tag.split(' ')[0]}>`, 'g'))].map((m) => m[1])

// The stable channel (channel-0) of cmdline-tools;latest, the archive of this Mac's architecture.
const pkg = blocks(xml, 'remotePackage path="cmdline-tools;latest"').find((b) => b.includes('<channelRef ref="channel-0"/>'))
if (!pkg) throw new Error('cmdline-tools;latest missing from the SDK index.')
const want = `commandlinetools-mac_${arch() === 'arm64' ? 'arm64' : 'x86_64'}-`
const archive = blocks(pkg, 'archive').find((a) => a.includes(want))
const name = archive && /<url>([^<]+)<\/url>/.exec(archive)?.[1]
const sha1 = archive && /<checksum type="sha1">([0-9a-f]{40})<\/checksum>/.exec(archive)?.[1]
if (!name || !sha1) throw new Error(`No ${want}… archive in the SDK index.`)

const url = new URL(name, INDEX)
console.error(`Android SDK Command-line Tools: downloading ${url}…`)
const response = await fetch(url)
if (!response.ok) throw new Error(`${url}: HTTP ${response.status}`)
const zip = Buffer.from(await response.arrayBuffer())
const got = createHash('sha1').update(zip).digest('hex')
if (got !== sha1) throw new Error(`${name}: SHA-1 ${got}, the index gives ${sha1}.`)

const work = mkdtempSync(join(tmpdir(), 'cmdline-tools-'))
try {
  writeFileSync(join(work, name), zip)
  execFileSync('unzip', ['-q', join(work, name), '-d', work])
  mkdirSync(join(sdk, 'cmdline-tools'), { recursive: true })
  renameSync(join(work, 'cmdline-tools'), join(sdk, 'cmdline-tools', 'latest'))
} finally {
  rmSync(work, { recursive: true, force: true })
}
console.error(`Android SDK Command-line Tools installed (${name}).`)
console.log(bin)

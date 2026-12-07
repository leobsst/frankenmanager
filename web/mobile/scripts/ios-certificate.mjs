/**
 * The Apple Development certificate the release workflow signs the iOS archive with, through the App Store Connect API:
 *
 *   node ios-certificate.mjs valid <cert.pem>          exit 0 when the certificate is still usable: not expiring within
 *                                                      a day, and still listed by Apple (a revoked one no longer is);
 *                                                      exit 2 when it is not, 1 on an error
 *   node ios-certificate.mjs create <csr.pem> <out.cer>  creates a certificate from the request, written as DER
 *
 * Environment: ASC_KEY_PATH (the .p8 key), ASC_KEY_ID, ASC_ISSUER_ID. The key needs the Admin role to create one.
 *
 * Without a certificate of its own, automatic signing creates a new one on every runner (the private key leaves with
 * it) until the account reaches its limit: the workflow keeps the one made here, with its key, in its secrets.
 */
import { createPrivateKey, sign, X509Certificate } from 'node:crypto'
import { readFileSync, writeFileSync } from 'node:fs'

const API = 'https://api.appstoreconnect.apple.com/v1'
const TYPES = ['DEVELOPMENT', 'IOS_DEVELOPMENT']
const DAY = 24 * 60 * 60 * 1000

function token() {
  const { ASC_KEY_PATH, ASC_KEY_ID, ASC_ISSUER_ID } = process.env
  if (!ASC_KEY_PATH || !ASC_KEY_ID || !ASC_ISSUER_ID) throw new Error('ASC_KEY_PATH, ASC_KEY_ID and ASC_ISSUER_ID are required.')
  const b64 = (o) => Buffer.from(JSON.stringify(o)).toString('base64url')
  const now = Math.floor(Date.now() / 1000)
  const body = `${b64({ alg: 'ES256', kid: ASC_KEY_ID, typ: 'JWT' })}.${b64({ iss: ASC_ISSUER_ID, iat: now, exp: now + 600, aud: 'appstoreconnect-v1' })}`
  const sig = sign('sha256', Buffer.from(body), { key: createPrivateKey(readFileSync(ASC_KEY_PATH)), dsaEncoding: 'ieee-p1363' })
  return `${body}.${sig.toString('base64url')}`
}

async function api(path, init = {}) {
  const res = await fetch(`${API}${path}`, { ...init, headers: { Authorization: `Bearer ${token()}`, 'Content-Type': 'application/json' } })
  const json = await res.json().catch(() => ({}))
  if (!res.ok) {
    const detail = (json.errors ?? []).map((e) => e.detail || e.title).join(' ') || res.statusText
    throw new Error(`App Store Connect ${res.status}: ${detail}`)
  }
  return json
}

/** Hex serial number without its leading zeros, as Apple and OpenSSL may write it differently. */
const serial = (s) => s.toUpperCase().replace(/^0+/, '')

async function valid(file) {
  const cert = new X509Certificate(readFileSync(file))
  if (new Date(cert.validTo).getTime() - Date.now() < DAY) {
    console.log(`ios-certificate: ${cert.serialNumber} expires on ${cert.validTo}.`)
    return false
  }
  const { data } = await api(`/certificates?filter[certificateType]=${TYPES.join(',')}&fields[certificates]=serialNumber&limit=200`)
  if (!data.some((c) => serial(c.attributes.serialNumber) === serial(cert.serialNumber))) {
    console.log(`ios-certificate: ${cert.serialNumber} is no longer listed by Apple (revoked).`)
    return false
  }
  console.log(`ios-certificate: ${cert.serialNumber} is valid until ${cert.validTo}.`)
  return true
}

async function create(csr, out) {
  const body = { data: { type: 'certificates', attributes: { certificateType: 'DEVELOPMENT', csrContent: readFileSync(csr, 'utf8') } } }
  let json
  try {
    json = await api('/certificates', { method: 'POST', body: JSON.stringify(body) })
  } catch (e) {
    throw new Error(`${e.message} If the account reached its limit, revoke the unused "Apple Development" certificates on developer.apple.com › Certificates.`)
  }
  writeFileSync(out, Buffer.from(json.data.attributes.certificateContent, 'base64'))
  console.log(`ios-certificate: certificate ${json.data.attributes.serialNumber} created.`)
}

const [cmd, ...args] = process.argv.slice(2)
try {
  if (cmd === 'valid' && args.length === 1) process.exit((await valid(args[0])) ? 0 : 2)
  else if (cmd === 'create' && args.length === 2) await create(args[0], args[1])
  else throw new Error('usage: ios-certificate.mjs valid <cert.pem> | create <csr.pem> <out.cer>')
} catch (e) {
  console.error(`::error::ios-certificate: ${e.message}`)
  process.exit(1)
}

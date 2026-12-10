// Bucket policies (`GET|PUT /api/v1/s3/buckets/{bucket}/policy`): the JSON of AWS, edited as text or as a list of
// rules. The list shows the subset the daemon evaluates (internal/s3policy): Sid, Effect, Principal "*", Action and
// Resource. A policy with anything else stays in the text editor, where the daemon explains what it refuses.

export const ARN_PREFIX = 'arn:aws:s3:::'
/** The actions that open something to the anonymous requests. */
export const POLICY_ACTIONS = ['s3:GetObject', 's3:ListBucket'] as const

/** A statement: its resources without the `arn:aws:s3:::` prefix (`media/img/*`, `media` for the bucket itself). */
export interface PolicyRule { sid: string; effect: 'Allow' | 'Deny'; actions: string[]; resources: string[] }
export interface PolicyRules { version: string; id: string; rules: PolicyRule[] }

const list = (v: unknown): string[] | null =>
  typeof v === 'string' ? [v] : Array.isArray(v) && v.every((x) => typeof x === 'string') ? v as string[] : null
const anonymous = (p: unknown) => {
  if (p === '*') return true
  if (!p || typeof p !== 'object' || Array.isArray(p) || Object.keys(p).join() !== 'AWS') return false
  const aws = list((p as { AWS: unknown }).AWS)
  return aws?.length === 1 && aws[0] === '*'
}

/** The rules of a policy text ('' has none), null when the list cannot show it. */
export function toRules(text: string): PolicyRules | null {
  if (!text.trim()) return { version: '2012-10-17', id: '', rules: [] }
  let doc: unknown
  try { doc = JSON.parse(text) } catch { return null }
  if (!doc || typeof doc !== 'object' || Array.isArray(doc)) return null
  const { Version = '2012-10-17', Id = '', Statement, ...rest } = doc as Record<string, unknown>
  if (Object.keys(rest).length || typeof Version !== 'string' || typeof Id !== 'string') return null
  const statements = Array.isArray(Statement) ? Statement : Statement && typeof Statement === 'object' ? [Statement] : null
  if (!statements) return null
  const rules: PolicyRule[] = []
  for (const s of statements as Record<string, unknown>[]) {
    if (!s || typeof s !== 'object') return null
    const { Sid = '', Effect, Principal, Action, Resource, ...other } = s
    const actions = list(Action)
    const resources = list(Resource)
    if (Object.keys(other).length || typeof Sid !== 'string' || (Effect !== 'Allow' && Effect !== 'Deny') || !anonymous(Principal)
      || !actions || !resources || !resources.every((r) => r.startsWith(ARN_PREFIX))) return null
    rules.push({ sid: Sid, effect: Effect, actions, resources: resources.map((r) => r.slice(ARN_PREFIX.length)) })
  }
  return { version: Version, id: Id, rules }
}

/** The policy text of rules, '' when there is none (the policy is then deleted). */
export function fromRules({ version, id, rules }: PolicyRules): string {
  if (!rules.length) return ''
  const one = (v: string[]) => (v.length === 1 ? v[0] : v)
  return JSON.stringify({
    Version: version || '2012-10-17',
    ...(id ? { Id: id } : {}),
    Statement: rules.map((r) => ({
      ...(r.sid ? { Sid: r.sid } : {}),
      Effect: r.effect,
      Principal: '*',
      Action: one(r.actions),
      Resource: one(r.resources.map((x) => ARN_PREFIX + x)),
    })),
  }, null, 2)
}

/** The common rules, to start from: a public folder, a public listing, a folder kept private. */
export function presetRule(kind: 'publicFolder' | 'listing' | 'denyFolder', bucket: string, folder = 'public/'): PolicyRule {
  if (kind === 'listing') return { sid: '', effect: 'Allow', actions: ['s3:ListBucket'], resources: [bucket] }
  return { sid: '', effect: kind === 'denyFolder' ? 'Deny' : 'Allow', actions: ['s3:GetObject'], resources: [`${bucket}/${folder}*`] }
}

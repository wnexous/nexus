// The account of a Claude plan in the motor: signed in to by a person, only
// so that Nexus can show how much of the plan is used. The agents don't run
// on it: they run on the token of "claude setup-token", which may call
// models and may not see the account. It is Claude Code itself that signs
// in, keeps what proves it, renews it, and asks for the usage, as its /usage
// does: no model is called.
import { query } from '@anthropic-ai/claude-agent-sdk'
import { spawn } from 'node:child_process'
import { existsSync, mkdirSync } from 'node:fs'
import { createRequire } from 'node:module'
import { dirname, join } from 'node:path'

const data = process.env.NEXUS_ENGINE_DATA ?? '/data'
// The command that the SDK carries, for what the SDK has no call for.
const sdk = createRequire(import.meta.resolve('@anthropic-ai/claude-agent-sdk'))
const claude = join(dirname(sdk.resolve(`@anthropic-ai/claude-agent-sdk-${process.platform}-${process.arch}/package.json`)), 'claude')

const slug = (s) => typeof s === 'string' && /^[a-z0-9][a-z0-9_-]*$/.test(s)
const plain = (text) => text.replace(/\x1b\[[0-9;?]*[A-Za-z]/g, '')

// home is where Claude Code keeps the sign-in of one provider, apart from
// what the agents that run here keep.
function homeOf(provider) {
  if (!slug(provider)) throw new Error('home must be the slug of a provider')
  const home = join(data, 'claude-accounts', provider)
  mkdirSync(home, { recursive: true, mode: 0o700 })
  return home
}
const env = (home) => ({ PATH: process.env.PATH, HOME: home, TZ: process.env.TZ ?? 'UTC', CLAUDE_CONFIG_DIR: home, BROWSER: '/bin/true', DISABLE_AUTOUPDATER: '1' })
const kept = (home) => existsSync(join(home, '.credentials.json'))

// claudeSignIn starts the sign-in, "claude auth login": it shows a page of
// Claude's, whose code the person pastes back, with claudeCode.
const signing = new Map()
export function claudeSignIn(provider) {
  const home = homeOf(provider)
  const running = signing.get(provider)
  if (running) return running.shown
  const p = spawn(claude, ['auth', 'login', '--claudeai'], { cwd: home, env: env(home), stdio: ['pipe', 'pipe', 'pipe'] })
  let text = ''
  let done = null
  const ended = new Promise((resolve) => (done = resolve))
  const shown = new Promise((resolve, reject) => {
    const look = (chunk) => {
      text = (text + chunk).slice(-8000)
      // Whole, once the line it is on has ended.
      const url = plain(text).match(/(https:\/\/\S+\/oauth\/authorize\S+)\s/)?.[1]
      if (url) resolve({ url, code: '', paste: true })
    }
    p.stdout.on('data', look)
    p.stderr.on('data', look)
    p.stdin.on('error', () => {}) // it ended before the code came
    p.on('error', reject)
    p.on('exit', (status) => {
      signing.delete(provider)
      const said = plain(text).split('prompted >').pop().replace(/https:\/\/\S+/g, '').trim().slice(-400)
      reject(new Error(`Claude's sign-in ended (${status}): ${said}`))
      done({ status, said })
    })
  })
  shown.catch(() => {})
  signing.set(provider, { shown, p, ended, said: () => plain(text).split('prompted >').pop().trim() })
  setTimeout(() => p.kill(), 16 * 60_000).unref()
  return shown
}

// claudeCode gives the sign-in under way the code that Claude's page showed.
export async function claudeCode(provider, code) {
  const running = signing.get(provider)
  if (!running) throw new Error('no sign-in is under way for this provider: start one first')
  code = String(code ?? '').trim()
  if (!code || /\s/.test(code) || code.length > 4000) throw new Error('paste the code that the page showed')
  const before = running.said()
  running.p.stdin.write(code + '\n')
  // A code that isn't whole is refused with a word, and the sign-in goes on
  // waiting for the right one; any other ends it.
  let look = null
  const refused = new Promise((resolve) => {
    let last = before
    let still = 0
    let all = 0
    look = setInterval(() => {
      const said = running.said()
      still = said === last ? still + 1 : 0
      last = said
      if ((said !== before && still >= 6) || ++all >= 45) resolve({ status: 'waiting', said: said.slice(before.length).trim() })
    }, 1000)
  })
  const { status, said } = await Promise.race([running.ended, refused])
  clearInterval(look)
  if (status !== 0) throw new Error(`Claude didn't take the code: ${said || status}`)
  return claudeAccount(provider)
}

// claudeAccount tells whether a provider's account is signed in.
export async function claudeAccount(provider) {
  const there = kept(homeOf(provider))
  return { signed_in: there, status: there ? 'signed in to Claude' : 'not signed in', signing: signing.has(provider) }
}

// claudeSignOut forgets the account of a provider.
export function claudeSignOut(provider) {
  const home = homeOf(provider)
  signing.get(provider)?.p.kill()
  return new Promise((resolve, reject) => {
    const p = spawn(claude, ['auth', 'logout'], { cwd: home, env: env(home), stdio: 'ignore' })
    p.on('error', reject)
    p.on('exit', () => (kept(home) ? reject(new Error('Claude Code kept the sign-in')) : resolve({ ok: true })))
  })
}

// told are the limits that Claude Code answers, in Nexus's words.
export function told(limits) {
  const one = (name, w) => (w && w.utilization != null ? [{ name, used: (w.utilization_precise ?? w.utilization) / 100, status: '', resets_at: Math.round(Date.parse(w.resets_at) / 1000) || 0 }] : [])
  return [
    ...['five_hour', 'seven_day', 'seven_day_opus', 'seven_day_sonnet'].flatMap((name) => one(name, limits?.[name])),
    ...(limits?.model_scoped ?? []).flatMap((w) => one('model:' + w.display_name, w)),
  ]
}

// claudeLimits asks how much of a provider's plan is used.
export async function claudeLimits(provider) {
  const home = homeOf(provider)
  if (!kept(home)) return { signed_in: false, account: '', limits: [] }
  const abort = new AbortController()
  const timer = setTimeout(() => abort.abort(), 45_000)
  let end = null
  const nothing = (async function* () {
    await new Promise((resolve) => (end = resolve)) // no message: no model is called
  })()
  const q = query({ prompt: nothing, options: { abortController: abort, cwd: home, env: env(home), settingSources: [], tools: [], persistSession: false } })
  try {
    const said = await q.usage_EXPERIMENTAL_MAY_CHANGE_DO_NOT_RELY_ON_THIS_API_YET({ skipBehaviors: true })
    const account = await q.accountInfo().catch(() => null)
    const limits = told(said?.rate_limits)
    if (limits.length === 0) throw new Error("Claude didn't tell the limits of this account: sign in again")
    return { signed_in: true, account: account?.email ?? '', limits }
  } finally {
    clearTimeout(timer)
    end?.()
    q.close()
  }
}

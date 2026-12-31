// Antigravity in the motor: how an engine of kind antigravity thinks. It is
// Google's own agent, its command agy, unchanged, run as an ACP server (agy
// acp: JSON-RPC on its input and output), on the Google AI plan of a person
// who signed it in. Its terms allow it so: calling the unchanged command
// from another harness by its ACP or its headless mode, for its owner's own
// use, never shared by several people.
//
// Nexus speaks to it as it speaks to the Claude Agent SDK, on one WebSocket
// for each turn of an agent, and what agy says is put in the same words.
// Nexus's tools reach the model as an MCP server that lives in this process,
// on a port that only this machine reaches, behind a token made for each turn.
//
// agy has none of its own tools here: its settings deny it this machine's
// files, commands and the web, and any permission it asks for anyway is
// refused. An agent does its work with Nexus's tools, as on Nexus's own engine.
import { spawn } from 'node:child_process'
import { randomBytes } from 'node:crypto'
import { existsSync, mkdirSync, readdirSync, readFileSync, rmSync, statSync, writeFileSync } from 'node:fs'
import http from 'node:http'
import { join } from 'node:path'
import { Server } from '@modelcontextprotocol/sdk/server/index.js'
import { StreamableHTTPServerTransport } from '@modelcontextprotocol/sdk/server/streamableHttp.js'
import { CallToolRequestSchema, ListToolsRequestSchema } from '@modelcontextprotocol/sdk/types.js'
import { cut, online } from './network.mjs'

const data = process.env.NEXUS_ENGINE_DATA ?? '/data'
// The command, which the image installs; another for whoever tests the motor.
const agy = process.env.NEXUS_ENGINE_AGY ?? '/app/antigravity/agy'
if (!existsSync(agy)) throw new Error(`agy isn't installed at ${agy}`)
export const antigravityVersion = await new Promise((resolve, reject) => {
  const p = spawn(agy, ['--version'], { env: { PATH: process.env.PATH, HOME: join(data, 'antigravity') }, stdio: ['ignore', 'pipe', 'pipe'] })
  let out = ''
  p.stdout.on('data', (chunk) => (out += chunk))
  p.on('error', reject)
  p.on('exit', (status) => (status === 0 ? resolve(out.trim().split(/\s+/).pop()) : reject(new Error(`agy --version ended with ${status}`))))
})

const slug = (s) => typeof s === 'string' && /^[a-z0-9][a-z0-9_-]*$/.test(s)

// What agy may do by itself here: nothing on this machine and nothing on the
// web, only Nexus's tools. Deny comes before allow, whatever else is there.
const permissions = {
  allow: ['mcp(nexus/*)'],
  deny: ['read_file(*)', 'write_file(*)', 'command(*)', 'read_url(*)', 'execute_url(*)', 'download_url(*)'],
}

// home is where agy keeps what is of one provider: its sign-in, its settings
// and the conversations of the agents that run on it.
function homeOf(provider) {
  if (!slug(provider)) throw new Error('home must be the slug of a provider')
  const home = join(data, 'antigravity', provider)
  const dir = join(home, '.gemini', 'antigravity-cli')
  mkdirSync(dir, { recursive: true, mode: 0o700 })
  const file = join(dir, 'settings.json')
  let settings = {}
  try {
    settings = JSON.parse(readFileSync(file, 'utf8'))
  } catch {}
  settings.permissions = permissions
  writeFileSync(file, JSON.stringify(settings, null, 2))
  prune(join(dir, 'log'), 40)
  return home
}

// prune keeps the newest files of a folder: agy writes a log each time it starts.
function prune(folder, keep) {
  try {
    const files = readdirSync(folder)
      .map((name) => ({ name, at: statSync(join(folder, name)).mtimeMs }))
      .sort((a, b) => b.at - a.at)
    for (const f of files.slice(keep)) rmSync(join(folder, f.name), { force: true })
  } catch {}
}

const env = (home) => ({ PATH: process.env.PATH, HOME: home, TZ: process.env.TZ ?? 'UTC' })
const plain = (text) => text.replace(/\x1b\[[0-9;?]*[A-Za-z]/g, '')

// acp starts agy as an ACP server in a folder, and speaks JSON-RPC to it.
// onRequest answers what agy asks; onNotice takes what it tells.
function acp(home, cwd, { onRequest, onNotice, onExit } = {}) {
  mkdirSync(cwd, { recursive: true })
  const p = spawn(agy, ['acp', '--disable-telemetry'], { cwd, env: env(home), stdio: ['pipe', 'pipe', 'pipe'] })
  const pending = new Map()
  let next = 0
  let buffer = ''
  let stderr = ''
  const write = (o) => p.stdin.writable && p.stdin.write(JSON.stringify({ jsonrpc: '2.0', ...o }) + '\n')
  p.stdout.on('data', (chunk) => {
    buffer += chunk
    for (let i; (i = buffer.indexOf('\n')) >= 0; buffer = buffer.slice(i + 1)) {
      let m
      try {
        m = JSON.parse(buffer.slice(0, i))
      } catch {
        continue
      }
      if (m.method && m.id !== undefined) {
        Promise.resolve()
          .then(() => (onRequest ? onRequest(m.method, m.params ?? {}) : undefined))
          .then(
            (result) => (result === undefined ? write({ id: m.id, error: { code: -32601, message: 'not here' } }) : write({ id: m.id, result })),
            (error) => write({ id: m.id, error: { code: -32603, message: String(error?.message ?? error) } }),
          )
      } else if (m.method) {
        onNotice?.(m.method, m.params ?? {})
      } else if (pending.has(m.id)) {
        const { resolve, reject } = pending.get(m.id)
        pending.delete(m.id)
        if (m.error) reject(Object.assign(new Error(m.error.message ?? 'agy refused'), { code: m.error.code, data: m.error.data }))
        else resolve(m.result ?? {})
      }
    }
  })
  p.stderr.on('data', (chunk) => (stderr = (stderr + chunk).slice(-4000)))
  const gone = (why) => {
    for (const { reject } of pending.values()) reject(new Error(why))
    pending.clear()
  }
  let ended
  const exited = new Promise((resolve) => (ended = resolve))
  p.on('error', (error) => {
    gone(`agy didn't start: ${error.message}`)
    ended()
  })
  p.on('exit', (status) => {
    gone(`agy ended (${status}): ${plain(stderr).trim().slice(-600)}`)
    onExit?.(status)
    ended()
  })
  return {
    exited,
    call: (method, params) =>
      new Promise((resolve, reject) => {
        const id = ++next
        pending.set(id, { resolve, reject })
        if (!write({ id, method, params })) reject(new Error('agy is gone'))
      }),
    tell: (method, params) => write({ method, params }),
    stop: () => p.kill(),
  }
}

const initialize = (c) =>
  c.call('initialize', {
    protocolVersion: 1,
    clientCapabilities: { fs: { readTextFile: false, writeTextFile: false }, terminal: false },
    clientInfo: { name: 'nexus', title: 'Nexus', version: '1' },
  })

// unsigned tells whether agy refused for want of a sign-in.
const unsigned = (error) => error?.code === -32000 || /authenticat/i.test(String(error?.message))

// options are the choices of a session that agy offers, by their id: its
// models and its thinking levels, each with the values it takes.
function options(session) {
  const out = {}
  for (const o of session?.configOptions ?? []) {
    const values = []
    const walk = (list) => {
      for (const v of list ?? []) {
        if (Array.isArray(v.options)) walk(v.options)
        else if (v.value !== undefined) values.push({ value: String(v.value), name: String(v.name ?? v.value) })
      }
    }
    walk(o.options)
    out[o.id] = { current: o.currentValue, values }
  }
  // Older ACP servers tell the models apart from the options.
  if (!out.model && session?.models?.availableModels) {
    out.model = { current: session.models.currentModelId, values: session.models.availableModels.map((m) => ({ value: m.modelId, name: m.name ?? m.modelId })) }
  }
  return out
}

// pick is the value of an option that a wish names, by its value or name.
function pick(option, wish) {
  if (!option || !wish) return null
  const want = String(wish).toLowerCase()
  const also = { xhigh: 'extra', extra: 'xhigh' }[want]
  return option.values.find((v) => [v.value.toLowerCase(), v.name.toLowerCase()].some((x) => x === want || x === also))?.value ?? null
}

// probe opens a session on a provider and closes it, to know whether it is
// signed in and what it offers. It asks no model anything.
async function probe(provider) {
  const home = homeOf(provider)
  const c = acp(home, join(home, 'probe'))
  try {
    await initialize(c)
    const session = await c.call('session/new', { cwd: join(home, 'probe'), mcpServers: [] })
    if (session.sessionId) c.call('session/close', { sessionId: session.sessionId }).catch(() => {})
    return { signedIn: true, options: options(session) }
  } catch (error) {
    if (unsigned(error)) return { signedIn: false, options: {} }
    throw error
  } finally {
    setTimeout(() => c.stop(), 500).unref()
  }
}

// antigravityModels are the models a provider's plan may use, as agy says.
export async function antigravityModels(provider) {
  const { signedIn, options: o } = await probe(provider)
  if (!signedIn) throw new Error('the provider is not signed in to Google: sign in on the Providers page first')
  return (o.model?.values ?? []).map((v) => ({ id: v.value, name: v.name, default: v.value === o.model.current }))
}

// antigravityAccount tells whether a provider is signed in.
export async function antigravityAccount(provider) {
  const { signedIn } = await probe(provider)
  return { signed_in: signedIn, status: signedIn ? 'signed in to Google' : 'not signed in', signing: signing.has(provider) }
}

// antigravitySignIn starts the sign-in of a provider's Google AI plan: agy's
// own "acp --login", which shows a page of Google's. The person signs in
// there and pastes back the code the page ends on, with antigravityCode.
const signing = new Map()
export function antigravitySignIn(provider) {
  const home = homeOf(provider)
  const running = signing.get(provider)
  if (running) return running.shown
  const p = spawn(agy, ['acp', '--login', '--disable-telemetry'], { cwd: home, env: env(home), stdio: ['pipe', 'pipe', 'pipe'] })
  let text = ''
  let done = null
  const ended = new Promise((resolve) => (done = resolve))
  const shown = new Promise((resolve, reject) => {
    const look = (chunk) => {
      text = (text + chunk).slice(-8000)
      const url = plain(text).match(/https:\/\/accounts\.google\.com\/\S+/)?.[0]
      if (url) resolve({ url, code: '', paste: true })
    }
    p.stdout.on('data', look)
    p.stderr.on('data', look)
    p.on('error', reject)
    p.on('exit', (status) => {
      signing.delete(provider)
      const said = plain(text).trim().slice(-600)
      reject(new Error(`agy's sign-in ended (${status}): ${said}`))
      done({ status, said })
    })
  })
  shown.catch(() => {})
  signing.set(provider, { shown, p, ended })
  setTimeout(() => p.kill(), 16 * 60_000).unref()
  return shown
}

// antigravityCode gives the sign-in under way the code that Google's page
// ended on, or the address of that page, and waits for agy to take it.
export async function antigravityCode(provider, code) {
  const running = signing.get(provider)
  if (!running) throw new Error('no sign-in is under way for this provider: start one first')
  code = String(code ?? '').trim()
  if (!code || /[\r\n]/.test(code) || code.length > 4000) throw new Error('paste the code that Google showed, or the address of the page it ended on')
  running.p.stdin.write(code + '\n')
  const { status, said } = await Promise.race([running.ended, new Promise((resolve) => setTimeout(() => resolve({ status: 'still running', said: '' }), 60_000))])
  if (status !== 0) {
    running.p.kill()
    throw new Error(`agy didn't take the code (${status}): ${said}`)
  }
  return antigravityAccount(provider)
}

// antigravitySignOut forgets the sign-in of a provider.
export function antigravitySignOut(provider) {
  const home = homeOf(provider)
  signing.get(provider)?.p.kill()
  return new Promise((resolve, reject) => {
    const p = spawn(agy, ['logout'], { cwd: home, env: env(home), stdio: 'ignore' })
    p.on('error', reject)
    p.on('exit', () => resolve({ ok: true }))
  })
}

// The agy of an agent's last run that is still ending, by the agent: the
// next one waits for it, as it writes the conversation down as it ends.
const ending = new Map()

// Nexus's tools, for the turns under way: by the token of each.
const turns = new Map()
const tools = http.createServer(async (req, res) => {
  const turn = turns.get((req.headers.authorization ?? '').replace(/^Bearer /, ''))
  if (!turn) {
    res.writeHead(401).end()
    return
  }
  const mcp = new Server({ name: 'nexus', version: '1' }, { capabilities: { tools: {} } })
  mcp.setRequestHandler(ListToolsRequestSchema, async () => ({
    tools: turn.tools.map((t) => ({ name: t.name, description: t.description, inputSchema: t.schema })),
  }))
  mcp.setRequestHandler(CallToolRequestSchema, (request) => turn.call(request.params))
  const transport = new StreamableHTTPServerTransport({ sessionIdGenerator: undefined })
  res.on('close', () => {
    transport.close()
    mcp.close()
  })
  try {
    let body = ''
    for await (const chunk of req) body += chunk
    await mcp.connect(transport)
    await transport.handleRequest(req, res, body ? JSON.parse(body) : undefined)
  } catch {
    if (!res.headersSent) res.writeHead(400).end()
  }
})
const listening = new Promise((ready) => tools.listen(0, '127.0.0.1', () => ready(tools.address().port)))

// why puts what went wrong with the model in the words Nexus knows: some of
// it passes, and the turn then waits and tries again.
function why(text) {
  if (/quota|rate.?limit|resource.?exhausted|too many requests|\b429\b|usage limit/i.test(text)) return 'rate_limit'
  if (cut(text)) return 'unreachable'
  if (/\b5\d\d\b|overloaded|unavailable|timed? ?out|connection (reset|closed|refused)|temporarily/i.test(text)) return 'server_error'
  return ''
}

// agy tells that the plan's quota is over as if the model had said it, in the
// last line of an answer that ends well: "⚠ Individual quota reached. Please
// upgrade your subscription to increase your limits. Resets in 1h18m30s."
const spent = /(?:^|\n)[ \t]*⚠[^\n]*\bquota (?:reached|exceeded|exhausted)\b[^\n]*\s*$/i

// tokens reads the use of a turn, as agy tells it, in the words Nexus knows.
function tokens(answer) {
  const u = answer?.usage ?? answer?._meta?.antigravity?.turnUsage ?? answer?.turnUsage ?? answer?._meta?.turnUsage ?? {}
  const n = (...keys) => keys.map((k) => Number(u[k])).find((v) => Number.isFinite(v)) ?? 0
  const read = n('cachedReadTokens', 'cachedTokens', 'cached_input_tokens', 'cacheReadTokens')
  const input = n('inputTokens', 'promptTokens', 'input_tokens', 'promptTokenCount')
  return {
    input_tokens: Math.max(0, input - read),
    output_tokens: n('outputTokens', 'completionTokens', 'output_tokens', 'candidatesTokenCount') + n('thoughtTokens', 'thoughtsTokenCount', 'reasoningTokens'),
    cache_read_input_tokens: read,
    cache_creation_input_tokens: n('cachedWriteTokens', 'cacheWriteTokens'),
  }
}

// run is a turn of an agent on Antigravity.
export function antigravityRun(ws) {
  const send = (frame) => ws.readyState === ws.OPEN && ws.send(JSON.stringify(frame))
  const key = randomBytes(24).toString('hex')
  const calls = new Map() // the calls of Nexus's tools that wait for their results
  const waiting = [] // what Nexus said that the model has not read
  let start = null
  let agent = null // agy, as an ACP server, for this run
  let session = '' // agy's own name for the conversation
  let asked = 0
  let busy = false
  let ended = false
  let round = 0
  let text = '' // what the model is writing, not yet sent
  let last = ''
  let prefix = 'a0_'
  const called = new Map() // agy's tool calls under way, by its id for them

  const fail = (error) => {
    send({ type: 'error', error: String(error?.message ?? error).slice(-3000) })
    ws.close()
  }
  const assistant = (id, content, usage) => ({
    type: 'assistant',
    session_id: session,
    parent_tool_use_id: null,
    message: { id: prefix + id, role: 'assistant', content, usage: usage ?? { input_tokens: 0, output_tokens: 0, cache_read_input_tokens: 0, cache_creation_input_tokens: 0 } },
  })
  // flush sends what the model wrote so far, as one message.
  const flush = (usage) => {
    if (text.trim()) {
      last = text
      send({ type: 'message', message: assistant('t' + ++asked, [{ type: 'text', text }], usage) })
    } else if (usage) {
      send({ type: 'message', message: assistant('u' + ++asked, [], usage) })
    }
    text = ''
  }
  const result = (subtype, errors) =>
    send({ type: 'message', message: { type: 'result', subtype, is_error: subtype !== 'success', result: last, errors: errors ?? [], session_id: session, queued_turn_count: waiting.length } })

  ws.on('message', (raw) => {
    let m
    try {
      m = JSON.parse(raw)
    } catch {
      return
    }
    switch (m.type) {
      case 'start':
        if (start) return
        try {
          start = begin(m)
        } catch (error) {
          fail(error)
        }
        break
      case 'say':
        waiting.push(m)
        pump()
        break
      case 'result':
        calls.get(m.id)?.(m)
        calls.delete(m.id)
        break
      case 'interrupt':
        if (session) agent?.tell('session/cancel', { sessionId: session })
        break
      case 'end':
        ended = true
        pump()
        break
    }
  })
  ws.on('close', () => {
    // Nexus went away: nothing of the turn goes on without it.
    turns.delete(key)
    if (agent && start) {
      const { m } = start
      const done = agent.exited.then(() => ending.get(m.agent) === done && ending.delete(m.agent))
      ending.set(m.agent, done)
    }
    agent?.stop()
    for (const answer of calls.values()) answer({ error: true, text: 'Nexus went away before this call was answered.' })
    calls.clear()
  })

  function begin(m) {
    if (!slug(m.agent)) throw new Error('start: agent must be a slug')
    const home = homeOf(m.home)
    const work = join(data, 'antigravity-work', m.agent)
    session = typeof m.resume === 'string' ? m.resume : ''
    turns.set(key, {
      tools: m.tools ?? [],
      // A call of a tool of Nexus's: it is told as the model's, then asked of Nexus.
      call: (params) =>
        new Promise((resolve) => {
          flush()
          const id = ++asked
          const use = prefix + 'c' + id
          send({ type: 'message', message: assistant('c' + id, [{ type: 'tool_use', id: use, name: 'mcp__nexus__' + params.name, input: params.arguments ?? {} }]) })
          calls.set(id, (r) => {
            const content = [{ type: 'text', text: r.text || '(no output)' }]
            for (const i of r.images ?? []) content.push({ type: 'image', data: i.data, mimeType: i.media_type })
            send({ type: 'message', message: { type: 'user', session_id: session, parent_tool_use_id: null, message: { role: 'user', content: [{ type: 'tool_result', tool_use_id: use, content: r.text || '(no output)' }] } } })
            resolve({ content, isError: r.error === true })
          })
          send({ type: 'call', id, name: params.name, input: params.arguments ?? {}, meta: { toolUseId: use } })
        }),
    })
    return { m, home, work }
  }

  // open starts agy and its session: a new one, or the agent's own again.
  async function open() {
    const { m, home, work } = start
    const port = await listening
    // An agy that ends in less than this is waited for; one that hangs, not.
    await Promise.race([ending.get(m.agent), new Promise((resolve) => setTimeout(resolve, 15_000).unref())])
    let replaying = false // what agy tells of a conversation it loads is the past: not said again
    const mine = acp(home, work, {
      // If agy ends, the next prompt starts it again, on the same conversation.
      onExit: () => agent === mine && (agent = null),
      // agy asks before what its settings don't let it do: here, nothing of its own.
      onRequest: (method, params) => {
        if (method !== 'session/request_permission') return undefined
        const no = (params.options ?? []).find((o) => /reject/.test(o.kind ?? '')) ?? (params.options ?? []).find((o) => /deny|reject|no/i.test(`${o.optionId} ${o.name}`))
        return no ? { outcome: { outcome: 'selected', optionId: no.optionId } } : { outcome: { outcome: 'cancelled' } }
      },
      onNotice: (method, params) => {
        if (method !== 'session/update' || replaying) return
        const u = params.update ?? {}
        switch (u.sessionUpdate) {
          case 'agent_message_chunk':
            if (u.content?.type === 'text') text += u.content.text ?? ''
            break
          case 'tool_call':
          case 'tool_call_update': {
            // An update tells only what changed: the rest is in what came before.
            const was = called.get(u.toolCallId) ?? {}
            const c = { title: u.title ?? was.title ?? '', kind: u.kind ?? was.kind ?? 'tool', rawInput: u.rawInput ?? was.rawInput ?? {} }
            if (u.status === 'completed' || u.status === 'failed') called.delete(u.toolCallId)
            else if (u.toolCallId) called.set(u.toolCallId, c)
            // Its own tools, which are refused here, are told for whoever reads the turn; Nexus's are told by the call itself.
            if (u.status === 'failed' && !/nexus/i.test(`${c.title} ${JSON.stringify(c.rawInput)}`.slice(0, 2000))) {
              flush()
              const id = prefix + 'o' + ++asked
              send({ type: 'message', message: assistant('o' + asked, [{ type: 'tool_use', id, name: `antigravity_${c.kind}`, input: { title: c.title, ...c.rawInput } }]) })
              send({ type: 'message', message: { type: 'user', session_id: session, parent_tool_use_id: null, message: { role: 'user', content: [{ type: 'tool_result', tool_use_id: id, content: 'refused: here only the tools of Nexus run' }] } } })
            }
            break
          }
        }
      },
    })
    agent = mine
    await initialize(agent)
    const params = {
      cwd: work,
      mcpServers: [{ type: 'http', name: 'nexus', url: `http://127.0.0.1:${port}/mcp`, headers: [{ name: 'Authorization', value: `Bearer ${key}` }] }],
      // What the engine's owner wrote comes first: agy's own instructions stay, as it lets only add to them.
      _meta: { antigravity: { systemPrompt: { append: [m.instructions, m.system].filter((x) => typeof x === 'string' && x.trim()).join('\n\n') } } },
    }
    let opened
    if (session) {
      // Nexus starts a new conversation on these words, as it does for Claude Code's.
      const lost = (error) => (error.code === -32002 || /not found/i.test(error.message) ? new Error(`No conversation found: ${error.message}`) : error)
      try {
        opened = await agent.call('session/resume', { sessionId: session, ...params })
      } catch (error) {
        if (unsigned(error)) throw error
        if (lost(error) !== error) throw lost(error)
        // agy resumes only what it can read as it is; the rest it loads,
        // telling the whole conversation again, which was already told.
        replaying = true
        try {
          opened = await agent.call('session/load', { sessionId: session, ...params })
        } catch (again) {
          if (unsigned(again)) throw again
          // A conversation agy can read neither way is lost: a new one starts.
          throw lost(again) !== again || /read session|load/i.test(again.message) ? new Error(`No conversation found: ${again.message}`) : again
        } finally {
          replaying = false
        }
      }
    } else {
      opened = await agent.call('session/new', params)
      session = opened.sessionId
    }
    send({ type: 'message', message: { type: 'system', subtype: 'init', session_id: session } })
    // The model and the thinking level the engine asks for, when agy has them.
    const offered = options(opened)
    const model = pick(offered.model, m.model)
    if (m.model && !model && offered.model) throw new Error(`the plan has no model ${m.model}: it has ${offered.model.values.map((v) => v.value).join(', ')}`)
    if (model && model !== offered.model?.current) await agent.call('session/set_config_option', { sessionId: session, configId: 'model', value: model })
    const level = pick(offered.thought_level, m.effort)
    if (level && level !== offered.thought_level?.current) await agent.call('session/set_config_option', { sessionId: session, configId: 'thought_level', value: level })
  }

  // pump gives the model what Nexus said, a prompt at a time.
  function pump() {
    if (!start || busy) return
    if (waiting.length === 0) {
      if (ended) {
        send({ type: 'done' })
        ws.close()
      }
      return
    }
    busy = true
    go(waiting.splice(0))
      .catch(async (error) => {
        // Off the internet, agy can't renew its sign-in and says it has none.
        if (cut(String(error?.message)) || (unsigned(error) && !(await online('oauth2.googleapis.com')))) {
          return send({ type: 'message', message: { ...assistant('refused', []), error: 'unreachable' } })
        }
        if (unsigned(error)) return fail(new Error('the provider is not signed in to Google: sign in again on the Providers page'))
        fail(error)
      })
      .finally(() => {
        busy = false
        pump()
      })
  }

  async function go(said) {
    if (!agent) await open()
    prefix = `a${++round}_`
    const prompt = []
    const words = said.map((s) => s.text).filter(Boolean).join('\n\n')
    if (words) prompt.push({ type: 'text', text: words })
    for (const s of said) for (const image of s.images ?? []) prompt.push({ type: 'image', data: image.data, mimeType: image.media_type ?? 'image/png' })
    let answer
    try {
      answer = await agent.call('session/prompt', { sessionId: session, prompt })
    } catch (error) {
      if (unsigned(error)) throw error
      flush()
      const kind = why(error.message)
      if (kind) send({ type: 'message', message: { ...assistant('refused', []), error: kind } })
      else result('error_during_execution', [error.message])
      return
    }
    if (spent.test(text)) {
      // What the model wrote before it stays; the turn waits, and goes on when there is quota.
      text = text.replace(spent, '')
      flush(tokens(answer))
      send({ type: 'message', message: { ...assistant('refused', []), error: 'rate_limit' } })
      return
    }
    flush(tokens(answer))
    switch (answer.stopReason) {
      case 'cancelled':
        result('error_during_execution', ['interrupted'])
        break
      case 'refusal':
        result('error_during_execution', ['the model refused to go on'])
        break
      default: // end_turn, max_tokens, max_turn_requests
        result('success')
    }
  }
}

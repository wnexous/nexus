// Codex in the motor: how an engine of kind codex thinks. It is OpenAI's own
// agent, run by its own SDK (@openai/codex-sdk, which starts the codex
// command), on an OpenAI key or on the sign-in of a ChatGPT plan.
//
// Nexus speaks to it as it speaks to the Claude Agent SDK, on one WebSocket
// for each turn of an agent, and what Codex says is put in the same words:
// the messages Nexus reads are the ones of the Claude Agent SDK, so that
// Nexus keeps one way of following a turn. Nexus's tools reach the model as
// an MCP server that lives in this process, on a port that only this machine
// reaches, behind a token made for each turn.
//
// Codex has none of its own tools here: no shell, no patches, no web. An
// agent does its work with Nexus's tools, as on Nexus's own engine.
import { spawn } from 'node:child_process'
import { randomBytes } from 'node:crypto'
import { existsSync, mkdirSync, readFileSync, rmSync, writeFileSync } from 'node:fs'
import http from 'node:http'
import { dirname, join } from 'node:path'
import { fileURLToPath } from 'node:url'
import { Server } from '@modelcontextprotocol/sdk/server/index.js'
import { StreamableHTTPServerTransport } from '@modelcontextprotocol/sdk/server/streamableHttp.js'
import { CallToolRequestSchema, ListToolsRequestSchema } from '@modelcontextprotocol/sdk/types.js'
import { Codex } from '@openai/codex-sdk'
import { cut } from './network.mjs'

const data = process.env.NEXUS_ENGINE_DATA ?? '/data'
const sdkDir = dirname(fileURLToPath(import.meta.resolve('@openai/codex-sdk')))
export const codexVersion = JSON.parse(readFileSync(join(sdkDir, '..', 'package.json'), 'utf8')).version
// The codex command the SDK carries, for what the SDK has no call for.
const codexBin = fileURLToPath(import.meta.resolve('@openai/codex/bin/codex.js'))
const efforts = ['minimal', 'low', 'medium', 'high', 'xhigh', 'max']
// More of Codex's settings, as JSON, for whoever runs the motor: a model
// provider of another place that speaks the Responses API, above all.
const extra = JSON.parse(process.env.NEXUS_ENGINE_CODEX_CONFIG || '{}')

const slug = (s) => typeof s === 'string' && /^[a-z0-9][a-z0-9_-]*$/.test(s)

// home is where Codex keeps what is of one provider: its sign-in, and the
// conversations of the agents that run on it.
function homeOf(provider) {
  if (!slug(provider)) throw new Error('home must be the slug of a provider')
  const home = join(data, 'codex', provider)
  mkdirSync(home, { recursive: true, mode: 0o700 })
  return home
}

const base = (home) => ({ PATH: process.env.PATH, HOME: home, TZ: process.env.TZ ?? 'UTC', CODEX_HOME: home })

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
  // Each request stands alone: nothing of one is kept for the next.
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

// codexModels asks Codex which models it knows: the list it carries, which
// is not what an account may use, and changes with each version of it.
let models = null
export async function codexModels() {
  if (models && Date.now() - models.at < 10 * 60_000) return models.list
  const list = await new Promise((resolve, reject) => {
    const home = homeOf('models')
    const p = spawn(process.execPath, [codexBin, 'app-server'], { env: base(home), stdio: ['pipe', 'pipe', 'ignore'] })
    const timer = setTimeout(() => (p.kill(), reject(new Error('Codex took too long to list its models'))), 30_000)
    const say = (o) => p.stdin.write(JSON.stringify(o) + '\n')
    let buffer = ''
    p.on('error', reject)
    p.stdout.on('data', (chunk) => {
      buffer += chunk
      for (let i; (i = buffer.indexOf('\n')) >= 0; buffer = buffer.slice(i + 1)) {
        let m
        try {
          m = JSON.parse(buffer.slice(0, i))
        } catch {
          continue
        }
        if (m.id === 1) {
          say({ method: 'initialized' })
          say({ id: 2, method: 'model/list', params: {} })
        } else if (m.id === 2) {
          clearTimeout(timer)
          p.kill()
          if (!Array.isArray(m.result?.data)) return reject(new Error('Codex listed no models'))
          resolve(
            m.result.data.map((x) => ({
              id: x.model ?? x.id,
              name: x.displayName ?? x.id,
              default: x.isDefault === true,
              efforts: (x.supportedReasoningEfforts ?? []).map((e) => e.reasoningEffort ?? e).filter((e) => efforts.includes(e)),
            })),
          )
        }
      }
    })
    say({ id: 1, method: 'initialize', params: { clientInfo: { name: 'nexus', title: 'Nexus', version: '1' } } })
  })
  models = { at: Date.now(), list }
  return list
}

// why puts what went wrong with the model in the words Nexus knows: some of
// it passes, and the turn then waits and tries again.
function why(text) {
  if (/usage limit|rate limit|too many requests|\b429\b|quota/i.test(text)) return 'rate_limit'
  if (cut(text)) return 'unreachable'
  if (/\b5\d\d\b|overloaded|stream disconnected|timed? ?out|connection (reset|closed|refused)|temporarily/i.test(text)) return 'server_error'
  return ''
}

// run is a turn of an agent on Codex.
export function codexRun(ws) {
  const send = (frame) => ws.readyState === ws.OPEN && ws.send(JSON.stringify(frame))
  const key = randomBytes(24).toString('hex')
  const calls = new Map() // the calls of Nexus's tools that wait for their results
  const waiting = [] // what Nexus said that the model has not read
  let start = null
  let asked = 0
  let busy = false
  let ended = false
  let thread = '' // Codex's own name for the conversation
  let abort = null
  let round = 0
  let temp = ''

  const fail = (error) => {
    send({ type: 'error', error: String(error?.message ?? error).slice(-3000) })
    ws.close()
  }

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
        abort?.abort()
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
    abort?.abort()
    for (const answer of calls.values()) answer({ error: true, text: 'Nexus went away before this call was answered.' })
    calls.clear()
    if (temp) rmSync(temp, { recursive: true, force: true })
  })

  function begin(m) {
    if (!slug(m.agent)) throw new Error('start: agent must be a slug')
    const home = homeOf(m.home)
    const work = join(data, 'codex-work', m.agent)
    // What the engine's owner wrote takes the place of Codex's own
    // instructions, which Codex reads from a file.
    let instructions = ''
    if (typeof m.instructions === 'string' && m.instructions.trim()) {
      instructions = join(home, 'instructions', m.agent + '.md')
      mkdirSync(dirname(instructions), { recursive: true })
      writeFileSync(instructions, m.instructions)
    }
    mkdirSync(work, { recursive: true })
    thread = typeof m.resume === 'string' ? m.resume : ''
    turns.set(key, {
      tools: m.tools ?? [],
      call: (params) =>
        new Promise((resolve) => {
          const id = ++asked
          calls.set(id, (r) => {
            const content = [{ type: 'text', text: r.text || '(no output)' }]
            for (const i of r.images ?? []) content.push({ type: 'image', data: i.data, mimeType: i.media_type })
            resolve({ content, isError: r.error === true })
          })
          send({ type: 'call', id, name: params.name, input: params.arguments ?? {} })
        }),
    })
    return { m, home, work, instructions }
  }

  // pump gives the model what Nexus said, a round at a time: Codex reads
  // nothing new in the middle of one.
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
      .catch(fail)
      .finally(() => {
        busy = false
        pump()
      })
  }

  async function go(said) {
    const { m, home, work, instructions } = start
    const port = await listening
    const prefix = `c${++round}_`
    const codex = new Codex({
      env: { ...base(home), NEXUS_TOOLS_TOKEN: key, ...(m.auth ?? {}) },
      config: {
        developer_instructions: m.system ?? '',
        ...(instructions ? { model_instructions_file: instructions } : {}),
        features: { shell_tool: false, apps: false, plugins: false, image_generation: false, browser_use: false, computer_use: false },
        mcp_servers: {
          nexus: {
            url: `http://127.0.0.1:${port}/mcp`,
            bearer_token_env_var: 'NEXUS_TOOLS_TOKEN',
            default_tools_approval_mode: 'approve', // nobody is there to answer
            startup_timeout_sec: 20,
            tool_timeout_sec: 30 * 60,
            required: true,
          },
        },
        ...extra,
      },
    })
    const options = {
      model: m.model || undefined,
      modelReasoningEffort: efforts.includes(m.effort) ? m.effort : undefined,
      sandboxMode: 'read-only',
      workingDirectory: work,
      skipGitRepoCheck: true,
      approvalPolicy: 'never',
      webSearchMode: 'disabled',
      networkAccessEnabled: false,
    }
    // What was said, as one message: its texts, and its images as files, which is how Codex takes them.
    const input = []
    const text = said.map((s) => s.text).filter(Boolean).join('\n\n')
    if (text) input.push({ type: 'text', text })
    for (const s of said) {
      for (const image of s.images ?? []) {
        temp ||= join(home, 'tmp', 'nexus-' + key.slice(0, 16))
        mkdirSync(temp, { recursive: true })
        const path = join(temp, `${input.length}.${(image.media_type ?? 'image/png').split('/')[1] ?? 'png'}`)
        writeFileSync(path, Buffer.from(image.data, 'base64'))
        input.push({ type: 'local_image', path })
      }
    }

    // The last thing the model wrote is held until the next comes, for the
    // tokens of the round to go with the last message of it.
    let held = null
    let last = ''
    const assistant = (id, content, usage) => ({
      type: 'assistant',
      session_id: thread,
      parent_tool_use_id: null,
      message: { id: prefix + id, role: 'assistant', content, usage: usage ?? { input_tokens: 0, output_tokens: 0, cache_read_input_tokens: 0, cache_creation_input_tokens: 0 } },
    })
    const flush = (usage) => {
      if (held) send({ type: 'message', message: assistant(held.id, held.content, usage) })
      held = null
    }
    const result = (subtype, errors) => {
      send({
        type: 'message',
        message: { type: 'result', subtype, is_error: subtype !== 'success', result: last, errors: errors ?? [], session_id: thread, queued_turn_count: waiting.length },
      })
    }
    // A model that couldn't be called: what passes is told as the Claude Agent SDK tells it.
    const refused = (message) => {
      flush()
      const kind = why(message)
      if (kind) send({ type: 'message', message: { ...assistant('refused', []), error: kind } })
      else result('error_during_execution', [message])
    }
    // The tools Codex ran by itself, which here are none unless whoever runs the motor let them.
    const own = (item) => {
      switch (item.type) {
        case 'command_execution':
          return { name: 'shell', input: { command: item.command }, output: `${item.aggregated_output ?? ''}${item.exit_code == null ? '' : `\n(exit ${item.exit_code})`}` }
        case 'file_change':
          return { name: 'apply_patch', input: { changes: item.changes }, output: item.status }
        case 'web_search':
          return { name: 'web_search', input: { query: item.query }, output: '(searched)' }
      }
      return null
    }

    abort = new AbortController()
    const mine = thread ? codex.resumeThread(thread, options) : codex.startThread(options)
    try {
      const { events } = await mine.runStreamed(input, { signal: abort.signal })
      for await (const event of events) {
        const item = event.item
        switch (event.type) {
          case 'thread.started':
            thread = event.thread_id
            send({ type: 'message', message: { type: 'system', subtype: 'init', session_id: thread } })
            break
          case 'item.started':
            if (item.type === 'mcp_tool_call') {
              flush()
              const name = item.server === 'nexus' ? 'mcp__nexus__' + item.tool : `mcp__${item.server}__${item.tool}`
              send({ type: 'message', message: assistant(item.id, [{ type: 'tool_use', id: prefix + item.id, name, input: item.arguments ?? {} }]) })
            } else if (own(item)) {
              flush()
              send({ type: 'message', message: assistant(item.id, [{ type: 'tool_use', id: prefix + item.id, name: own(item).name, input: own(item).input }]) })
            }
            break
          case 'item.completed':
            if (item.type === 'agent_message') {
              flush()
              if (item.text?.trim()) {
                held = { id: item.id, content: [{ type: 'text', text: item.text }] }
                last = item.text
              }
            } else if (item.type === 'mcp_tool_call' || own(item)) {
              // What Nexus answered itself it has kept already: this is for the rest, and for a call that never reached it.
              const output = item.type === 'mcp_tool_call' ? (item.error?.message ? 'error: ' + item.error.message : (item.result?.content ?? []).map((c) => c.text ?? `(${c.type})`).join('\n')) : own(item).output
              send({
                type: 'message',
                message: { type: 'user', session_id: thread, parent_tool_use_id: null, message: { role: 'user', content: [{ type: 'tool_result', tool_use_id: prefix + item.id, content: output || '(no output)' }] } },
              })
            } else if (item.type === 'error' && item.message) {
              console.error(`codex: ${m.agent}: ${item.message}`)
            }
            break
          case 'turn.completed': {
            const u = event.usage ?? {}
            const cached = u.cached_input_tokens ?? 0
            flush({ input_tokens: Math.max(0, (u.input_tokens ?? 0) - cached), output_tokens: u.output_tokens ?? 0, cache_read_input_tokens: cached, cache_creation_input_tokens: 0 })
            result('success')
            break
          }
          case 'turn.failed':
            refused(event.error?.message ?? 'the turn failed')
            break
          case 'error':
            // Codex tells of what it tries again by itself, too: what ends the round comes as a failed turn, or as the end of the command.
            console.error(`codex: ${m.agent}: ${event.message}`)
            break
        }
      }
    } catch (error) {
      if (abort.signal.aborted) {
        flush()
        result('error_during_execution', ['interrupted'])
        return
      }
      refused(String(error?.message ?? error))
    } finally {
      abort = null
    }
  }
}

// signIn starts the sign-in of a ChatGPT plan for a provider, by a code that
// a person types at OpenAI's page: Codex's own "codex login --device-auth".
// It answers the page and the code, and goes on waiting for the person.
const signing = new Map()
export function codexSignIn(provider) {
  const home = homeOf(provider)
  const running = signing.get(provider)
  if (running) return running.shown
  const p = spawn(process.execPath, [codexBin, 'login', '--device-auth'], { env: base(home), stdio: ['ignore', 'pipe', 'pipe'] })
  let text = ''
  const shown = new Promise((resolve, reject) => {
    const look = (chunk) => {
      text = (text + chunk).slice(-4000)
      const plain = text.replace(/\x1b\[[0-9;]*[A-Za-z]/g, '')
      const url = plain.match(/https:\/\/\S+/)?.[0]
      const code = plain.match(/\b[A-Z0-9]{4,5}-[A-Z0-9]{4,5}\b/)?.[0]
      if (url && code) resolve({ url, code })
    }
    p.stdout.on('data', look)
    p.stderr.on('data', look)
    p.on('error', reject)
    p.on('exit', (status) => {
      signing.delete(provider)
      reject(new Error(`Codex's sign-in ended (${status}): ${text.replace(/\x1b\[[0-9;]*[A-Za-z]/g, '').trim().slice(-600)}`))
    })
  })
  shown.catch(() => {})
  signing.set(provider, { shown, p })
  setTimeout(() => p.kill(), 16 * 60_000).unref() // a code lasts a quarter of an hour
  return shown
}

// codexAccount tells whether a provider is signed in, in Codex's own words.
export function codexAccount(provider) {
  const home = homeOf(provider)
  return new Promise((resolve, reject) => {
    const p = spawn(process.execPath, [codexBin, 'login', 'status'], { env: base(home), stdio: ['ignore', 'pipe', 'pipe'] })
    let text = ''
    p.stdout.on('data', (chunk) => (text += chunk))
    p.stderr.on('data', (chunk) => (text += chunk))
    p.on('error', reject)
    p.on('exit', () => {
      const said = text.replace(/\x1b\[[0-9;]*[A-Za-z]/g, '').split('\n').filter((line) => line.trim() && !line.startsWith('WARNING')).join(' ').trim()
      resolve({ signed_in: /logged in/i.test(said) && !/not logged in/i.test(said), status: said.slice(0, 300), signing: signing.has(provider) })
    })
  })
}

// codexSignOut forgets the sign-in of a provider.
export function codexSignOut(provider) {
  const home = homeOf(provider)
  signing.get(provider)?.p.kill()
  return new Promise((resolve, reject) => {
    const p = spawn(process.execPath, [codexBin, 'logout'], { env: base(home), stdio: 'ignore' })
    p.on('error', reject)
    p.on('exit', () => resolve({ ok: true }))
  })
}

// told are the limits of a ChatGPT plan, in Nexus's words: a window is named
// by how long it lasts, and a limit of its own by its name too.
export function told(said) {
  const long = (minutes) => (minutes === 300 ? 'five_hour' : minutes === 10080 ? 'seven_day' : `minutes:${minutes ?? 0}`)
  const main = said?.rateLimits
  const others = Object.values(said?.rateLimitsByLimitId ?? {}).filter((l) => l?.limitName && l.limitId !== main?.limitId)
  return [main, ...others].flatMap((l) =>
    [l?.primary, l?.secondary].flatMap((w) =>
      w ? [{ name: l === main ? long(w.windowDurationMins) : `${long(w.windowDurationMins)}:${l.limitName}`, used: w.usedPercent / 100, status: '', resets_at: Math.round(w.resetsAt ?? 0) }] : [],
    ),
  )
}

// codexLimits asks how much of a provider's plan is used, of Codex's own
// server for programs (codex app-server): no model is called.
export async function codexLimits(provider) {
  const home = homeOf(provider)
  if (!existsSync(join(home, 'auth.json'))) return { signed_in: false, account: '', limits: [] }
  const p = spawn(process.execPath, [codexBin, 'app-server'], { cwd: home, env: base(home), stdio: ['pipe', 'pipe', 'ignore'] })
  const timer = setTimeout(() => p.kill(), 45_000)
  const waiting = new Map()
  const ended = new Promise((_, reject) => {
    p.on('error', reject)
    p.on('exit', () => reject(new Error("Codex ended before it told the plan's limits")))
  })
  ended.catch(() => {})
  p.stdin.on('error', () => {})
  let text = ''
  p.stdout.on('data', (chunk) => {
    const lines = (text + chunk).split('\n')
    text = lines.pop()
    for (const line of lines) {
      if (!line.trim()) continue
      const m = JSON.parse(line)
      waiting.get(m.id)?.(m)
    }
  })
  let last = 0
  const ask = (method, params) => {
    const id = ++last
    const answer = new Promise((resolve, reject) => waiting.set(id, (m) => (m.error ? reject(new Error(m.error.message)) : resolve(m.result))))
    p.stdin.write(JSON.stringify({ id, method, params }) + '\n')
    return Promise.race([answer, ended])
  }
  try {
    await ask('initialize', { clientInfo: { name: 'nexus', title: 'Nexus', version: '1' } })
    p.stdin.write(JSON.stringify({ method: 'initialized' }) + '\n')
    const limits = told(await ask('account/rateLimits/read'))
    const { account } = await ask('account/read', {})
    return { signed_in: true, account: account?.email ?? '', limits }
  } finally {
    clearTimeout(timer)
    p.kill()
  }
}

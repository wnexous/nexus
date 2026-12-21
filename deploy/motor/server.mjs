// The motor: it runs the engines that are not Nexus's own. This file is the
// Claude Agent SDK, which is how an engine of kind claude thinks; codex.mjs
// is OpenAI's Codex, for an engine of kind codex; opencode.mjs is OpenCode,
// for one of kind opencode; antigravity.mjs is Google's Antigravity (agy),
// for one of kind antigravity. Nexus calls it, never the other way: one WebSocket
// for each turn of an agent, on which Nexus says what the agent is and what
// arrived, and gets back what the model said and the tools it called. The
// tools are Nexus's own, served to the model as an MCP server that lives in
// this process: a call comes here, goes to Nexus on the same socket, and its
// result comes back the same way.
//
// An agent with no environment runs here, with none of Claude Code's own
// tools: only Nexus's. An agent with an environment runs there: this process
// asks Nexus to start Claude Code on that machine (Nexus has the SSH) and only
// carries its input and output.
//
// It holds nothing of Nexus: no database, no files, no keys but the token of
// the model, which comes with each turn and is kept only in the memory of
// that turn's process.
import { createHash, timingSafeEqual } from 'node:crypto'
import { EventEmitter } from 'node:events'
import { mkdirSync, readFileSync } from 'node:fs'
import http from 'node:http'
import { dirname, join } from 'node:path'
import { PassThrough } from 'node:stream'
import { fileURLToPath } from 'node:url'
import { McpServer } from '@modelcontextprotocol/sdk/server/mcp.js'
import { CallToolRequestSchema, ListToolsRequestSchema } from '@modelcontextprotocol/sdk/types.js'
import { WebSocketServer } from 'ws'

const token = process.env.NEXUS_ENGINE_TOKEN ?? ''
const data = process.env.NEXUS_ENGINE_DATA ?? '/data'
const port = Number(process.env.NEXUS_ENGINE_PORT ?? 9444)
if (token.length < 16) {
  console.error('NEXUS_ENGINE_TOKEN must be set, with 16 characters or more')
  process.exit(2)
}

// Each engine is loaded by itself, and is the newest there was when this was
// built: one whose SDK no longer loads leaves the others running, and Nexus
// is told why it is out.
const errors = {}
async function load(name, from) {
  try {
    return await from()
  } catch (error) {
    errors[name] = String(error?.message ?? error).slice(0, 500)
    console.error(`motor: the engine ${name} doesn't load: ${errors[name]}`)
    return null
  }
}
const claudeSDK = await load('claude', () => import('@anthropic-ai/claude-agent-sdk'))
const codex = await load('codex', () => import('./codex.mjs'))
// OpenCode has a folder of its own, with what it needs installed beside it: see the Dockerfile.
const opencode = await load('opencode', () => import('./opencode/opencode.mjs'))
// Antigravity is Google's agy command, which the image installs.
const antigravity = await load('antigravity', () => import('./antigravity.mjs'))

// What this is made of, for Nexus to tell: the SDK, and the Claude Code it
// carries, which is the version an environment must have; and Codex.
const versions = { sdk: '', claude: '', codex: codex?.codexVersion ?? '', opencode: opencode?.opencodeVersion ?? '', antigravity: antigravity?.antigravityVersion ?? '' }
if (claudeSDK) {
  const sdk = JSON.parse(readFileSync(join(dirname(fileURLToPath(import.meta.resolve('@anthropic-ai/claude-agent-sdk'))), 'package.json'), 'utf8'))
  versions.sdk = sdk.version
  versions.claude = sdk.claudeCodeVersion
}

// Claude Code's own tools, which an agent has where it works: those that do
// the work on that machine, its commands and its files, and nothing that
// Nexus does itself. So no fetching of pages (web_fetch), no subagents, whose
// work no turn's page shows (other agents, tasks), no list of its own (plan)
// and no skills of its own (Nexus's skills). The web search stays: Nexus has
// none. All are let through without asking: nobody is there to answer, and
// the environment is the agent's to work in.
const builtin = ['Bash', 'Read', 'Edit', 'Write', 'Glob', 'Grep', 'NotebookEdit', 'WebSearch']

// ownBrowser is a command that opens, installs or looks for a browser of the
// machine's own, where a web page is Nexus's browser's to open: the one the
// owner sees and can take over. Running a project's own tests with
// Playwright stays allowed. It is a guard against the usual ways, not a wall:
// a script that opens one from a file isn't seen.
const ownBrowser =
  /\b(playwright|puppeteer|pyppeteer|selenium|webdriver|chromedriver|geckodriver|msedgedriver|chromium(-browser)?|google-chrome(-stable)?|chrome-headless-shell|headless[_-]?chrome|firefox|msedge|ms-playwright|agent-browser|lightpanda)\b/i
const notOwnBrowser =
  "Not done: here a web page is opened only in Nexus's browser, which the owner sees and can take over. Use mcp__nexus__browser_open, then browser_read, " +
  'browser_click, browser_type, browser_mouse and browser_see; or mcp__nexus__web_fetch to just read a page. Never install, run or look for a browser of ' +
  "this machine's own (Playwright, Puppeteer, Selenium, Chrome, Chromium, Firefox). A project's own tests may run with `playwright test`."
const hooks = {
  PreToolUse: [
    {
      matcher: 'Bash',
      hooks: [
        async (input) => {
          const command = String(input?.tool_input?.command ?? '').replace(/\bplaywright\s+test\b/gi, '')
          if (!ownBrowser.test(command)) return { continue: true }
          return { hookSpecificOutput: { hookEventName: 'PreToolUse', permissionDecision: 'deny', permissionDecisionReason: notOwnBrowser } }
        },
      ],
    },
  ],
}
const efforts = ['low', 'medium', 'high', 'xhigh', 'max']

// settings are Claude Code's own that an agent of Nexus runs with. No memory
// of Claude Code's own (auto-memory, and its consolidation): an agent's
// memory is Nexus's files, which people see and plug into agents; a second
// one, hidden on the machine, said other things, and each note written there
// changed the prompt and so lost the cache.
const settings = { autoMemoryEnabled: false, autoDreamEnabled: false }

function authorized(req) {
  const given = Buffer.from((req.headers.authorization ?? '').replace(/^Bearer /, ''))
  const want = Buffer.from(token)
  return given.length === want.length && timingSafeEqual(given, want)
}

// What Nexus asks about an engine besides a turn: its models, and the
// sign-in of a person's plan, which is kept here, for a provider (home).
// Codex's is a ChatGPT plan, Antigravity's a Google AI plan.
const asks = {
  'GET /v1/codex/models': ['codex', () => codex.codexModels()],
  'GET /v1/codex/account': ['codex', (q) => codex.codexAccount(q.home)],
  'POST /v1/codex/login': ['codex', (q) => codex.codexSignIn(q.home)],
  'POST /v1/codex/logout': ['codex', (q) => codex.codexSignOut(q.home)],
  'GET /v1/antigravity/models': ['antigravity', (q) => antigravity.antigravityModels(q.home)],
  'GET /v1/antigravity/account': ['antigravity', (q) => antigravity.antigravityAccount(q.home)],
  'POST /v1/antigravity/login': ['antigravity', (q) => antigravity.antigravitySignIn(q.home)],
  'POST /v1/antigravity/login/code': ['antigravity', (q, body) => antigravity.antigravityCode(q.home, body.code)],
  'POST /v1/antigravity/logout': ['antigravity', (q) => antigravity.antigravitySignOut(q.home)],
}
const loaded = { codex: () => codex, antigravity: () => antigravity }

// body reads a small JSON body, or nothing.
async function body(req) {
  let text = ''
  for await (const chunk of req) {
    text += chunk
    if (text.length > 64 << 10) throw new Error('the body is too big')
  }
  return text ? JSON.parse(text) : {}
}

const server = http.createServer((req, res) => {
  const url = new URL(req.url, 'http://motor')
  const [name, ask] = asks[`${req.method} ${url.pathname}`] ?? []
  const json = (status, body) => res.writeHead(status, { 'Content-Type': 'application/json' }).end(JSON.stringify(body))
  if (!authorized(req)) {
    res.writeHead(401).end()
  } else if (req.method === 'GET' && url.pathname === '/v1/health') {
    json(200, { ok: true, ...versions, errors, runs: wss.clients.size })
  } else if (ask && !loaded[name]()) {
    json(503, { error: `${name} doesn't load in the motor: ${errors[name]}` })
  } else if (ask) {
    body(req)
      .then((given) => ask(Object.fromEntries(url.searchParams), given))
      .then(
        (out) => json(200, out),
        (error) => json(500, { error: String(error?.message ?? error) }),
      )
  } else {
    res.writeHead(404).end()
  }
})
const wss = new WebSocketServer({ noServer: true, maxPayload: 64 << 20 })
// out answers a run of an engine that didn't load.
const out = (name) => (ws) => {
  ws.send(JSON.stringify({ type: 'error', error: `the engine ${name} doesn't load in the motor: ${errors[name]}` }))
  ws.close()
}
const kinds = {
  '/v1/run': claudeSDK ? run : out('claude'),
  '/v1/codex/run': codex ? codex.codexRun : out('codex'),
  '/v1/opencode/run': opencode ? opencode.opencodeRun : out('opencode'),
  '/v1/antigravity/run': antigravity ? antigravity.antigravityRun : out('antigravity'),
}
server.on('upgrade', (req, socket, head) => {
  if (!authorized(req) || !kinds[req.url]) {
    socket.write('HTTP/1.1 401 Unauthorized\r\n\r\n')
    socket.destroy()
    return
  }
  wss.handleUpgrade(req, socket, head, kinds[req.url])
})
server.listen(port, () => console.log(`motor: listening on :${port}, Agent SDK ${versions.sdk}, Claude Code ${versions.claude}, Codex ${versions.codex}, OpenCode ${versions.opencode}, Antigravity ${versions.antigravity}`))
process.on('SIGTERM', () => {
  for (const ws of wss.clients) ws.close(1001)
  server.close(() => process.exit(0))
  setTimeout(() => process.exit(0), 5000).unref()
})

// Channel is what Nexus says to the model, as it comes: the SDK reads it for
// as long as the turn may go on.
class Channel {
  #items = []
  #wake = null
  #done = false
  push(item) {
    this.#items.push(item)
    this.#wake?.()
  }
  end() {
    this.#done = true
    this.#wake?.()
  }
  async *[Symbol.asyncIterator]() {
    for (;;) {
      if (this.#items.length > 0) yield this.#items.shift()
      else if (this.#done) return
      else await new Promise((wake) => (this.#wake = wake))
      this.#wake = null
    }
  }
}

// parts are a text and images as the blocks of a message, or of a tool's result.
function parts(text, images, image) {
  const out = []
  if (text) out.push({ type: 'text', text })
  for (const i of images ?? []) out.push(image(i))
  return out
}

// A Claude plan has limits, of five hours and of a week, and Nexus shows how
// they are. Claude Code tells of one when it hears of it from the model's
// servers, often without the part used (heard); and it may be asked of all,
// which calls no model but works only with a token that may see the account
// (told). It is asked at most every five minutes for a token, and every six
// hours for one that may not.
const heard = (i) =>
  /^(five_hour|seven_day)/.test(i?.rateLimitType ?? '') && i.rateLimitType !== 'seven_day_overage_included'
    ? [{ name: i.rateLimitType, used: i.utilization ?? null, status: i.status ?? '', resets_at: Math.round(i.resetsAt ?? 0) }]
    : []
function told(limits) {
  const one = (name, w) => (w && w.utilization != null ? [{ name, used: (w.utilization_precise ?? w.utilization) / 100, status: '', resets_at: Math.round(Date.parse(w.resets_at) / 1000) || 0 }] : [])
  return [
    ...['five_hour', 'seven_day', 'seven_day_opus', 'seven_day_sonnet'].flatMap((name) => one(name, limits?.[name])),
    ...(limits?.model_scoped ?? []).flatMap((w) => one('model:' + w.display_name, w)),
  ]
}
const nextAsk = new Map() // by the token's hash
async function askLimits(q, token) {
  const id = createHash('sha256').update(token).digest('hex')
  if (Date.now() < (nextAsk.get(id) ?? 0)) return []
  nextAsk.set(id, Date.now() + 5 * 60_000)
  const said = await q.usage_EXPERIMENTAL_MAY_CHANGE_DO_NOT_RELY_ON_THIS_API_YET({ skipBehaviors: true })
  if (!said?.rate_limits_available) {
    nextAsk.set(id, Date.now() + 6 * 60 * 60_000)
    console.log("motor: a plan's token may not see its limits; what the turns tell of them is still kept")
  }
  return told(said?.rate_limits)
}

function run(ws) {
  const send = (frame) => ws.readyState === ws.OPEN && ws.send(JSON.stringify(frame))
  const input = new Channel()
  const calls = new Map() // the calls of Nexus's tools that wait for their results
  let started = false
  let asked = 0
  let q = null // the query
  let proc = null // Claude Code where the agent works, which Nexus started
  let stderr = ''

  const fail = (error) => {
    const text = String(error?.message ?? error)
    send({ type: 'error', error: stderr.trim() ? `${text}\n${stderr.trim().slice(-2000)}` : text })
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
        if (started) return
        started = true
        begin(m).catch(fail)
        break
      case 'say':
        input.push({
          type: 'user',
          parent_tool_use_id: null,
          message: {
            role: 'user',
            content: parts(m.text, m.images, (i) => ({ type: 'image', source: { type: 'base64', media_type: i.media_type, data: i.data } })),
          },
        })
        break
      case 'result':
        calls.get(m.id)?.(m)
        calls.delete(m.id)
        break
      case 'interrupt':
        q?.interrupt().catch(() => {})
        break
      case 'end':
        input.end()
        break
      case 'proc_out':
        proc?.out(m.data)
        break
      case 'proc_exit':
        proc?.exit(m.code ?? 1)
        break
    }
  })
  ws.on('close', () => {
    // Nexus went away: nothing of the turn goes on without it.
    input.end()
    for (const answer of calls.values()) answer({ error: true, text: 'Nexus went away before this call was answered.' })
    calls.clear()
    proc?.exit(143)
    q?.close()
  })

  // nexus is the MCP server of Nexus's tools, with their schemas as Nexus
  // wrote them.
  function nexus(tools) {
    const mcp = new McpServer({ name: 'nexus', version: '1' }, { capabilities: { tools: {} } })
    mcp.server.setRequestHandler(ListToolsRequestSchema, async () => ({
      tools: tools.map((t) => ({ name: t.name, description: t.description, inputSchema: t.schema })),
    }))
    mcp.server.setRequestHandler(
      CallToolRequestSchema,
      (request) =>
        new Promise((resolve) => {
          const id = ++asked
          calls.set(id, (m) =>
            resolve({
              content: parts(m.text || '(no output)', m.images, (i) => ({ type: 'image', data: i.data, mimeType: i.media_type })),
              isError: m.error === true,
            }),
          )
          send({ type: 'call', id, name: request.params.name, input: request.params.arguments ?? {}, meta: request.params._meta })
        }),
    )
    return { type: 'sdk', name: 'nexus', instance: mcp, timeout: 30 * 60_000 }
  }

  // elsewhere starts Claude Code where the agent works: Nexus runs it there,
  // and this is the process as the SDK sees it.
  function elsewhere(spawned) {
    const events = new EventEmitter()
    const stdin = new PassThrough()
    const stdout = new PassThrough()
    const p = {
      stdin,
      stdout,
      killed: false,
      exitCode: null,
      kill(signal) {
        p.killed = true
        send({ type: 'proc_kill', signal })
        return true
      },
      on: (event, listener) => void events.on(event, listener),
      once: (event, listener) => void events.once(event, listener),
      off: (event, listener) => void events.off(event, listener),
    }
    stdin.on('data', (chunk) => send({ type: 'proc_in', data: chunk.toString('base64') }))
    stdin.on('end', () => send({ type: 'proc_end' }))
    spawned.signal.addEventListener('abort', () => p.exitCode === null && p.kill('SIGTERM'))
    proc = {
      out: (chunk) => stdout.write(Buffer.from(chunk, 'base64')),
      exit(code) {
        if (p.exitCode !== null) return
        p.exitCode = code
        stdout.end()
        events.emit('exit', code, null)
      },
    }
    // Only what the SDK and the model's account need goes there: nothing of
    // this machine's own.
    const env = {}
    for (const [name, value] of Object.entries(spawned.env)) {
      if (/^(CLAUDE_|ANTHROPIC_|MCP_|DISABLE_|ENABLE_|MAX_|API_)/.test(name) && typeof value === 'string' && !/[\r\n]/.test(value)) env[name] = value
    }
    send({ type: 'spawn', args: spawned.args, env })
    return p
  }

  async function begin(m) {
    if (!/^[a-z0-9][a-z0-9_-]*$/.test(m.agent ?? '')) throw new Error('start: agent must be a slug')
    const there = m.place != null
    const options = {
      model: m.model || undefined,
      effort: efforts.includes(m.effort) ? m.effort : undefined,
      resume: m.resume || undefined,
      mcpServers: { nexus: nexus(m.tools ?? []) },
      strictMcpConfig: true,
      permissionMode: 'dontAsk',
      stderr: (text) => (stderr = (stderr + text).slice(-8000)),
    }
    if (there) {
      // Where the agent works: Claude Code's tools for the work there, in its
      // folder, with what that folder says of itself (CLAUDE.md, .claude/).
      options.tools = builtin
      options.allowedTools = [...builtin, 'mcp__nexus']
      options.hooks = hooks
      // Claude Code's own instructions, and Nexus's after them; or, if the
      // engine's owner wrote some, those in their place. The prompt is
      // recorded once for the conversation (snapshot) and sent as it was
      // at every turn: rendered again at each launch, Claude Code's own
      // words could change between two turns, and the whole conversation
      // was written to the cache again. What Nexus says there that changes
      // later is told in a message (internal/agent, promptNote).
      options.systemPrompt = m.instructions
        ? { type: 'custom', prompt: m.instructions + '\n\n' + (m.system ?? ''), snapshot: true }
        : { type: 'preset', preset: 'claude_code', append: m.system ?? '', snapshot: true }
      options.settingSources = ['project']
      options.settings = settings
      options.cwd = m.place.dir || undefined
      options.env = { ...m.auth }
      options.pathToClaudeCodeExecutable = 'claude'
      options.spawnClaudeCodeProcess = elsewhere
    } else {
      // Nowhere: the model and Nexus's tools, and no way to touch this machine.
      const home = join(data, 'agents', m.agent)
      mkdirSync(join(home, 'work'), { recursive: true })
      options.tools = []
      options.allowedTools = ['mcp__nexus']
      options.systemPrompt = { type: 'custom', prompt: (m.instructions ? m.instructions + '\n\n' : '') + (m.system ?? ''), snapshot: true }
      options.settingSources = []
      options.settings = settings
      options.cwd = join(home, 'work')
      options.env = { PATH: process.env.PATH, HOME: home, TZ: process.env.TZ, CLAUDE_CONFIG_DIR: join(home, 'claude'), ...m.auth }
    }
    q = claudeSDK.query({ prompt: input, options })
    const plan = m.auth?.CLAUDE_CODE_OAUTH_TOKEN
    const limits = (list) => list.length > 0 && send({ type: 'limits', limits: list })
    let looked = !plan
    for await (const message of q) {
      if (message.type === 'rate_limit_event') limits(heard(message.rate_limit_info))
      else send({ type: 'message', message })
      if (looked || message.type !== 'assistant') continue
      looked = true // beside the turn, which never waits for it
      askLimits(q, plan).then(limits, (error) => console.error(`motor: the plan's limits: ${String(error?.message ?? error).slice(0, 200)}`))
    }
    send({ type: 'done' })
    ws.close()
  }
}

// OpenCode in the motor: how an engine of kind opencode thinks. It is the
// open agent of that name, run by its own SDK (@opencode/sdk), in this
// process, on a provider's API by a key: Anthropic's own, or one that speaks
// as OpenAI's chat completions do.
//
// Nexus speaks to it as it speaks to the Claude Agent SDK, on one WebSocket
// for each turn of an agent, and what OpenCode says is put in the same
// words. Each turn has a host of OpenCode of its own, made for it and closed
// with it, over the agent's own database of conversations: so the provider,
// its key, the model and Nexus's tools are those of that turn alone, and the
// key is kept nowhere but in the memory of the turn.
//
// OpenCode has none of its own tools here: no shell, no patches, no web, no
// subagents. An agent does its work with Nexus's tools, as on Nexus's own
// engine. And nothing of this machine's files reaches it: no config of
// OpenCode, no AGENTS.md.
import { mkdirSync, readFileSync } from 'node:fs'
import { dirname, join } from 'node:path'
import { fileURLToPath } from 'node:url'
import { cut } from './network.mjs'

const data = process.env.NEXUS_ENGINE_DATA ?? '/data'
const root = join(data, 'opencode')
// Where OpenCode keeps what is its own, which it decides when it is loaded:
// in the motor's disk, and nowhere in a home.
for (const [name, dir] of Object.entries({ XDG_DATA_HOME: 'data', XDG_CACHE_HOME: 'cache', XDG_CONFIG_HOME: 'config', XDG_STATE_HOME: 'state' })) {
  process.env[name] = join(root, 'xdg', dir)
  mkdirSync(process.env[name], { recursive: true })
}
const { OpenCode } = await import('@opencode/sdk')
const { Plugin } = await import('@opencode/plugin')

export const opencodeVersion = JSON.parse(readFileSync(join(dirname(fileURLToPath(import.meta.resolve('@opencode/sdk'))), '..', 'package.json'), 'utf8')).version
// More of OpenCode's config, as JSON, for whoever runs the motor: each key
// replaces the one this file would write.
const extra = JSON.parse(process.env.NEXUS_ENGINE_OPENCODE_CONFIG || '{}')

const slug = (s) => typeof s === 'string' && /^[a-z0-9][a-z0-9_-]*$/.test(s)
const sleep = (ms) => new Promise((done) => setTimeout(done, ms))

// run is a turn of an agent on OpenCode.
export function opencodeRun(ws) {
  const send = (frame) => ws.readyState === ws.OPEN && ws.send(JSON.stringify(frame))
  const calls = new Map() // the calls of Nexus's tools that wait for their results
  const early = [] // what Nexus said before the host was ready
  const names = new Map() // of the tools the model is calling, by the id of each call
  const writing = new Set() // the messages of the model whose text has not ended
  const held = [] // the calls that came before the text they follow had ended
  let unread = 0 // what Nexus said that the model has not read yet
  let started = false
  let asked = 0
  let host = null
  let session = '' // OpenCode's own name for the conversation
  let mine = false // whether Nexus asked for what the host is running
  let running = false
  let ended = false
  let closed = false
  let last = ''
  let stop = null // ends the reading of the host's events

  const fail = (error) => {
    send({ type: 'error', error: String(error?.message ?? error).slice(-3000) })
    ws.close()
  }
  const message = (message) => send({ type: 'message', message })
  const assistant = (id, content, usage) => ({
    type: 'assistant',
    session_id: session,
    parent_tool_use_id: null,
    message: { id, role: 'assistant', content, usage: usage ?? { input_tokens: 0, output_tokens: 0, cache_read_input_tokens: 0, cache_creation_input_tokens: 0 } },
  })
  const result = (subtype, errors, status) =>
    message({ type: 'result', subtype, is_error: subtype !== 'success', result: last, errors: errors ?? [], session_id: session, queued_turn_count: unread, api_error_status: status ?? null })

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
        if (session && host) say(m).catch(fail)
        else early.push(m)
        break
      case 'result':
        calls.get(m.id)?.(m)
        calls.delete(m.id)
        break
      case 'interrupt':
        if (host && session) host.sessions.interrupt({ sessionID: session }).catch(() => {})
        break
      case 'end':
        ended = true
        finish()
        break
    }
  })
  ws.on('close', () => {
    // Nexus went away: nothing of the turn goes on without it.
    closed = true
    for (const answer of calls.values()) answer({ error: true, text: 'Nexus went away before this call was answered.' })
    calls.clear()
    stop?.abort()
    const h = host
    host = null
    if (h) {
      Promise.resolve(session ? h.sessions.interrupt({ sessionID: session }) : null)
        .catch(() => {})
        .then(() => h.close())
        .catch(() => {})
    }
  })

  // finish ends the run once Nexus has no more to say and the model no more to do.
  function finish() {
    if (ended && !running && unread === 0 && early.length === 0) {
      send({ type: 'done' })
      ws.close()
    }
  }

  async function say(m) {
    mine = true
    const files = (m.images ?? []).map((image, i) => ({ uri: `data:${image.media_type};base64,${image.data}`, name: `image-${i + 1}.${(image.media_type ?? 'image/png').split('/')[1] ?? 'png'}` }))
    // What arrives while the model works is read at its next step.
    unread++
    try {
      await host.sessions.prompt({ sessionID: session, text: m.text ?? '', ...(files.length ? { files } : {}), delivery: 'steer' })
    } catch (error) {
      unread--
      throw error
    }
  }

  async function begin(m) {
    if (!slug(m.agent)) throw new Error('start: agent must be a slug')
    const key = m.auth?.key
    if (!key) throw new Error('start: the provider has no key')
    const anthropic = m.provider?.kind === 'anthropic'
    const provider = anthropic ? 'anthropic' : 'nexus'
    const work = join(root, 'work', m.agent)
    mkdirSync(work, { recursive: true })
    mkdirSync(join(root, 'agents'), { recursive: true })
    const tools = m.tools ?? []
    const effort = typeof m.effort === 'string' ? m.effort : ''
    const config = {
      default_agent: 'nexus',
      // Only the provider of this turn: OpenCode has a free one of its own, which would otherwise be there.
      policies: [
        { action: 'provider.use', resource: '*', effect: 'deny' },
        { action: 'provider.use', resource: provider, effect: 'allow' },
      ],
      providers: anthropic
        ? { anthropic: { settings: { apiKey: key } } }
        : {
            nexus: {
              name: 'Nexus',
              package: '@opencode/ai/providers/openai-compatible',
              settings: { baseURL: m.provider?.base_url, apiKey: key },
              models: { [m.model]: effort ? { variants: [{ id: effort, body: { reasoning_effort: effort } }] } : {} },
            },
          },
      agents: {
        nexus: {
          mode: 'primary',
          description: 'An agent of Nexus',
          // The last rule that fits wins: nothing but Nexus's tools, and nothing that would ask a person, who isn't there.
          permissions: [{ action: '*', resource: '*', effect: 'deny' }, ...tools.map((t) => ({ action: t.name, resource: '*', effect: 'allow' }))],
        },
      },
      ...extra,
    }
    const plugin = Plugin.define({
      id: 'nexus.motor',
      setup: async (ctx) => {
        await ctx.tool.transform((list) => {
          for (const tool of list.list()) list.remove(tool.id)
          for (const t of tools) {
            list.add({
              name: t.name,
              description: t.description,
              input: t.schema,
              options: { codemode: false }, // a tool the model calls itself, not one behind OpenCode's code mode
              execute: (input, context) =>
                new Promise((resolve) => {
                  const id = ++asked
                  calls.set(id, (r) => {
                    const content = [{ type: 'text', text: (r.error === true && !String(r.text).startsWith('error') ? 'error: ' : '') + (r.text || '(no output)') }]
                    ;(r.images ?? []).forEach((image, i) => content.push({ type: 'file', uri: `data:${image.media_type};base64,${image.data}`, mime: image.media_type, name: `image-${i + 1}` }))
                    resolve({ content: content.length === 1 ? content[0].text : content })
                  })
                  send({ type: 'call', id, name: t.name, input: input ?? {}, meta: { toolUseId: context.id } })
                }),
            })
          }
        })
        // What the model is told before anything is Nexus's text, whole, and nothing of OpenCode's own.
        await ctx.session.hook('context', (event) => {
          event.system = [{ type: 'text', text: (m.instructions ? m.instructions + '\n\n' : '') + (m.system ?? '') }]
          if (event.tools) delete event.tools.execute
        })
        // No call to the model just to name the conversation.
        await ctx.session.hook('title', (event) => {
          event.result = `nexus ${m.agent}`
        })
        // A provider that refuses is Nexus's to wait for and try again: it has the turn's page to say so.
        await ctx.session.hook('retry', (event) => {
          event.decision = { retry: false }
        })
        await ctx.permission.hook('evaluate', (event) => {
          if (event.effect === 'ask') {
            event.effect = 'deny'
            event.message = 'Nobody is there to approve this: it is not allowed here.'
          }
        })
      },
    })
    // The conversation to go on with is named before the host exists: a host takes up by itself a turn that died
    // with the run before, and what it starts that Nexus didn't ask for is stopped as it starts.
    if (typeof m.resume === 'string' && m.resume) session = m.resume
    host = await OpenCode.create({
      app: { name: 'nexus-motor', version: '1' },
      database: { path: join(root, 'agents', m.agent + '.db') },
      config: { directory: join(root, 'config'), project: false, claude: false, content: JSON.stringify(config) },
      instructions: { claude: false },
      models: { fetch: false },
      fs: { filewatcher: false, fff: false },
      plugins: [plugin],
      log: { level: 'error', emit: (entry) => console.error(`opencode: ${m.agent}: ${entry.message}${entry.cause ? ' ' + String(entry.cause).slice(0, 300) : ''}`) },
    })
    if (closed) {
      const h = host
      host = null
      await h.close()
      return
    }
    stop = new AbortController()
    follow(stop.signal).catch((error) => closed || fail(error))

    // The host is ready when what belongs to the folder has loaded.
    const location = { directory: work }
    for (let i = 0; (await host.plugin.list({ location })).data.length === 0; i++) {
      if (i > 600) throw new Error('OpenCode took too long to get ready')
      await sleep(25)
    }
    const model = { providerID: provider, id: m.model, ...(effort ? { variant: effort } : {}) }
    if (anthropic) {
      // The model must be one OpenCode knows of Anthropic's, and the effort one of its.
      const known = (await host.model.list({ location })).data.filter((x) => x.providerID === 'anthropic')
      const found = known.find((x) => x.id === m.model)
      if (!found) {
        throw new Error(`OpenCode doesn't know the model ${m.model} of Anthropic's. It knows: ${known.map((x) => x.id).join(', ') || 'none'}`)
      }
      if (effort && !found.variants?.some((v) => v.id === effort)) delete model.variant
    }
    if (typeof m.resume === 'string' && m.resume) {
      try {
        await host.sessions.get({ sessionID: m.resume })
      } catch (error) {
        session = ''
        // In the words Nexus knows for a conversation that is gone.
        throw new Error(`No conversation found with the id ${m.resume} (${String(error?.message ?? error?._tag ?? error).slice(0, 200)})`)
      }
      // What a turn that died left to run again, or to say, is not Nexus's to ask now.
      await host.sessions.interrupt({ sessionID: session }).catch(() => {})
      for (const item of await host.sessions.inbox.list({ sessionID: session }).catch(() => [])) {
        await host.sessions.inbox.cancel({ sessionID: session, inboxID: item.id }).catch(() => {})
      }
      await host.sessions.switchModel({ sessionID: session, model }).catch((error) => console.error(`opencode: ${m.agent}: the model of the conversation stays as it was: ${String(error?.message ?? error)}`))
    } else {
      session = (await host.sessions.create({ location, model })).id
    }
    message({ type: 'system', subtype: 'init', session_id: session })
    for (const said of early.splice(0)) await say(said)
    finish()
  }

  // follow reads what the host tells, and tells Nexus what is of this turn.
  async function follow(signal) {
    for await (const event of host.events.subscribe({ signal })) {
      const d = event.data ?? {}
      if (!session || d.sessionID !== session) continue
      switch (event.type) {
        case 'session.inbox.delivered':
          if (mine && unread > 0) unread--
          break
        case 'session.execution.started':
          if (!mine) {
            // A turn that the host took up by itself, of a run that died: nobody asked for it.
            host.sessions.interrupt({ sessionID: session }).catch(() => {})
            break
          }
          running = true
          break
        case 'session.text.started':
          writing.add(d.assistantMessageID)
          break
        case 'session.text.ended':
          writing.delete(d.assistantMessageID)
          if (mine && d.text?.trim()) {
            last = d.text
            message(assistant(d.assistantMessageID, [{ type: 'text', text: d.text }]))
          }
          // What it called while it wrote comes after what it wrote, as it is read.
          for (const call of held.splice(0)) message(call)
          break
        case 'session.tool.input.started':
          names.set(d.id, d.name)
          break
        case 'session.tool.called':
          if (mine) {
            const call = assistant(d.assistantMessageID, [{ type: 'tool_use', id: d.id, name: 'mcp__nexus__' + (names.get(d.id) ?? 'unknown'), input: d.input ?? {} }])
            if (writing.has(d.assistantMessageID)) held.push(call)
            else message(call)
          }
          break
        case 'session.tool.failed':
          // A call that never reached Nexus, as one with arguments that don't fit: the turn's page still tells of it.
          if (mine) {
            message({
              type: 'user',
              session_id: session,
              parent_tool_use_id: null,
              message: { role: 'user', content: [{ type: 'tool_result', tool_use_id: d.id, content: 'error: ' + (d.error?.message ?? d.error?.type ?? 'the call failed') }] },
            })
          }
          break
        case 'session.step.ended': {
          writing.delete(d.assistantMessageID)
          for (const call of held.splice(0)) message(call)
          // The tokens of a call to the model come when it ends: they go with what it wrote.
          const t = d.tokens ?? {}
          if (mine) {
            message(
              assistant(d.assistantMessageID + ':usage', [], {
                input_tokens: t.input ?? 0,
                output_tokens: (t.output ?? 0) + (t.reasoning ?? 0),
                cache_read_input_tokens: t.cache?.read ?? 0,
                cache_creation_input_tokens: t.cache?.write ?? 0,
              }),
            )
          }
          break
        }
        case 'session.execution.succeeded':
          if (!mine) break
          running = false
          result('success')
          finish()
          break
        case 'session.execution.interrupted':
          if (!mine) break
          running = false
          result('error_during_execution', ['interrupted'])
          finish()
          break
        case 'session.execution.failed': {
          if (!mine) break
          running = false
          const error = d.error ?? {}
          const text = `${error.type ?? 'error'}: ${error.message ?? ''}${error.response?.body ? ' ' + String(error.response.body).slice(0, 600) : ''}`.trim()
          // What passes is told as the Claude Agent SDK tells it: Nexus then waits and tries again.
          if (error.type === 'provider.rate-limit') message({ ...assistant('refused', []), error: 'rate_limit' })
          else if (cut(text)) message({ ...assistant('refused', []), error: 'unreachable' })
          else if (error.type === 'provider.internal' || error.type === 'provider.transport') message({ ...assistant('refused', []), error: 'server_error' })
          else result('error_during_execution', [text], typeof error.status === 'number' ? error.status : undefined)
          finish()
          break
        }
      }
    }
  }
}

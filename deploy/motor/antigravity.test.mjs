// The Antigravity engine with an agy that isn't Google's: it says what each
// test gives it. Run: npm ci && node --test
import assert from 'node:assert/strict'
import { EventEmitter } from 'node:events'
import { chmodSync, mkdtempSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { after, test } from 'node:test'

const folder = mkdtempSync(join(tmpdir(), 'nexus-agy-'))
const agy = join(folder, 'agy')
writeFileSync(
  agy,
  `#!${process.execPath}
if (process.argv.includes('--version')) { console.log('agy 0.0.0'); process.exit() }
const say = (o) => console.log(JSON.stringify({ jsonrpc: '2.0', ...o }))
require('node:readline').createInterface({ input: process.stdin }).on('line', (line) => {
  const m = JSON.parse(line)
  if (m.method === 'session/new') return say({ id: m.id, result: { sessionId: 's1' } })
  if (m.method !== 'session/prompt') return m.id !== undefined && say({ id: m.id, result: {} })
  // What it is asked is what it answers, in two pieces.
  const text = m.params.prompt[0].text, half = text.length >> 1
  for (const piece of [text.slice(0, half), text.slice(half)])
    say({ method: 'session/update', params: { sessionId: 's1', update: { sessionUpdate: 'agent_message_chunk', content: { type: 'text', text: piece } } } })
  say({ id: m.id, result: { stopReason: 'end_turn' } })
})
`,
)
chmodSync(agy, 0o755)
process.env.NEXUS_ENGINE_AGY = agy
process.env.NEXUS_ENGINE_DATA = folder
const { antigravityRun } = await import('./antigravity.mjs')
after(() => {
  rmSync(folder, { recursive: true, force: true })
  setTimeout(() => process.exit(), 100) // its server of tools listens for good
})

// answered is what Nexus hears of a turn whose model answers these words.
function answered(words) {
  return new Promise((resolve) => {
    const heard = []
    const ws = Object.assign(new EventEmitter(), {
      OPEN: 1,
      readyState: 1,
      send: (raw) => heard.push(JSON.parse(raw)),
      close: () => {
        ws.readyState = 3
        ws.emit('close')
        resolve(heard)
      },
    })
    antigravityRun(ws)
    for (const m of [{ type: 'start', agent: 'ana', home: 'plano' }, { type: 'say', text: words }, { type: 'end' }]) ws.emit('message', JSON.stringify(m))
  })
}
const texts = (heard) => heard.filter((f) => f.message?.type === 'assistant').flatMap((f) => f.message.message.content.map((b) => b.text))
const errors = (heard) => heard.map((f) => f.message?.error).filter(Boolean)
const quota = '\n⚠ Individual quota reached. Please upgrade your subscription to increase your limits. Resets in 1h18m30s.\n'

test('a plan without quota is a refusal that passes, not an answer', async () => {
  const heard = await answered(quota)
  assert.deepEqual(errors(heard), ['rate_limit'])
  assert.deepEqual(texts(heard), [])
  assert.ok(!heard.some((f) => f.message?.type === 'result'))
})

test('what the model wrote before the quota ended is kept', async () => {
  const heard = await answered('I go on with the video.\n' + quota)
  assert.deepEqual(errors(heard), ['rate_limit'])
  assert.deepEqual(texts(heard).map((t) => t.trim()), ['I go on with the video.'])
})

test('a model that only talks about a quota answered', async () => {
  for (const words of ['The quota reached its end yesterday.', '⚠ Individual quota reached. It said so.\nI told Iris about it.']) {
    const heard = await answered(words)
    assert.deepEqual(errors(heard), [])
    assert.deepEqual(texts(heard), [words])
    assert.ok(heard.some((f) => f.message?.type === 'result' && f.message.subtype === 'success'))
  }
})

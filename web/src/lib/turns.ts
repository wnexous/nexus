import { useEffect, useState } from 'react'
import type { SignKind } from '@/components/brand'
import type { Agent, Turn } from '@/lib/api'
import { locale, t, tn } from '@/lib/i18n'

// useNow gives the time, again every few seconds, for lines like "há 3 min".
export function useNow(every = 10_000) {
  const [now, setNow] = useState(() => Date.now())
  useEffect(() => {
    const timer = window.setInterval(() => setNow(Date.now()), every)
    return () => clearInterval(timer)
  }, [every])
  return now
}

// span says how long something took or how long ago it was: "40 s", "12 min".
export function span(ms: number) {
  if (ms >= 0 && ms < 1000) return `${Math.round(ms)} ms`
  const s = Math.max(0, Math.round(ms / 1000))
  if (s < 60) return `${s} s`
  if (s < 3600) return `${Math.floor(s / 60)} min`
  const h = Math.floor(s / 3600)
  const m = Math.floor((s % 3600) / 60)
  return m ? `${h} h ${m} min` : `${h} h`
}

export function clock(at: string) {
  return new Date(at).toLocaleTimeString(locale(), { hour: '2-digit', minute: '2-digit' })
}

function host(url: string) {
  try {
    return new URL(url).host
  } catch {
    return url
  }
}

// doingText says in words what a turn is at, from its doing: "model",
// "summary", or a tool's name and its main arguments.
export function doingText(doing: string | null) {
  if (!doing) return t('working')
  if (doing === 'model') return t('thinking')
  if (doing === 'summary') return t('summarizing the conversation, which got long')
  const space = doing.indexOf(' ')
  const tool = space < 0 ? doing : doing.slice(0, space)
  const rest = space < 0 ? '' : doing.slice(space + 1)
  const first = rest.split(' ')[0]
  switch (tool) {
    case 'emit':
      return rest.startsWith('whatsapp.')
        ? t('sending a WhatsApp message {kind}', { kind: rest.split('.')[1] ?? '' })
        : t('creating the event {type}', { type: rest })
    case 'pending':
      return t('leaving an event for later')
    case 'done':
      return t('closing an event')
    case 'fs_list':
      return t('looking at the files {path}', { path: rest }).trim()
    case 'fs_read':
      return t('reading {path}', { path: rest })
    case 'fs_search':
      return t('searching the files')
    case 'fs_write':
    case 'fs_append':
      return t('writing {path}', { path: rest })
    case 'fs_delete':
      return t('deleting {path}', { path: rest })
    case 'fs_look':
      return t('looking at {path}', { path: rest })
    case 'fs_see':
      return t('viewing {path}', { path: rest })
    case 'ssh_see':
      return t('viewing images from {server}: {path}', { server: first, path: rest.slice(first.length + 1) })
    case 'ssh_list':
      return t('looking at the servers')
    case 'ssh':
      return t('running on {server}: {command}', { server: first, command: rest.slice(first.length + 1) })
    case 'ssh_upload':
      return t('copying to {server}: {path}', { server: first, path: rest.slice(first.length + 1) })
    case 'ssh_download':
      return t('bringing from {server}: {path}', { server: first, path: rest.slice(first.length + 1) })
    case 'web_fetch':
      return t('opening {host}', { host: host(first) })
    case 'browser_list':
      return t('looking at the browsers')
    case 'browser_open':
      return t('opening {host} in the browser', { host: host(first) })
    case 'browser_read':
      return t('reading the page in the browser')
    case 'browser_click':
      return t('clicking on the page')
    case 'browser_type':
      return t('typing on the page')
    case 'browser_key':
      return t('pressing a key on the page')
    case 'browser_mouse':
      return t('using the mouse on the page')
    case 'browser_see':
      return t('looking at the page')
    case 'browser_ask':
      return t('asking for help in the browser')
    case 'browser_size':
      return t('resizing the page')
    case 'browser_close':
      return t('closing the browser')
    case 'phone_list':
      return t('looking at the phones')
    case 'phone_open':
      return t('opening an app on the phone')
    case 'phone_read':
      return t('reading the phone screen')
    case 'phone_tap':
      return t('touching the phone screen')
    case 'phone_type':
      return t('typing on the phone')
    case 'phone_swipe':
      return t('swiping on the phone')
    case 'phone_key':
      return t('pressing a key on the phone')
    case 'phone_see':
      return t('looking at the phone screen')
    case 'phone_install':
      return t('installing an app on the phone')
    case 'phone_close':
      return t('stopping the phone')
    case 'nexus_api':
      return t('calling the API: {call}', { call: rest })
    case 'plan':
      return t('updating the plan')
    case 'task_list':
      return t('looking at the tasks')
    case 'task_save':
      return t('changing a task')
  }
  return doing
}

// reasonText puts the reasons Nexus writes in the person's words.
export function reasonText(reason: string | null) {
  if (!reason) return ''
  const by = reason.match(/^stopped by (.*)$/)
  if (by) return t('by {who}', { who: by[1] })
  if (reason === 'a new session was started') return t('a new session was started')
  const same = reason.match(/^it made the same call (\d+) times in a row with the same result: (.*)$/)
  if (same) return t('repeated the same call {n} times with the same result ({call})', { n: same[1], call: same[2] })
  if (reason.includes('without getting anywhere')) return t('resumed 3 times without getting anywhere')
  return reason
}

export type TurnState = { sign: SignKind; word: string; detail: string; tone: string; needsYou: boolean }

// turnState says how an agent is, in a word and a line: what it is doing, why
// it waits, or how its last turn ended.
// An agent may come with its engine and provider: null for either is an agent
// that is unplugged, and waits.
type Plugs = Partial<Pick<Agent, 'engine_slug' | 'provider_slug'>>

export function turnState(agent: Pick<Agent, 'enabled' | 'turn' | 'jobs'> & Plugs & { wake?: Agent['wake'] }, now: number): TurnState {
  const state = stateOf(agent, now)
  // Between turns, with a wake-up set: that is what it waits for.
  if (agent.wake && agent.enabled && !isOpen(agent.turn)) {
    return { ...state, detail: t('wakes at {time}', { time: clock(agent.wake.at) }) + (state.detail ? ' · ' + state.detail : '') }
  }
  return state
}

function stateOf(agent: Pick<Agent, 'enabled' | 'turn' | 'jobs'> & Plugs, now: number): TurnState {
  const turn = agent.turn
  if (!agent.enabled) return { sign: 'off', word: t('off'), detail: '', tone: 'text-muted-foreground', needsYou: false }
  if (agent.engine_slug === null || agent.provider_slug === null) {
    const detail = agent.engine_slug === null ? t('no engine: what comes for it waits') : t('its engine has no provider: what comes for it waits')
    return { sign: 'off', word: t('unplugged'), detail, tone: 'text-muted-foreground', needsYou: false }
  }
  const job = agent.jobs?.[0]
  if (job && !isOpen(turn)) {
    // No turn, but a command of its goes on by itself: its result will wake it.
    const more = agent.jobs.length > 1 ? ' ' + t('(and {n} more)', { n: agent.jobs.length - 1 }) : ''
    const last = job.last_line ? ` · ${job.last_line}` : ''
    return {
      sign: 'reading',
      word: t('waiting for a command'),
      detail:
        t('on {server} for {time}{more}: {command}', {
          server: job.connection,
          time: span(now - Date.parse(job.started_at)),
          more,
          command: job.command,
        }) + last,
      tone: 'text-ocre',
      needsYou: false,
    }
  }
  if (!turn) return { sign: 'off', word: t('idle'), detail: t('has not worked yet'), tone: 'text-muted-foreground', needsYou: false }
  switch (turn.status) {
    case 'running': {
      const since = turn.doing_since ? ` · ${span(now - Date.parse(turn.doing_since))}` : ''
      const stopping = turn.stop ? ' · ' + t('stopping after this step') : ''
      return { sign: 'reading', word: t('working'), detail: doingText(turn.doing) + since + stopping, tone: 'text-ocre', needsYou: false }
    }
    case 'waiting':
      return {
        sign: 'waiting',
        word: t('waiting for the provider'),
        detail: (turn.retry_at ? t('tries again at {time}', { time: clock(turn.retry_at) }) : '') + (turn.reason ? ` · ${turn.reason}` : ''),
        tone: 'text-ocre',
        needsYou: true,
      }
    case 'failed':
      return { sign: 'pending', word: t('failed'), detail: reasonText(turn.reason), tone: 'text-tijolo', needsYou: true }
    case 'stopped': {
      const byItself = !!turn.reason && !turn.reason.startsWith('stopped by') && turn.reason !== 'a new session was started'
      return {
        sign: byItself ? 'pending' : 'done',
        word: t('stopped'),
        detail: reasonText(turn.reason),
        tone: byItself ? 'text-tijolo' : 'text-muted-foreground',
        needsYou: byItself,
      }
    }
  }
  const ago = turn.ended_at ? t('last turn {time} ago', { time: span(now - Date.parse(turn.ended_at)) }) : ''
  return { sign: 'off', word: t('idle'), detail: `${ago} · ${tn(turn.calls, '1 call', '{n} calls')}`, tone: 'text-muted-foreground', needsYou: false }
}

// open tells whether a turn is still going: running, or waiting to go on.
export function isOpen(turn: Turn | null) {
  return turn?.status === 'running' || turn?.status === 'waiting'
}

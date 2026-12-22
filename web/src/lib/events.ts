import { type InfiniteData, type QueryClient, useInfiniteQuery, useQuery, useQueryClient } from '@tanstack/react-query'
import { useEffect, useState, useSyncExternalStore } from 'react'
import { type Agent, api, type DeliveryStatus, type Event, type Turn } from '@/lib/api'
import { t } from '@/lib/i18n'
import { framed } from '@/lib/places'
import { matchesType } from '@/lib/utils'

// statusNames are read when shown, so they are in the reader's language.
export const statusNames: Record<DeliveryStatus, string> = {
  get new() {
    return t('new')
  },
  get pending() {
    return t('pending')
  },
  get done() {
    return t('done')
  },
}

// isReading: an agent's turn has the event and has not finished.
export function isReading(event: Event) {
  return Object.values(event.deliveries).some((d) => d.reading)
}

// isWaiting: an agent's turn has the event and waits for its provider.
export function isWaiting(event: Event) {
  return Object.values(event.deliveries).some((d) => d.waiting)
}

// isStopped: the event is done because someone stopped the turn that had it.
export function isStopped(event: Event) {
  return Object.values(event.deliveries).some((d) => d.reason?.startsWith('stopped by'))
}

// The types may be patterns, like order.*. None means all.
// find is words the content has.
export type Filters = { types: string[]; agent: string; status: string; find?: string }

type Page = { events: Event[]; before?: string } // before: where the next page starts

const pageSize = 100

function matches(e: Event, f: Filters) {
  return (
    (f.types.length === 0 || f.types.some((pattern) => matchesType(e.event_type, pattern))) &&
    (!f.status || e.status === f.status) &&
    (!f.agent || f.agent in e.deliveries || e.source === 'agent:' + f.agent)
  )
}

// merge puts a new or changed event in the pages, or takes it out if it no
// longer matches. Older events that aren't loaded stay out.
function merge(pages: Page[], e: Event, f: Filters): Page[] {
  const known = pages.some((p) => p.events.some((x) => x.id === e.id))
  if (known) {
    return pages.map((p) => ({
      ...p,
      events: matches(e, f)
        ? p.events.map((x) => (x.id === e.id ? e : x))
        : p.events.filter((x) => x.id !== e.id),
    }))
  }
  if (f.find) return pages // only the server knows if its words are there
  const [first, ...rest] = pages
  if (!first || !matches(e, f) || e.seq < (first.events[0]?.seq ?? 0)) {
    return pages
  }
  return [{ ...first, events: [e, ...first.events] }, ...rest]
}

// Live events that arrive while a page loads: the page may be older than them.
const loading = new Set<Event[]>()

async function loadPage(f: Filters, before: string | undefined): Promise<Page> {
  const arrived: Event[] = []
  loading.add(arrived)
  try {
    const query = new URLSearchParams(f.types.map((type) => ['type', type]))
    if (f.agent) query.set('agent', f.agent)
    if (f.status) query.set('status', f.status)
    if (f.find) query.set('q', f.find)
    if (before) query.set('before', before)
    const events = await api<Event[]>('GET', '/events?' + query)
    let page: Page = { events, before: events.length === pageSize ? events[pageSize - 1].id : undefined }
    for (const e of arrived) {
      if (!before || page.events.some((x) => x.id === e.id)) {
        page = merge([page], e, f)[0]
      }
    }
    return page
  } finally {
    loading.delete(arrived)
  }
}

export function useEvents(filters: Filters) {
  return useInfiniteQuery({
    queryKey: ['events', filters],
    queryFn: ({ pageParam }) => loadPage(filters, pageParam),
    initialPageParam: undefined as string | undefined,
    getNextPageParam: (last: Page) => last.before,
  })
}

export function useEventTypes() {
  return useQuery({ queryKey: ['event-types'], queryFn: () => api<string[]>('GET', '/event-types') })
}

// Events that changed live stay lit until they are seen, or for two minutes.
const fresh = new Map<string, number>()
const watchers = new Set<() => void>()
let freshVersion = 0

function changed() {
  freshVersion++
  for (const watch of watchers) watch()
}

function light(id: string) {
  clearTimeout(fresh.get(id))
  fresh.set(id, window.setTimeout(() => see(id), 120_000))
  changed()
}

function see(id: string) {
  if (!fresh.has(id)) return
  clearTimeout(fresh.get(id))
  fresh.delete(id)
  changed()
}

// useFresh tells which events changed while the page was open and were not
// seen yet, and marks one as seen.
export function useFresh() {
  useSyncExternalStore(
    (watch) => {
      watchers.add(watch)
      return () => watchers.delete(watch)
    },
    () => freshVersion,
  )
  return { isFresh: (id: string) => fresh.has(id), see }
}

// What a message makes old is asked for again once, however many messages came
// meanwhile: at once if it wasn't asked lately, or else when that time is
// over. A window that is out of sight asks when it is drawn again.
const every: Record<string, number> = { agents: 2000, browsers: 2000 } // long lists, that every window has
const asked = new Map<string, number>()
const asking = new Set<string>()

function renew(client: QueryClient, ...queryKey: string[]) {
  const key = queryKey.join(' ')
  if (asking.has(key)) return
  asking.add(key)
  const ask = () => {
    asking.delete(key)
    asked.set(key, Date.now())
    client.invalidateQueries({ queryKey })
  }
  const wait = (asked.get(key) ?? 0) + (every[queryKey[0]] ?? 400) - Date.now()
  window.setTimeout(() => (framed ? requestAnimationFrame(ask) : ask()), Math.max(0, wait))
}

// A turn changed: the agent it is of has it now, and whoever reads its
// journal reads on.
function turned(client: QueryClient, turn: Turn) {
  client.setQueryData<Agent[]>(['agents'], (agents) =>
    agents?.map((a) => {
      if (a.slug !== turn.agent_slug) return a
      // Its open turn, or else its newest.
      const older = a.turn && a.turn.id !== turn.id && Date.parse(a.turn.started_at) > Date.parse(turn.started_at)
      return older ? a : { ...a, turn }
    }),
  )
  // Its plan and its commands on servers may have changed with it.
  renew(client, 'agents')
  renew(client, 'turn', turn.id)
  renew(client, 'turns', turn.agent_slug)
}

function receive(client: QueryClient, e: Event | { turn: Turn } | { task: string } | { question: string } | { approval: string } | { browser: string } | { phone: string }) {
  if ('turn' in e) return turned(client, e.turn)
  if ('phone' in e) return renew(client, 'phones')
  if ('browser' in e) return renew(client, 'browsers')
  if ('approval' in e) return renew(client, 'approvals')
  if ('question' in e) return renew(client, 'questions')
  if ('task' in e) return renew(client, 'tasks')
  light(e.id)
  client.setQueryData<string[]>(['event-types'], (types) =>
    !types || types.includes(e.event_type) ? types : [...types, e.event_type].sort(),
  )
  for (const arrived of loading) arrived.push(e)
  for (const query of client.getQueryCache().findAll({ queryKey: ['events'] })) {
    const filters = query.queryKey[1] as Filters
    client.setQueryData<InfiniteData<Page>>(
      query.queryKey,
      (data) => data && { ...data, pages: merge(data.pages, e, filters) },
    )
  }
}

// useLive keeps the events up to date and tells whether it is connected.
export function useLive() {
  const client = useQueryClient()
  const [connected, setConnected] = useState(false)
  useEffect(() => {
    let socket: WebSocket
    let retry: number
    let stopped = false
    const connect = () => {
      socket = new WebSocket(`${location.protocol === 'https:' ? 'wss' : 'ws'}://${location.host}/ws`)
      socket.onopen = () => {
        setConnected(true)
        // Only now, so nothing is missed between loading and connecting.
        client.invalidateQueries({ queryKey: ['events'] })
      }
      socket.onmessage = (message) => receive(client, JSON.parse(message.data))
      socket.onclose = () => {
        if (stopped) return
        setConnected(false)
        client.invalidateQueries({ queryKey: ['me'] }) // maybe logged out
        retry = window.setTimeout(connect, 2000)
      }
    }
    connect()
    return () => {
      stopped = true
      clearTimeout(retry)
      socket.close()
    }
  }, [client])
  return connected
}

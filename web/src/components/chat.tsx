import { useMutation, useQuery } from '@tanstack/react-query'
import { ChevronLeft, ChevronRight, ListFilter, MessageSquare, Minus, PanelRight, PictureInPicture2, Users } from 'lucide-react'
import { useEffect, useRef, useState, useSyncExternalStore } from 'react'
import { Link } from 'react-router'
import { toast } from 'sonner'
import { Sign } from '@/components/brand'
import { Bubble, Day, dayOf, Face, groupGap } from '@/components/bubble'
import { Composer, useDraft } from '@/components/composer'
import { Markdown } from '@/components/markdown'
import { Choice } from '@/components/choices'
import { Deliveries, Status } from '@/components/event'
import { IconButton } from '@/components/icon-button'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { useIsMobile } from '@/hooks/use-mobile'
import { type Agent, api, type Event } from '@/lib/api'
import { message } from '@/lib/attachments'
import { useEvents, useEventTypes } from '@/lib/events'
import { t, tn } from '@/lib/i18n'
import { keepKept, readKept } from '@/lib/kept'
import { doingText, span, turnState, useNow } from '@/lib/turns'
import { cn, matchesType, toggle } from '@/lib/utils'

type Settings = {
  listen: string[] // event types or patterns, like order.*; ["*"] for all; empty for the type it sends
  type: string
  agents: string[] // to direct to
}

// heard is what the chat shows: the types it listens to, [] for all of them.
// Unless the person chose, it is the type it sends: the conversation.
function heard(settings: Settings) {
  if (settings.listen.includes('*')) return []
  return settings.listen.length ? settings.listen : [settings.type]
}

// The settings are remembered in this browser: those of the chat, and those
// of the conversation in the window of each agent.
function useSettings(key = 'chat') {
  const [settings, setSettings] = useState<Settings>(() => {
    const defaults = { listen: [], type: 'chat', agents: [] }
    try {
      return { ...defaults, ...JSON.parse(localStorage.getItem(key) ?? '{}') }
    } catch {
      return defaults
    }
  })
  const change = (changes: Partial<Settings>) => {
    const next = { ...settings, ...changes }
    setSettings(next)
    try {
      localStorage.setItem(key, JSON.stringify(next))
    } catch {
      // Then they are only kept until the page is closed.
    }
  }
  return [settings, change] as const
}

// Whether the chat is open or minimised, remembered in this browser, the same
// on every page.
const watchers = new Set<() => void>()
const tell = () => {
  for (const watch of watchers) watch()
}
const watch = (w: () => void) => {
  watchers.add(w)
  return () => watchers.delete(w)
}
let opened = readKept('chat-open') === '1'
function openChat(open = true) {
  opened = open
  keepKept('chat-open', open ? '1' : '0')
  tell()
}
function useOpened() {
  return useSyncExternalStore(watch, () => opened)
}

// Layout is how the chat sits on a computer: a window floating at the bottom
// right, of a size the person drags, or a bar docked at the right that the
// page makes room for. A phone always has it from the bottom.
type Layout = { docked: boolean; width: number; height: number; bar: number }
const layoutDefaults: Layout = { docked: false, width: 420, height: 640, bar: 400 }
let layout: Layout = (() => {
  try {
    return { ...layoutDefaults, ...JSON.parse(readKept('chat-layout') ?? '{}') }
  } catch {
    return layoutDefaults
  }
})()
function setLayout(changes: Partial<Layout>) {
  layout = { ...layout, ...changes }
  keepKept('chat-layout', JSON.stringify(layout))
  tell()
}
function useLayout() {
  return useSyncExternalStore(watch, () => layout)
}

// The width of the bar, as CSS: what was dragged, but never so wide that the
// page has no room, nor so narrow that the chat has none.
const barWidth = (bar: number) => `clamp(20rem, ${bar}px, calc(100vw - 26rem))`

// useChatRoom is the room the page leaves at its right for the chat, while it
// is docked and open: a CSS length, or undefined.
export function useChatRoom() {
  const open = useOpened()
  const { docked, bar } = useLayout()
  const mobile = useIsMobile()
  return open && docked && !mobile ? `calc(${barWidth(bar)} + 0.5rem)` : undefined
}

// Resize lets a person drag the chat's edge or corner to change its size.
// The chat is held at its bottom right, so dragging left or up makes it
// bigger. A double click gives the size it had at first.
function Resize(props: { edge: 'left' | 'top' | 'corner'; onResize: (dx: number, dy: number, done: boolean) => void; onReset: () => void }) {
  const start = useRef<{ x: number; y: number } | null>(null)
  const place = {
    left: 'top-6 bottom-6 -left-1 w-2 cursor-ew-resize',
    top: '-top-1 right-6 left-6 h-2 cursor-ns-resize',
    corner: '-top-1 -left-1 size-5 cursor-nwse-resize',
  }[props.edge]
  return (
    <div
      aria-hidden
      title={t('Drag to resize; double click to go back to the first size')}
      className={cn('absolute z-10 touch-none select-none', place)}
      onPointerDown={(e) => {
        if (e.button !== 0) return
        e.preventDefault()
        e.currentTarget.setPointerCapture(e.pointerId)
        start.current = { x: e.clientX, y: e.clientY }
      }}
      onPointerMove={(e) => {
        if (start.current) props.onResize(start.current.x - e.clientX, start.current.y - e.clientY, false)
      }}
      onPointerUp={(e) => {
        if (!start.current) return
        props.onResize(start.current.x - e.clientX, start.current.y - e.clientY, true)
        start.current = null
      }}
      onPointerCancel={() => (start.current = null)}
      onDoubleClick={props.onReset}
    />
  )
}

// ChatPage is the chat as a whole page, as in a window of the canvas: it fills
// it, and doesn't float, dock or minimise.
export function ChatPage() {
  const [settings, change] = useSettings()
  const agents = useQuery({ queryKey: ['agents'], queryFn: () => api<Agent[]>('GET', '/agents') })
  const focus = settings.agents.find((slug) => agents.data?.some((a) => a.slug === slug)) ?? ''
  const list = useEvents({ types: heard(settings), agent: focus, status: '' })
  return (
    <section aria-label="Chat" className="fixed inset-0 flex flex-col">
      <Chat key={focus} settings={settings} change={change} list={list} focus={focus} />
    </section>
  )
}

// AgentChat is the conversation with one agent, in its window: it fills what
// is around it, and says nothing of who it is with, which is already there.
export function AgentChat({ slug }: { slug: string }) {
  const [settings, change] = useSettings('chat:' + slug)
  const list = useEvents({ types: heard(settings), agent: slug, status: '' })
  return <Chat settings={settings} change={change} list={list} focus={slug} alone />
}

// FloatingChat is the chat, over every page: a window at the bottom right, or
// from the bottom on a phone, that minimises to a button. The button counts
// what arrived, of what the chat listens to and no person wrote, since the
// chat was last seen.
export function FloatingChat() {
  const open = useOpened()
  const mobile = useIsMobile()
  const [settings, change] = useSettings()
  // The agent the chat is with, if it still exists: the conversation is its.
  const agents = useQuery({ queryKey: ['agents'], queryFn: () => api<Agent[]>('GET', '/agents') })
  const focus = settings.agents.find((slug) => agents.data?.some((a) => a.slug === slug)) ?? ''
  const list = useEvents({ types: heard(settings), agent: focus, status: '' })
  const latest = list.data?.pages[0]?.events ?? []
  const [seen, setSeen] = useState(() => Number(readKept('chat-seen')) || Date.now())
  const newest = latest[0] ? Date.parse(latest[0].created_at) : 0
  // What was there when it was minimised was seen. It leaves as it came,
  // and then it is minimised.
  const [leaving, setLeaving] = useState(false)
  const minimise = () => {
    const at = Math.max(seen, newest)
    setSeen(at)
    keepKept('chat-seen', String(at))
    setLeaving(true)
    window.setTimeout(() => {
      setLeaving(false)
      openChat(false)
    }, 180)
  }
  const unread = open ? 0 : latest.filter((e) => e.source !== 'user' && Date.parse(e.created_at) > seen).length
  // The size while it is dragged; it is kept when the drag ends.
  const saved = useLayout()
  const [dragged, setDragged] = useState<Partial<Layout> | null>(null)
  const { docked, width, height, bar } = { ...saved, ...dragged }
  const resize = (changes: (from: Layout) => Partial<Layout>) => (dx: number, dy: number, done: boolean) => {
    const next = changes(saved)
    const within = (n: number, low: number, high: number) => Math.round(Math.max(low, Math.min(n, high)))
    const sized = {
      ...next,
      ...(next.width !== undefined && { width: within(next.width + dx, 340, window.innerWidth - 40) }),
      ...(next.height !== undefined && { height: within(next.height + dy, 420, window.innerHeight - 40) }),
      ...(next.bar !== undefined && { bar: within(next.bar + dx, 320, window.innerWidth - 416) }),
    }
    if (done) {
      setLayout(sized)
      setDragged(null)
    } else setDragged(sized)
  }
  if (!open) {
    return (
      <button
        type="button"
        aria-label={unread ? t('Open the chat: {n} new', { n: unread }) : t('Open the chat')}
        onClick={() => openChat()}
        className="glass-float fixed right-4 bottom-[calc(5.75rem+env(safe-area-inset-bottom))] z-40 grid size-13 animate-in place-items-center rounded-full text-paper transition-transform duration-200 fade-in-0 zoom-in-75 hover:scale-105 md:right-5 md:bottom-5"
      >
        <MessageSquare className="size-5.5" />
        {unread > 0 && (
          <span className="absolute -top-0.5 -right-0.5 grid h-5 min-w-5 place-items-center rounded-full bg-paper px-1 text-[11px] font-semibold text-ink-0">
            {unread > 99 ? '99+' : unread}
          </span>
        )}
      </button>
    )
  }
  const bare = mobile || docked
  const motion = leaving
    ? 'animate-out fill-mode-forwards fade-out-0 ' + (mobile ? 'slide-out-to-bottom' : docked ? 'slide-out-to-right-8' : 'zoom-out-90 slide-out-to-bottom-4')
    : 'animate-in fade-in-0 ' + (mobile ? 'slide-in-from-bottom' : docked ? 'slide-in-from-right-8' : 'zoom-in-90 slide-in-from-bottom-4')
  return (
    <section
      aria-label="Chat"
      onKeyDown={(e) => e.key === 'Escape' && minimise()}
      style={mobile ? undefined : docked ? { width: barWidth(bar) } : { width: `min(${width}px, calc(100vw - 2.5rem))`, height: `min(${height}px, calc(100svh - 2.5rem))` }}
      className={cn(
        mobile
          ? 'glass-float fixed inset-x-0 bottom-0 z-50 flex h-[88svh] flex-col rounded-t-[28px] pb-[env(safe-area-inset-bottom)]'
          : docked
            ? 'glass-float fixed top-2 right-2 bottom-2 z-30 flex flex-col rounded-[28px]'
            : 'glass-float fixed right-5 bottom-5 z-50 flex origin-bottom-right flex-col rounded-[28px]',
        'duration-200 ease-[cubic-bezier(.2,.8,.2,1)]',
        motion,
      )}
    >
      {!mobile && docked && <Resize edge="left" onResize={resize((l) => ({ bar: l.bar }))} onReset={() => setLayout({ bar: layoutDefaults.bar })} />}
      {!bare && (
        <>
          <Resize edge="left" onResize={resize((l) => ({ width: l.width }))} onReset={() => setLayout({ width: layoutDefaults.width })} />
          <Resize edge="top" onResize={resize((l) => ({ height: l.height }))} onReset={() => setLayout({ height: layoutDefaults.height })} />
          <Resize
            edge="corner"
            onResize={resize((l) => ({ width: l.width, height: l.height }))}
            onReset={() => setLayout({ width: layoutDefaults.width, height: layoutDefaults.height })}
          />
        </>
      )}
      <Chat
        key={focus}
        settings={settings}
        change={change}
        list={list}
        focus={focus}
        onMinimise={minimise}
        docked={mobile ? undefined : docked}
      />
    </section>
  )
}

function Chat(props: {
  settings: Settings
  change: (c: Partial<Settings>) => void
  list: ReturnType<typeof useEvents>
  focus: string
  onMinimise?: () => void // none where it can't be minimised, as in a window of the desk
  docked?: boolean // undefined where it can't be docked, on a phone
  alone?: boolean // with one agent only, whose name is around it
}) {
  const { settings, change, list, focus } = props
  const [filtering, setFiltering] = useState(false)
  const draft = useDraft(focus)
  const messages = useRef<HTMLDivElement>(null)
  const agents = useQuery({ queryKey: ['agents'], queryFn: () => api<Agent[]>('GET', '/agents') })
  const events = list.data?.pages.flatMap((page) => page.events) ?? []
  const agent = agents.data?.find((a) => a.slug === focus)
  // One agent at a time, or everyone: the conversation shows what is of the
  // chosen one, and what is written goes to it.
  const choose = (slug: string) => {
    change({ agents: slug ? [slug] : [] })
    messages.current?.scrollTo({ top: 0 })
  }

  const send = useMutation({
    mutationFn: async () => {
      const files = await draft.keep()
      const context = files.length ? JSON.stringify({ text: draft.text, files }) : draft.text
      return api<Event>('POST', '/events', { event_type: settings.type, agents: focus ? [focus] : [], context })
    },
    onSuccess: (e) => {
      draft.clear()
      const shown = heard(settings)
      if (shown.length > 0 && !shown.some((p) => matchesType(e.event_type, p))) {
        change({ listen: [...shown, e.event_type] }) // or it wouldn't show up
      }
      if (Object.keys(e.deliveries).length === 0) toast.warning(t('No agent receives this event'))
      messages.current?.scrollTo({ top: 0 }) // the bottom, as it is reversed
    },
  })

  // Newest first, as the log is reversed: a day's line goes after its oldest
  // message, and a message starts a group unless the one before it, from the
  // same one, is a few minutes older.
  const rows: React.ReactNode[] = []
  events.forEach((e, i) => {
    const older = events[i + 1]
    const day = dayOf(e.created_at)
    const sameDay = !!older && dayOf(older.created_at) === day
    const first = !sameDay || older.source !== e.source || older.person !== e.person || Date.parse(e.created_at) - Date.parse(older.created_at) > groupGap
    rows.push(<Message key={e.id} event={e} first={first} />)
    if (!sameDay) rows.push(<Day key={'day-' + e.id} at={e.created_at} />)
  })
  const working = (agents.data ?? []).filter((a) => a.enabled && a.turn?.status === 'running' && (!focus || a.slug === focus))

  const filter = (
    <IconButton
      label={heard(settings).length ? t('Listening to {types}', { types: heard(settings).join(', ') }) : t('Listening to all events')}
      icon={ListFilter}
      className={settings.listen.length && !settings.listen.includes('*') ? 'text-paper' : 'text-muted-foreground'}
      aria-pressed={filtering}
      onClick={() => setFiltering(!filtering)}
    />
  )

  return (
    <>
      {!props.alone && (
        <header className="flex min-w-0 items-center gap-1 border-b px-4 py-2.5">
          {agent ? <Heading agent={agent} /> : <h2 className="flex-1 text-base font-semibold">Chat</h2>}
          {filter}
          {props.docked !== undefined && (
            <IconButton
              label={props.docked ? t('Float the chat') : t('Dock the chat at the right')}
              icon={props.docked ? PictureInPicture2 : PanelRight}
              onClick={() => setLayout({ docked: !props.docked })}
            />
          )}
          {props.onMinimise && <IconButton label={t('Minimize')} icon={Minus} onClick={props.onMinimise} />}
        </header>
      )}
      {filtering && (
        <div className="border-b px-4 py-3">
          <Listen types={settings.listen} sends={settings.type} onChange={(listen) => change({ listen })} />
        </div>
      )}
      {!props.alone && <Rail agents={agents.data ?? []} focus={focus} onChoose={choose} />}

      {/* Reversed: it starts, and stays, at the newest event. */}
      <div
        ref={messages}
        {...draft.drop}
        role="log"
        aria-label={t('Conversation')}
        className="flex min-h-0 flex-1 flex-col-reverse gap-1 overflow-y-auto px-3 py-3"
      >
        {/* Who is working now, under the newest event: what each says as it goes. */}
        {working.map((a) => (
          <Working key={a.slug} agent={a} />
        ))}
        {rows}
        {list.isSuccess && events.length === 0 && (
          <p className="m-auto px-6 text-center text-sm text-muted-foreground">
            {agent ? t('Nothing with {name} yet. Write below and it reads it in its next turn.', { name: agent.name }) : t('No events yet.')}
          </p>
        )}
        {list.hasNextPage && (
          <Button
            variant="outline"
            size="sm"
            className="mb-2 self-center"
            onClick={() => list.fetchNextPage()}
            disabled={list.isFetchingNextPage}
          >
            {t('Load earlier')}
          </Button>
        )}
      </div>

      <TypeList />
      <Composer
        draft={draft}
        placeholder={agent ? t('Message {name}', { name: agent.name }) : t('Message whoever listens')}
        sending={send.isPending}
        disabled={!agents.data} // or the choices would be lost
        onSend={() => send.mutate()}
      >
        <div className="flex items-center justify-between gap-2">
          <Kind type={settings.type} agent={agent} onChange={(type) => change({ type })} />
          {props.alone && filter}
        </div>
      </Composer>
    </>
  )
}

// Rail is who the chat is with: everyone, or one agent, by its round
// picture, with a dot while it works or needs a person. More than fit go
// sideways: the mouse wheel turns them, and an arrow shows at each end
// that has more, as a finger drags them on a phone.
function Rail({ agents, focus, onChoose }: { agents: Agent[]; focus: string; onChoose: (slug: string) => void }) {
  const now = useNow(30_000)
  const strip = useRef<HTMLDivElement>(null)
  const [more, setMore] = useState({ left: false, right: false })
  useEffect(() => {
    const el = strip.current
    if (!el) return
    const look = () => setMore({ left: el.scrollLeft > 1, right: el.scrollLeft + el.clientWidth < el.scrollWidth - 1 })
    // A wheel that turns up and down moves the strip sideways, while it has where to go.
    const wheel = (e: WheelEvent) => {
      if (e.ctrlKey || Math.abs(e.deltaY) <= Math.abs(e.deltaX)) return
      const room = e.deltaY > 0 ? el.scrollWidth - el.clientWidth - el.scrollLeft : el.scrollLeft
      if (room < 1) return
      e.preventDefault()
      el.scrollLeft += e.deltaY * (e.deltaMode === 1 ? 32 : 1)
    }
    const sized = new ResizeObserver(look)
    sized.observe(el)
    el.addEventListener('scroll', look, { passive: true })
    el.addEventListener('wheel', wheel, { passive: false })
    look()
    return () => {
      sized.disconnect()
      el.removeEventListener('scroll', look)
      el.removeEventListener('wheel', wheel)
    }
  }, [agents.length])
  // The one chosen is always in sight.
  useEffect(() => {
    strip.current?.querySelector('[aria-pressed="true"]')?.scrollIntoView({ block: 'nearest', inline: 'nearest' })
  }, [focus])
  const turn = (side: -1 | 1) => strip.current?.scrollBy({ left: side * strip.current.clientWidth * 0.8, behavior: 'smooth' })
  const arrow = (side: -1 | 1) => (
    <button
      type="button"
      tabIndex={-1}
      aria-label={side < 0 ? t('Earlier agents') : t('More agents')}
      onClick={() => turn(side)}
      className={cn(
        'absolute inset-y-0 z-10 hidden w-9 place-items-center text-paper-dim hover:text-paper pointer-fine:grid',
        side < 0
          ? 'left-0 bg-gradient-to-r from-[var(--glass-float)] from-40% to-transparent'
          : 'right-0 bg-gradient-to-l from-[var(--glass-float)] from-40% to-transparent',
      )}
    >
      {side < 0 ? <ChevronLeft className="size-4" /> : <ChevronRight className="size-4" />}
    </button>
  )
  const item = 'grid w-14 shrink-0 justify-items-center gap-1 rounded-2xl py-1 text-[11px] leading-tight outline-none focus-visible:ring-2 focus-visible:ring-ring'
  const ring = (on: boolean) => cn('rounded-full p-0.5 transition-colors', on ? 'ring-2 ring-paper' : 'ring-1 ring-transparent')
  return (
    <div className="relative border-b">
      {more.left && arrow(-1)}
      {more.right && arrow(1)}
      <div ref={strip} role="group" aria-label={t('Who the chat is with')} className="flex gap-1 overflow-x-auto px-2 py-2 [scrollbar-width:none]">
        <button type="button" className={item} aria-pressed={!focus} onClick={() => onChoose('')}>
          <span className={ring(!focus)}>
            <span className="grid size-10 place-items-center rounded-full bg-ink-3 text-paper-dim">
              <Users className="size-4.5" />
            </span>
          </span>
          <span className={cn('max-w-full truncate', !focus ? 'text-paper' : 'text-muted-foreground')}>{t('Everyone')}</span>
        </button>
        {agents.map((a) => {
          const on = focus === a.slug
          const state = turnState(a, now)
          const busy = a.enabled && a.turn?.status === 'running'
          return (
            <button
              key={a.slug}
              type="button"
              className={item}
              aria-pressed={on}
              title={`${a.name}: ${state.word}${state.detail ? ' · ' + state.detail : ''}`}
              onClick={() => onChoose(on ? '' : a.slug)}
            >
              <span className={cn('relative', ring(on))}>
                <Face source={'agent:' + a.slug} size={40} />
                {(busy || state.needsYou) && (
                  <span
                    className={cn(
                      'absolute right-0 bottom-0 size-3 rounded-full border-2 border-[var(--glass-float)]',
                      busy ? 'animate-pulse bg-ocre' : 'bg-tijolo',
                    )}
                  />
                )}
              </span>
              <span className={cn('max-w-full truncate', on ? 'text-paper' : 'text-muted-foreground')}>{a.name}</span>
            </button>
          )
        })}
      </div>
    </div>
  )
}

// Heading is the agent the chat is with: who, how it is now, and its page.
function Heading({ agent }: { agent: Agent }) {
  const now = useNow(30_000)
  const state = turnState(agent, now)
  return (
    <Link to={`/agents/${agent.slug}`} className="flex min-w-0 flex-1 items-center gap-2.5 rounded-xl hover:opacity-90">
      <Face source={'agent:' + agent.slug} size={30} />
      <span className="grid min-w-0">
        <span className="truncate text-base leading-tight font-semibold">{agent.name}</span>
        <span className="flex min-w-0 items-center gap-1.5 text-xs text-muted-foreground">
          <Sign kind={state.sign} />
          <span className={cn('shrink-0', state.tone)}>{state.word}</span>
          <span className="truncate">{state.detail}</span>
        </span>
      </span>
    </Link>
  )
}

// Kind is who what is written goes to, and the type of its event: chat,
// unless it is changed here, for other agents' subscriptions.
function Kind({ type, agent, onChange }: { type: string; agent?: Agent; onChange: (type: string) => void }) {
  const [editing, setEditing] = useState(false)
  return (
    <div className="flex min-w-0 items-center gap-1.5 px-1 text-xs text-muted-foreground">
      <span className="truncate">{agent ? t('To {name}, and whoever listens to', { name: agent.name }) : t('To whoever listens to')}</span>
      {editing ? (
        <Input
          autoFocus
          className="h-7 w-36 font-mono text-xs"
          aria-label={t('Event type')}
          value={type}
          onChange={(e) => onChange(e.target.value)}
          onBlur={() => setEditing(false)}
          onKeyDown={(e) => e.key === 'Enter' && (e.preventDefault(), setEditing(false))}
          pattern="[a-z0-9][a-z0-9._\-]*"
          title={t('Lowercase letters, numbers, dot, hyphen and _')}
          list="event-types"
          required
        />
      ) : (
        <button
          type="button"
          className="mono shrink-0 rounded-md border border-[var(--glass-border)] px-1.5 py-0.5 text-paper-dim hover:text-paper"
          title={t('The type of the event: change it to reach who listens to another')}
          onClick={() => setEditing(true)}
        >
          {type}
        </button>
      )}
    </div>
  )
}

// TypeList is what the type of a new event is chosen from.
function TypeList() {
  const known = useEventTypes()
  return (
    <datalist id="event-types">
      {(known.data ?? [])
        .filter((type) => !type.includes('*'))
        .map((type) => (
          <option key={type} value={type} />
        ))}
    </datalist>
  )
}

function Listen({ types, sends, onChange }: { types: string[]; sends: string; onChange: (types: string[]) => void }) {
  const known = useEventTypes()
  const all = types.includes('*')
  const chosen = all ? [] : types
  const options = [...new Set([...(known.data ?? []), ...chosen])].filter((type) => type !== '*').sort()
  return (
    <div
      className="flex max-h-24 flex-wrap items-center gap-2 overflow-y-auto"
      role="group"
      aria-label={t('Events to listen to')}
    >
      <span className="text-sm text-muted-foreground">{t('Listening to:')}</span>
      <Choice selected={types.length === 0} onClick={() => onChange([])}>
        {t('The conversation ({type})', { type: sends })}
      </Choice>
      <Choice selected={all} onClick={() => onChange(['*'])}>
        {t('All')}
      </Choice>
      {options.map((type) => (
        <Choice key={type} selected={chosen.includes(type)} onClick={() => onChange(toggle(chosen, type))}>
          {type}
        </Choice>
      ))}
      <form
        onSubmit={(e) => {
          e.preventDefault()
          const pattern = String(new FormData(e.currentTarget).get('pattern')).trim()
          if (pattern === '*') onChange(['*'])
          else if (pattern && !chosen.includes(pattern)) onChange([...chosen, pattern])
          e.currentTarget.reset()
        }}
      >
        <Input name="pattern" className="h-7 w-36" placeholder="agents.* + Enter" aria-label={t('Listen to a pattern')} />
      </form>
    </div>
  )
}

// Working is an agent in the middle of a turn, as the conversation shows it:
// the last lines it wrote while working, and what it is at this moment.
// They are no messages, and go away when the turn ends.
function Working({ agent }: { agent: Agent }) {
  const now = useNow()
  const turn = agent.turn
  if (!turn) return null
  const since = turn.doing_since ? ' ' + t('for {time}', { time: span(now - Date.parse(turn.doing_since)) }) : ''
  return (
    <div className="mt-2.5 flex max-w-[88%] min-w-0 gap-2 self-start" role="status" aria-label={t('{name} working', { name: agent.name })}>
      <Face source={'agent:' + agent.slug} size={28} />
      <div className="grid min-w-0 grid-cols-[minmax(0,1fr)] gap-1 text-sm">
        <p className="flex flex-wrap items-baseline gap-x-2 text-xs text-muted-foreground">
          <span className="font-medium text-paper-dim">{agent.name}</span>
          <span>{t('working for {time}', { time: span(now - Date.parse(turn.started_at)) })}</span>
          <span>{tn(turn.calls, '1 call', '{n} calls')}</span>
        </p>
        <div className="grid w-fit max-w-full min-w-0 gap-1.5 rounded-[1.25rem] rounded-tl-md border border-dashed border-[var(--glass-border)] px-3.5 py-2 text-paper-dim">
          {agent.said.map((line) => (
            <Markdown key={line.at} text={line.text} />
          ))}
          <p className="flex min-w-0 items-center gap-1.5 text-xs text-ocre">
            <Sign kind="reading" />
            <span className="truncate">
              {doingText(turn.doing)}
              {since}
              {turn.stop ? ' · ' + t('stopping after this step') : ''}
            </span>
          </p>
        </div>
      </div>
    </div>
  )
}

// Message is an event as a chat shows it: on the right what a person wrote,
// on the left the rest.
function Message({ event, first }: { event: Event; first: boolean }) {
  const { text, files, plain } = message(event.context)
  return (
    <Bubble
      mine={event.source === 'user'}
      first={first}
      source={event.source}
      person={event.person}
      at={event.created_at}
      type={event.event_type === 'chat' ? undefined : event.event_type}
      text={text}
      data={plain === false}
      files={files}
    >
      <Receipts event={event} />
    </Bubble>
  )
}

// Receipts is how the agents are doing with an event: a small picture and
// a word each, or the whole of it when one has a problem.
function Receipts({ event }: { event: Event }) {
  const list = Object.entries(event.deliveries)
  const trouble = !!event.status_context || list.some(([, d]) => d.status === 'pending' || !!d.reason || !!d.attempts)
  if (trouble) {
    return (
      <div className="grid gap-1 text-xs">
        <Deliveries event={event} />
      </div>
    )
  }
  if (list.length === 0) return null
  return (
    <p className="flex flex-wrap items-center gap-x-2.5 gap-y-1">
      {list.map(([agent, d]) => (
        <span key={agent} className="inline-flex items-center gap-1" title={agent}>
          <Face source={'agent:' + agent} size={14} />
          <Status status={d.status} reading={d.reading} waiting={d.waiting} stopped={d.reason?.startsWith('stopped by')} className="gap-1 text-[11px] font-normal" />
        </span>
      ))}
    </p>
  )
}

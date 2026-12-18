import { useMutation, useQuery } from '@tanstack/react-query'
import { ListFilter, MessageSquare, Minus, Paperclip, SendHorizontal } from 'lucide-react'
import { useEffect, useRef, useState, useSyncExternalStore } from 'react'
import { Navigate } from 'react-router'
import { toast } from 'sonner'
import { Sign } from '@/components/brand'
import { Attachment, Chips, Recorder } from '@/components/attachments'
import { AgentChoices, Choice } from '@/components/choices'
import { Deliveries, Source } from '@/components/event'
import { IconButton } from '@/components/icon-button'
import { Who } from '@/components/profile'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Textarea } from '@/components/ui/textarea'
import { useIsMobile } from '@/hooks/use-mobile'
import { type Agent, api, type Event } from '@/lib/api'
import { message, type Pending, pending, send as keep } from '@/lib/attachments'
import { useEvents, useEventTypes } from '@/lib/events'
import { locale, t, tn } from '@/lib/i18n'
import { doingText, span, useNow } from '@/lib/turns'
import { cn, matchesType, toggle } from '@/lib/utils'

type Settings = {
  listen: string[] // event types or patterns, like order.*; empty for all
  type: string
  agents: string[] // to direct to
}

// The settings are remembered in this browser.
function useSettings() {
  const [settings, setSettings] = useState<Settings>(() => {
    const defaults = { listen: [], type: 'chat', agents: [] }
    try {
      return { ...defaults, ...JSON.parse(localStorage.getItem('chat') ?? '{}') }
    } catch {
      return defaults
    }
  })
  const change = (changes: Partial<Settings>) => {
    const next = { ...settings, ...changes }
    setSettings(next)
    try {
      localStorage.setItem('chat', JSON.stringify(next))
    } catch {
      // Then they are only kept until the page is closed.
    }
  }
  return [settings, change] as const
}

// Whether the chat is open or minimised, remembered in this browser, the same
// on every page.
const watchers = new Set<() => void>()
const read = (key: string) => {
  try {
    return localStorage.getItem(key)
  } catch {
    return null
  }
}
const write = (key: string, value: string) => {
  try {
    localStorage.setItem(key, value)
  } catch {
    // Then it is only kept until the page is closed.
  }
}
let opened = read('chat-open') === '1'
export function openChat(open = true) {
  opened = open
  write('chat-open', open ? '1' : '0')
  for (const watch of watchers) watch()
}
function useOpened() {
  return useSyncExternalStore(
    (watch) => {
      watchers.add(watch)
      return () => watchers.delete(watch)
    },
    () => opened,
  )
}

// ChatRoute is where /chat used to be: it opens the chat over the start page.
export function ChatRoute() {
  useEffect(() => openChat(), [])
  return <Navigate to="/home" replace />
}

// FloatingChat is the chat, over every page: a window at the bottom right, or
// from the bottom on a phone, that minimises to a button. The button counts
// what arrived, of what the chat listens to and no person wrote, since the
// chat was last seen.
export function FloatingChat() {
  const open = useOpened()
  const mobile = useIsMobile()
  const [settings, change] = useSettings()
  const list = useEvents({ types: settings.listen, agent: '', status: '' })
  const latest = list.data?.pages[0]?.events ?? []
  const [seen, setSeen] = useState(() => Number(read('chat-seen')) || Date.now())
  const newest = latest[0] ? Date.parse(latest[0].created_at) : 0
  // What was there when it was minimised was seen. It leaves as it came,
  // and then it is minimised.
  const [leaving, setLeaving] = useState(false)
  const minimise = () => {
    const at = Math.max(seen, newest)
    setSeen(at)
    write('chat-seen', String(at))
    setLeaving(true)
    window.setTimeout(() => {
      setLeaving(false)
      openChat(false)
    }, 180)
  }
  const unread = open ? 0 : latest.filter((e) => e.source !== 'user' && Date.parse(e.created_at) > seen).length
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
  return (
    <section
      aria-label="Chat"
      onKeyDown={(e) => e.key === 'Escape' && minimise()}
      className={cn(
        mobile
          ? 'glass-float fixed inset-x-0 bottom-0 z-50 flex h-[88svh] flex-col rounded-t-[28px] pb-[env(safe-area-inset-bottom)]'
          : 'glass-float fixed right-5 bottom-5 z-50 flex h-[min(640px,calc(100svh-6rem))] w-[420px] origin-bottom-right flex-col rounded-[28px]',
        'duration-200 ease-[cubic-bezier(.2,.8,.2,1)]',
        leaving
          ? 'animate-out fill-mode-forwards fade-out-0 ' + (mobile ? 'slide-out-to-bottom' : 'zoom-out-90 slide-out-to-bottom-4')
          : 'animate-in fade-in-0 ' + (mobile ? 'slide-in-from-bottom' : 'zoom-in-90 slide-in-from-bottom-4'),
      )}
    >
      <Chat settings={settings} change={change} list={list} onMinimise={minimise} />
    </section>
  )
}

function Chat(props: { settings: Settings; change: (c: Partial<Settings>) => void; list: ReturnType<typeof useEvents>; onMinimise: () => void }) {
  const { settings, change, list } = props
  const [filtering, setFiltering] = useState(false)
  const [text, setText] = useState('')
  // Files to go with the text: chosen, pasted, dropped or recorded.
  const [files, setFiles] = useState<Pending[]>([])
  const picker = useRef<HTMLInputElement>(null)
  const add = (list: Iterable<File>) => {
    const more = [...list].map((f) => pending(f, f.name)).filter((p): p is Pending => !!p)
    if (more.length) setFiles((was) => [...was, ...more])
  }
  const removeFile = (id: string) =>
    setFiles((was) =>
      was.filter((p) => {
        if (p.id === id) URL.revokeObjectURL(p.preview)
        return p.id !== id
      }),
    )
  const drop = {
    onDragOver: (e: React.DragEvent) => {
      if (e.dataTransfer.types.includes('Files')) e.preventDefault()
    },
    onDrop: (e: React.DragEvent) => {
      if (!e.dataTransfer.files.length) return
      e.preventDefault()
      add(e.dataTransfer.files)
    },
  }
  const messages = useRef<HTMLDivElement>(null)
  const agents = useQuery({ queryKey: ['agents'], queryFn: () => api<Agent[]>('GET', '/agents') })
  const events = list.data?.pages.flatMap((page) => page.events) ?? []
  // A remembered agent may no longer exist.
  const selected = settings.agents.filter((slug) => agents.data?.some((a) => a.slug === slug))

  const send = useMutation({
    // The files go to Arquivos first, and the event names them.
    mutationFn: async () => {
      const sent = []
      for (const p of files) sent.push(await keep(p))
      const context = sent.length ? JSON.stringify({ text, files: sent }) : text
      return api<Event>('POST', '/events', { event_type: settings.type, agents: selected, context })
    },
    onSuccess: (e) => {
      setText('')
      for (const p of files) URL.revokeObjectURL(p.preview)
      setFiles([])
      if (settings.listen.length > 0 && !settings.listen.some((p) => matchesType(e.event_type, p))) {
        change({ listen: [...settings.listen, e.event_type] }) // or it wouldn't show up
      }
      if (Object.keys(e.deliveries).length === 0) toast.warning(t('No agent receives this event'))
      messages.current?.scrollTo({ top: 0 }) // the bottom, as it is reversed
    },
  })

  return (
    <>
      <header className="flex items-center gap-1 border-b px-4 py-2.5">
        <h2 className="flex-1 text-base font-semibold">Chat</h2>
        <IconButton
          label={settings.listen.length ? t('Listening to {types}', { types: settings.listen.join(', ') }) : t('Listening to all events')}
          icon={ListFilter}
          className={settings.listen.length ? 'text-paper' : 'text-muted-foreground'}
          aria-pressed={filtering}
          onClick={() => setFiltering(!filtering)}
        />
        <IconButton label={t('Minimize')} icon={Minus} onClick={props.onMinimise} />
      </header>
      {filtering && (
        <div className="border-b px-4 py-3">
          <Listen types={settings.listen} onChange={(listen) => change({ listen })} />
        </div>
      )}

      {/* Reversed: it starts, and stays, at the newest event. */}
      <div
        ref={messages}
        {...drop}
        role="log"
        aria-label={t('Conversation')}
        className="flex min-h-0 flex-1 flex-col-reverse gap-3 overflow-y-auto px-4 py-3"
      >
        {/* Who is working now, under the newest event: what each says as it goes. */}
        {(agents.data ?? []).filter((a) => a.enabled && a.turn?.status === 'running').map((a) => (
          <Working key={a.slug} agent={a} />
        ))}
        {events.map((e) => (
          <Message key={e.id} event={e} />
        ))}
        {list.isSuccess && events.length === 0 && (
          <p className="m-auto text-sm text-muted-foreground">{t('No events yet.')}</p>
        )}
        {list.hasNextPage && (
          <Button
            variant="outline"
            size="sm"
            className="self-center"
            onClick={() => list.fetchNextPage()}
            disabled={list.isFetchingNextPage}
          >
            {t('Load earlier')}
          </Button>
        )}
      </div>

      <form
        {...drop}
        className="grid gap-2.5 border-t px-4 pt-3 pb-4"
        onSubmit={(e) => {
          e.preventDefault()
          if (!send.isPending && agents.data) send.mutate() // or the choices would be lost
        }}
      >
        <AgentChoices agents={agents.data ?? []} selected={selected} onChange={(agents) => change({ agents })} />
        <TypeList />
        <label className="flex items-center gap-2 text-sm font-medium">
          {t('Type')}
          <Input
            className="h-8 w-40 font-mono text-xs"
            value={settings.type}
            onChange={(e) => change({ type: e.target.value })}
            pattern="[a-z0-9][a-z0-9._\-]*"
            title={t('Lowercase letters, numbers, dot, hyphen and _')}
            list="event-types"
            required
          />
        </label>
        <Chips list={files} onRemove={removeFile} />
        <div className="flex items-end gap-1.5">
          <input
            ref={picker}
            type="file"
            multiple
            hidden
            onChange={(e) => {
              add(e.target.files ?? [])
              e.target.value = ''
            }}
          />
          <IconButton label={t('Attach files')} icon={Paperclip} className="mb-1.5" onClick={() => picker.current?.click()} />
          <span className="mb-1.5">
            <Recorder onDone={(p) => setFiles((was) => [...was, p])} />
          </span>
          <Textarea
            className="max-h-40 min-h-11"
            aria-label={t('Content')}
            placeholder={t('Write. Enter sends, Shift+Enter breaks the line.')}
            rows={1}
            value={text}
            onChange={(e) => setText(e.target.value)}
            onPaste={(e) => {
              if (e.clipboardData.files.length) {
                e.preventDefault()
                add(e.clipboardData.files)
              }
            }}
            onKeyDown={(e) => {
              if (e.key === 'Enter' && !e.shiftKey && !e.nativeEvent.isComposing) {
                e.preventDefault()
                e.currentTarget.form?.requestSubmit()
              }
            }}
            required={files.length === 0}
          />
          <IconButton type="submit" label={send.isPending && files.length ? t('Sending the files...') : t('Send')} icon={SendHorizontal} className="mb-1.5" disabled={send.isPending || !agents.data} />
        </div>
      </form>
    </>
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

function Listen({ types, onChange }: { types: string[]; onChange: (types: string[]) => void }) {
  const known = useEventTypes()
  const options = [...new Set([...(known.data ?? []), ...types])].sort()
  return (
    <div
      className="flex max-h-24 flex-wrap items-center gap-2 overflow-y-auto"
      role="group"
      aria-label={t('Events to listen to')}
    >
      <span className="text-sm text-muted-foreground">{t('Listening to:')}</span>
      <Choice selected={types.length === 0} onClick={() => onChange([])}>
        {t('All')}
      </Choice>
      {options.map((type) => (
        <Choice key={type} selected={types.includes(type)} onClick={() => onChange(toggle(types, type))}>
          {type}
        </Choice>
      ))}
      <form
        onSubmit={(e) => {
          e.preventDefault()
          const pattern = String(new FormData(e.currentTarget).get('pattern')).trim()
          if (pattern === '*') onChange([])
          else if (pattern && !types.includes(pattern)) onChange([...types, pattern])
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
    <div className="grid max-w-[85%] min-w-0 grid-cols-[minmax(0,1fr)] gap-1 self-start text-sm" role="status" aria-label={t('{name} working', { name: agent.name })}>
      <p className="flex flex-wrap items-center gap-x-2 text-xs text-muted-foreground">
        <Who handle={agent.slug} size={14} />
        <span>{t('working for {time}', { time: span(now - Date.parse(turn.started_at)) })}</span>
        <span>{tn(turn.calls, '1 call', '{n} calls')}</span>
      </p>
      <div className="grid w-fit max-w-full min-w-0 gap-1.5 rounded-[1.25rem] border border-dashed border-[var(--glass-border)] px-3.5 py-2 text-paper-dim">
        {agent.said.map((line) => (
          <p key={line.at} className="whitespace-pre-wrap [overflow-wrap:anywhere]">
            {line.text}
          </p>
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
  )
}

function Message({ event }: { event: Event }) {
  const mine = event.source === 'user'
  const { text, files } = message(event.context)
  return (
    <div className={cn('grid max-w-[85%] min-w-0 grid-cols-[minmax(0,1fr)] gap-1 text-sm', mine ? 'justify-items-end self-end' : 'self-start')}>
      <p className="flex flex-wrap items-center gap-x-2 text-xs text-muted-foreground">
        <Source source={event.source} />
        <span>{event.event_type}</span>
        <span>{new Date(event.created_at).toLocaleString(locale(), { dateStyle: 'short', timeStyle: 'short' })}</span>
      </p>
      {(text || files.length === 0) && (
        <p
          className={cn(
            'w-fit max-w-full min-w-0 rounded-[1.25rem] px-3.5 py-2 whitespace-pre-wrap [overflow-wrap:anywhere]',
            mine ? 'bg-paper text-ink-0' : 'border border-[var(--glass-border)] bg-ink-2',
          )}
        >
          {text || t('(no content)')}
        </p>
      )}
      {files.map((f) => (
        <Attachment key={f.file} file={f} />
      ))}
      {/* That nobody gets an answer is how it usually is. */}
      {(Object.keys(event.deliveries).length > 0 || mine) && (
        <div className="grid gap-1 text-xs">
          <Deliveries event={event} />
        </div>
      )}
    </div>
  )
}

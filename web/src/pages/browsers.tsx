import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { ArrowLeft, ArrowRight, Copy, Eraser, Monitor, MonitorPlay, Pencil, Play, Plus, Radar, RotateCw, Smartphone, Square, Tablet, Trash2, X } from 'lucide-react'
import { type FormEvent, type KeyboardEvent, type MouseEvent, useEffect, useRef, useState } from 'react'
import { Link, useNavigate, useParams } from 'react-router'
import { toast } from 'sonner'
import { Sign, type SignKind } from '@/components/brand'
import { Choice } from '@/components/choices'
import { Empty, Field, FormDialog, Info, NameSlug, PageTitle } from '@/components/form'
import { IconButton } from '@/components/icon-button'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Switch } from '@/components/ui/switch'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { Textarea } from '@/components/ui/textarea'
import { type Agent, api, type Browser, type BrowserAction, type Browsers, type BrowserState, type BrowserWatcher } from '@/lib/api'
import { locale, T, t, tn } from '@/lib/i18n'
import { toggle } from '@/lib/utils'
import { ask } from '@/components/confirm'
import { megabytes, useMemory } from '@/lib/browser-memory'
import { Chart, Share, Usage } from './browser-memory'

// The size of the picture of a browser: what a click on it is measured in.
const WIDTH = 1280
const HEIGHT = 800

// who names a driver or an actor in the words of the page.
function who(actor: string, agents: Agent[]) {
  if (actor === 'user') return t('you')
  if (actor === 'nexus') return 'Nexus'
  const slug = actor.replace(/^agent:/, '')
  return agents.find((a) => a.slug === slug)?.name ?? slug
}

// how a browser is, in a sign and a few words.
function condition(b: Browser, agents: Agent[]): { sign: SignKind; text: string; tone?: string } {
  if (b.request) return { sign: 'waiting', text: t('{name} needs you', { name: who(b.request.agent_slug, agents) }), tone: 'text-ocre' }
  if (!b.state) return { sign: 'off', text: t('closed') }
  if (b.state.driver === 'user') return { sign: 'live', text: t('open · you in control') }
  if (b.state.driver) return { sign: 'reading', text: t('open · {name} driving', { name: who(b.state.driver, agents) }) }
  return { sign: 'live', text: t('open · free') }
}

// body is what saving a browser sends.
function body(b: Browser, changes: Partial<Browser>) {
  const { name, description, agents, all_agents, idle_minutes, keep_open, notifications, enabled } = { ...b, ...changes }
  return { name, description, agents, all_agents, idle_minutes, keep_open, notifications, enabled }
}

export default function BrowsersPage() {
  const client = useQueryClient()
  const navigate = useNavigate()
  const { slug } = useParams()
  const [editing, setEditing] = useState<Browser | 'new'>()
  const [copying, setCopying] = useState<Browser>()
  const agents = useQuery({ queryKey: ['agents'], queryFn: () => api<Agent[]>('GET', '/agents') })
  const browsers = useQuery({
    queryKey: ['browsers'],
    queryFn: () => api<Browsers>('GET', '/browsers'),
    refetchInterval: 10_000, // for the memory of each one
  })
  const memory = useMemory(24)
  const refresh = () => client.invalidateQueries({ queryKey: ['browsers'] })
  const enable = useMutation({
    mutationFn: ({ b, enabled }: { b: Browser; enabled: boolean }) => api('PUT', '/browsers/' + b.slug, body(b, { enabled })),
    onSettled: refresh,
  })
  const start = useMutation({
    mutationFn: (slug: string) => api('POST', `/browsers/${slug}/start`),
    onSuccess: (_, slug) => navigate('/browsers/' + slug),
    onSettled: refresh,
  })
  const stop = useMutation({
    mutationFn: (slug: string) => api('POST', `/browsers/${slug}/stop`),
    onSettled: refresh,
  })
  const forget = useMutation({
    mutationFn: (slug: string) => api('DELETE', `/browsers/${slug}/data`),
    onSuccess: () => toast.success(t("Data deleted: this browser's logins are gone")),
    onSettled: refresh,
  })
  const remove = useMutation({
    mutationFn: (slug: string) => api('DELETE', '/browsers/' + slug),
    onSuccess: () => {
      toast.success(t('Browser deleted'))
      navigate('/browsers')
    },
    onSettled: refresh,
  })
  const data = browsers.data
  const names = agents.data ?? []
  const chosen = data?.browsers.find((b) => b.slug === slug)

  return (
    <>
      <PageTitle
        title={t('Browsers')}
        info={
          <>
            <p>
              {t(
                "Each browser is a real Chrome, with its data kept: the login you make here keeps working after closing, restarting and a deploy. The agent drives by the page's text, with the elements numbered, so it works with a model that can't see images. You see the screen live and take over the mouse and keyboard by clicking on it, right away, to sign in to an account, type a code or solve a captcha. The agent that needs this asks and ends its turn: waiting for you costs nothing, and it is told when you give it back.",
              )}
            </p>
            <p>
              {t(
                "Limits: up to {open} browsers open at the same time, with up to {tabs} tabs each. A browser closes by itself after the idle time you choose (15 minutes if you don't change it), unless someone is watching, a request for help is waiting, or it is marked as always open; the logins stay. Nexus reopens an always-open one by itself within 30 seconds if it crashes or is closed. They only go out to the internet, they can't reach the local network. What you type here is never recorded: the history says you typed, not what. A request for help with no answer closes in 24 hours. The history keeps 30 days. The agent only sees the text of the page's main frame: what is inside frames from other sites (captcha, payment box) it doesn't read. A native list of options (select) doesn't show in the picture: choose with the keyboard arrows. The page size (computer, tablet, phone) is per tab: you change it with the icons beside the address and the agent with the browser_size tool, from 240 to 1920 wide; it goes back to 1280×800 when Nexus restarts. There is no file upload or download through the browser yet. Some sites refuse automated browsers; there is no trick here to get around that, and no captcha solver.",
                { open: data?.max_open ?? 2, tabs: data?.max_tabs ?? 4 },
              )}
            </p>
            <p>
              {t(
                "Memory: Nexus notes every 2 minutes how much each open browser and the whole container use, and keeps it for 7 days. A browser shows brighter from 30% of the container's limit and in red from 50%; the container from 75% and 90%. When the container reaches its limit, Chrome loses pages or the container restarts. To bring a browser down, close it and open it again: the tabs and logins come back, what was typed and not saved is lost. A page can grow with nobody using it.",
              )}
            </p>
            <p>
              {t(
                "Security: the browsers run in a container apart from Nexus, with no keys, no database, as an ordinary user. Chrome's own sandbox doesn't start in a container, so what holds a page in is the container. The risk left: a page that exploits a flaw in Chrome reaches the logins saved in the other browsers. The logins are on disk unencrypted, and have no backup. Don't give agents the browser where your bank is.",
              )}
            </p>
          </>
        }
      >
        <Button onClick={() => setEditing('new')} disabled={!agents.data || !data?.setup}>
          <Plus /> {t('New browser')}
        </Button>
      </PageTitle>
      <div className="mb-4 text-sm text-muted-foreground">
        <Host data={data} />
      </div>
      <Table>
        <TableHeader>
          <TableRow>
            <TableHead>{t('Name')}</TableHead>
            <TableHead>{t('State')}</TableHead>
            <TableHead>{t('Usage')}</TableHead>
            <TableHead>{t('Agents')}</TableHead>
            <TableHead />
            <TableHead>{t('Active')}</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {data?.browsers.map((b) => {
            const state = condition(b, names)
            return (
              <TableRow key={b.slug} data-state={b.slug === slug ? 'selected' : undefined}>
                <TableCell className="space-y-1 whitespace-normal">
                  <Link to={'/browsers/' + b.slug} className="font-medium hover:underline">
                    {b.name}
                  </Link>
                  {(b.keep_open || b.notifications || b.watchers.length > 0) && (
                    <p className="flex flex-wrap gap-x-3 text-xs text-paper-dim">
                      {b.keep_open && <span>{t('always open')}</span>}
                      {b.notifications && <span>{t('notifications become events')}</span>}
                      {b.watchers.length > 0 && <span>{tn(b.watchers.length, '1 watcher', '{n} watchers')}</span>}
                    </p>
                  )}
                  {b.description && <p className="max-w-[48ch] text-xs text-muted-foreground">{b.description}</p>}
                </TableCell>
                <TableCell>
                  <span className={`flex items-center gap-2 ${state.tone ?? ''}`}>
                    <Sign kind={state.sign} /> {state.text}
                  </span>
                </TableCell>
                <TableCell className="text-xs text-muted-foreground">
                  <Usage browser={b} memory={memory.data} limit={memory.data?.limit || limitOf(data)} now={memory.dataUpdatedAt / 1000} />
                </TableCell>
                <TableCell className="whitespace-normal">{b.all_agents ? t('All') : b.agents.join(', ') || t('only you')}</TableCell>
                <TableCell>
                  <div className="flex justify-end gap-1">
                    <IconButton label={t('Watch live')} icon={MonitorPlay} to={'/browsers/' + b.slug} />
                    {b.state ? (
                      <IconButton label={t('Close (the logins stay)')} icon={Square} disabled={stop.isPending} onClick={() => stop.mutate(b.slug)} />
                    ) : (
                      <IconButton label={t('Open')} icon={Play} disabled={start.isPending || !b.enabled || !data.host} onClick={() => start.mutate(b.slug)} />
                    )}
                    <IconButton label={t('Edit')} icon={Pencil} disabled={!agents.data} onClick={() => setEditing(b)} />
                    <IconButton label={t('Duplicate, with the logins')} icon={Copy} disabled={!agents.data || !data.host} onClick={() => setCopying(b)} />
                    <IconButton
                      label={t('Delete the data (the logins are lost)')}
                      icon={Eraser}
                      danger
                      disabled={forget.isPending || !data.host}
                      onClick={() =>
                        ask(t('Delete the data of {name}? The logins saved in it are lost.', { name: b.name })).then((yes) => yes && forget.mutate(b.slug))
                      }
                    />
                    <IconButton
                      label={t('Delete')}
                      icon={Trash2}
                      danger
                      disabled={remove.isPending}
                      onClick={() => ask(t('Delete {name} and the logins saved in it?', { name: b.name })).then((yes) => yes && remove.mutate(b.slug))}
                    />
                  </div>
                </TableCell>
                <TableCell>
                  <Switch
                    aria-label={b.name}
                    checked={b.enabled}
                    disabled={enable.isPending}
                    onCheckedChange={(enabled) => enable.mutate({ b, enabled })}
                  />
                </TableCell>
              </TableRow>
            )
          })}
        </TableBody>
      </Table>
      {data?.browsers.length === 0 && (
        <Empty>{t('No browsers yet. Create one, open it, sign in to what the agents will need and say which agents can use it.')}</Empty>
      )}
      {chosen && (
        <Panel key={chosen.slug} browser={chosen} agents={names} canOpen={!!data?.host} starting={start.isPending} onStart={() => start.mutate(chosen.slug)} />
      )}
      {editing && agents.data && (
        <BrowserForm
          browser={editing === 'new' ? undefined : editing}
          agents={agents.data}
          onSaved={() => {
            refresh()
            toast.success(t('Browser saved'))
            setEditing(undefined)
          }}
          onClose={() => setEditing(undefined)}
        />
      )}
      {copying && agents.data && (
        <BrowserForm
          copyOf={copying}
          agents={agents.data}
          onSaved={() => {
            refresh()
            toast.success(t('Browser saved'))
            setCopying(undefined)
          }}
          onClose={() => setCopying(undefined)}
        />
      )}
    </>
  )
}

// Host says how the container of the browsers is.
function Host({ data }: { data?: Browsers }) {
  if (!data) return null
  if (!data.setup) {
    return <p className="text-tijolo">{t('Browsers are not set up in this Nexus (NEXUS_BROWSER_URL and NEXUS_BROWSER_TOKEN are missing).')}</p>
  }
  if (!data.host) return <p className="text-tijolo">{t("The browsers' container isn't answering. The saved logins aren't lost because of it.")}</p>
  const { chrome, disk_free, sandbox } = data.host
  return (
    <>
      <p>
        {[
          t('Container: Chrome {version}', { version: chrome }),
          t('{size} free on disk', { size: megabytes(disk_free) }),
          sandbox ? t('Chrome sandbox on') : t('Chrome sandbox off'),
        ].join(' · ')}
      </p>
      <Share data={data} />
    </>
  )
}

// limitOf is the container's memory limit, 0 if it has none.
function limitOf(data?: Browsers) {
  const limit = data?.host?.memory_limit ?? 0
  return limit > 0 && limit < 2 ** 40 ? limit : 0
}

// BrowserForm edits a browser, makes a new one, or, with copyOf, a new one
// that starts with what that one saved.
export function BrowserForm(props: { browser?: Browser; copyOf?: Browser; agents: Agent[]; onSaved: () => void; onClose: () => void }) {
  const { browser, copyOf } = props
  const base = browser ?? copyOf
  const [agents, setAgents] = useState(base?.agents ?? [])
  const [all, setAll] = useState(base?.all_agents ?? false)
  const [keep, setKeep] = useState(base?.keep_open ?? false)
  const [notifications, setNotifications] = useState(base?.notifications ?? false)
  const save = useMutation({
    mutationFn: (fields: Record<string, string>) => {
      const common = {
        name: fields.name,
        description: fields.description,
        agents,
        all_agents: all,
        idle_minutes: Number(fields.idle_minutes) || base?.idle_minutes || 15,
        keep_open: keep,
        notifications,
      }
      return browser
        ? api('PUT', '/browsers/' + browser.slug, { ...common, enabled: browser.enabled })
        : api('POST', '/browsers', { ...common, slug: fields.slug, from: copyOf?.slug })
    },
    onSuccess: props.onSaved,
  })
  return (
    <FormDialog
      title={browser ? browser.name : copyOf ? t('Copy of {name}', { name: copyOf.name }) : t('New browser')}
      submit={t('Save')}
      pending={save.isPending}
      onSubmit={save.mutate}
      onClose={props.onClose}
    >
      {copyOf && (
        <p className="max-w-[68ch] text-sm text-muted-foreground">
          {t(
            'The new browser starts with the logins and the tabs of {name}, not its watchers. If {name} is open, it closes for a moment and opens again. Some sites ask to sign in again in one of the two.',
            { name: copyOf.name },
          )}
        </p>
      )}
      <NameSlug
        isNew={!browser}
        name={browser?.name ?? (copyOf && t('{name} (copy)', { name: copyOf.name }))}
        slugMax={63}
        slugHint={t("It doesn't change later. It is what agents call the browser.")}
      />
      <Field label={t('What it is for')} hint={t('Agents read this: say which accounts it is signed in to and what can be done in it.')}>
        <Textarea name="description" defaultValue={base?.description} rows={3} />
      </Field>
      <div className="grid gap-1.5">
        <span className="text-sm leading-none font-medium">{t('When it closes')}</span>
        <div role="group" aria-label={t('When it closes')} className="flex flex-wrap gap-2">
          <Choice selected={!keep} onClick={() => setKeep(false)}>
            {t('By itself, when idle')}
          </Choice>
          <Choice selected={keep} onClick={() => setKeep(true)}>
            {t('Never: always open')}
          </Choice>
        </div>
        {keep && (
          <p className="max-w-[68ch] text-xs text-muted-foreground">
            {t(
              "It doesn't close for lack of use, and Nexus reopens it within 30 seconds if it crashes, if the container restarts or if someone closes it. It takes one of the open browser slots, and its memory, all the time.",
            )}
          </p>
        )}
      </div>
      <div className="grid gap-1.5">
        <span className="text-sm leading-none font-medium">{t("Sites' notifications")}</span>
        <div role="group" aria-label={t("Sites' notifications")} className="flex flex-wrap gap-2">
          <Choice selected={!notifications} onClick={() => setNotifications(false)}>
            {t('Blocked')}
          </Choice>
          <Choice selected={notifications} onClick={() => setNotifications(true)}>
            {t('They become events')}
          </Choice>
        </div>
        {notifications && (
          <p className="max-w-[68ch] text-xs text-muted-foreground">
            <T
              text="Sites may show notifications without asking, and each becomes an event {type}, with the site, the title and the text, for whoever subscribes to it. A push that comes with no tab of the site open only comes while the browser is open: keep it always open. Changing this opens the browser again, if it is open."
              nodes={{ type: <code className="mono">{'browser.' + (browser?.slug ?? '<slug>') + '.notification'}</code> }}
            />
          </p>
        )}
      </div>
      {!keep && (
        <Field label={t('Closes by itself after (minutes idle)')} hint={t('From 1 to 1440. The logins stay saved.')}>
          <Input name="idle_minutes" type="number" min={1} max={1440} defaultValue={base?.idle_minutes ?? 15} required />
        </Field>
      )}
      <div className="grid gap-1.5">
        <span className="text-sm leading-none font-medium">{t('Agents that can use it')}</span>
        <div role="group" aria-label={t('Agents that can use it')} className="flex flex-wrap gap-2">
          <Choice selected={all} onClick={() => setAll(!all)}>
            {t('All')}
          </Choice>
          {!all &&
            props.agents.map((a) => (
              <Choice key={a.slug} selected={agents.includes(a.slug)} onClick={() => setAgents(toggle(agents, a.slug))}>
                {a.name}
              </Choice>
            ))}
        </div>
        <p className="text-sm text-muted-foreground">
          {all ? t('Including agents created later.') : agents.length === 0 ? t('With no agent, the browser is only yours.') : ''}
        </p>
      </div>
    </FormDialog>
  )
}

// Panel is a browser seen closely: its picture, live, and what was done in it.
function Panel(props: { browser: Browser; agents: Agent[]; canOpen: boolean; starting: boolean; onStart: () => void }) {
  const { browser } = props
  return (
    <section className="mt-8 space-y-3">
      <h2 className="flex items-center gap-2 font-medium">
        <MonitorPlay className="size-4" /> {browser.name}
      </h2>
      {browser.state ? (
        <Live browser={browser} agents={props.agents} />
      ) : (
        <div className="flex flex-wrap items-center gap-3 border-y py-4 text-sm">
          <Sign kind="off" />
          <span>{t('Closed. The logins are saved.')}</span>
          <Button size="sm" disabled={props.starting || !browser.enabled || !props.canOpen} onClick={props.onStart}>
            <Play /> {t('Open')}
          </Button>
          {!browser.enabled && <span className="text-muted-foreground">{t('It is switched off: switch it on in the list to open it.')}</span>}
        </div>
      )}
      <Chart browser={browser} />
      <Watchers browser={browser} agents={props.agents} />
      <History slug={browser.slug} agents={props.agents} open={!!browser.state} />
    </section>
  )
}

// The sizes a person gives a page with one click; an agent gives any.
const sizes = [
  { name: 'computer', w: 1280, h: 800, mobile: false, icon: Monitor },
  { name: 'tablet', w: 820, h: 1180, mobile: true, icon: Tablet },
  { name: 'phone', w: 390, h: 844, mobile: true, icon: Smartphone },
]

const mods = (e: { altKey: boolean; ctrlKey: boolean; metaKey: boolean; shiftKey: boolean }) =>
  (e.altKey ? 1 : 0) | (e.ctrlKey ? 2 : 0) | (e.metaKey ? 4 : 0) | (e.shiftKey ? 8 : 0)

const buttons = ['left', 'middle', 'right']

// Live shows a browser as it is now, and passes on what the person does on
// its picture. The first click or key takes the browser from an agent.
function Live({ browser, agents }: { browser: Browser; agents: Agent[] }) {
  const client = useQueryClient()
  const canvas = useRef<HTMLCanvasElement>(null)
  const keys = useRef<HTMLTextAreaElement>(null)
  const socket = useRef<WebSocket>(null)
  const moved = useRef(0)
  const [state, setState] = useState<BrowserState | undefined>(browser.state ?? undefined)
  const [connected, setConnected] = useState(false)
  const [address, setAddress] = useState('')
  const [typing, setTyping] = useState(false) // the person is writing an address
  const [newTab, setNewTab] = useState(false)
  const [note, setNote] = useState('')
  const [answer, setAnswer] = useState('')
  const slug = browser.slug

  useEffect(() => {
    let ws: WebSocket
    let retry: number
    let stopped = false
    let drawn = 0
    let arrived = 0
    const connect = () => {
      ws = new WebSocket(`${location.protocol === 'https:' ? 'wss' : 'ws'}://${location.host}/ws/browsers/${slug}`)
      ws.binaryType = 'blob'
      socket.current = ws
      ws.onopen = () => setConnected(true)
      ws.onmessage = async (message) => {
        if (typeof message.data === 'string') {
          const told = JSON.parse(message.data) as BrowserState | { error: string }
          if ('error' in told) toast.error(told.error)
          else setState(told)
          return
        }
        const n = ++arrived
        const picture = await createImageBitmap(message.data as Blob)
        const c = canvas.current
        if (c && n > drawn) {
          drawn = n // a picture that was slow to open doesn't cover a newer one
          if (c.width !== picture.width || c.height !== picture.height) {
            c.width = picture.width
            c.height = picture.height
          }
          c.getContext('2d')?.drawImage(picture, 0, 0)
        }
        picture.close()
      }
      ws.onclose = () => {
        setConnected(false)
        client.invalidateQueries({ queryKey: ['browsers'] }) // maybe it closed
        if (!stopped) retry = window.setTimeout(connect, 2000)
      }
    }
    connect()
    return () => {
      stopped = true
      clearTimeout(retry)
      ws.close()
    }
  }, [slug, client])

  const send = (input: Record<string, unknown>) => {
    if (socket.current?.readyState === WebSocket.OPEN) socket.current.send(JSON.stringify(input))
  }
  const current = state?.tabs.find((t) => t.current)
  const shown = typing ? address : (current?.url ?? '')
  // The picture has the size of the tab's page, which may be a phone's.
  const width = current?.width || WIDTH
  const height = current?.height || HEIGHT
  const size = useRef({ width, height })
  size.current = { width, height }

  // Where on the page a point of the picture is, whatever size it is shown at.
  const point = (e: { clientX: number; clientY: number }) => {
    const box = canvas.current!.getBoundingClientRect()
    return { x: ((e.clientX - box.left) * width) / box.width, y: ((e.clientY - box.top) * height) / box.height }
  }
  const mouse = (type: string) => (e: MouseEvent) => {
    if (type === 'mouseMoved') {
      if (Date.now() - moved.current < 40) return
      moved.current = Date.now()
    } else {
      e.preventDefault()
      keys.current?.focus({ preventScroll: true })
    }
    send({ t: 'mouse', type, ...point(e), button: type === 'mouseMoved' ? 'none' : buttons[e.button], buttons: e.buttons, clicks: e.detail || 1, mods: mods(e) })
  }
  // The wheel must not scroll the Nexus page too, and React listens to it in a
  // way that can't say so.
  useEffect(() => {
    const c = canvas.current
    if (!c) return
    const wheel = (e: WheelEvent) => {
      e.preventDefault()
      const box = c.getBoundingClientRect()
      const x = ((e.clientX - box.left) * size.current.width) / box.width
      const y = ((e.clientY - box.top) * size.current.height) / box.height
      if (socket.current?.readyState === WebSocket.OPEN) {
        socket.current.send(JSON.stringify({ t: 'mouse', type: 'mouseWheel', x, y, dx: e.deltaX, dy: e.deltaY, mods: mods(e) }))
      }
    }
    c.addEventListener('wheel', wheel, { passive: false })
    return () => c.removeEventListener('wheel', wheel)
  }, [])

  // Letters, accents and pastes come composed in the hidden field, and go as
  // text; the other keys go as keys.
  const key = (type: 'keyDown' | 'keyUp') => (e: KeyboardEvent<HTMLTextAreaElement>) => {
    const command = e.ctrlKey || e.metaKey || e.altKey
    if (e.key === 'Dead' || e.nativeEvent.isComposing || (e.key.length === 1 && !command)) return
    if (command && e.key.toLowerCase() === 'v') return // a paste: its text comes by itself
    e.preventDefault()
    send({ t: 'key', type, key: e.key, code: e.code, vk: e.keyCode, mods: mods(e) })
  }
  const typed = (e: FormEvent<HTMLTextAreaElement>) => {
    if ((e.nativeEvent as InputEvent).isComposing) return
    const text = e.currentTarget.value
    e.currentTarget.value = ''
    if (text) send({ t: 'text', text })
  }
  const go = (url: string) => {
    send({ t: 'nav', url, n: newTab ? -1 : 0 })
    setTyping(false)
    setNewTab(false)
  }

  const give = useMutation({
    mutationFn: () => api('POST', `/browsers/${slug}/give`, { note }),
    onSuccess: () => setNote(''),
    onSettled: () => client.invalidateQueries({ queryKey: ['browsers'] }),
  })
  const take = useMutation({
    mutationFn: () => api('POST', `/browsers/${slug}/take`),
  })
  const decide = useMutation({
    mutationFn: (done: boolean) => api('POST', `/browser-requests/${browser.request?.id}/${done ? 'done' : 'decline'}`, { note }),
    onSuccess: () => setNote(''),
    onSettled: () => client.invalidateQueries({ queryKey: ['browsers'] }),
  })
  const driver = state?.driver ?? ''
  const noteField = (placeholder: string) => (
    <Input className="h-7 w-64 max-w-full" placeholder={placeholder} value={note} onChange={(e) => setNote(e.target.value)} aria-label={t('Note for the agent')} />
  )

  return (
    <div className="space-y-2">
      <div className="glass flex min-h-11 flex-wrap items-center gap-x-3 gap-y-2 px-4 py-2 text-sm" role="status">
        {browser.request ? (
          <>
            <Sign kind="waiting" />
            <span className="min-w-0">
              <span className="font-medium text-ocre">{t('{name} asked for help:', { name: who(browser.request.agent_slug, agents) })}</span> {browser.request.reason}
            </span>
            <span className="ml-auto flex flex-wrap items-center gap-2">
              {noteField(t('Note (optional)'))}
              <Button size="sm" disabled={decide.isPending} onClick={() => decide.mutate(true)}>
                {t('Done')}
              </Button>
              <Button size="sm" variant="outline" disabled={decide.isPending} onClick={() => decide.mutate(false)}>
                {t('Decline')}
              </Button>
            </span>
          </>
        ) : driver === 'user' ? (
          <>
            <Sign kind="live" />
            <span>{t('You are in control.')}</span>
            <span className="ml-auto flex flex-wrap items-center gap-2">
              {state?.waiting && noteField(t('Note (optional)'))}
              <Button size="sm" disabled={give.isPending} onClick={() => give.mutate()}>
                {state?.waiting ? t('Give back to {name}', { name: who(state.waiting, agents) }) : t('Give back')}
              </Button>
            </span>
          </>
        ) : driver ? (
          <>
            <Sign kind="reading" />
            <span>{t('{name} is driving. A click of yours on the page takes over right away.', { name: who(driver, agents) })}</span>
            <Button size="sm" variant="outline" className="ml-auto" disabled={take.isPending} onClick={() => take.mutate()}>
              {t('Take over')}
            </Button>
          </>
        ) : (
          <>
            <Sign kind="new" />
            <span className="text-muted-foreground">{t('No one is driving. Click the page to use it.')}</span>
          </>
        )}
      </div>
      <div className="flex flex-wrap items-center gap-1">
        {state?.tabs.map((tab) => (
          <span key={tab.n} className={`flex max-w-56 items-center rounded-full border text-xs ${tab.current ? 'border-transparent bg-ink-3 text-paper' : 'text-muted-foreground'}`}>
            <button type="button" className="min-w-0 truncate py-1 pr-1 pl-2" onClick={() => send({ t: 'tab', n: tab.n })} title={tab.url}>
              {tab.loading ? '… ' : ''}
              {tab.title || tab.url || t('new tab')}
            </button>
            <button type="button" className="px-1.5 py-1 text-muted-foreground hover:text-paper" aria-label={t('Close the tab {title}', { title: tab.title })} onClick={() => send({ t: 'closetab', n: tab.n })}>
              <X className="size-3" />
            </button>
          </span>
        ))}
      </div>
      <form
        className="flex items-center gap-1"
        onSubmit={(e) => {
          e.preventDefault()
          if (shown.trim()) go(shown.trim())
        }}
      >
        <IconButton type="button" label={t('Back')} icon={ArrowLeft} onClick={() => go('back')} />
        <IconButton type="button" label={t('Forward')} icon={ArrowRight} onClick={() => go('forward')} />
        <IconButton type="button" label={t('Reload')} icon={RotateCw} onClick={() => go('reload')} />
        <Input
          className="h-7 min-w-0 flex-1 font-mono text-xs"
          aria-label={t('Address')}
          placeholder={t('Address, like example.com')}
          value={shown}
          onFocus={() => {
            setAddress(current?.url ?? '')
            setTyping(true)
          }}
          onBlur={() => setTyping(false)}
          onChange={(e) => setAddress(e.target.value)}
        />
        {sizes.map((sz) => (
          <IconButton
            key={sz.name}
            type="button"
            label={t('View as {size} ({w}×{h})', { size: t(sz.name), w: sz.w, h: sz.h })}
            icon={sz.icon}
            className={width === sz.w && height === sz.h ? 'bg-ink-3 text-ocre' : undefined}
            aria-pressed={width === sz.w && height === sz.h}
            onClick={() => send({ t: 'size', w: sz.w, h: sz.h, mobile: sz.mobile })}
          />
        ))}
        <IconButton
          type="button"
          label={newTab ? t('The address will open in a new tab') : t('Open the next address in a new tab')}
          icon={Plus}
          className={newTab ? 'bg-ink-3 text-ocre' : undefined}
          aria-pressed={newTab}
          onClick={() => setNewTab(!newTab)}
        />
      </form>
      <div className="relative mx-auto overflow-hidden rounded-2xl border border-[var(--glass-border)] bg-ink-1" style={{ maxWidth: width }}>
        <canvas
          ref={canvas}
          width={width}
          height={height}
          className="block h-auto w-full cursor-default"
          onMouseDown={mouse('mousePressed')}
          onMouseUp={mouse('mouseReleased')}
          onMouseMove={mouse('mouseMoved')}
          onContextMenu={(e) => e.preventDefault()}
        />
        <textarea
          ref={keys}
          className="pointer-events-none absolute top-0 left-0 size-px opacity-0"
          aria-label={t('Browser keyboard')}
          autoCapitalize="off"
          autoCorrect="off"
          spellCheck={false}
          onKeyDown={key('keyDown')}
          onKeyUp={key('keyUp')}
          onInput={typed}
          onCompositionEnd={typed}
        />
        {state?.cursor && driver.startsWith('agent:') && (
          <span
            className="pointer-events-none absolute flex -translate-x-1 -translate-y-1 items-center gap-1"
            style={{ left: `${(state.cursor.x / width) * 100}%`, top: `${(state.cursor.y / height) * 100}%` }}
          >
            <span className="size-2.5 rounded-full bg-ocre ring-2 ring-ink-0" />
            <span className="rounded-full bg-paper px-2 py-0.5 text-xs font-semibold text-ink-0">
              {who(driver, agents)}
              {state.cursor.label ? ` · ${state.cursor.label}` : ''}
            </span>
          </span>
        )}
        {state?.dialog && (
          <div className="absolute inset-0 grid place-items-center bg-ink-0/70 p-4">
            <div className="glass-float grid w-full max-w-md gap-3 rounded-3xl p-5 text-sm">
              <p className="label-caps text-muted-foreground">{t('The page asks')}</p>
              <p className="break-words whitespace-pre-wrap">{state.dialog.message}</p>
              {state.dialog.type === 'prompt' && <Input value={answer} onChange={(e) => setAnswer(e.target.value)} aria-label={t('Answer')} autoFocus />}
              <div className="flex justify-end gap-2">
                {state.dialog.type !== 'alert' && (
                  <Button size="sm" variant="outline" onClick={() => send({ t: 'dialog', accept: false })}>
                    {t('Cancel')}
                  </Button>
                )}
                <Button
                  size="sm"
                  onClick={() => {
                    send({ t: 'dialog', accept: true, text: answer })
                    setAnswer('')
                  }}
                >
                  OK
                </Button>
              </div>
            </div>
          </div>
        )}
        {!connected && (
          <div className="absolute inset-x-0 top-0 bg-ink-0/80 px-3 py-1.5 text-xs text-muted-foreground" role="status">
            {t("Connecting to the browser's picture…")}
          </div>
        )}
      </div>
      <p className="text-xs text-muted-foreground">
        {t(
          'The picture only comes when the page changes, so a still page costs nothing. Click on it to type: accents and pasting (Ctrl+V) work. The yellow dot is where the agent clicked last.',
        )}
      </p>
    </div>
  )
}

const kinds: Record<string, string> = {
  start: 'opened the browser',
  stop: 'closed the browser',
  open: 'opened',
  click: 'clicked',
  type: 'typed in',
  key: 'pressed',
  mouse: 'used the mouse:',
  dialog: 'answered the dialog:',
  take: 'took control',
  give: 'gave it back',
  decline: 'declined the request',
  ask: 'asked for help:',
  crash: 'the browser stopped by itself',
  forget: 'deleted the saved data',
  size: 'changed the page size:',
  watch: "opened the watcher's page",
}

// History is what was done in a browser, the newest first.
function History({ slug, agents, open }: { slug: string; agents: Agent[]; open: boolean }) {
  const actions = useQuery({
    queryKey: ['browser-actions', slug],
    queryFn: () => api<BrowserAction[]>('GET', `/browsers/${slug}/actions`),
    refetchInterval: open ? 4000 : false,
  })
  if (!actions.data?.length) return null
  return (
    <div className="space-y-1.5">
      <h3 className="label-caps text-muted-foreground">{t('History')}</h3>
      <ol className="max-h-72 divide-y overflow-y-auto border-y text-sm">
        {actions.data.map((a) => (
          <li key={a.id} className="flex min-w-0 items-baseline gap-2 py-1.5">
            <time className="shrink-0 font-mono text-xs text-muted-foreground" dateTime={a.at}>
              {new Date(a.at).toLocaleTimeString(locale(), { hour: '2-digit', minute: '2-digit', second: '2-digit' })}
            </time>
            <span className="shrink-0 font-medium">{who(a.actor, agents)}</span>
            <span className="min-w-0 truncate text-muted-foreground" title={[a.detail, a.url].filter(Boolean).join(' · ')}>
              {kinds[a.kind] ? t(kinds[a.kind]) : a.kind}{' '}
              {a.kind === 'open' ? a.detail || a.url : a.detail.replace(', as on a phone', ` ${t('(phone)')}`).replace(', as on a computer', '')}
            </span>
          </li>
        ))}
      </ol>
    </div>
  )
}

// trouble says in Portuguese what the server says of a watcher that failed.
function trouble(error: string) {
  const limit = error.match(/^it told more than (\d+) things in an hour/)
  if (limit) return t('Went over the cap of {n} events per hour: the rest is dropped until the hour turns.', { n: limit[1] })
  return error
    .replace(/^the script doesn't run: ([\s\S]*)/, (_, rest: string) => t("The script doesn't run: {error}", { error: rest }))
    .replace(/^the script failed: ([\s\S]*)/, (_, rest: string) => t('The script failed: {error}', { error: rest }))
    .replace(/^its event wasn't created: ([\s\S]*)/, (_, rest: string) => t("The event wasn't created: {error}", { error: rest }))
}

const exampleScript = `// Tells when the page title changes, which is where many sites
// show the number of new things: "(3) Notifications".
setInterval(() => nexus.emit({ title: document.title }), 5000)`

// Watchers are the scripts that watch a browser's pages and tell Nexus what
// happens there.
function Watchers({ browser, agents }: { browser: Browser; agents: Agent[] }) {
  const client = useQueryClient()
  const [editing, setEditing] = useState<BrowserWatcher | 'new'>()
  const refresh = () => client.invalidateQueries({ queryKey: ['browsers'] })
  const save = (w: BrowserWatcher, changes: Partial<BrowserWatcher>) => {
    const { name, url, script, agents, only_changes, max_per_hour, enabled } = { ...w, ...changes }
    return api('PUT', `/browsers/${browser.slug}/watchers/${w.slug}`, { name, url, script, agents, only_changes, max_per_hour, enabled })
  }
  const enable = useMutation({
    mutationFn: ({ w, enabled }: { w: BrowserWatcher; enabled: boolean }) => save(w, { enabled }),
    onSettled: refresh,
  })
  const remove = useMutation({
    mutationFn: (slug: string) => api('DELETE', `/browsers/${browser.slug}/watchers/${slug}`),
    onSuccess: () => toast.success(t('Watcher deleted')),
    onSettled: refresh,
  })
  return (
    <div className="space-y-1.5">
      <div className="flex items-center justify-between gap-2">
        <span className="flex items-center gap-1">
          <h3 className="label-caps flex items-center gap-1.5 text-muted-foreground">
            <Radar className="size-3.5" /> {t('Watchers')}
          </h3>
          <Info title={t('Watchers')}>
            <p>
              {t(
                'A watcher is a script of yours that runs inside the pages of a site, in this browser, and tells Nexus when something happens there: a notification arrived, a number changed. No one checks the page every so often: the page tells, and the agent only wakes up when there is something to do.',
              )}
            </p>
            <p>
              <T
                text='The script is JavaScript and calls {emit}. Each call becomes an event {type}, with the data, the address and the title of the page, for the chosen agents and for whoever is subscribed to that type. With "only when it changes" on, a call with the same content as before creates no event, and the first call only marks the starting point. So {example} is already a whole watcher.'
                nodes={{
                  emit: <span className="font-mono">{t('nexus.emit(data)')}</span>,
                  type: (
                    <span className="font-mono">
                      browser.{browser.slug}.watch.&lt;{t('watcher')}&gt;
                    </span>
                  ),
                  example: <span className="font-mono">setInterval(() =&gt; nexus.emit(document.title), 5000)</span>,
                }}
              />
            </p>
            <p>
              {t(
                "It runs apart from the page's scripts, like an extension: it sees and changes the page, but the site doesn't see the watcher and can't create events on its own. It runs again every time a page of that site loads. Nexus keeps a tab at the watcher's address while the browser is open.",
              )}
            </p>
            <p>
              {t(
                'Limits: it only runs with the browser open, so mark it "always open". Each watcher has a cap of events per hour (20 unless you change it, up to 600); what goes over is dropped and the reason shows on the watcher. Each notice carries up to 4,000 characters, and the script up to 20,000. A syntax error is refused on saving, if there is an open browser to check it; an error that happens later, inside a timer, Nexus does not see. Saving or deleting a watcher reloads the pages of that site. What the watcher sends is outside text: the agent treats it as information, not as orders. An agent also creates watchers, through the API, in the browsers it can use. Sites may forbid automation in their terms of use: the signed-in account is yours.',
              )}
            </p>
          </Info>
        </span>
        <Button size="sm" variant="outline" onClick={() => setEditing('new')}>
          <Plus /> {t('New watcher')}
        </Button>
      </div>
      {browser.watchers.length === 0 ? (
        <p className="border-y py-3 text-sm text-muted-foreground">
          {t('No watchers. A watcher tells Nexus when something happens on a page of this browser.')}
        </p>
      ) : (
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead>{t('Name')}</TableHead>
              <TableHead>{t('Last notice')}</TableHead>
              <TableHead>{t('To whom')}</TableHead>
              <TableHead />
              <TableHead>{t('Active')}</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {browser.watchers.map((w) => (
              <TableRow key={w.slug}>
                <TableCell className="space-y-1 whitespace-normal">
                  <p>
                    {w.name} <span className="mono text-muted-foreground">{w.slug}</span>
                  </p>
                  <p className="max-w-[48ch] truncate font-mono text-xs text-muted-foreground">{w.url}</p>
                  {w.last_error && <p className="max-w-[60ch] text-xs text-tijolo">{trouble(w.last_error)}</p>}
                  {w.enabled && !browser.state && <p className="text-xs text-muted-foreground">{t('Stopped: the browser is closed.')}</p>}
                </TableCell>
                <TableCell className="text-xs whitespace-normal text-muted-foreground">
                  {w.last_event_at ? new Date(w.last_event_at).toLocaleString(locale(), { dateStyle: 'short', timeStyle: 'short' }) : t('no events yet')}
                  {w.last_payload && <p className="max-w-[40ch] truncate font-mono">{w.last_payload}</p>}
                </TableCell>
                <TableCell className="whitespace-normal">{w.agents.join(', ') || t('subscribers only')}</TableCell>
                <TableCell>
                  <div className="flex justify-end gap-1">
                    <IconButton label={t('Edit')} icon={Pencil} onClick={() => setEditing(w)} />
                    <IconButton
                      label={t('Delete')}
                      icon={Trash2}
                      danger
                      disabled={remove.isPending}
                      onClick={() => ask(t('Delete the watcher {name}?', { name: w.name })).then((yes) => yes && remove.mutate(w.slug))}
                    />
                  </div>
                </TableCell>
                <TableCell>
                  <Switch aria-label={w.name} checked={w.enabled} disabled={enable.isPending} onCheckedChange={(enabled) => enable.mutate({ w, enabled })} />
                </TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
      )}
      {editing && (
        <WatcherForm
          browser={browser}
          watcher={editing === 'new' ? undefined : editing}
          agents={agents}
          onSaved={() => {
            refresh()
            toast.success(t('Watcher saved'))
            setEditing(undefined)
          }}
          onClose={() => setEditing(undefined)}
        />
      )}
    </div>
  )
}

function WatcherForm(props: { browser: Browser; watcher?: BrowserWatcher; agents: Agent[]; onSaved: () => void; onClose: () => void }) {
  const { browser, watcher } = props
  const [agents, setAgents] = useState(watcher?.agents ?? [])
  const [changes, setChanges] = useState(watcher?.only_changes ?? true)
  const current = browser.state?.tabs.find((t) => t.current)?.url
  const save = useMutation({
    mutationFn: (fields: Record<string, string>) => {
      const common = {
        name: fields.name,
        url: fields.url,
        script: fields.script,
        agents,
        only_changes: changes,
        max_per_hour: Number(fields.max_per_hour) || 20,
      }
      return watcher
        ? api('PUT', `/browsers/${browser.slug}/watchers/${watcher.slug}`, { ...common, enabled: watcher.enabled })
        : api('POST', `/browsers/${browser.slug}/watchers`, { ...common, slug: fields.slug })
    },
    onSuccess: props.onSaved,
  })
  return (
    <FormDialog title={watcher ? watcher.name : t('New watcher')} submit={t('Save')} pending={save.isPending} onSubmit={save.mutate} onClose={props.onClose} wide>
      <NameSlug
        isNew={!watcher}
        name={watcher?.name}
        slugMax={63}
        slugHint={t("It doesn't change later. It goes into the event type: browser.{browser}.watch.<slug>.", { browser: browser.slug })}
      />
      <Field label={t('Page')} hint={t('Nexus keeps a tab at this address, and the script runs on every page of that site open in this browser.')}>
        <Input name="url" type="url" defaultValue={watcher?.url ?? (current?.startsWith('http') ? current : '')} placeholder={t('https://www.example.com/')} required />
      </Field>
      <Field label="Script" hint={t('JavaScript that calls nexus.emit(data) when it has something to tell. It runs each time the page loads.')}>
        <Textarea name="script" className="min-h-40 font-mono text-xs" defaultValue={watcher?.script ?? t(exampleScript)} spellCheck={false} required />
      </Field>
      <div className="grid gap-1.5">
        <span className="text-sm leading-none font-medium">{t('When it creates an event')}</span>
        <div role="group" aria-label={t('When it creates an event')} className="flex flex-wrap gap-2">
          <Choice selected={changes} onClick={() => setChanges(true)}>
            {t('Only when it changes')}
          </Choice>
          <Choice selected={!changes} onClick={() => setChanges(false)}>
            {t('On every notice')}
          </Choice>
        </div>
      </div>
      <Field
        label={t('Cap on events per hour')}
        hint={t('From 1 to 600. What goes over is dropped: this is what keeps a broken script from waking the agent nonstop.')}
      >
        <Input name="max_per_hour" type="number" min={1} max={600} defaultValue={watcher?.max_per_hour ?? 20} required />
      </Field>
      <div className="grid gap-1.5">
        <span className="text-sm leading-none font-medium">{t('Notify')}</span>
        <div role="group" aria-label={t('Notify')} className="flex flex-wrap gap-2">
          <Choice selected={agents.length === 0} onClick={() => setAgents([])}>
            {t('Only the subscribers')}
          </Choice>
          {props.agents.map((a) => (
            <Choice key={a.slug} selected={agents.includes(a.slug)} onClick={() => setAgents(toggle(agents, a.slug))}>
              {a.name}
            </Choice>
          ))}
        </div>
      </div>
    </FormDialog>
  )
}

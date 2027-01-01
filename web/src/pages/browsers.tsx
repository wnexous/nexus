import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { ArrowLeft, ArrowRight, Copy, Download, Eraser, Globe, Keyboard as KeyboardIcon, ListCollapse, Loader2, Monitor, Pencil, Play, Plus, Power, Radar, RotateCw, Smartphone, Square, Tablet, Trash2, X } from 'lucide-react'
import { type FormEvent, type KeyboardEvent, type MouseEvent, type PointerEvent, type ReactNode, useEffect, useRef, useState } from 'react'
import { Link, useParams } from 'react-router'
import { toast } from 'sonner'
import { Mark, Sign, type SignKind } from '@/components/brand'
import { Choice, UsersField } from '@/components/choices'
import { Empty, Field, FormDialog, Info, NameSlug, SectionTitle } from '@/components/form'
import { IconButton } from '@/components/icon-button'
import { CanUse, UnitCard } from '@/components/unit-card'
import { Modal } from '@/components/modal'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Switch } from '@/components/ui/switch'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { Textarea } from '@/components/ui/textarea'
import { type Actors, handleOf, isAgent, useActors } from '@/lib/actors'
import { type Agent, api, type Browser, type BrowserAction, type BrowserDownload, type Browsers, type BrowserState, type BrowserTab, type BrowserWatcher } from '@/lib/api'
import { locale, T, t, tn } from '@/lib/i18n'
import { playsFilm, projector } from '@/lib/film'
import { finger, type Hand } from '@/lib/finger'
import { soft, useCovered } from '@/lib/keyboard'
import { painter } from '@/lib/picture'
import { cn, toggle } from '@/lib/utils'
import { ask } from '@/components/confirm'
import { megabytes, useMemory } from '@/lib/browser-memory'
import { Chart, Share, Usage } from './browser-memory'

// The size of the picture of a browser: what a click on it is measured in.
const WIDTH = 1280
const HEIGHT = 800

// how a browser is, in a sign and a few words.
export function browserState(b: Browser, actors: Actors): { sign: SignKind; text: string; tone?: string } {
  const names = (who: string[]) => new Intl.ListFormat(locale()).format([...new Set(who)].map(actors.name))
  if (b.requests.length > 0) return { sign: 'waiting', text: t('{name} needs you', { name: names(b.requests.map((r) => 'agent:' + r.agent_slug)) }), tone: 'text-ocre' }
  if (!b.state) return { sign: 'off', text: t('closed') }
  const drivers = b.state.tabs.map((tab) => tab.driver).filter(Boolean)
  const working = drivers.filter((d) => !actors.mine(d))
  if (working.length > 0) return { sign: 'reading', text: t('open · {name} driving', { name: names(working) }) }
  if (drivers.length > 0) return { sign: 'live', text: t('open · you in control') }
  return { sign: 'live', text: t('open · free') }
}

// body is what saving a browser sends.
function body(b: Browser, changes: Partial<Browser>) {
  const { name, description, agents, all_agents, idle_minutes, keep_open, notifications, enabled } = { ...b, ...changes }
  return { name, description, agents, all_agents, idle_minutes, keep_open, notifications, enabled }
}

const refetchBrowsers = 10_000 // for the memory of each one

function useBrowsers() {
  return useQuery({ queryKey: ['browsers'], queryFn: () => api<Browsers>('GET', '/browsers'), refetchInterval: refetchBrowsers })
}

// usePower opens a browser and closes it.
function usePower() {
  const client = useQueryClient()
  const refresh = () => client.invalidateQueries({ queryKey: ['browsers'] })
  const start = useMutation({ mutationFn: (slug: string) => api('POST', `/browsers/${slug}/start`), onSettled: refresh })
  const stop = useMutation({ mutationFn: (slug: string) => api('POST', `/browsers/${slug}/stop`), onSettled: refresh })
  return { start, stop }
}

// BrowserList is every browser, with its picture, to open, close and change:
// a part of the control.
export function BrowserList() {
  const client = useQueryClient()
  const [editing, setEditing] = useState<Browser | 'new'>()
  const [copying, setCopying] = useState<Browser>()
  const agents = useQuery({ queryKey: ['agents'], queryFn: () => api<Agent[]>('GET', '/agents') })
  const browsers = useBrowsers()
  const memory = useMemory(24)
  const refresh = () => client.invalidateQueries({ queryKey: ['browsers'] })
  const enable = useMutation({
    mutationFn: ({ b, enabled }: { b: Browser; enabled: boolean }) => api('PUT', '/browsers/' + b.slug, body(b, { enabled })),
    onSettled: refresh,
  })
  const { start, stop } = usePower()
  const forget = useMutation({
    mutationFn: (slug: string) => api('DELETE', `/browsers/${slug}/data`),
    onSuccess: () => toast.success(t("Data deleted: this browser's logins are gone")),
    onSettled: refresh,
  })
  const remove = useMutation({
    mutationFn: (slug: string) => api('DELETE', '/browsers/' + slug),
    onSuccess: () => toast.success(t('Browser deleted')),
    onSettled: refresh,
  })
  const data = browsers.data
  const names = agents.data ?? []
  const actors = useActors()

  return (
    <>
      <SectionTitle
        title={t('Browsers')}
        info={
          <>
            <p>
              {t(
                "Each browser is a real Chrome, with its data kept: the login you make here keeps working after closing, restarting and a deploy. The agent drives by the page's text, with the elements numbered, so it works with a model that can't see images. You see the screen live and take over the mouse and keyboard by clicking on it, right away, to sign in to an account, type a code or solve a captcha. With a finger, a tap clicks, going up or down scrolls, and going sideways, or holding still first, drags. On a phone, the keyboard opens when you tap a field to write in, or by its button. The agent that needs this asks and ends its turn: waiting for you costs nothing, and it is told when you give it back.",
              )}
            </p>
            <p>
              {t(
                "Limits: any number of browsers may be open while there is memory (from 90% of the container's, no other opens until you close one), with up to {tabs} tabs each. Each agent works in a tab of its own, so several use the same browser at once, with the same logins: one that signs out of an account signs everyone out. A browser closes by itself after the idle time you choose (15 minutes if you don't change it, and at least 1 hour while a window shows it), unless a request for help is waiting, or it is marked as always open; the logins stay. Nexus reopens an always-open one by itself within 30 seconds if it crashes or is closed. They only go out to the internet, they can't reach the local network. What you type here is never recorded: the history says you typed, not what. A request for help with no answer closes in 24 hours. The history keeps 30 days. The agent only sees the text of the page's main frame: what is inside frames from other sites (captcha, payment box) it doesn't read. A native list of options (select) doesn't show in the picture: choose with the keyboard arrows. The page size (computer, tablet, phone) is per tab: you change it with the icons beside the address and the agent with the browser_size tool, from 240 to 1920 wide; it goes back to 1280×800 when Nexus restarts. An agent can put one of the files in a page, and take to the files what a page downloads (browser_download), up to 300 MB; you find it in the list of downloads of the browser. A download is kept for 6 hours, and until the browser closes. Some sites refuse automated browsers; there is no trick here to get around that, and no captcha solver.",
                { tabs: data?.max_tabs ?? 8 },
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
      </SectionTitle>
      <div className="mb-4 text-sm text-muted-foreground">
        <Host data={data} />
      </div>
      <div className="grid gap-4 sm:grid-cols-2 xl:grid-cols-3">
        {data?.browsers.map((b) => (
          <UnitCard
            key={b.slug}
            to={'/browsers/' + b.slug}
            name={b.name}
            picture={<Preview browser={b} />}
            state={browserState(b, actors)}
            about={b.description}
            users={<CanUse all={b.all_agents} slugs={b.agents} agents={names} />}
            controls={
              <>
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
                <Switch className="ml-2" aria-label={b.name} checked={b.enabled} disabled={enable.isPending} onCheckedChange={(enabled) => enable.mutate({ b, enabled })} />
              </>
            }
          >
            <div className="text-xs text-muted-foreground">
              <Usage browser={b} memory={memory.data} limit={memory.data?.limit || limitOf(data)} now={memory.dataUpdatedAt / 1000} />
            </div>
            {(b.keep_open || b.notifications || b.watchers.length > 0) && (
              <p className="flex flex-wrap gap-x-3 text-xs text-paper-dim">
                {b.keep_open && <span>{t('always open')}</span>}
                {b.notifications && <span>{t('notifications become events')}</span>}
                {b.watchers.length > 0 && <span>{tn(b.watchers.length, '1 watcher', '{n} watchers')}</span>}
              </p>
            )}
          </UnitCard>
        ))}
      </div>
      {data?.browsers.length === 0 && (
        <Empty>{t('No browsers yet. Create one, open it, sign in to what the agents will need and say which agents can use it.')}</Empty>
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

// Preview is a browser's open tabs, in pictures: those in use first, and the
// last one used. Of a tab nobody uses, the picture is the last one taken. They come again every 20 seconds while the page is in view.
function Preview({ browser }: { browser: Browser }) {
  const [at, setAt] = useState(() => Date.now())
  useEffect(() => {
    const every = window.setInterval(() => document.hidden || setAt(Date.now()), 20_000)
    return () => clearInterval(every)
  }, [])
  const rank = (tab: BrowserTab) => (tab.driver ? 2 : 0) + (tab.current ? 1 : 0)
  const all = [...(browser.state?.tabs ?? [])].sort((a, b) => rank(b) - rank(a))
  const tabs = all.slice(0, 4)
  return (
    <div className="relative aspect-[16/10] overflow-hidden rounded-2xl bg-ink-1">
      {!browser.state ? (
        <div className="grid size-full place-items-center text-sm text-muted-foreground">
          <span className="flex items-center gap-2">
            <Sign kind="off" /> {t('closed')}
          </span>
        </div>
      ) : tabs.length === 0 ? (
        <div className="grid size-full place-items-center text-sm text-muted-foreground">{t('no tabs')}</div>
      ) : (
        <div className={cn('grid size-full gap-1', tabs.length > 1 && 'grid-cols-2', tabs.length > 2 && 'grid-rows-2')}>
          {tabs.map((tab, i) => (
            <Shot
              key={tab.n}
              src={`/api/browsers/${browser.slug}/screenshot?tab=${tab.n}&at=${at}`}
              title={tab.title || tab.url || t('new tab')}
              tab={tab}
              more={i === 3 ? all.length - 4 : 0}
              className={tabs.length === 3 && i === 0 ? 'row-span-2' : undefined}
            />
          ))}
        </div>
      )}
    </div>
  )
}

// Face is who is in a tab, a person or an agent: lit while they use it or it
// waits for a person there, and quiet for the last agent that did.
function Face({ tab, size = 16 }: { tab: BrowserTab; size?: number }) {
  const handle = handleOf(tab.driver) || tab.agent
  if (!handle) return null
  return <Mark name={handle} size={size} className={tab.driver || tab.request ? 'ring-2 ring-ocre' : 'opacity-45'} />
}

// Shot is the picture of a tab with its title over it, or only the title
// when there is no picture of it yet. more is how many tabs aren't shown.
function Shot({ src, title, tab, more, className }: { src: string; title: string; tab: BrowserTab; more: number; className?: string }) {
  const [failed, setFailed] = useState('')
  return (
    <div className={cn('relative min-h-0 overflow-hidden bg-ink-2', className)}>
      {failed !== src && <img src={src} alt="" loading="lazy" className="size-full object-cover object-top" onError={() => setFailed(src)} />}
      <span className="absolute inset-x-1.5 bottom-1.5 flex items-center gap-1.5 rounded-full bg-ink-0/75 px-2 py-0.5 text-[11px] text-paper backdrop-blur-sm" title={title}>
        <Face tab={tab} size={13} />
        <span className="min-w-0 truncate">{title}</span>
        {more > 0 && <span className="ml-auto shrink-0 text-muted-foreground">+{more}</span>}
      </span>
    </div>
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
export function BrowserForm(props: { browser?: Browser; copyOf?: Browser; agents: Agent[]; onSaved: (slug: string) => void; onClose: () => void }) {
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
    onSuccess: (_, fields) => props.onSaved(fields.slug),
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
        <Field label={t('Closes by itself after (minutes idle)')} hint={t('From 1 to 1440. While a window shows it, at least 60. The logins stay saved.')}>
          <Input name="idle_minutes" type="number" min={1} max={1440} defaultValue={base?.idle_minutes ?? 15} required />
        </Field>
      )}
      <UsersField agents={props.agents} all={all} selected={agents} onAll={setAll} onChange={setAgents} none={t('With no agent, the browser is only yours.')} />
    </FormDialog>
  )
}

// BrowserWindow is one browser, live: the window is the browser. What is
// around it, its memory, its watchers and what was done in it, opens apart.
export function BrowserWindow() {
  const { slug = '' } = useParams()
  const agents = useQuery({ queryKey: ['agents'], queryFn: () => api<Agent[]>('GET', '/agents') })
  const browsers = useBrowsers()
  const { start, stop } = usePower()
  const [about, setAbout] = useState(false)
  const names = agents.data ?? []
  const browser = browsers.data?.browsers.find((b) => b.slug === slug)
  if (browsers.isSuccess && !browser) return <div className="p-4"><Empty>{t('There is no browser {slug}.', { slug })}</Empty></div>
  if (!browser) return null
  const actions = (
    <>
      <IconButton label={t('Memory, watchers and history')} icon={ListCollapse} onClick={() => setAbout(true)} />
      {browser.state && <IconButton label={t('Close (the logins stay)')} icon={Power} disabled={stop.isPending} onClick={() => stop.mutate(slug)} />}
    </>
  )
  return (
    <div className="flex h-dvh flex-col">
      {browser.state ? (
        <Live key={slug} browser={browser} actions={actions} />
      ) : (
        <>
          <div className="flex justify-end px-2 pt-2">{actions}</div>
          <div className="grid flex-1 place-items-center p-6">
            <div className="grid justify-items-center gap-4 text-center text-sm">
              <Globe className="size-10 text-muted-foreground" strokeWidth={1.25} />
              <p className="text-muted-foreground">{t('Closed. The logins are saved.')}</p>
              {browser.enabled ? (
                <Button disabled={start.isPending || !browsers.data?.host} onClick={() => start.mutate(slug)}>
                  {start.isPending ? <Loader2 className="animate-spin" /> : <Play />} {t('Open')}
                </Button>
              ) : (
                <Link to="/control" className="text-muted-foreground underline">
                  {t('It is switched off: switch it on in the control to open it.')}
                </Link>
              )}
            </div>
          </div>
        </>
      )}
      {about && (
        <Modal title={browser.name} description={browser.description} size="xl" onClose={() => setAbout(false)}>
          <Chart browser={browser} />
          <Watchers browser={browser} agents={names} />
          <History slug={browser.slug} open={!!browser.state} />
        </Modal>
      )}
    </div>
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
const held = [1, 4, 2] // the same buttons, as what a mouse holds tells them

// destination is what the address bar opens: an address as it is, and other
// text as a Google search, as Chrome does.
function destination(text: string) {
  const s = text.trim()
  if (/^[a-z][a-z0-9+.-]*:\/\//i.test(s) || s === 'about:blank') return s
  const host = /^(localhost|[^\s/?#:]+\.[a-z]{2,}|\d{1,3}(\.\d{1,3}){3})(:\d+)?([/?#]|$)/i
  if (!/\s/.test(s) && host.test(s)) return s
  return 'https://www.google.com/search?q=' + encodeURIComponent(s)
}

// Live shows a browser as it is now, and passes on what the person does on
// its picture: a tab of it, the one the person chose, whoever is in the
// others. Doing anything in it while someone else, or no one, drives it asks
// first whether to take control of that tab; the person gives it back, or it
// goes back by itself when they leave or do nothing for a while.
function Live({ browser, actions }: { browser: Browser; actions: ReactNode }) {
  const client = useQueryClient()
  const actors = useActors()
  const canvas = useRef<HTMLCanvasElement>(null)
  const keys = useRef<HTMLTextAreaElement>(null)
  const bar = useRef<HTMLInputElement>(null)
  const socket = useRef<WebSocket>(null)
  const moved = useRef(0)
  const [state, setState] = useState<BrowserState | undefined>(browser.state ?? undefined)
  const [connected, setConnected] = useState(false)
  const [address, setAddress] = useState('')
  const [typing, setTyping] = useState(false) // the person is writing an address
  const [asking, setAsking] = useState<{ then: () => void } | null>(null) // whether to take control, before doing this
  const [note, setNote] = useState('')
  const [answer, setAnswer] = useState('')
  const [downloads, setDownloads] = useState(false) // their list is open
  const slug = browser.slug
  // The tab that is watched, to come back to it: first, one where an agent waits.
  const at = useRef(browser.requests[0]?.tab ?? 0)
  // On a phone the keyboard takes half of the screen: it opens when a tap
  // leaves the page waiting for text, or by its button, and then the page
  // takes the rest of it.
  const area = useRef<HTMLDivElement>(null)
  const covered = useCovered(area)
  const [writing, setWriting] = useState(false) // what is typed goes to the page
  const byFinger = useRef(false) // the last touch on the picture wasn't a mouse's
  const last = useRef(0) // where the last tap was, down the page, from 0 to 1
  const [tapped, setTapped] = useState(0) // the same, once the keyboard opens: a page that moves under a finger isn't tapped
  const [whole, setWhole] = useState(true) // what an agent asked for is all shown, where there is little room

  useEffect(() => {
    let ws: WebSocket
    let retry: number
    let stopped = false
    let plays: boolean | null = null
    let film: ReturnType<typeof projector> | null = null
    const paint = painter(() => canvas.current)
    const connect = async () => {
      plays ??= await playsFilm()
      if (stopped) return
      film?.stop()
      film = projector(
        () => canvas.current,
        () => {},
        () => {
          plays = false // from here on, in pictures
          ws.close()
        },
      )
      ws = new WebSocket(`${location.protocol === 'https:' ? 'wss' : 'ws'}://${location.host}/ws/browsers/${slug}?tab=${at.current}${plays ? '&video=1' : ''}`)
      ws.binaryType = 'arraybuffer'
      socket.current = ws
      ws.onopen = () => setConnected(true)
      ws.onmessage = (message) => {
        if (typeof message.data === 'string') {
          const told = JSON.parse(message.data) as BrowserState | { error: string }
          if ('error' in told) toast.error(refusal(told.error), { id: told.error })
          else {
            at.current = told.tabs.find((tab) => tab.current)?.n ?? 0
            setState(told)
          }
          return
        }
        // A picture is a JPEG; the first byte of a frame of the video is 0 or 1.
        const data = message.data as ArrayBuffer
        if (new Uint8Array(data, 0, 1)[0] < 2) film?.show(data)
        else paint.show(new Blob([data], { type: 'image/jpeg' }))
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
      paint.stop()
      film?.stop()
      clearTimeout(retry)
      ws?.close()
    }
  }, [slug, client])

  const current = state?.tabs.find((tab) => tab.current)
  const driver = current?.driver ?? ''
  const mine = actors.mine(driver)
  const request = browser.requests.find((r) => r.id === current?.request)
  const elsewhere = browser.requests.find((r) => r.tab > 0 && r.tab !== current?.n)
  // Who already uses one tab needs no question to go on in a free one.
  const may = mine || (!driver && !request && !!state?.tabs.some((tab) => actors.mine(tab.driver)))
  const driving = useRef(mine)
  useEffect(() => {
    driving.current = mine
  }, [mine])
  const covering = writing && covered > 0 && !current?.dialog
  const write = () => {
    setTapped(last.current)
    keys.current?.blur() // closed by the phone's own button, its keyboard opens only for a new focus
    keys.current?.focus({ preventScroll: true })
  }
  const taps = current?.taps ?? 0
  const field = !!current?.field
  const seen = useRef({ tab: 0, taps: 0 })
  useEffect(() => {
    const before = seen.current
    seen.current = { tab: current?.n ?? 0, taps }
    if (before.tab !== seen.current.tab || before.taps === taps || !byFinger.current || !driving.current || !soft()) return
    if (!field) keys.current?.blur()
    else if (document.activeElement !== keys.current || !covered) write()
    else setTapped(last.current)
  }, [taps, field, current?.n, covered])
  const send = (input: Record<string, unknown>) => {
    if (socket.current?.readyState === WebSocket.OPEN) socket.current.send(JSON.stringify(input))
  }
  // guard does something in the tab at once if the person drives it, and else
  // asks first.
  const guard = (then: () => void) => (may ? then() : setAsking({ then }))
  const watch = (n: number) => {
    send({ t: 'tab', n })
    setTyping(false)
    setAsking(null)
  }
  const closeTab = (tab: BrowserTab) => {
    const close = () => send({ t: 'closetab', n: tab.n })
    if ((!tab.driver || actors.mine(tab.driver)) && !tab.request) return close()
    ask(t('{name} is using this tab. Close it?', { name: actors.mine(tab.driver) || !tab.driver ? actors.named(tab.agent) : actors.name(tab.driver) })).then((yes) => yes && close())
  }
  const blank = (url?: string) => !url || url === 'about:blank'
  const shown = typing ? address : blank(current?.url) ? '' : (current?.url ?? '')
  // The picture has the size of the tab's page, which may be a phone's.
  const width = current?.width || WIDTH
  const height = current?.height || HEIGHT
  const size = useRef({ width, height })
  size.current = { width, height }

  // Where on the page a point of the picture is, whatever size it is shown at.
  const point = (e: { clientX: number; clientY: number }) => {
    const box = canvas.current!.getBoundingClientRect()
    // What is dragged out of the picture stays at the page's edge.
    const within = (at: number, side: number) => Math.min(Math.max(at, 0), side - 1)
    return { x: within(((e.clientX - box.left) * width) / box.width, width), y: within(((e.clientY - box.top) * height) / box.height, height) }
  }
  const mouse = (type: string) => (e: MouseEvent) => {
    if (type === 'mouseMoved') {
      if (!mine || Date.now() - moved.current < 40) return
      moved.current = Date.now()
    } else {
      e.preventDefault()
      if (!may) {
        if (type === 'mousePressed') guard(() => (byFinger.current && soft()) || keys.current?.focus({ preventScroll: true }))
        return
      }
      keys.current?.focus({ preventScroll: true })
    }
    // The moves are sent at a pace: where it lets go is told as a move too, or what is dragged stops short of it.
    if (type === 'mouseReleased') send({ t: 'mouse', type: 'mouseMoved', ...point(e), button: 'none', buttons: held[e.button] ?? 0, mods: mods(e) })
    send({ t: 'mouse', type, ...point(e), button: type === 'mouseMoved' ? 'none' : buttons[e.button], buttons: e.buttons, clicks: e.detail || 1, mods: mods(e) })
  }
  // A finger, or a pen, while the person drives. Before that a tap comes as a
  // mouse's, which asks whether to take control.
  const hand: Hand = {
    point,
    move: (at, pressed) => send({ t: 'mouse', type: 'mouseMoved', ...at, button: 'none', buttons: pressed ? 1 : 0 }),
    press: (at, clicks) => send({ t: 'mouse', type: 'mousePressed', ...at, button: 'left', buttons: 1, clicks }),
    release: (at, clicks) => {
      last.current = at.y / height
      send({ t: 'mouse', type: 'mouseReleased', ...at, button: 'left', buttons: 0, clicks })
    },
    scroll: (at, dx, dy) => send({ t: 'mouse', type: 'mouseWheel', ...at, dx, dy }),
    tapped: () => soft() || keys.current?.focus({ preventScroll: true }),
  }
  const [fingers] = useState(finger)
  const touch = (does: 'down' | 'move' | 'up' | 'lost') => (e: PointerEvent<HTMLCanvasElement>) => {
    if (does === 'down') byFinger.current = e.pointerType !== 'mouse'
    if (does === 'down' && mine && e.pointerType === 'mouse') e.currentTarget.setPointerCapture(e.pointerId) // it may let go out of the picture
    if (e.pointerType === 'mouse' || (does === 'down' && !mine)) return
    if (does === 'down') {
      e.preventDefault() // no mouse events after it
      e.currentTarget.setPointerCapture(e.pointerId)
    }
    fingers[does](e.nativeEvent, hand)
  }
  // The wheel must not scroll the Nexus page too, and React listens to it in a
  // way that can't say so. While the person doesn't drive, it scrolls the
  // Nexus page.
  useEffect(() => {
    const c = canvas.current
    if (!c) return
    const wheel = (e: WheelEvent) => {
      if (!driving.current) return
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
    if (!mine) return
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
    if (text && mine) send({ t: 'text', text })
  }
  const go = (url: string) =>
    guard(() => {
      send({ t: 'nav', url, n: 0 })
      setTyping(false)
    })
  // A new tab, as Chrome's +: with no page, and the address bar ready. It
  // takes nothing from anyone.
  const another = () => {
    send({ t: 'nav', url: 'new', n: 0 })
    setAddress('')
    setTyping(true)
    bar.current?.focus()
  }

  const give = useMutation({
    mutationFn: () => api('POST', `/browsers/${slug}/give`, { tab: current?.n ?? 0, note }),
    onSuccess: () => setNote(''),
    onSettled: () => client.invalidateQueries({ queryKey: ['browsers'] }),
  })
  const take = useMutation({
    mutationFn: () => api('POST', `/browsers/${slug}/take`, { tab: current?.n ?? 0 }),
  })
  const decide = useMutation({
    mutationFn: (done: boolean) => api('POST', `/browser-requests/${request?.id}/${done ? 'done' : 'decline'}`, { note }),
    onSuccess: () => setNote(''),
    onSettled: () => client.invalidateQueries({ queryKey: ['browsers'] }),
  })
  const noteField = (placeholder: string) => (
    <Input className="h-7 w-64 max-w-full" placeholder={placeholder} value={note} onChange={(e) => setNote(e.target.value)} aria-label={t('Note for the agent')} />
  )
  const takeOver = async () => {
    const then = asking?.then
    setAsking(null)
    setWhole(false)
    await take.mutateAsync()
    then?.()
  }

  return (
    <>
      <div className={cn('@container flex shrink-0 items-start gap-2 border-b py-1 pr-2 pl-3 text-sm', covering && 'hidden')}>
        <div className="flex min-h-8 min-w-0 flex-1 flex-wrap items-center gap-x-3 gap-y-1 pointer-coarse:min-h-11" role="status">
          {request ? (
            <>
              <Sign kind="waiting" />
              <button
                type="button"
                className={cn('min-w-0 cursor-default text-left @max-xl:cursor-pointer', !whole && '@max-xl:flex-1 @max-xl:truncate')}
                aria-expanded={whole}
                onClick={() => setWhole(!whole)}
              >
                <span className="font-medium text-ocre">{t('{name} asked for help:', { name: actors.named(request.agent_slug) })}</span> {request.reason}
              </button>
              <span className="ml-auto flex flex-wrap items-center gap-2">
                <span className={cn(!whole && '@max-xl:hidden')}>{noteField(t('Note (optional)'))}</span>
                <Button size="sm" disabled={decide.isPending} onClick={() => decide.mutate(true)}>
                  {t('Done')}
                </Button>
                <Button size="sm" variant="outline" className={cn(!whole && '@max-xl:hidden')} disabled={decide.isPending} onClick={() => decide.mutate(false)}>
                  {t('Decline')}
                </Button>
              </span>
            </>
          ) : mine ? (
            <>
              <Mark name={handleOf(driver)} size={20} />
              <span>{t('With you. It goes back by itself if you leave or stop for 2 minutes.')}</span>
              <span className="ml-auto flex flex-wrap items-center gap-2">
                {current?.waiting && noteField(t('Note (optional)'))}
                <Button size="sm" disabled={give.isPending} onClick={() => give.mutate()}>
                  {current?.waiting ? t('Give back to {name}', { name: actors.named(current.waiting) }) : t('Give back')}
                </Button>
              </span>
            </>
          ) : driver ? (
            <>
              <Mark name={handleOf(driver)} size={20} />
              <span>{t('{name} is using it.', { name: actors.name(driver) })}</span>
              <Button size="sm" variant="outline" className="ml-auto" disabled={take.isPending} onClick={() => setAsking({ then: () => {} })}>
                {t('Take over')}
              </Button>
            </>
          ) : (
            <>
              <Sign kind="new" />
              <span className="text-muted-foreground">{t('Free. Click the screen to use it.')}</span>
            </>
          )}
        </div>
        <span className="flex min-h-8 items-center pointer-coarse:min-h-11">
          {!!state?.downloads?.length && <IconButton label={t('Downloads')} icon={Download} onClick={() => setDownloads(true)} />}
          {actions}
        </span>
      </div>
      {elsewhere && (
        <div className={cn('flex shrink-0 items-center gap-2 border-b py-1 pr-2 pl-3 text-sm', covering && 'hidden')} role="status">
          <Sign kind="waiting" />
          <span className="min-w-0 truncate">
            <span className="font-medium text-ocre">{t('{name} asked for help in another tab:', { name: actors.named(elsewhere.agent_slug) })}</span> {elsewhere.reason}
          </span>
          <Button size="sm" variant="outline" className="ml-auto shrink-0" onClick={() => watch(elsewhere.tab)}>
            {t('Go to it')}
          </Button>
        </div>
      )}
      <div ref={area} className="flex min-h-0 flex-1 flex-col bg-ink-1">
        {/* The tabs, as Chrome's: the one seen joins the bar under it, and many get narrow. */}
        <div className={cn('flex shrink-0 items-end gap-px px-2 pt-2', covering && 'hidden')} role="tablist" aria-label={t('Tabs')}>
          {state?.tabs.map((tab) => (
            <div
              key={tab.n}
              role="tab"
              aria-selected={tab.current}
              className={cn(
                '@container relative flex h-9 w-56 min-w-0 shrink items-center gap-1 rounded-t-xl pr-1.5 pl-2.5 text-xs',
                tab.current ? 'bg-ink-3 text-paper' : 'text-muted-foreground hover:bg-ink-2',
              )}
            >
              <button
                type="button"
                className="flex h-full min-w-0 flex-1 items-center gap-2 text-left"
                onClick={() => watch(tab.n)}
                title={[tab.driver ? actors.name(tab.driver) : actors.named(tab.agent), tab.title, tab.url].filter(Boolean).join('\n')}
              >
                <Face tab={tab} />
                {tab.loading ? <Loader2 className="size-3.5 shrink-0 animate-spin" /> : !tab.agent && !tab.driver && <Globe className="size-3.5 shrink-0" />}
                {tab.request && <Sign kind="waiting" />}
                <span className="min-w-0 flex-1 truncate">{tab.title || (blank(tab.url) ? t('New tab') : tab.url)}</span>
              </button>
              <button
                type="button"
                className={cn(
                  'grid size-5 shrink-0 place-items-center rounded-full text-muted-foreground hover:bg-ink-1 hover:text-paper',
                  !tab.current && '@max-[5.5rem]:hidden',
                )}
                aria-label={t('Close the tab {title}', { title: tab.title })}
                onClick={() => closeTab(tab)}
              >
                <X className="size-3" />
              </button>
            </div>
          ))}
          <IconButton
            label={t('New tab')}
            icon={Plus}
            className="mb-1 ml-1 size-7 shrink-0 rounded-full"
            onClick={another}
          />
        </div>
        <form
          className="flex shrink-0 items-center gap-1 bg-ink-3 px-2 py-1.5"
          onSubmit={(e) => {
            e.preventDefault()
            if (shown.trim()) go(destination(shown))
          }}
        >
          <IconButton type="button" label={t('Back')} icon={ArrowLeft} onClick={() => go('back')} />
          <IconButton type="button" label={t('Forward')} icon={ArrowRight} onClick={() => go('forward')} />
          <IconButton type="button" label={t('Reload')} icon={RotateCw} onClick={() => go('reload')} />
          <Input
            ref={bar}
            className="h-8 min-w-0 flex-1 rounded-full border-transparent bg-ink-1 px-4 text-[13px]"
            aria-label={t('Address')}
            placeholder={t('Search Google or type a URL')}
            value={shown}
            onFocus={(e) => {
              setAddress(blank(current?.url) ? '' : (current?.url ?? ''))
              setTyping(true)
              e.currentTarget.select()
            }}
            onBlur={() => setTyping(false)}
            onChange={(e) => setAddress(e.target.value)}
          />
          {mine && (
            <IconButton
              type="button"
              label={t('Keyboard')}
              icon={KeyboardIcon}
              className={cn('hidden pointer-coarse:inline-flex', covering && 'bg-ink-1 text-ocre')}
              aria-pressed={covering}
              onMouseDown={(e) => e.preventDefault()} // it doesn't take the focus, which would close the keyboard
              onClick={() => (covering ? keys.current?.blur() : write())}
            />
          )}
          {!covering && sizes.map((sz) => (
            <IconButton
              key={sz.name}
              type="button"
              label={t('View as {size} ({w}×{h})', { size: t(sz.name), w: sz.w, h: sz.h })}
              icon={sz.icon}
              className={width === sz.w && height === sz.h ? 'bg-ink-1 text-ocre' : undefined}
              aria-pressed={width === sz.w && height === sz.h}
              onClick={() => guard(() => send({ t: 'size', w: sz.w, h: sz.h, mobile: sz.mobile }))}
            />
          ))}
        </form>
        {/* The picture is as large as it fits whole in the window. Over a phone's
            keyboard it is as wide as the window, at where the person tapped. */}
        <div className={cn('relative grid min-h-0 flex-1 overflow-hidden [container-type:size]', covering ? 'place-items-start' : 'place-items-center')}>
          <textarea
            ref={keys}
            className="pointer-events-none absolute top-0 left-0 size-px text-base opacity-0"
            aria-label={t('Browser keyboard')}
            autoCapitalize="off"
            autoCorrect="off"
            spellCheck={false}
            onFocus={() => setWriting(true)}
            onBlur={() => setWriting(false)}
            onKeyDown={key('keyDown')}
            onKeyUp={key('keyUp')}
            onInput={typed}
            onCompositionEnd={typed}
          />
          <div
            className="relative"
            style={
              covering
                ? { width: '100cqw', transform: `translateY(calc(-1 * clamp(0px, ${(100 * tapped * height) / width}cqw - 40cqh, max(0px, ${(100 * height) / width}cqw - 100cqh))))` }
                : { width: `min(100cqw, calc(100cqh * ${width / height}))` }
            }
          >
            <canvas
              ref={canvas}
              width={width}
              height={height}
              className={cn('block h-auto w-full', mine ? 'cursor-default touch-none' : 'cursor-pointer')}
              onPointerDown={touch('down')}
              onPointerMove={touch('move')}
              onPointerUp={touch('up')}
              onPointerCancel={touch('lost')}
              onMouseDown={mouse('mousePressed')}
              onMouseUp={mouse('mouseReleased')}
              onMouseMove={mouse('mouseMoved')}
              onContextMenu={(e) => e.preventDefault()}
            />
            {current?.cursor && isAgent(driver) && (
              <span
                className="pointer-events-none absolute flex -translate-x-1 -translate-y-1 items-center gap-1"
                style={{ left: `${(current.cursor.x / width) * 100}%`, top: `${(current.cursor.y / height) * 100}%` }}
              >
                <span className="size-2.5 rounded-full bg-ocre ring-2 ring-ink-0" />
                <span className="rounded-full bg-paper px-2 py-0.5 text-xs font-semibold text-ink-0">
                  {actors.name(driver)}
                  {current.cursor.label ? ` · ${current.cursor.label}` : ''}
                </span>
              </span>
            )}
            {current?.dialog && mine && (
              <div className="absolute inset-0 grid place-items-center bg-ink-0/70 p-4">
                <div className="glass-float grid w-full max-w-md gap-3 rounded-3xl p-5 text-sm">
                  <p className="label-caps text-muted-foreground">{t('The page asks')}</p>
                  <p className="break-words whitespace-pre-wrap">{current.dialog.message}</p>
                  {current.dialog.type === 'prompt' && <Input value={answer} onChange={(e) => setAnswer(e.target.value)} aria-label={t('Answer')} autoFocus />}
                  <div className="flex justify-end gap-2">
                    {current.dialog.type !== 'alert' && (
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
            {asking && (
              <div className="absolute inset-0 grid place-items-center bg-ink-0/70 p-4 backdrop-blur-[2px]" role="dialog" aria-modal="true" aria-label={t('Take control?')}>
                <div className="glass-float grid w-full max-w-sm gap-3 rounded-3xl p-5 text-sm">
                  <p className="text-base font-semibold">{t('Take control?')}</p>
                  <p className="text-muted-foreground">
                    {isAgent(driver)
                      ? t('{name} is using this tab. While you use it, it waits, and it is told when you give it back. The other tabs go on.', { name: actors.name(driver) })
                      : driver
                        ? t('{name} is using this tab. If you take it, it is with you, and they go on watching.', { name: actors.name(driver) })
                        : request
                        ? t('{name} asked for your help here. While you use this tab, no agent acts in it.', { name: actors.named(request.agent_slug) })
                        : t('While you use this tab, no agent acts in it.')}{' '}
                    {t('It goes back by itself if you leave or do nothing for 2 minutes.')}
                  </p>
                  <div className="flex justify-end gap-2">
                    <Button size="sm" variant="outline" onClick={() => setAsking(null)}>
                      {t('Cancel')}
                    </Button>
                    <Button size="sm" autoFocus disabled={take.isPending} onClick={takeOver}>
                      {t('Take control')}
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
        </div>
        <div className="shrink-0" style={{ height: covered }} aria-hidden />
      </div>
      {downloads && <Downloads slug={slug} list={state?.downloads ?? []} onClose={() => setDownloads(false)} />}
    </>
  )
}

// Downloads are the files that the pages of a browser downloaded, for a
// person to keep on their computer.
function Downloads({ slug, list, onClose }: { slug: string; list: BrowserDownload[]; onClose: () => void }) {
  const says = (d: BrowserDownload) => {
    if (d.state === 'failed') return t('failed')
    if (d.state === 'ready') return weight(d.size)
    return d.size > 0 ? t('coming: {got} of {size}', { got: weight(d.got), size: weight(d.size) }) : t('coming: {got} so far', { got: weight(d.got) })
  }
  return (
    <Modal title={t('Downloads')} description={t('What the pages of this browser downloaded. It is kept for 6 hours, and until the browser closes.')} onClose={onClose}>
      <ul className="grid grid-cols-1 divide-y">
        {list.map((d) => (
          <li key={d.n} className="flex min-h-12 min-w-0 items-center gap-3 py-1.5 text-sm">
            <span className="min-w-0 flex-1">
              <span className="block truncate" title={d.name}>
                {d.name}
              </span>
              <span className="block text-xs text-muted-foreground">
                {says(d)} · {new Date(d.at).toLocaleTimeString(locale(), { timeStyle: 'short' })}
              </span>
            </span>
            {d.state === 'coming' && <Loader2 className="size-4 shrink-0 animate-spin text-muted-foreground" aria-hidden />}
            {d.state === 'ready' && (
              <Button asChild size="sm" variant="outline">
                <a href={`/api/browsers/${slug}/downloads/${d.n}`} download={d.name}>
                  <Download /> {t('Download')}
                </a>
              </Button>
            )}
          </li>
        ))}
      </ul>
    </Modal>
  )
}

// weight is the size of a file, as people read it.
const weight = (bytes: number) => (bytes < 1 << 20 ? Math.max(1, Math.round(bytes / 1024)) + ' KB' : megabytes(bytes))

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
  upload: 'put a file in the page:',
  download: 'took a download to the files:',
}

// History is what was done in a browser, the newest first.
function History({ slug, open }: { slug: string; open: boolean }) {
  const actors = useActors()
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
            <span className="inline-flex shrink-0 items-center gap-1.5 self-center font-medium">
              {handleOf(a.actor) && <Mark name={handleOf(a.actor)} size={16} />}
              {actors.name(a.actor)}
            </span>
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

/** What went wrong with what a person did on the live picture. */
function refusal(error: string) {
  if (!error.startsWith("the page didn't get it")) return error
  return t(
    "The page didn't get the click: something of Chrome's own, which the picture doesn't show, is probably over it. Open the address in a new tab, and close this one.",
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

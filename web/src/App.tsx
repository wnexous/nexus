import { useQuery } from '@tanstack/react-query'
import {
  Activity,
  Blocks,
  Bot,
  Clock,
  Cpu,
  Eye,
  Folder,
  Gauge,
  KeyRound,
  KeySquare,
  List,
  Map as MapIcon,
  MemoryStick,
  MessageSquare,
  Plug,
  Settings as SettingsIcon,
  SlidersHorizontal,
  Sparkles,
  SquareKanban,
  Users as UsersIcon,
  Webhook,
} from 'lucide-react'
import { Fragment, lazy, type ReactNode, Suspense, useEffect, useMemo, useState } from 'react'
import { Link, Navigate, Route, Routes, useLocation, useNavigate } from 'react-router'
import { ApprovalRow } from '@/components/approvals'
import { Sign } from '@/components/brand'
import { ChatPage, FloatingChat, useChatRoom } from '@/components/chat'
import { Asker } from '@/components/confirm'
import { Empty } from '@/components/form'
import { Modal } from '@/components/modal'
import { type Section, SettingsWindow } from '@/components/settings-window'
import { TooltipProvider } from '@/components/ui/tooltip'
import { useApprovals } from '@/lib/approvals'
import { type Agent, api, ApiError, type Browsers, type Profile, type User } from '@/lib/api'
import { useLive } from '@/lib/events'
import { tell, useTall } from '@/lib/frame'
import { language, setLanguage, t, tn } from '@/lib/i18n'
import { Looks, looksFor } from '@/lib/marks'
import { shortcutOf } from '@/lib/keys'
import { framed, general, openWindow, placeOf, settingsAt, settingsHash } from '@/lib/places'
import { onTouch, stayOn } from '@/lib/push'
import { turnState, useNow } from '@/lib/turns'
import AgentPage from '@/pages/agent'
import Agents from '@/pages/agents'
import { BrowserWindow } from '@/pages/browsers'
import Control from '@/pages/control'
import Spending from '@/pages/spending'
import Crons from '@/pages/crons'
import Engines from '@/pages/engines'
import { EnvironmentWindow } from '@/pages/environments/window'
import Events from '@/pages/events'
import Files from '@/pages/files'
import Integrations from '@/pages/integrations'
import Login, { ChoosePassword } from '@/pages/login'
import Memories from '@/pages/memories'
import Now from '@/pages/now'
import { PhoneWindow } from '@/pages/phones'
import Providers from '@/pages/providers'
import Secrets from '@/pages/secrets'
import Sentinels from '@/pages/sentinels'
import Settings from '@/pages/settings'
import Skills from '@/pages/skills'
import Tasks from '@/pages/tasks'
import Tokens from '@/pages/tokens'
import Users from '@/pages/users'
import Webhooks from '@/pages/webhooks'

// The map draws in 3D, and the canvas has a library of its own too: each
// loads when it is opened.
const MapPage = lazy(() => import('@/pages/map'))
const Desk = lazy(() => import('@/pages/desk'))

type Page = Section & { element: ReactNode }

// What the canvas opens in windows, besides each agent, browser, phone and
// environment.
const windows: Page[] = [
  { path: '/now', name: 'Now', icon: Activity, element: <Now /> },
  { path: '/control', name: 'Control', icon: SlidersHorizontal, element: <Control /> },
  { path: '/usage', name: 'Spending', icon: Gauge, element: <Spending /> },
  { path: '/chat', name: 'Chat', icon: MessageSquare, element: <ChatPage /> },
  { path: '/tasks', name: 'Tasks', icon: SquareKanban, element: <Tasks /> },
  { path: '/files', name: 'Files', icon: Folder, element: <Files /> },
  { path: '/events', name: 'Events', icon: List, element: <Events /> },
  { path: '/map', name: 'Map', icon: MapIcon, element: <MapPage /> },
]

// The settings, grouped as their menu shows them: what is of all of Nexus,
// then the agents, where events come from, what makes agents think, and who
// and what enters.
const settings: Page[][] = [
  [{ path: general, name: 'General', icon: SettingsIcon, element: <Settings /> }],
  [
    { path: '/agents', name: 'Agents', icon: Bot, element: <Agents /> },
    { path: '/memories', name: 'Memories', icon: MemoryStick, element: <Memories /> },
    { path: '/skills', name: 'Skills', icon: Sparkles, element: <Skills /> },
  ],
  [
    { path: '/crons', name: 'Crons', icon: Clock, element: <Crons /> },
    { path: '/sentinels', name: 'Sentinels', icon: Eye, element: <Sentinels /> },
    { path: '/webhooks', name: 'Webhooks', icon: Webhook, element: <Webhooks /> },
    { path: '/integrations', name: 'Integrations', icon: Blocks, element: <Integrations /> },
  ],
  [
    { path: '/engines', name: 'Engines', icon: Cpu, element: <Engines /> },
    { path: '/providers', name: 'Providers', icon: Plug, element: <Providers /> },
  ],
  [
    { path: '/users', name: 'Users', icon: UsersIcon, element: <Users /> },
    { path: '/secrets', name: 'Secrets', icon: KeyRound, element: <Secrets /> },
    { path: '/tokens', name: 'API tokens', icon: KeySquare, element: <Tokens /> },
  ],
]

const settingsRoutes = (
  <>
    {settings.flat().map((page) => (
      <Route key={page.path} path={page.path} element={page.element} />
    ))}
    <Route path="/settings" element={<Settings />} />
    <Route path="/integrations/:slug" element={<Integrations />} />
  </>
)

export default function App() {
  const me = useQuery({
    queryKey: ['me'],
    queryFn: () =>
      api<User>('GET', '/me').catch((error) => {
        if (error instanceof ApiError && error.status === 401) return null
        throw error
      }),
  })
  if (me.data?.must_change) return <ChoosePassword user={me.data} />
  if (me.data) return <Main user={me.data} />
  if (me.isPending) return null
  if (me.isError) return <p className="p-6">{t("Couldn't reach the server. Reload the page.")}</p>
  return <Login />
}

function Main({ user }: { user: User }) {
  const connected = useLive()
  const profiles = useQuery({ queryKey: ['profiles'], queryFn: () => api<Profile[]>('GET', '/profiles') })
  const looks = useMemo(() => looksFor(profiles.data ?? []), [profiles.data])
  // Everything is shown in the language of the reader's profile; when it
  // changes, the whole app is drawn again in it.
  const lang = profiles.data?.find((p) => p.handle === user.handle)?.language ?? language()
  if (lang !== language()) setLanguage(lang)
  return (
    <Fragment key={lang}>
      <Looks value={looks}>
        <TooltipProvider>
          {framed ? <Framed /> : <Around user={user} connected={connected} />}
          <Asker />
        </TooltipProvider>
      </Looks>
    </Fragment>
  )
}

// Framed is what a window of the canvas has inside: one thing, alone. It
// tells the canvas where it went.
function Framed() {
  const { pathname, search } = useLocation()
  useEffect(() => tell({ nexus: 'route', path: pathname + search }), [pathname, search])
  // The keys of the canvas work here too.
  useEffect(() => {
    const pressed = (e: KeyboardEvent) => {
      const key = shortcutOf(e)
      if (!key) return
      e.preventDefault()
      tell({ nexus: 'key', key })
    }
    window.addEventListener('keydown', pressed)
    return () => window.removeEventListener('keydown', pressed)
  }, [])
  // The map, the chat, an agent, a browser and a phone take the whole window;
  // the rest is a sheet with a margin.
  const whole = /^\/(map|chat|agents|browsers|phones)(\/|$)/.test(pathname)
  const tall = useTall()
  const place = placeOf(pathname + search)
  if (place && place.path !== pathname + search) return <Navigate to={place.path} replace />
  return (
    <div ref={whole ? undefined : tall} className={whole ? undefined : 'page mx-auto w-full max-w-6xl px-4 pt-4 pb-10 sm:px-6'}>
      <Suspense fallback={null}>
        <Routes>
          {windows.map((page) => (
            <Route key={page.path} path={page.path} element={page.element} />
          ))}
          <Route path="/map/:slug" element={<MapPage />} />
          <Route path="/agents/:slug" element={<AgentPage />} />
          <Route path="/browsers/:slug" element={<BrowserWindow />} />
          <Route path="/phones/:slug" element={<PhoneWindow />} />
          <Route path="/environments/:slug" element={<EnvironmentWindow />} />
          {settingsRoutes}
          <Route path="*" element={<Empty>{t('There is nothing at this address. The canvas is open around this window.')}</Empty>} />
        </Routes>
      </Suspense>
    </div>
  )
}

const sections = settings.map((group) => group.map(({ path, name, icon }) => ({ path, name, icon })))
const openable = windows.map(({ path, name, icon }) => ({ path, name, icon }))

// Around is Nexus itself: the canvas, always, and what opens over it.
function Around({ user, connected }: { user: User; connected: boolean }) {
  const { pathname, search, hash } = useLocation()
  const navigate = useNavigate()
  const agents = useQuery({ queryKey: ['agents'], queryFn: () => api<Agent[]>('GET', '/agents') })
  useEffect(() => void stayOn(user.handle), [user.handle])
  useEffect(() => onTouch(navigate), [navigate])
  // Any address is something on the canvas: it opens there, and the address
  // is the canvas's again.
  useEffect(() => {
    if (pathname === '/') return
    const place = placeOf(pathname + search)
    navigate({ pathname: '/', search: '', hash: place?.kind === 'settings' ? settingsHash(place.path) : hash }, { replace: true })
    if (place?.kind === 'window') openWindow(place.path)
  }, [pathname, search, hash, navigate])
  // The chat docked at the right takes its room from the canvas.
  const room = useChatRoom()
  const at = settingsAt(hash)
  return (
    <>
      <main className="fixed inset-y-0 left-0 transition-[right] duration-200" style={{ right: room ?? 0 }}>
        <Suspense fallback={null}>
          <Desk windows={openable} sections={sections.flat()} />
        </Suspense>
        <div className="pointer-events-none absolute inset-x-0 top-0 z-10 mx-auto grid w-full max-w-3xl justify-items-center gap-2 px-4 pt-16 md:pt-3">
          {!connected && (
            <span className="glass-pill label-caps pointer-events-auto flex h-9 items-center gap-2 px-3 text-destructive" role="status">
              <Sign kind="down" /> {t('reconnecting')}
            </span>
          )}
          <NeedsYou agents={agents.data ?? []} />
        </div>
      </main>
      <FloatingChat />
      {at && (
        <SettingsWindow groups={sections} at={at} user={user} onClose={() => navigate('/')}>
          <Routes location={at}>
            {settingsRoutes}
            <Route path="*" element={<Empty>{t('There is no such setting.')}</Empty>} />
          </Routes>
        </SettingsWindow>
      )}
    </>
  )
}

// NeedsYou is a strip over the canvas while an agent asked for something
// only a person approves, waits for its provider, failed, or stopped by
// itself: what a person should look at. The requests open to be answered
// there.
function NeedsYou({ agents }: { agents: Agent[] }) {
  const now = useNow(30_000)
  const [answering, setAnswering] = useState(false)
  const asked = (useApprovals().data ?? []).filter((a) => a.status === 'waiting')
  const needy = agents.filter((a) => turnState(a, now).needsYou)
  // An agent that stopped at a login or a captcha waits for a person too.
  const browsers = useQuery({ queryKey: ['browsers'], queryFn: () => api<Browsers>('GET', '/browsers') })
  const stuck = (browsers.data?.browsers ?? []).filter((b) => b.request)
  if (needy.length + asked.length + stuck.length === 0) return null
  return (
    <div className="glass-float pointer-events-auto grid w-full gap-1 rounded-2xl px-4 py-2.5">
        {answering && (
          <Modal title={t('Requests waiting for you')} size="lg" onClose={() => setAnswering(false)}>
            <div className="glass-list">
              {asked.map((a) => (
                <ApprovalRow key={a.id} approval={a} agents={agents} />
              ))}
              {asked.length === 0 && <p className="py-3 text-sm text-muted-foreground">{t('Nothing waiting now.')}</p>}
            </div>
          </Modal>
        )}
        {asked.length > 0 && (
          <button type="button" onClick={() => setAnswering(true)} className="flex min-w-0 items-center gap-2 text-left text-sm hover:underline">
            <Sign kind="waiting" />
            <span className="max-w-full shrink-0 truncate font-medium text-ocre">
              {tn(asked.length, '1 request waiting for you to approve', '{n} requests waiting for you to approve')}
            </span>
            <span className="min-w-0 flex-1 truncate text-muted-foreground">
              {asked.map((a) => `${agents.find((x) => x.slug === a.agent_slug)?.name ?? a.agent_slug}: ${a.what}`).join(' · ')}
            </span>
          </button>
        )}
        {stuck.map((b) => (
          <Link key={b.slug} to={`/browsers/${b.slug}`} className="flex min-w-0 items-center gap-2 text-sm hover:underline">
            <Sign kind="waiting" />
            <span className="max-w-[70%] min-w-0 truncate font-medium text-ocre">
              {t('{agent} asked for help in the browser {browser}', {
                agent: agents.find((a) => a.slug === b.request?.agent_slug)?.name ?? b.request?.agent_slug ?? '',
                browser: b.name,
              })}
            </span>
            <span className="min-w-0 flex-1 truncate text-muted-foreground">{b.request?.reason}</span>
          </Link>
        ))}
        {needy.map((a) => {
          const state = turnState(a, now)
          return (
            <Link key={a.slug} to={`/agents/${a.slug}`} className="flex min-w-0 items-center gap-2 text-sm hover:underline">
              <Sign kind={state.sign} />
              <span className="max-w-[45%] min-w-0 truncate font-medium">{a.name}</span>
              <span className={`shrink-0 ${state.tone}`}>{state.word}</span>
              <span className="min-w-0 flex-1 truncate text-muted-foreground">{state.detail}</span>
            </Link>
          )
        })}
    </div>
  )
}

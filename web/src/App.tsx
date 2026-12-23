import { useQuery } from '@tanstack/react-query'
import {
  Activity,
  Blocks,
  Bot,
  CircleHelp,
  Clock,
  Cpu,
  Eye,
  Folder,
  Gauge,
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
  Wallet as WalletIcon,
  Webhook,
} from 'lucide-react'
import { Fragment, lazy, type ReactNode, Suspense, useEffect, useMemo } from 'react'
import { Navigate, Route, Routes, useLocation, useNavigate } from 'react-router'
import { Sign } from '@/components/brand'
import { ChatPage, useUnread } from '@/components/chat'
import { Asker } from '@/components/confirm'
import { Empty } from '@/components/form'
import { OwnWindows, useOwnRoom } from '@/components/own-windows'
import { Viewer } from '@/components/viewer'
import { type Section, SettingsWindow } from '@/components/settings-window'
import { TooltipProvider } from '@/components/ui/tooltip'
import { api, ApiError, type Profile, type User } from '@/lib/api'
import { useLive } from '@/lib/events'
import { tell, useTall } from '@/lib/frame'
import { language, setLanguage, t } from '@/lib/i18n'
import { Looks, looksFor } from '@/lib/marks'
import { shortcutOf } from '@/lib/keys'
import { openOwn } from '@/lib/own'
import { framed, fullAt, general, placeOf, settingsAt, settingsHash } from '@/lib/places'
import { onTouch, stayOn } from '@/lib/push'
import { useWaiting } from '@/lib/questions'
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
import Questions from '@/pages/questions'
import Sentinels from '@/pages/sentinels'
import Settings from '@/pages/settings'
import Skills from '@/pages/skills'
import Tasks from '@/pages/tasks'
import Tokens from '@/pages/tokens'
import Users from '@/pages/users'
import Wallets from '@/pages/wallets'
import Webhooks from '@/pages/webhooks'

// The map draws in 3D, and the canvas has a library of its own too: each
// loads when it is opened.
const MapPage = lazy(() => import('@/pages/map'))
const Desk = lazy(() => import('@/pages/desk'))

// useCount is what is new in it for the person, who may be seeing it.
type Page = Section & { element: ReactNode; useCount?: (showing: boolean) => number }

// What the canvas opens in windows, besides each agent, browser, phone and
// environment.
const windows: Page[] = [
  { path: '/now', name: 'Now', icon: Activity, element: <Now /> },
  { path: '/control', name: 'Control', icon: SlidersHorizontal, element: <Control /> },
  { path: '/usage', name: 'Spending', icon: Gauge, element: <Spending /> },
  { path: '/chat', name: 'Chat', icon: MessageSquare, element: <ChatPage />, useCount: useUnread },
  { path: '/tasks', name: 'Tasks', icon: SquareKanban, element: <Tasks /> },
  { path: '/questions', name: 'Questions', icon: CircleHelp, element: <Questions />, useCount: () => useWaiting().count },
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
    { path: '/wallets', name: 'Wallets', icon: WalletIcon, element: <Wallets /> },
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
          {framed ? (
            <Framed />
          ) : (
            <>
              <Around user={user} connected={connected} />
              <Viewer />
            </>
          )}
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
  // The map, the chat, the questions, an agent, a browser and a phone take the whole window;
  // the rest is a sheet with a margin.
  const whole = /^\/(map|chat|questions|agents|browsers|phones)(\/|$)/.test(pathname)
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
const openable = windows.map(({ path, name, icon, useCount }) => ({ path, name, icon, useCount }))

// Around is Nexus itself: the canvas, always, and what opens over it: the
// person's own windows, and the settings.
function Around({ user, connected }: { user: User; connected: boolean }) {
  const { pathname, search, hash } = useLocation()
  const navigate = useNavigate()
  useEffect(() => void stayOn(user.handle), [user.handle])
  useEffect(
    () =>
      onTouch((path) => {
        if (placeOf(path)?.kind === 'window') openOwn(path)
        else navigate(path)
      }),
    [navigate],
  )
  // An address, as that of a notification, opens for the person alone, in a
  // window of their own or in the settings, and is the canvas's again.
  useEffect(() => {
    if (pathname === '/') return
    const place = placeOf(pathname + search)
    navigate({ pathname: '/', search: '', hash: place?.kind === 'settings' ? settingsHash(place.path) : hash }, { replace: true })
    if (place?.kind === 'window') openOwn(place.path)
  }, [pathname, search, hash, navigate])
  const room = useOwnRoom()
  const at = settingsAt(hash)
  return (
    <>
      <main className="fixed inset-y-0 left-0 transition-[right] duration-200" style={{ right: room }}>
        <Suspense fallback={null}>
          <Desk windows={openable} sections={sections.flat()} />
        </Suspense>
        {!connected && (
          <div className="pointer-events-none absolute inset-x-0 top-0 z-10 flex justify-center px-4 pt-18 md:pt-3">
            <span className="glass-pill label-caps pointer-events-auto flex h-9 items-center gap-2 px-3 text-destructive" role="status">
              <Sign kind="down" /> {t('reconnecting')}
            </span>
          </div>
        )}
      </main>
      <OwnWindows pages={openable} full={fullAt(hash) !== null} />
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

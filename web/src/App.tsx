import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Activity, AppWindow, ArrowUpCircle, Blocks, Bot, Clock, Cpu, Ellipsis, Eye, Folder, Globe, KeyRound, KeySquare, List, LogOut, type LucideIcon, Map as MapIcon, MemoryStick, SquareKanban, Plug, Server, Settings as SettingsIcon, Smartphone, Sparkles, Users as UsersIcon, Webhook } from 'lucide-react'
import { Fragment, lazy, type ReactNode, Suspense, useEffect, useMemo, useState } from 'react'
import { Link, Navigate, Route, Routes, useLocation } from 'react-router'
import { ApprovalRow } from '@/components/approvals'
import { Logo, Mark, Sign, Wordmark } from '@/components/brand'
import { ChatPage, ChatRoute, FloatingChat, useChatRoom } from '@/components/chat'
import { Asker } from '@/components/confirm'
import { Empty } from '@/components/form'
import { Modal } from '@/components/modal'
import { PersonDialog } from '@/components/profile'
import {
  Sidebar,
  SidebarContent,
  SidebarFooter,
  SidebarGroup,
  SidebarGroupLabel,
  SidebarHeader,
  SidebarInset,
  SidebarMenu,
  SidebarMenuButton,
  SidebarMenuItem,
  SidebarProvider,
  SidebarTrigger,
  useSidebar,
} from '@/components/ui/sidebar'
import { TooltipProvider } from '@/components/ui/tooltip'
import { useApprovals } from '@/lib/approvals'
import { type Agent, api, ApiError, type Browsers, type Profile, type User } from '@/lib/api'
import { language, setLanguage, t, tn } from '@/lib/i18n'
import { Looks, looksFor } from '@/lib/marks'
import { turnState, useNow } from '@/lib/turns'
import { useLive } from '@/lib/events'
import AgentPage from '@/pages/agent'
import BrowsersPage from '@/pages/browsers'
import PhonesPage from '@/pages/phones'
import Agents from '@/pages/agents'
import Engines from '@/pages/engines'
import Environments from '@/pages/environments'
import Crons from '@/pages/crons'
import Events from '@/pages/events'
import Files from '@/pages/files'
import Integrations from '@/pages/integrations'
import Now from '@/pages/now'
import Memories from '@/pages/memories'
import Login, { ChoosePassword } from '@/pages/login'
import Providers from '@/pages/providers'
import Secrets from '@/pages/secrets'
import Sentinels from '@/pages/sentinels'
import Settings from '@/pages/settings'
import Skills from '@/pages/skills'
import Tasks from '@/pages/tasks'
import Tokens from '@/pages/tokens'
import Users from '@/pages/users'
import Webhooks from '@/pages/webhooks'

// The map draws in 3D, with a library of its own: it loads when it is opened.
const MapPage = lazy(() => import('@/pages/map'))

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

type Page = { path: string; name: string; icon: LucideIcon; element: ReactNode }

// The pages, grouped as the menu shows them: what is going on first, then the
// agents, then where events come from (with all of them last, as with the
// agents), what agents work with, what makes them think, and what is set
// once at the end.
const groups: { name?: string; pages: Page[] }[] = [
  {
    pages: [
      { path: '/desk', name: 'Desk', icon: AppWindow, element: <DeskRoute /> },
      { path: '/tasks', name: 'Tasks', icon: SquareKanban, element: <Tasks /> },
      { path: '/map', name: 'Map', icon: MapIcon, element: <MapPage /> },
    ],
  },
  {
    name: 'Events',
    pages: [
      { path: '/crons', name: 'Crons', icon: Clock, element: <Crons /> },
      { path: '/sentinels', name: 'Sentinels', icon: Eye, element: <Sentinels /> },
      { path: '/webhooks', name: 'Webhooks', icon: Webhook, element: <Webhooks /> },
      { path: '/integrations', name: 'Integrations', icon: Blocks, element: <Integrations /> },
      { path: '/events', name: 'All events', icon: List, element: <Events /> },
    ],
  },
  {
    name: 'Work',
    pages: [
      { path: '/memories', name: 'Memories', icon: MemoryStick, element: <Memories /> },
      { path: '/files', name: 'Files', icon: Folder, element: <Files /> },
      { path: '/skills', name: 'Skills', icon: Sparkles, element: <Skills /> },
      { path: '/environments', name: 'Environments', icon: Server, element: <Environments /> },
      { path: '/browsers', name: 'Browsers', icon: Globe, element: <BrowsersPage /> },
      { path: '/phones', name: 'Phones', icon: Smartphone, element: <PhonesPage /> },
    ],
  },
  {
    name: 'Models',
    pages: [
      { path: '/engines', name: 'Engines', icon: Cpu, element: <Engines /> },
      { path: '/providers', name: 'Providers', icon: Plug, element: <Providers /> },
    ],
  },
  {
    name: 'System',
    pages: [
      { path: '/users', name: 'Users', icon: UsersIcon, element: <Users /> },
      { path: '/secrets', name: 'Secrets', icon: KeyRound, element: <Secrets /> },
      { path: '/tokens', name: 'API tokens', icon: KeySquare, element: <Tokens /> },
      { path: '/settings', name: 'Settings', icon: SettingsIcon, element: <Settings /> },
    ],
  },
]

const pages = groups.flatMap((g) => g.pages)

// Pages that aren't in the menu: they open in windows of the desk.
const deskPages: Page[] = [{ path: '/now', name: 'Now', icon: Activity, element: <Now /> }]

// The addresses Nexus had in Portuguese, before it spoke English, and the
// home page, which the desk took the place of: they still open, at the new
// one.
const renamed: Record<string, string> = {
  inicio: 'desk',
  home: 'desk',
  tarefas: 'tasks',
  mapa: 'map',
  agentes: 'agents',
  memorias: 'memories',
  arquivos: 'files',
  ambientes: 'environments',
  navegadores: 'browsers',
  celulares: 'phones',
  eventos: 'events',
  sentinelas: 'sentinels',
  integracoes: 'integrations',
  motores: 'engines',
  usuarios: 'users',
  configuracoes: 'settings',
  conexoes: 'environments',
}

function Renamed() {
  const { pathname, search, hash } = useLocation()
  const [, first, ...rest] = pathname.split('/')
  return <Navigate to={['', renamed[first] ?? first, ...rest].join('/') + search + hash} replace />
}

// A page in a window of the desk is shown alone: no menu, no bar, no chat
// over it. It tells the desk where it went. The desk itself doesn't open in
// one of its windows.
const framed = window.self !== window.top

// DeskRoute is the desk, with the pages it can open.
const Desk = lazy(() => import('@/pages/desk'))
function DeskRoute() {
  return (
    <Suspense fallback={null}>
      <Desk pages={[...deskPages, ...pages].map(({ path, name, icon }) => ({ path, name, icon }))} />
    </Suspense>
  )
}

// PageRoutes are the pages, by address.
function PageRoutes() {
  return (
    <Routes>
      {[...pages, ...deskPages].map((page) => (
        <Route key={page.path} path={page.path} element={page.element} />
      ))}
      <Route path="/browsers/:slug" element={<BrowsersPage />} />
      <Route path="/phones/:slug" element={<PhonesPage />} />
      <Route path="/integrations/:slug" element={<Integrations />} />
      {Object.keys(renamed).map((old) => (
        <Route key={old} path={`/${old}/*`} element={<Renamed />} />
      ))}
      <Route path="/chat" element={framed ? <ChatPage /> : <ChatRoute />} />
      <Route path="/agents" element={<Agents />} />
      <Route path="/agents/:slug" element={<AgentPage />} />
      <Route path="*" element={<Navigate to="/desk" replace />} />
    </Routes>
  )
}

function Main({ user }: { user: User }) {
  const connected = useLive()
  const { pathname, search } = useLocation()
  useEffect(() => {
    if (framed) window.parent.postMessage({ nexus: 'route', path: pathname + search }, location.origin)
  }, [pathname, search])
  const agents = useQuery({ queryKey: ['agents'], queryFn: () => api<Agent[]>('GET', '/agents') })
  const profiles = useQuery({ queryKey: ['profiles'], queryFn: () => api<Profile[]>('GET', '/profiles') })
  const looks = useMemo(() => looksFor(profiles.data ?? []), [profiles.data])
  // Everything is shown in the language of the reader's profile; when it
  // changes, the whole app is drawn again in it.
  const lang = profiles.data?.find((p) => p.handle === user.handle)?.language ?? language()
  if (lang !== language()) setLanguage(lang)
  // The map takes the whole stage, under the header's glass.
  const map = pathname === '/map' || pathname.startsWith('/map/')
  // The chat docked at the right takes its room from the page.
  const room = useChatRoom()
  if (framed) {
    if (pathname === '/desk') return <Empty>{t('The desk is open around this window.')}</Empty>
    return (
      <Fragment key={lang}>
        <Looks value={looks}>
          <TooltipProvider>
            {map ? (
              <Suspense fallback={null}>
                <Routes>
                  <Route path="/map" element={<MapPage />} />
                  <Route path="/map/:slug" element={<MapPage />} />
                </Routes>
              </Suspense>
            ) : (
              <div className="page mx-auto w-full max-w-6xl px-4 pt-4 pb-10 sm:px-6">
                <PageRoutes />
              </div>
            )}
            <Asker />
          </TooltipProvider>
        </Looks>
      </Fragment>
    )
  }
  return (
    <Fragment key={lang}>
    <Looks value={looks}>
    <TooltipProvider>
      <SidebarProvider>
        <Menu user={user} agents={agents.data ?? []} />
        <SidebarInset className="min-w-0 bg-transparent transition-[margin] duration-200" style={{ marginRight: room }}>
          <header className="pointer-events-none sticky top-0 z-20 flex h-12 items-end justify-between px-3 sm:px-4">
            <span className="glass-pill pointer-events-auto flex h-9 items-center gap-2 px-3 md:hidden">
              <Logo size={18} />
              <Wordmark className="text-xs" />
            </span>
            <SidebarTrigger className="glass-pill pointer-events-auto hidden size-9 rounded-full hover:bg-[var(--glass-float)] md:inline-flex" />
            <span
              className={`glass-pill label-caps pointer-events-auto flex h-9 items-center gap-2 px-3 ${connected ? 'text-muted-foreground' : 'text-destructive'}`}
              role="status"
            >
              <Sign kind={connected ? 'live' : 'down'} />
              {connected ? t('live') : t('reconnecting')}
            </span>
          </header>
          {!map && <NeedsYou agents={agents.data ?? []} floating={pathname === '/desk'} />}
          {map ? (
            <Suspense fallback={null}>
              <Routes>
                <Route path="/map" element={<MapPage />} />
                <Route path="/map/:slug" element={<MapPage />} />
              </Routes>
            </Suspense>
          ) : pathname === '/desk' ? (
            <DeskRoute />
          ) : (
            <div className="page mx-auto w-full max-w-6xl px-4 pt-6 pb-40 sm:px-6 md:pb-24">
              <PageRoutes />
            </div>
          )}
          <TabBar />
          <FloatingChat />
          <Asker />
        </SidebarInset>
      </SidebarProvider>
    </TooltipProvider>
    </Looks>
    </Fragment>
  )
}

// NeedsYou is a strip on every page, floating over the desk, while an agent
// asked for something only a person approves, waits for its provider,
// failed, or stopped by itself: what a person should look at. The requests
// open to be answered there.
function NeedsYou({ agents, floating }: { agents: Agent[]; floating?: boolean }) {
  const now = useNow(30_000)
  const [answering, setAnswering] = useState(false)
  const asked = (useApprovals().data ?? []).filter((a) => a.status === 'waiting')
  const needy = agents.filter((a) => turnState(a, now).needsYou)
  // An agent that stopped at a login or a captcha waits for a person too.
  const browsers = useQuery({ queryKey: ['browsers'], queryFn: () => api<Browsers>('GET', '/browsers') })
  const stuck = (browsers.data?.browsers ?? []).filter((b) => b.request)
  if (needy.length + asked.length + stuck.length === 0) return null
  return (
    <div className={floating ? 'pointer-events-none absolute inset-x-0 top-14 z-10 mx-auto w-full max-w-3xl px-4' : 'mx-auto w-full max-w-6xl px-4 pt-4 sm:px-6'}>
      <div className="glass pointer-events-auto grid gap-1 px-4 py-2.5">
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
    </div>
  )
}

type VersionState = { version: string; checking: boolean; outdated: boolean; latest: { version: string; url: string } }

// NewVersion is, at the foot of the sidebar, the news that a newer Nexus was
// released, with its page; otherwise, quietly, the version this one is.
function NewVersion() {
  const { state } = useSidebar()
  const v = useQuery({
    queryKey: ['version'],
    queryFn: () => api<VersionState>('GET', '/version'),
    staleTime: 60 * 60_000,
    refetchInterval: 60 * 60_000,
  })
  if (!v.data) return null
  if (!v.data.outdated) {
    return state === 'collapsed' ? null : <p className="mono px-2 text-[11px] text-muted-foreground">Nexus {v.data.version}</p>
  }
  return (
    <SidebarMenu>
      <SidebarMenuItem>
        <SidebarMenuButton
          asChild
          tooltip={t('Nexus {version} is out', { version: v.data.latest.version })}
          className="h-auto border border-ocre/40 bg-ocre/10 py-2 text-ocre hover:bg-ocre/20 hover:text-ocre"
        >
          <a href={v.data.latest.url} target="_blank" rel="noreferrer">
            <ArrowUpCircle />
            <span className="grid min-w-0 leading-tight">
              <span className="truncate font-medium">{t('Nexus {version} is out', { version: v.data.latest.version })}</span>
              <span className="truncate text-[11px] text-ocre/80">{t('You have {version}: see what changed', { version: v.data.version })}</span>
            </span>
          </a>
        </SidebarMenuButton>
      </SidebarMenuItem>
    </SidebarMenu>
  )
}

// TabBar is how a phone goes between the places most gone to: a bar of glass
// that floats over the foot of the page. The rest is in the menu, which its
// last button opens.
const tabs: { path: string; name: string; icon: LucideIcon }[] = [
  { path: '/desk', name: 'Desk', icon: AppWindow },
  { path: '/agents', name: 'Agents', icon: Bot },
  { path: '/browsers', name: 'Browser', icon: Globe },
]

function TabBar() {
  const { pathname } = useLocation()
  const { setOpenMobile } = useSidebar()
  const item = 'flex min-w-0 flex-1 flex-col items-center gap-0.5 rounded-[1.375rem] px-0.5 py-1.5 text-[0.65625rem] font-medium'
  return (
    <nav
      aria-label={t('Main')}
      className="glass-float fixed inset-x-3 bottom-3 z-30 flex justify-around gap-1 rounded-4xl p-1.5 pb-[max(0.375rem,env(safe-area-inset-bottom))] md:hidden"
    >
      {tabs.map((tab) => {
        const active = pathname === tab.path || pathname.startsWith(tab.path + '/')
        return (
          <Link key={tab.path} to={tab.path} aria-current={active ? 'page' : undefined} className={`${item} ${active ? 'bg-ink-3 text-paper' : 'text-muted-foreground'}`}>
            <tab.icon className="size-5" />
            <span className="max-w-full truncate">{t(tab.name)}</span>
          </Link>
        )
      })}
      <button type="button" className={`${item} text-muted-foreground`} onClick={() => setOpenMobile(true)}>
        <Ellipsis className="size-5" />
        <span>Menu</span>
      </button>
    </nav>
  )
}

function Menu({ user, agents }: { user: User; agents: Agent[] }) {
  const client = useQueryClient()
  const { pathname } = useLocation()
  const { setOpenMobile } = useSidebar()
  const now = useNow(30_000)
  const [profile, setProfile] = useState(false)
  const logout = useMutation({
    mutationFn: () => api('POST', '/logout'),
    onSuccess: () => {
      client.clear()
      location.assign('/')
    },
  })
  return (
    <Sidebar variant="floating">
      <SidebarHeader className="h-12 flex-row items-center gap-2.5 border-b px-4">
        <Logo size={22} />
        <Wordmark className="text-sm" />
      </SidebarHeader>
      <SidebarContent>
        {groups.map((group, i) => (
          <Fragment key={group.name ?? ''}>
            <SidebarGroup>
              {group.name && <SidebarGroupLabel className="label-caps text-ink-6">{t(group.name)}</SidebarGroupLabel>}
              <SidebarMenu>
                {group.pages.map((page) => {
                  const active = pathname === page.path || pathname.startsWith(page.path + '/')
                  return (
                    <SidebarMenuItem key={page.path}>
                      <SidebarMenuButton asChild isActive={active}>
                        <Link to={page.path} onClick={() => setOpenMobile(false)}>
                          <page.icon />
                          {t(page.name)}
                        </Link>
                      </SidebarMenuButton>
                    </SidebarMenuItem>
                  )
                })}
              </SidebarMenu>
            </SidebarGroup>
            {i === 0 && (
              <SidebarGroup>
                <SidebarGroupLabel className="label-caps text-ink-6">{t('Agents')}</SidebarGroupLabel>
                <SidebarMenu>
                  {agents.map((a) => {
                    const state = turnState(a, now)
                    const active = pathname === `/agents/${a.slug}`
                    return (
                      <SidebarMenuItem key={a.slug}>
                        <SidebarMenuButton asChild isActive={active} tooltip={`${state.word}${state.detail ? ' · ' + state.detail : ''}`}>
                          <Link to={`/agents/${a.slug}`} onClick={() => setOpenMobile(false)}>
                            <Mark name={a.slug} size={16} />
                            <span className="truncate">{a.name}</span>
                            <span className="ml-auto flex items-center" title={state.word}>
                              <Sign kind={state.sign} />
                            </span>
                          </Link>
                        </SidebarMenuButton>
                      </SidebarMenuItem>
                    )
                  })}
                  <SidebarMenuItem>
                    <SidebarMenuButton asChild isActive={pathname === '/agents'}>
                      <Link to="/agents" onClick={() => setOpenMobile(false)}>
                        <Bot />
                        {t('All agents')}
                      </Link>
                    </SidebarMenuButton>
                  </SidebarMenuItem>
                </SidebarMenu>
              </SidebarGroup>
            )}
          </Fragment>
        ))}
      </SidebarContent>
      <SidebarFooter>
        <NewVersion />
        <SidebarMenu>
          <SidebarMenuItem>
            <SidebarMenuButton onClick={() => setProfile(true)} tooltip={t('My profile')}>
              <Mark name={user.handle} size={18} />
              <span className="truncate">{user.name}</span>
            </SidebarMenuButton>
          </SidebarMenuItem>
        </SidebarMenu>
        {profile && <PersonDialog handle={user.handle} onClose={() => setProfile(false)} />}
        <SidebarMenu>
          <SidebarMenuItem>
            <SidebarMenuButton onClick={() => logout.mutate()} disabled={logout.isPending}>
              <LogOut />
              {t('Log out')}
            </SidebarMenuButton>
          </SidebarMenuItem>
        </SidebarMenu>
      </SidebarFooter>
    </Sidebar>
  )
}

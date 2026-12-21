import { useQuery } from '@tanstack/react-query'
import {
  type DockviewApi,
  DockviewReact,
  type DockviewTheme,
  type IDockviewHeaderActionsProps,
  type IDockviewPanelProps,
} from 'dockview-react'
import 'dockview-react/dist/styles/dockview.css'
import { Bot, Globe, type LucideIcon, Maximize2, Minimize2, MessageSquare, PictureInPicture2, Plus, RotateCcw, Smartphone, SquareArrowOutUpRight } from 'lucide-react'
import { createContext, useContext, useEffect, useRef, useState } from 'react'
import { ask } from '@/components/confirm'
import { Empty } from '@/components/form'
import { IconButton } from '@/components/icon-button'
import { Modal } from '@/components/modal'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { useIsMobile } from '@/hooks/use-mobile'
import { type Agent, api, type Browsers, type Phones } from '@/lib/api'
import { t } from '@/lib/i18n'

// The desk is Nexus in windows: any of its pages opens in one, and the
// windows sit side by side, in tabs, or float over the others, as a person
// arranges them by dragging. Each window is the page itself, in a frame of
// its own, so it works as the page does and goes where its links go. The
// arrangement is kept in this browser.

export type DeskPage = { path: string; name: string; icon: LucideIcon }

const KEY = 'nexus.desk'

const theme: DockviewTheme = {
  name: 'nexus',
  className: 'dockview-theme-dark desk',
  colorScheme: 'dark',
  gap: 8,
  dndOverlayMounting: 'absolute',
  dndPanelOverlay: 'group',
}

// What a window shows, and the name it has, follow its page: the desk keeps
// the names of the places it knows.
type Names = (path: string) => string
const NamesOf = createContext<Names>((path) => path)

export default function Desk({ pages }: { pages: DeskPage[] }) {
  const mobile = useIsMobile()
  const [dock, setDock] = useState<DockviewApi>()
  const [choosing, setChoosing] = useState(false)
  const agents = useQuery({ queryKey: ['agents'], queryFn: () => api<Agent[]>('GET', '/agents') })
  const browsers = useQuery({ queryKey: ['browsers'], queryFn: () => api<Browsers>('GET', '/browsers') })
  const phones = useQuery({ queryKey: ['phones'], queryFn: () => api<Phones>('GET', '/phones') })
  const names: Names = (path) => {
    const [, first, slug] = path.split('?')[0].split('/')
    const of = (list: { slug: string; name: string }[] | undefined) => list?.find((x) => x.slug === slug)?.name ?? slug
    if (slug && first === 'agents') return of(agents.data)
    if (slug && first === 'browsers') return of(browsers.data?.browsers)
    if (slug && first === 'phones') return of(phones.data?.phones)
    if (first === 'chat') return t('Chat')
    const page = pages.find((p) => p.path === '/' + first)
    return page ? t(page.name) : path
  }
  // The names come after the lists: the windows already open take them then.
  useEffect(() => {
    for (const panel of dock?.panels ?? []) {
      const path = (panel.params as { path?: string } | undefined)?.path
      if (path) panel.api.setTitle(names(path))
    }
  })

  const open = (path: string) => {
    if (!dock) return
    dock.addPanel({
      id: 'w' + Date.now().toString(36) + Math.random().toString(36).slice(2, 6),
      component: 'page',
      params: { path },
      title: names(path),
      renderer: 'always', // a frame that moves in the page loads again: this one never moves
    })
    setChoosing(false)
  }

  if (mobile) return <Empty>{t('The desk is for a large screen: on a phone, use the pages from the menu.')}</Empty>

  return (
    <div className="flex h-[calc(100dvh-3rem)] flex-col gap-2 px-3 pb-3">
      <div className="flex items-center gap-2">
        <h1 className="sr-only">{t('Desk')}</h1>
        <Button size="sm" onClick={() => setChoosing(true)} disabled={!dock}>
          <Plus /> {t('Open a window')}
        </Button>
        <IconButton
          label={t('Start over')}
          icon={RotateCcw}
          disabled={!dock}
          onClick={() =>
            ask(t('Close every window and start over?')).then((yes) => {
              if (!yes || !dock) return
              dock.clear()
              localStorage.removeItem(KEY)
              starting(dock)
            })
          }
        />
        <span className="ml-auto text-xs text-muted-foreground">{t('Drag a tab to put the window beside another, in front of it or floating.')}</span>
      </div>
      <Frames className="min-h-0 flex-1">
        <NamesOf.Provider value={names}>
        <DockviewReact
          theme={theme}
          components={{ page: Page }}
          rightHeaderActionsComponent={Actions}
          watermarkComponent={Watermark}
          onReady={(e) => {
            setDock(e.api)
            const kept = localStorage.getItem(KEY)
            try {
              if (kept) e.api.fromJSON(JSON.parse(kept))
            } catch {
              e.api.clear()
            }
            if (e.api.panels.length === 0) starting(e.api)
            e.api.onDidLayoutChange(() => localStorage.setItem(KEY, JSON.stringify(e.api.toJSON())))
          }}
        />
        </NamesOf.Provider>
      </Frames>
      {choosing && <Chooser pages={pages} agents={agents.data ?? []} browsers={browsers.data} phones={phones.data} onOpen={open} onClose={() => setChoosing(false)} />}
    </div>
  )
}

// starting is the desk the first time: the chat beside the home page.
function starting(dock: DockviewApi) {
  const home = dock.addPanel({ id: 'home', component: 'page', params: { path: '/home' }, title: t('Home'), renderer: 'always' })
  dock.addPanel({
    id: 'chat',
    component: 'page',
    params: { path: '/chat' },
    title: t('Chat'),
    renderer: 'always',
    position: { referencePanel: home, direction: 'right' },
    initialWidth: 420,
  })
}

// Frames keeps the pages in the windows from taking the mouse while one is
// dragged or a border moves: a frame would keep the movement to itself.
function Frames({ className, children }: { className?: string; children: React.ReactNode }) {
  const [moving, setMoving] = useState(false)
  useEffect(() => {
    const stop = () => setMoving(false)
    window.addEventListener('pointerup', stop)
    window.addEventListener('dragend', stop)
    window.addEventListener('drop', stop)
    return () => {
      window.removeEventListener('pointerup', stop)
      window.removeEventListener('dragend', stop)
      window.removeEventListener('drop', stop)
    }
  }, [])
  return (
    <div className={className + (moving ? ' desk-moving' : '')} onPointerDownCapture={() => setMoving(true)} onDragStartCapture={() => setMoving(true)}>
      {children}
    </div>
  )
}

// Page is a window: a Nexus page in a frame. The page tells where it went,
// and the window takes its name and keeps the place for the next time.
function Page({ params, api }: IDockviewPanelProps<{ path: string }>) {
  const names = useContext(NamesOf)
  const named = useRef(names)
  useEffect(() => {
    named.current = names
  })
  const frame = useRef<HTMLIFrameElement>(null)
  const [src] = useState(params.path) // where it went after this is the frame's own business
  useEffect(() => {
    const told = (e: MessageEvent) => {
      if (e.source !== frame.current?.contentWindow || e.origin !== location.origin) return
      const data = e.data as { nexus?: string; path?: string }
      if (data?.nexus !== 'route' || !data.path) return
      api.updateParameters({ path: data.path })
      api.setTitle(named.current(data.path))
    }
    window.addEventListener('message', told)
    return () => window.removeEventListener('message', told)
  }, [api])
  return <iframe ref={frame} src={src} title={api.title ?? ''} className="size-full border-0 bg-transparent" />
}

// Actions are a group's own buttons: bigger, floating, in a window of its own.
function Actions({ api, containerApi, group, activePanel }: IDockviewHeaderActionsProps) {
  const [, redraw] = useState(0)
  useEffect(() => {
    const a = api.onDidLocationChange(() => redraw((n) => n + 1))
    const b = containerApi.onDidLayoutChange(() => redraw((n) => n + 1))
    return () => {
      a.dispose()
      b.dispose()
    }
  }, [api, containerApi])
  const floating = api.location.type === 'floating'
  const maximized = api.isMaximized()
  const path = (activePanel?.params as { path?: string } | undefined)?.path
  return (
    <div className="flex h-full items-center gap-0.5 px-1">
      {path && <IconButton label={t('Open in a new tab')} icon={SquareArrowOutUpRight} className="size-7" onClick={() => window.open(path, '_blank')} />}
      <IconButton
        label={floating ? t('Put back in place') : t('Float')}
        icon={PictureInPicture2}
        className="size-7"
        onClick={() => (floating ? api.moveTo({ position: 'right' }) : containerApi.addFloatingGroup(group, { width: 520, height: 600 }))}
      />
      {!floating && (
        <IconButton
          label={maximized ? t('Restore') : t('Maximize')}
          icon={maximized ? Minimize2 : Maximize2}
          className="size-7"
          onClick={() => (maximized ? api.exitMaximized() : api.maximize())}
        />
      )}
    </div>
  )
}

function Watermark() {
  return <div className="grid size-full place-items-center text-sm text-muted-foreground">{t('No windows. Open one above.')}</div>
}

// Chooser is the list of what can open in a window: the pages, the chat,
// and each agent, browser and phone.
function Chooser(props: { pages: DeskPage[]; agents: Agent[]; browsers?: Browsers; phones?: Phones; onOpen: (path: string) => void; onClose: () => void }) {
  const [find, setFind] = useState('')
  const items: { path: string; name: string; icon: LucideIcon; kind: string }[] = [
    { path: '/chat', name: t('Chat'), icon: MessageSquare, kind: t('Pages') },
    ...props.pages.filter((p) => p.path !== '/desk').map((p) => ({ path: p.path, name: t(p.name), icon: p.icon, kind: t('Pages') })),
    ...props.agents.map((a) => ({ path: '/agents/' + a.slug, name: a.name, icon: Bot, kind: t('Agents') })),
    ...(props.browsers?.browsers ?? []).map((b) => ({ path: '/browsers/' + b.slug, name: b.name, icon: Globe, kind: t('Browsers') })),
    ...(props.phones?.phones ?? []).map((p) => ({ path: '/phones/' + p.slug, name: p.name, icon: Smartphone, kind: t('Phones') })),
  ]
  const shown = items.filter((i) => i.name.toLowerCase().includes(find.trim().toLowerCase()))
  const kinds = [...new Set(shown.map((i) => i.kind))]
  return (
    <Modal title={t('Open a window')} size="lg" onClose={props.onClose}>
      <Input
        autoFocus
        placeholder={t('Find')}
        aria-label={t('Find')}
        value={find}
        onChange={(e) => setFind(e.target.value)}
        onKeyDown={(e) => e.key === 'Enter' && shown[0] && props.onOpen(shown[0].path)}
      />
      <div className="grid gap-4">
        {kinds.map((kind) => (
          <section key={kind} className="grid gap-1.5">
            <h3 className="label-caps text-muted-foreground">{kind}</h3>
            <div className="flex flex-wrap gap-1.5">
              {shown
                .filter((i) => i.kind === kind)
                .map((i) => (
                  <Button key={i.path} size="sm" variant="outline" onClick={() => props.onOpen(i.path)}>
                    <i.icon /> {i.name}
                  </Button>
                ))}
            </div>
          </section>
        ))}
        {shown.length === 0 && <p className="text-sm text-muted-foreground">{t('Nothing with that name.')}</p>}
      </div>
    </Modal>
  )
}

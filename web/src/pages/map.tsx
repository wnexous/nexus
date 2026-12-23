import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { ArrowUpRight, Bot, Captions, CaptionsOff, Cpu, Globe, type LucideIcon, MemoryStick, Pencil, Plug, Plus, Radio, RotateCcw, Scan, Server, Trash2, Unplug, X } from 'lucide-react'
import { type ReactNode, useContext, useEffect, useMemo, useRef, useState } from 'react'
import { toast } from 'sonner'
import { createPortal } from 'react-dom'
import { Link, Navigate, useNavigate, useParams, useSearchParams } from 'react-router'
import { Logo, Mark, Sign } from '@/components/brand'
import { AgentForm } from '@/components/agent-form'
import { ask } from '@/components/confirm'
import { DeleteAgent } from '@/components/delete-agent'
import { Source, Status } from '@/components/event'
import { Info } from '@/components/form'
import { IconButton } from '@/components/icon-button'
import { listensTo, useHeard, Whose } from '@/components/listens'
import { CardFace, memoryName, tokenCount } from '@/components/memory-card'
import { TurnLine } from '@/components/turn'
import { browserState } from '@/pages/browsers'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { useIsMobile } from '@/hooks/use-mobile'
import {
  type Agent,
  agentBody,
  api,
  type Browser,
  type Browsers,
  type Engine,
  type EngineKind,
  type Environment,
  type Event,
  type MemoryCard,
  type Provider,
  type ProviderKind,
} from '@/lib/api'
import { useEvents } from '@/lib/events'
import { locale, t, tn } from '@/lib/i18n'
import { type AgentScreen, drawnByProcessor, type Kind, MapScene, type MapInput, type MapItem, type MapLive } from '@/lib/map/scene'
import { span, turnState, useNow } from '@/lib/turns'
import { hash, Looks, markColors, photoURL } from '@/lib/marks'
import { cn } from '@/lib/utils'
import { BrowserForm } from '@/pages/browsers'
import { EngineForm } from '@/pages/engines'
import { EnvironmentForm } from '@/pages/environments'
import { kinds as environmentKinds } from '@/pages/environments/kinds'
import { type Actors, useActors } from '@/lib/actors'
import { type Choice, choices, cut, useLinks } from '@/lib/map/links'
import { LinkDialog } from '@/pages/map-links'
import { NewMemory } from '@/pages/memories'
import { ProviderForm } from '@/pages/providers'
import { preview } from '@/lib/attachments'

// The map: the whole Nexus, every agent with what it has, in 3D and live.
// /map?sel=<piece> opens it with that piece chosen; /map/<agent>, from before,
// opens it with that agent chosen.
export default function MapPage() {
  const { slug } = useParams()
  const agents = useQuery({ queryKey: ['agents'], queryFn: () => api<Agent[]>('GET', '/agents') })
  if (slug) return <Navigate to={`/map?sel=${encodeURIComponent('agent:' + slug)}`} replace />
  if (!agents.data) return null
  return <Floor agents={agents.data} />
}

// What the labels and the sheet read, by what they are.
type Data = {
  agents: Agent[]
  actors: Actors
  engines: Engine[]
  providers: Provider[]
  environments: Environment[]
  memories: MemoryCard[]
  browsers: Browser[]
  engineKinds: EngineKind[]
  providerKinds: ProviderKind[]
  shots: Record<string, string> // the newest picture of each open browser
}

function Floor({ agents }: { agents: Agent[] }) {
  const [search] = useSearchParams()
  const mobile = useIsMobile()
  const looks = useContext(Looks)
  const engines = useQuery({ queryKey: ['engines'], queryFn: () => api<Engine[]>('GET', '/engines') })
  const providers = useQuery({ queryKey: ['providers'], queryFn: () => api<Provider[]>('GET', '/providers') })
  const environments = useQuery({ queryKey: ['environments'], queryFn: () => api<Environment[]>('GET', '/environments') })
  const memories = useQuery({ queryKey: ['memories'], queryFn: () => api<MemoryCard[]>('GET', '/memories') })
  const browsers = useQuery({ queryKey: ['browsers'], queryFn: () => api<Browsers>('GET', '/browsers') })
  const engineKinds = useQuery({ queryKey: ['engine-kinds'], queryFn: () => api<EngineKind[]>('GET', '/engine-kinds') })
  const providerKinds = useQuery({ queryKey: ['provider-kinds'], queryFn: () => api<ProviderKind[]>('GET', '/provider-kinds') })
  const places = useQuery({ queryKey: ['map-places'], queryFn: () => api<Place[]>('GET', '/map/places') })

  const stage = useRef<HTMLDivElement>(null)
  const [scene, setScene] = useState<MapScene | null>(null)
  const [items, setItems] = useState<MapItem[]>([])
  // What is chosen: what the address says, or nothing, and the whole floor
  // in view.
  const [start] = useState(() => search.get('sel'))
  const [sel, choose] = useState<string | null>(start)
  // The names over the pieces can be hidden, for a cleaner view; the choice
  // stays in this browser.
  const [quiet, setQuiet] = useState(() => localStorage.getItem('map-quiet') === '1')
  useEffect(() => {
    scene?.setQuiet(quiet)
    localStorage.setItem('map-quiet', quiet ? '1' : '0')
  }, [scene, quiet])
  const [shots, setShots] = useState<Record<string, string>>({})

  const data: Data = {
    agents,
    actors: useActors(),
    engines: engines.data ?? [],
    providers: providers.data ?? [],
    environments: environments.data ?? [],
    memories: memories.data ?? [],
    browsers: browsers.data?.browsers ?? [],
    engineKinds: engineKinds.data ?? [],
    providerKinds: providerKinds.data ?? [],
    shots,
  }
  const dataRef = useRef(data)
  useEffect(() => {
    dataRef.current = data
  })
  // A cable dragged from a piece to another connects them: at once when
  // there is one way and it changes nothing else, or else after saying so.
  const links = useLinks()
  const [linking, setLinking] = useState<Choice[] | null>(null)
  const [creating, setCreating] = useState<Kind | null>(null)
  const client = useQueryClient()
  const connect = (from: string, to: string) => {
    const options = choices(from, to, dataRef.current)
    if (options.length === 1 && !options[0].note) links.mutate(options[0].run, { onSuccess: () => toast.success(t('Cable connected')) })
    else if (options.length) setLinking(options)
  }
  const connectRef = useRef(connect)
  useEffect(() => {
    connectRef.current = connect
  })
  // Moving pieces: where one is let go, it stays, for everyone, and so do
  // the others where they stand.
  const [dragging, setDragging] = useState<{ from: string; targets: number } | null>(null)
  const placeRef = useRef((places: Place[]) => {
    const items = new Set(places.map((p) => p.item))
    client.setQueryData<Place[]>(['map-places'], (was = []) => [...was.filter((p) => !items.has(p.item)), ...places])
    api<Place[]>('PUT', '/map/places', { places })
      .then((now) => client.setQueryData(['map-places'], now))
      .catch(() => client.invalidateQueries({ queryKey: ['map-places'] }))
  })
  // With no graphics card the processor draws the map, which is slow and holds
  // all of the browser: it is drawn only if asked for, and that is remembered.
  const [no3D, setNo3D] = useState<'slow' | 'none' | null>(null)
  const [anyway, setAnyway] = useState(() => localStorage.getItem('map-anyway') === '1')
  useEffect(() => {
    if (!anyway && drawnByProcessor()) {
      setNo3D('slow')
      return
    }
    let s: MapScene
    try {
      s = new MapScene(stage.current!, {
        select: choose,
        items: setItems,
        link: { can: (from, to) => choices(from, to, dataRef.current).length > 0, drop: (from, to) => connectRef.current(from, to), dragging: setDragging },
        place: (places) => placeRef.current(places),
      })
    } catch (err) {
      console.error(err)
      setNo3D('none')
      return
    }
    setNo3D(null)
    setScene(s)
    return () => s.dispose()
  }, [anyway])

  // What is on the floor. It is drawn again only when it changes.
  const input = useMemo((): MapInput | null => {
    if (!engines.data || !providers.data || !environments.data || !memories.data || !browsers.data || !places.data) return null
    const known = new Set(agents.map((a) => a.slug))
    const engineSlugs = new Set(engines.data.map((e) => e.slug))
    const providerSlugs = new Set(providers.data.map((p) => p.slug))
    return {
      agents: agents.map((a) => {
        const l = looks.get(a.slug)
        return {
          slug: a.slug,
          color: l?.color ?? (hash(a.slug) >>> 13) % markColors,
          seed: l?.seed ?? a.slug,
          photo: l?.photo ? photoURL(l.photo) : '',
          engine: a.engine_slug && engineSlugs.has(a.engine_slug) ? a.engine_slug : null,
        }
      }),
      engines: engines.data.map((e) => ({ slug: e.slug, provider: e.provider_slug && providerSlugs.has(e.provider_slug) ? e.provider_slug : null })),
      providers: providers.data.map((p) => p.slug),
      environments: environments.data.map((e) => ({
        slug: e.slug,
        enabled: e.enabled,
        homes: e.homes.map((h) => h.agent).filter((s) => known.has(s)),
        agents: e.agents.filter((s) => known.has(s)),
        all: e.all_agents,
      })),
      memories: memories.data.map((m) => ({
        folder: m.folder,
        name: memoryName(m),
        files: m.files,
        tokens: tokenCount(m.tokens),
        updated: m.updated ? new Date(m.updated).toLocaleDateString(locale(), { day: '2-digit', month: '2-digit' }) : '',
        plugged: m.plugged.map((p) => p.agent).filter((s) => known.has(s)),
      })),
      browsers: browsers.data.browsers.map((b) => ({ slug: b.slug, agents: b.agents.filter((s) => known.has(s)), all: b.all_agents })),
      places: Object.fromEntries(places.data.map((p) => [p.item, { x: p.x, z: p.z }])),
    }
  }, [agents, looks, engines.data, providers.data, environments.data, memories.data, browsers.data, places.data])
  const plan = input && JSON.stringify(input)
  useEffect(() => {
    if (scene && plan) scene.build(JSON.parse(plan))
  }, [scene, plan])

  // What happens now: who works, which motors think, which browser an agent
  // drives and where its commands run.
  const live = useMemo((): MapLive => {
    const running = agents.filter((a) => a.turn?.status === 'running')
    const places = (environments.data ?? []).map((e) => e.slug)
    return {
      running: running.map((a) => a.slug),
      thinking: [
        ...new Set(running.filter((a) => !a.turn?.doing || a.turn.doing === 'model' || a.turn.doing === 'summary').flatMap((a) => (a.engine_slug ? [a.engine_slug] : []))),
      ],
      driving: (browsers.data?.browsers ?? []).flatMap((b) =>
        (b.state?.tabs ?? []).flatMap((tab) => (tab.driver.startsWith('agent:') ? [`${b.slug}:${tab.driver.slice(6)}`] : [])),
      ),
      // A tool names the environment it works in first, as the journal says it.
      busy: agents.flatMap((a) => {
        const words = (a.turn?.status === 'running' && a.turn.doing?.split(' ')) || []
        return places.filter((p) => words[1] === p || a.jobs.some((j) => j.connection === p)).map((p) => `${p}:${a.slug}`)
      }),
    }
  }, [agents, environments.data, browsers.data])
  const now = JSON.stringify(live)
  useEffect(() => {
    scene?.setLive(JSON.parse(now))
  }, [scene, now])

  // The monitors show the page open in each browser, a new picture every 15 s.
  const onFloor = input?.browsers.map((b) => b.slug) ?? []
  const open = (browsers.data?.browsers ?? []).filter((b) => onFloor.includes(b.slug) && b.state).map((b) => b.slug)
  const screens = onFloor.map((s) => `${s}:${open.includes(s) ? 1 : 0}`).join(',')
  useEffect(() => {
    if (!scene) return
    const list = screens ? screens.split(',').map((x) => [x.slice(0, -2), x.endsWith(':1')] as const) : []
    const look = () => {
      const next: Record<string, string> = {}
      for (const [b, on] of list) {
        const url = on ? `/api/browsers/${b}/screenshot?at=${Date.now()}` : null
        scene.setScreen(b, url)
        if (url) next[b] = url
      }
      setShots(next)
    }
    look()
    const every = window.setInterval(look, 15_000)
    return () => clearInterval(every)
  }, [scene, screens])

  // Every event runs in the pipe: out of who emitted it, into who gets it.
  // When the map opens, those of the last three minutes run again.
  const events = useEvents({ types: [], agent: '', status: '' })
  const latest = events.data?.pages[0]?.events
  const seen = useRef<Set<string> | null>(null)
  useEffect(() => {
    if (!scene || !latest || !plan) return
    const run = (e: Event, delay: number) => {
      const from = e.source.startsWith('agent:') ? e.source.slice(6) : null
      if (from) scene.shoot('out', from, delay)
      for (const to of Object.keys(e.deliveries)) scene.shoot('in', to, delay + (from ? 1.4 : 0))
    }
    if (!seen.current) {
      seen.current = new Set(latest.map((e) => e.id))
      latest
        .filter((e) => Date.now() - Date.parse(e.created_at) < 180_000)
        .slice(0, 6)
        .reverse()
        .forEach((e, i) => run(e, 0.8 + i * 1.6))
      return
    }
    for (const e of [...latest].reverse()) {
      if (seen.current.has(e.id)) continue
      seen.current.add(e.id)
      run(e, 0)
    }
  }, [scene, latest, plan])

  // Each agent's monitor: how it is, and its latest events, in and out.
  const clock = useNow(20_000)
  const monitors = useMemo(() => {
    const out: Record<string, AgentScreen> = {}
    for (const a of agents) {
      const st = turnState(a, clock)
      const feed = (latest ?? [])
        .filter((e) => e.source === 'agent:' + a.slug || a.slug in e.deliveries)
        .slice(0, 4)
        .map((e) => ({ way: e.source === 'agent:' + a.slug ? ('out' as const) : ('in' as const), type: e.event_type, ago: span(clock - Date.parse(e.created_at)) }))
      out[a.slug] = { on: a.turn?.status === 'running', alert: a.turn?.status === 'failed', word: st.word, detail: st.detail, feed }
    }
    // The events machine: everyone's latest events, and how many in the last hour.
    const hour = (latest ?? []).filter((e) => clock - Date.parse(e.created_at) < 3_600_000).length
    out['*'] = {
      on: hour > 0,
      alert: false,
      word: t('Events'),
      detail: tn(hour, '1 in the last hour', '{n} in the last hour'),
      feed: (latest ?? []).slice(0, 4).map((e) => ({ way: 'in' as const, type: e.event_type, ago: span(clock - Date.parse(e.created_at)) })),
    }
    return JSON.stringify(out)
  }, [agents, latest, clock])
  useEffect(() => {
    scene?.setScreens(JSON.parse(monitors))
  }, [scene, monitors, plan])
  useEffect(() => {
    scene?.select(sel)
  }, [scene, sel])

  // The whole floor in view, unless the address chose a piece.
  useEffect(() => {
    if (!start) scene?.home()
  }, [scene, start])
  useEffect(() => {
    // Clear of the sheet, and of the agent's card at the top.
    scene?.setInset(sel && !mobile ? 432 : 0, sel && mobile ? Math.round(window.innerHeight * 0.58) : 0, sel ? (mobile ? 124 : 96) : 0)
  }, [scene, sel, mobile])

  const saved = (what: string) => {
    for (const key of ['agents', 'engines', 'providers', 'environments', 'memories', 'browsers']) client.invalidateQueries({ queryKey: [key] })
    toast.success(what)
    setCreating(null)
  }
  // The events machine opens what goes through it: everyone's events.
  const item = sel && !sel.startsWith('pipe:') && !sel.startsWith('wire:') && sel !== 'hub:events' ? items.find((i) => i.id === sel) : undefined
  const wire = sel?.startsWith('wire:') ? sel.slice(5).split('|') : undefined
  const pipe = sel === 'hub:events' ? '*' : sel?.startsWith('pipe:') ? (sel === 'pipe:*' ? '*' : agents.find((a) => a.slug === sel.slice(5))) : undefined

  return (
    <div ref={stage} className="absolute inset-0 overflow-hidden">
      {items.map((it) => createPortal(<Label item={it} data={data} />, it.el, it.id))}
      {no3D === 'slow' && (
        <div className="absolute inset-0 grid place-items-center p-6">
          <div className="glass-float grid max-w-sm gap-3 rounded-3xl p-5 text-sm">
            <p className="font-medium">{t('This browser has no graphics card for the map.')}</p>
            <p className="text-muted-foreground">{t('It can still draw it, but slowly, and the rest of the browser may get slow too. Turning on hardware acceleration in its settings solves it.')}</p>
            <Button
              className="justify-self-start"
              onClick={() => {
                localStorage.setItem('map-anyway', '1')
                setAnyway(true)
              }}
            >
              {t('Draw it anyway')}
            </Button>
          </div>
        </div>
      )}
      {no3D === 'none' && (
        <div className="absolute inset-0 grid place-items-center p-6">
          <div className="glass-float grid max-w-sm gap-3 rounded-3xl p-5 text-sm">
            <p className="font-medium">{t("This browser couldn't draw the map in 3D.")}</p>
            <p className="text-muted-foreground">{t('Reload the page. If it goes on, turn on hardware acceleration in the browser settings, or open the map in another browser.')}</p>
            <Button className="justify-self-start" onClick={() => location.reload()}>
              <RotateCcw />
              {t('Reload')}
            </Button>
          </div>
        </div>
      )}

      <div className="glass-pill pointer-events-auto absolute top-16 right-3 left-3 z-10 flex items-center gap-3 py-1.5 pr-1.5 pl-1.5 sm:right-auto sm:left-4 sm:max-w-[calc(100%-2rem)]">
        <Logo size={36} />
        <div className="grid min-w-0 flex-1 gap-0.5">
          <h1 className="truncate text-base leading-5 font-semibold">Nexus</h1>
          <p className="truncate text-xs text-muted-foreground">
            {tn(agents.length, '1 agent', '{n} agents')} · {tn(data.environments.length, '1 environment', '{n} environments')} ·{' '}
            {tn(data.engines.length, '1 engine', '{n} engines')}
          </p>
        </div>
        <IconButton
          label={t('See all')}
          icon={Scan}
          onClick={() => {
            choose(null)
            scene?.home()
          }}
        />
        <IconButton label={quiet ? t('Show names') : t('Hide names')} icon={quiet ? Captions : CaptionsOff} aria-pressed={quiet} onClick={() => setQuiet(!quiet)} />
        <Info title={t('Map')}>
          <p>
            {t(
              "All of Nexus: every agent, and everything connected to each one. Each thing is the icon of its tab, in 3D: the engine is the chip, the provider the plug, the memory the memory card, the browser the monitor with the page open in it. The agent is a block, a machine with its mark on top and its screen in front, and the environment a fenced plot. Skills don't show: they belong to everyone, and there are many.",
            )}
          </p>
          <p>
            {t(
              "Each environment is a fenced plot, with whoever works in it inside; whoever works in none stands loose, left of the plots. At its front corner, a post with its name and a lamp: on while the environment is on, blinking while a command runs in it. In front of the agents, the engines, and in front of those the providers' plugs. Behind, the browsers and the memories.",
            )}
          </p>
          <p>
            {t(
              "Each connection has a cable of its own, with weight: when the map opens, the cables fall to the floor and settle; where two cross, one goes over the other, and none goes through another. Each runs in a lane of its own and turns at right angles: between the agents and the engines, between the engines and the plugs, and behind the agents. The dotted cable goes to a socket at the back of each environment an agent can use without working in it.",
            )}
          </p>
          <p>{t("From the map button on an agent's page, the map opens with its card.")}</p>
          <p>
            {t(
              'Everything is live. An agent at work lights up: the pieces of its mark rise and fall, a light runs round its top and its lights run; its screen says what it is doing, and its latest events in and out. The chip lights up when the engine thinks. Light runs along the wires when the agent uses the thing: the memories on each turn, the browser when it drives, the environment when one of its commands runs there. Each event goes through the hoses: the white capsule goes from the events machine into the agent, the grey one from the agent back to the machine. When the map opens, the events of the last 3 minutes go through again.',
            )}
          </p>
          <p>
            {t(
              "Click a piece to see its card and what it is connected to; a cable, what it joins and whether anything runs on it now; an agent's hose, its subscriptions and events; the events machine, everyone's latest events. From afar, the labels show only the name.",
            )}
          </p>
          <p>{t("The monitors show a new picture of the page every 15 seconds, only of the open browsers. They don't open any.")}</p>
          <p>
            {t(
              "To connect two pieces, drag from the dot that shows at the right of a piece's label to the other piece, or use Connect to in a piece's card: an agent to an engine, a memory, a browser or an environment; an engine to a plug. A cable that changes something besides, or has more than one way, asks first. To disconnect, click the cable and Disconnect: every cable comes off, and an agent left without an engine, or an engine without a provider, waits, with what comes for it, until it is plugged again. The pencil on a piece's card edits it, in the same form as its tab, and the bin deletes it. The bar at the right creates something new, with the same form as its tab. An agent's subscriptions change on its hose.",
            )}
          </p>
          <p>
            {t(
              'Drag a piece, or its label, to where it goes: it stays there, for everyone, the others stay where they are, and its cables and hose find their way again. Over another piece it turns red, and let go there it goes back. Who works in an environment moves with its plot; the plot itself goes by its label or its post. Put all back, at the foot of the bar at the right, returns every piece to where the map places it.',
            )}
          </p>
        </Info>
      </div>

      {/* At the right, what can be made new, and Put all back. While a card
          is open, on a computer it stands left of the card; on a phone the
          card covers it. */}
      <nav
        aria-label={t('New')}
        className={cn(
          'glass-pill pointer-events-auto absolute top-36 right-3 z-10 flex flex-col items-center gap-1 p-1.5 transition-[translate,opacity] duration-300 ease-[cubic-bezier(.2,.8,.2,1)] md:top-1/2 md:right-4 md:-translate-y-1/2',
          sel && 'max-md:pointer-events-none max-md:opacity-0 md:-translate-x-[416px]',
        )}
      >
        {(
          [
            ['agent', t('New agent'), Bot, !data.engines.length],
            ['engine', t('New engine'), Cpu, !data.providers.length || !engineKinds.data],
            ['provider', t('New provider'), Plug, !providerKinds.data],
            ['memory', t('New memory'), MemoryStick, false],
            ['env', t('New environment'), Server, false],
            ['browser', t('New browser'), Globe, !browsers.data?.setup],
          ] as const
        ).map(([kind, label, icon, off]) => (
          <IconButton key={kind} label={label} icon={icon} side="left" disabled={off} onClick={() => setCreating(kind)} />
        ))}
        <i className="my-0.5 h-px w-5 bg-border" />
        <IconButton
          label={t('Put all back')}
          icon={RotateCcw}
          side="left"
          disabled={!places.data?.length}
          onClick={async () => {
            if (!(await ask(t('Put every piece back where the map places it?')))) return
            client.setQueryData(['map-places'], await api<Place[]>('DELETE', '/map/places'))
          }}
        />
      </nav>

      {dragging ? (
        <div className="glass-pill pointer-events-none absolute bottom-5 left-4 z-10 hidden px-3.5 py-2 text-xs text-paper md:block">
          {dragging.targets ? t('Let go on a marked piece to connect them') : t('Nothing on the map can be connected to this piece')}
        </div>
      ) : (
        <div className="glass-pill pointer-events-none absolute bottom-5 left-4 z-10 hidden px-3.5 py-2 text-xs text-muted-foreground md:block">
          {t('Drag a piece to move it · drag from its dot to connect · drag the floor to turn · scroll to zoom')}
        </div>
      )}
      <div className="glass-pill pointer-events-none absolute right-22 bottom-5 z-10 hidden items-center gap-3.5 px-3.5 py-2 text-xs text-muted-foreground md:flex">
        <span className="flex items-center gap-1.5">
          <i className="h-[3px] w-5 rounded-sm bg-[#6a6a72]" />
          {t('wired')}
        </span>
        <span className="flex items-center gap-1.5">
          <i className="h-1 w-5 bg-[radial-gradient(circle,#8a8a92_1.6px,transparent_2px)] bg-[length:6px_4px] bg-repeat-x" />
          {t('can use')}
        </span>
        <span className="flex items-center gap-1.5">
          <i className="h-2.5 w-5 rounded-[5px] border border-white/35 bg-[linear-gradient(90deg,transparent_30%,#fff_30%_50%,transparent_50%)]" />
          {t('events')}
        </span>
        <span className="flex items-center gap-1.5">
          <i className="h-3 w-4 rounded border border-dashed border-white/40" />
          {t('environment')}
        </span>
      </div>

      <aside
        aria-hidden={!sel}
        className={cn(
          'glass-float absolute z-40 flex flex-col gap-3.5 overflow-hidden p-5 transition-transform duration-300 ease-[cubic-bezier(.2,.8,.2,1)]',
          'inset-x-0 bottom-0 h-[58svh] rounded-t-[28px] md:inset-x-auto md:top-16 md:right-4 md:bottom-22 md:h-auto md:w-[400px] md:rounded-[28px]',
          sel ? 'translate-0' : 'translate-y-[110%] md:translate-x-[440px] md:translate-y-0',
        )}
      >
        {item && <ItemSheet item={item} items={items} data={data} onChoose={choose} onLink={connect} />}
        {wire && <WireSheet ids={wire} items={items} data={data} onChoose={choose} />}
        {pipe && <PipeSheet agent={pipe === '*' ? undefined : pipe} onClose={() => choose(null)} />}
      </aside>

      {linking && <LinkDialog options={linking} onClose={() => setLinking(null)} />}
      {creating === 'agent' && <AgentForm onClose={() => setCreating(null)} />}
      {creating === 'engine' && engineKinds.data && (
        <EngineForm kinds={engineKinds.data} providers={data.providers} onSaved={() => saved(t('Engine saved'))} onClose={() => setCreating(null)} />
      )}
      {creating === 'provider' && providerKinds.data && (
        <ProviderForm kinds={providerKinds.data} onSaved={() => saved(t('Provider saved'))} onClose={() => setCreating(null)} />
      )}
      {creating === 'memory' && (
        <NewMemory taken={data.memories.map((m) => m.folder)} onCreated={() => saved(t('Memory created'))} onClose={() => setCreating(null)} />
      )}
      {creating === 'env' && <EnvironmentForm agents={agents} onSaved={() => saved(t('Environment saved'))} onClose={() => setCreating(null)} />}
      {creating === 'browser' && <BrowserForm agents={agents} onSaved={() => saved(t('Browser saved'))} onClose={() => setCreating(null)} />}
    </div>
  )
}

// Where a piece was moved to on the map.
type Place = { item: string; x: number; z: number }

const kindNames: Record<Kind, string> = {
  agent: 'Agent',
  engine: 'Engine',
  provider: 'Provider',
  env: 'Environment',
  memory: 'Memory',
  browser: 'Browser',
  hub: 'Events',
}

const kindIcons: Record<Exclude<Kind, 'agent'>, LucideIcon> = { engine: Cpu, provider: Plug, env: Server, memory: MemoryStick, browser: Globe, hub: Radio }

function Glyph({ kind, size = 26 }: { kind: Exclude<Kind, 'agent'>; size?: number }) {
  const Icon = kindIcons[kind]
  return (
    <span className="grid shrink-0 place-items-center rounded-[26%] bg-ink-3 text-paper-dim" style={{ width: size, height: size }} aria-hidden>
      <Icon style={{ width: size * 0.58, height: size * 0.58 }} />
    </span>
  )
}

function face(kind: Kind, key: string, size = 26) {
  return kind === 'agent' ? <Mark name={key} size={size} /> : <Glyph kind={kind} size={size} />
}

// What a provider's key is, as on its tab.
function keyWord(p: Provider, kind: ProviderKind | undefined) {
  if (kind?.sign_in) return p.connected ? 'logged in' : 'not logged in'
  if (kind && !kind.need_key) return 'not needed'
  return p.connected ? 'connected' : 'no key'
}

// title, slug and one fact of a thing.
function describe(item: MapItem, d: Data): { title: string; slug?: string; fact: ReactNode } {
  const k = item.key
  switch (item.kind) {
    case 'agent': {
      const a = d.agents.find((x) => x.slug === k)
      return { title: a?.name ?? k, slug: k, fact: a && <TurnLine agent={a} className="text-[11.5px]" /> }
    }
    case 'engine': {
      const e = d.engines.find((x) => x.slug === k)
      return { title: e?.name ?? k, fact: e && `${e.model}${e.effort ? ' · ' + e.effort : ''}` }
    }
    case 'provider': {
      const p = d.providers.find((x) => x.slug === k)
      const kind = d.providerKinds.find((x) => x.kind === p?.kind)
      return { title: p?.name ?? k, fact: p && `${kind?.name ?? p.kind} · ${t(keyWord(p, kind))}` }
    }
    case 'env': {
      const e = d.environments.find((x) => x.slug === k)
      return { title: e?.name ?? k, slug: k, fact: e && environmentKinds[e.kind]?.summary(e) }
    }
    case 'memory': {
      const m = d.memories.find((x) => x.folder === k)
      return {
        title: m ? memoryName(m) : k,
        fact: m && tn(m.files, '1 file · ~{tokens} in the prompt', '{n} files · ~{tokens} in the prompt', { tokens: tokenCount(m.tokens) }),
      }
    }
    case 'hub':
      return { title: t('Events'), fact: t('every event of Nexus goes through it') }
    case 'browser': {
      const b = d.browsers.find((x) => x.slug === k)
      const st = b && browserState(b, d.actors)
      return {
        title: b?.name ?? k,
        fact: st && (
          <>
            <Sign kind={st.sign} />
            <span className="truncate">{st.text}</span>
          </>
        ),
      }
    }
  }
}

// Label is the card that floats over a thing.
function Label({ item, data }: { item: MapItem; data: Data }) {
  const { title, fact } = describe(item, data)
  const small = useIsMobile()
  return (
    <>
      {face(item.kind, item.key, small ? 20 : 26)}
      <div className="min-w-0 [[data-far]_.lb:not([data-hot]):not([data-sel]):not([data-lit]):not([data-target])_&]:hidden">
        <b className="block text-[13px] leading-4 font-medium max-sm:text-xs">{title}</b>
        {fact && (
          <div className="flex max-w-48 min-w-0 items-center gap-1.5 truncate text-[11.5px] leading-[15px] text-muted-foreground max-sm:hidden">
            {fact}
          </div>
        )}
      </div>
    </>
  )
}

function SheetHead({ kind, title, slug, actions, onClose }: { kind: string; title: string; slug?: string; actions?: ReactNode; onClose: () => void }) {
  return (
    <div className="flex items-start gap-3">
      <div className="min-w-0 flex-1">
        <p className="text-xs font-medium text-muted-foreground">{kind}</p>
        <h2 className="mt-0.5 flex min-w-0 items-baseline gap-2 text-xl leading-7 font-semibold">
          <span className="truncate">{title}</span>
          {slug && <span className="mono shrink-0 font-normal text-muted-foreground">{slug}</span>}
        </h2>
      </div>
      {actions}
      <IconButton label={t('Close')} icon={X} onClick={onClose} />
    </div>
  )
}

function Row({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="grid gap-1 py-2.5">
      <span className="text-xs font-medium text-muted-foreground">{label}</span>
      <div className="min-w-0 text-sm [overflow-wrap:anywhere]">{children}</div>
    </div>
  )
}

function Rows({ children }: { children: ReactNode }) {
  return <div className="glass-list divide-y divide-ink-4 px-4">{children}</div>
}

function Open({ to, children }: { to: string; children: ReactNode }) {
  return (
    <Link to={to} className="inline-flex items-center gap-1 text-sm text-paper-dim hover:text-paper hover:underline">
      {children}
      <ArrowUpRight className="size-3.5" />
    </Link>
  )
}

// ItemSheet is the card of a thing, as its tab has it, and what it is wired to.
// Actions are what a piece's card does to it: change it, in the same form as
// its tab (a memory, on its page), and delete it, after saying what goes
// with it. The events machine has none.
function Actions({ item, data: d, onGone }: { item: MapItem; data: Data; onGone: () => void }) {
  const client = useQueryClient()
  const navigate = useNavigate()
  const [editing, setEditing] = useState(false)
  const refresh = () => {
    for (const key of ['agents', 'engines', 'providers', 'environments', 'memories', 'browsers', 'memory']) client.invalidateQueries({ queryKey: [key] })
  }
  const saved = (what: string) => {
    refresh()
    toast.success(what)
    setEditing(false)
  }
  const remove = useMutation({ mutationFn: (path: string) => api('DELETE', path), onSuccess: refresh })
  const names = (slugs: string[]) => slugs.map((s) => d.agents.find((a) => a.slug === s)?.name ?? s).join(', ')
  const close = () => setEditing(false)
  const k = item.key
  let form: ReactNode = null
  let gone: { ask: string; path: string; done: string } | null = null
  switch (item.kind) {
    case 'agent': {
      const a = d.agents.find((x) => x.slug === k)
      if (!a) return null
      return (
        <span className="flex gap-1">
          <IconButton label={t('Edit')} icon={Pencil} onClick={() => setEditing(true)} />
          <DeleteAgent agent={a} onDeleted={onGone} />
          {editing && <AgentForm agent={a} onClose={close} />}
        </span>
      )
    }
    case 'engine': {
      const e = d.engines.find((x) => x.slug === k)
      if (!e) return null
      form = <EngineForm engine={e} kinds={d.engineKinds} providers={d.providers} onSaved={() => saved(t('Engine saved'))} onClose={close} />
      gone = {
        ask: [
          t('Delete the engine {name}?', { name: e.name }),
          e.agents.length ? t('{agents} are left without an engine: they wait, with what comes for them, until each is plugged into another.', { agents: names(e.agents) }) : '',
        ].join(' '),
        path: '/engines/' + e.slug,
        done: t('Engine deleted'),
      }
      break
    }
    case 'provider': {
      const p = d.providers.find((x) => x.slug === k)
      if (!p) return null
      const engines = d.engines.filter((e) => e.provider_slug === p.slug)
      form = <ProviderForm provider={p} kinds={d.providerKinds} onSaved={() => saved(t('Provider saved'))} onClose={close} />
      gone = {
        ask: [
          t('Delete {name}?', { name: p.name }),
          engines.length
            ? t('{engines} are left without a provider: their agents wait, with what comes for them, until each is plugged into another.', {
                engines: engines.map((e) => e.name).join(', '),
              })
            : '',
        ].join(' '),
        path: '/providers/' + p.slug,
        done: t('Provider deleted'),
      }
      break
    }
    case 'env': {
      const e = d.environments.find((x) => x.slug === k)
      if (!e) return null
      form = <EnvironmentForm environment={e} agents={d.agents} onSaved={() => saved(t('Environment saved'))} onClose={close} />
      gone = {
        ask: t('Delete {name}? Whoever works in it is left with no environment. The server itself is not touched.', { name: e.name }),
        path: '/environments/' + e.slug,
        done: t('Environment deleted'),
      }
      break
    }
    case 'browser': {
      const b = d.browsers.find((x) => x.slug === k)
      if (!b) return null
      form = <BrowserForm browser={b} agents={d.agents} onSaved={() => saved(t('Browser saved'))} onClose={close} />
      gone = { ask: t('Delete {name} and the logins saved in it?', { name: b.name }), path: '/browsers/' + b.slug, done: t('Browser deleted') }
      break
    }
    case 'memory': {
      const m = d.memories.find((x) => x.folder === k)
      if (!m) return null
      gone = {
        ask: t('Delete the memory {name} and everything in it? It is unplugged from every agent.', { name: memoryName(m) }),
        path: '/folders/' + m.folder.split('/').map(encodeURIComponent).join('/'),
        done: t('Memory deleted'),
      }
      break
    }
    default:
      return null
  }
  const edit = () => (item.kind === 'memory' ? navigate(`/memories?${new URLSearchParams({ m: k })}`) : setEditing(true))
  return (
    <span className="flex gap-1">
      <IconButton label={item.kind === 'memory' ? t('Edit in Memories') : t('Edit')} icon={Pencil} onClick={edit} />
      {gone && (
        <IconButton
          label={t('Delete')}
          icon={Trash2}
          danger
          disabled={remove.isPending}
          onClick={async () => {
            if (!gone || !(await ask(gone.ask))) return
            const { path, done } = gone
            remove.mutate(path, {
              onSuccess: () => {
                toast.success(done)
                onGone()
              },
            })
          }}
        />
      )}
      {editing && form}
    </span>
  )
}

function ItemSheet({
  item,
  items,
  data: d,
  onChoose,
  onLink,
}: {
  item: MapItem
  items: MapItem[]
  data: Data
  onChoose: (id: string | null) => void
  onLink: (from: string, to: string) => void
}) {
  const heard = useHeard()
  const k = item.key
  const name = (s: string) => d.agents.find((a) => a.slug === s)?.name ?? s
  let body: ReactNode = null
  let open: ReactNode = null
  switch (item.kind) {
    case 'agent': {
      const a = d.agents.find((x) => x.slug === k)
      if (!a) break
      const env = d.environments.find((e) => e.slug === a.environment_slug)
      body = (
        <Rows>
          <Row label={t('Now')}>
            <TurnLine agent={a} className="text-sm" />
          </Row>
          <Row label={t('Engine')}>
            {a.engine_name ?? <span className="text-muted-foreground">{t('none: it waits, with what comes for it')}</span>}{' '}
            {a.effort && <Badge variant="outline">{a.effort}</Badge>}
          </Row>
          <Row label={t('Environment')}>{env ? `${env.name} · ${a.workdir || '~'}` : t('no environment')}</Row>
          <Row label={t('Listens to')}>
            {a.event_types.length ? (
              <span className="flex flex-wrap gap-1">
                {a.event_types.map((type) => (
                  <Badge key={type} variant="secondary">
                    {heard(type)}
                  </Badge>
                ))}
              </span>
            ) : (
              <span className="text-muted-foreground">{t('none')}</span>
            )}
          </Row>
        </Rows>
      )
      open = (
        <>
          <Open to={`/agents/${k}`}>{t('Open its page')}</Open>
        </>
      )
      break
    }
    case 'engine': {
      const e = d.engines.find((x) => x.slug === k)
      if (!e) break
      body = (
        <Rows>
          <Row label={t('Type')}>
            <Badge variant="outline">{d.engineKinds.find((x) => x.kind === e.kind)?.name ?? e.kind}</Badge> <span className="mono text-muted-foreground">{e.slug}</span>
          </Row>
          <Row label={t('Model')}>
            {e.model}{' '}
            <span className="text-muted-foreground">
              {e.provider_slug ? t('on {provider}', { provider: d.providers.find((p) => p.slug === e.provider_slug)?.name ?? e.provider_slug }) : t('without a provider: its agents wait')}
            </span>{' '}
            {e.effort && <Badge variant="outline">{e.effort}</Badge>}
          </Row>
          <Row label={t('Agents')}>{e.agents.map(name).join(', ') || '-'}</Row>
        </Rows>
      )
      open = <Open to="/engines">{t('Open in Engines')}</Open>
      break
    }
    case 'provider': {
      const p = d.providers.find((x) => x.slug === k)
      if (!p) break
      const kind = d.providerKinds.find((x) => x.kind === p.kind)
      const word = keyWord(p, kind)
      body = (
        <Rows>
          <Row label={t('Type')}>
            <Badge variant="outline">{kind?.name ?? p.kind}</Badge> <span className="mono text-muted-foreground">{p.slug}</span>
          </Row>
          <Row label={t('Key')}>
            <Badge variant={word === 'logged in' || word === 'connected' ? 'default' : word === 'not needed' ? 'secondary' : 'outline'}>{t(word)}</Badge>
          </Row>
          <Row label={t('Engines')}>{d.engines.filter((e) => e.provider_slug === p.slug).map((e) => e.name).join(', ') || '-'}</Row>
        </Rows>
      )
      open = <Open to="/providers">{t('Open in Providers')}</Open>
      break
    }
    case 'env': {
      const e = d.environments.find((x) => x.slug === k)
      if (!e) break
      body = (
        <Rows>
          <Row label={t('Where')}>
            <span className="mono">{environmentKinds[e.kind]?.summary(e)}</span>
          </Row>
          <Row label={t('Who works here')}>
            {e.homes.length
              ? e.homes.map((h) => (
                  <span key={h.agent} className="block">
                    {name(h.agent)} <span className="mono text-muted-foreground">{h.dir || '~'}</span>
                  </span>
                ))
              : '-'}
          </Row>
          <Row label={t('Who can use it')}>{e.all_agents ? t('All') : e.agents.map(name).join(', ') || '-'}</Row>
          <Row label={t('Active')}>{e.enabled ? t('yes') : t('no')}</Row>
        </Rows>
      )
      open = <Open to="/environments">{t('Open in Environments')}</Open>
      break
    }
    case 'memory': {
      const m = d.memories.find((x) => x.folder === k)
      if (!m) break
      body = <CardFace memory={m} agents={d.agents} link />
      open = <Open to={`/memories?${new URLSearchParams({ m: m.folder })}`}>{t('Open in Memories')}</Open>
      break
    }
    case 'browser': {
      const b = d.browsers.find((x) => x.slug === k)
      if (!b) break
      const st = browserState(b, d.actors)
      body = (
        <>
          {d.shots[k] && <img src={d.shots[k]} width={1280} height={800} alt={t('The page open in {name}', { name: b.name })} className="h-auto w-full rounded-2xl border border-ink-4" />}
          <Rows>
            <Row label={t('State')}>
              <span className="inline-flex items-center gap-2">
                <Sign kind={st.sign} />
                {st.text}
              </span>
            </Row>
            {b.description && <Row label={t('Purpose')}>{b.description}</Row>}
            <Row label={t('Usage')}>
              {b.state ? tn(b.state.tabs.length, '1 tab · {size}', '{n} tabs · {size}', { size: megabytes(b.memory) }) : '-'}
              {b.disk > 0 && ` · ${t('{size} on disk', { size: megabytes(b.disk) })}`}
            </Row>
            <Row label={t('Agents')}>{b.all_agents ? t('All') : b.agents.map(name).join(', ') || t('only you')}</Row>
          </Rows>
        </>
      )
      open = <Open to={`/browsers/${b.slug}`}>{t('Open the browser')}</Open>
      break
    }
  }
  const links = item.links.map((l) => items.find((i) => i.id === l)).filter((i): i is MapItem => !!i)
  // What it can be connected to that it isn't, in the order of the floor.
  const can = items.filter((i) => choices(item.id, i.id, d).length > 0)
  const head = describe(item, d)
  return (
    <>
      <SheetHead
        kind={t(kindNames[item.kind])}
        title={head.title}
        slug={head.slug}
        actions={<Actions item={item} data={d} onGone={() => onChoose(null)} />}
        onClose={() => onChoose(null)}
      />
      <div className="-mx-1 flex min-h-0 flex-1 flex-col gap-4 overflow-y-auto px-1 pb-1">
        {body}
        {links.length > 0 && (
          <div>
            <h3 className="mb-2 text-xs font-medium text-muted-foreground">{t('Connected to')}</h3>
            <div className="flex flex-wrap gap-1.5">
              {links.map((l) => (
                <button
                  key={l.id}
                  type="button"
                  onClick={() => onChoose(l.id)}
                  className="inline-flex h-8 items-center gap-1.5 rounded-full bg-ink-3 pr-3 pl-1.5 text-[12.5px] font-medium text-paper-dim hover:bg-ink-5 hover:text-paper"
                >
                  {face(l.kind, l.key, 20)}
                  {describe(l, d).title}
                </button>
              ))}
            </div>
          </div>
        )}
        {can.length > 0 && (
          <div>
            <h3 className="mb-2 text-xs font-medium text-muted-foreground">{t('Connect to')}</h3>
            <div className="flex flex-wrap gap-1.5">
              {can.map((l) => (
                <button
                  key={l.id}
                  type="button"
                  onClick={() => onLink(item.id, l.id)}
                  className="inline-flex h-8 items-center gap-1.5 rounded-full border border-dashed border-ink-5 pr-3 pl-1.5 text-[12.5px] font-medium text-paper-dim hover:border-paper/40 hover:text-paper"
                >
                  {face(l.kind, l.key, 20)}
                  {describe(l, d).title}
                </button>
              ))}
            </div>
          </div>
        )}
        <div className="flex flex-wrap gap-x-4 gap-y-1">{open}</div>
      </div>
    </>
  )
}

// WireSheet is a cable: what it joins, in what way, and whether something
// runs on it now.
function WireSheet({ ids, items, data: d, onChoose }: { ids: string[]; items: MapItem[]; data: Data; onChoose: (id: string | null) => void }) {
  const links = useLinks()
  const ends = ids.map((id) => items.find((i) => i.id === id)).filter((i): i is MapItem => !!i)
  if (ends.length !== 2) return null
  const off = cut(ends[0].id, ends[1].id, d)
  const of = (kind: Kind) => ends.find((e) => e.kind === kind)?.key ?? ''
  const agent = d.agents.find((a) => a.slug === of('agent'))
  const running = agent?.turn?.status === 'running'
  const name = (e: MapItem) => describe(e, d).title
  let what: ReactNode = null
  let how: ReactNode = null
  let now: ReactNode = null
  if (of('engine') && agent) {
    const e = d.engines.find((x) => x.slug === of('engine'))
    what = t('The engine {engine} is what makes {agent} think.', { engine: e?.name ?? of('engine'), agent: agent.name })
    how =
      e &&
      t('{model}, on {provider}', {
        model: `${e.model}${e.effort ? ', ' + e.effort : ''}`,
        provider: d.providers.find((p) => p.slug === e.provider_slug)?.name ?? e.provider_slug ?? t('no provider'),
      })
    now = running
      ? t('{name} is in a turn: the light runs through here.', { name: agent.name })
      : t('Idle. The light runs when {name} is in a turn.', { name: agent.name })
  } else if (of('provider')) {
    const e = d.engines.find((x) => x.slug === of('engine'))
    const p = d.providers.find((x) => x.slug === of('provider'))
    const kind = d.providerKinds.find((k) => k.kind === p?.kind)
    const thinking = d.agents.some((a) => a.engine_slug === e?.slug && a.turn?.status === 'running' && (!a.turn.doing || a.turn.doing === 'model' || a.turn.doing === 'summary'))
    what = t('The provider {provider} feeds the engine {engine}: it is the account the model runs on.', {
      provider: p?.name ?? of('provider'),
      engine: e?.name ?? of('engine'),
    })
    how = p && `${kind?.name ?? p.kind} · ${t(keyWord(p, kind))}`
    now = thinking ? t('The engine is thinking now.') : t('Idle. The light runs when the engine thinks, for any of its agents.')
  } else if (of('memory') && agent) {
    const m = d.memories.find((x) => x.folder === of('memory'))
    const plug = m?.plugged.find((p) => p.agent === agent.slug)
    what = t('The memory {memory} is plugged into {agent}.', { memory: m ? memoryName(m) : of('memory'), agent: agent.name })
    how = plug?.writable ? t('Reads and writes.') : t('Reads only.')
    now = running ? t("It went into the prompt of the agent's current turn.") : t("It goes into the prompt on each of the agent's turns.")
  } else if (of('browser') && agent) {
    const b = d.browsers.find((x) => x.slug === of('browser'))
    what = t('{agent} can use the browser {browser}.', { agent: agent.name, browser: b?.name ?? of('browser') })
    how = b?.all_agents ? t('The browser is for all agents.') : t('Chosen on the browser.')
    now =
      b?.state?.tabs.some((tab) => tab.driver === 'agent:' + agent.slug)
        ? t('{name} is driving now.', { name: agent.name })
        : b?.state
          ? t('Open, without it driving.')
          : t('Closed.')
  } else if (of('env') && agent) {
    const e = d.environments.find((x) => x.slug === of('env'))
    const words = (running && agent.turn?.doing?.split(' ')) || []
    const busy = words[1] === e?.slug || agent.jobs.some((j) => j.connection === e?.slug)
    what = t('{agent} can use the environment {environment}, without working in it.', { agent: agent.name, environment: e?.name ?? of('env') })
    how = e?.all_agents ? t('The environment is open to all agents.') : t('Chosen on the environment.')
    now = busy ? t('One of its commands runs there now.') : t('None of its commands there now.')
  }
  return (
    <>
      <SheetHead kind={t('Connection')} title={`${name(ends[0])} · ${name(ends[1])}`} onClose={() => onChoose(null)} />
      <div className="-mx-1 flex min-h-0 flex-1 flex-col gap-4 overflow-y-auto px-1 pb-1">
        <Rows>
          {what && <Row label={t('What it joins')}>{what}</Row>}
          {how && <Row label={t('How')}>{how}</Row>}
          {now && <Row label={t('Now')}>{now}</Row>}
        </Rows>
        <div>
          <h3 className="mb-2 text-xs font-medium text-muted-foreground">{t('The ends')}</h3>
          <div className="flex flex-wrap gap-1.5">
            {ends.map((l) => (
              <button
                key={l.id}
                type="button"
                onClick={() => onChoose(l.id)}
                className="inline-flex h-8 items-center gap-1.5 rounded-full bg-ink-3 pr-3 pl-1.5 text-[12.5px] font-medium text-paper-dim hover:bg-ink-5 hover:text-paper"
              >
                {face(l.kind, l.key, 20)}
                {name(l)}
              </button>
            ))}
          </div>
        </div>
        {off && 'why' in off && <p className="text-xs text-muted-foreground">{off.why}</p>}
        {off && 'run' in off && (
          <Button
            variant="outline"
            className="self-start"
            disabled={links.isPending}
            onClick={async () => {
              if (!(await ask([t('Disconnect {a} from {b}?', { a: name(ends[0]), b: name(ends[1]) }), off.warn].filter(Boolean).join(' ')))) return
              links.mutate(off.run, {
                onSuccess: () => {
                  toast.success(t('Cable disconnected'))
                  onChoose(null)
                },
              })
            }}
          >
            <Unplug />
            {t('Disconnect')}
          </Button>
        )}
      </div>
    </>
  )
}

function megabytes(bytes: number) {
  return bytes >= 1 << 30
    ? (bytes / (1 << 30)).toLocaleString(locale(), { minimumFractionDigits: 1, maximumFractionDigits: 1 }) + ' GB'
    : Math.round(bytes / (1 << 20)) + ' MB'
}

// PipeSheet is what runs in an agent's pipe: what it is subscribed to, and
// the events it got and emitted. Without an agent, the main pipe: everyone's.
function PipeSheet({ agent, onClose }: { agent?: Agent; onClose: () => void }) {
  const slug = agent?.slug ?? ''
  const events = useEvents({ types: [], agent: slug, status: '' })
  const [tab, setTab] = useState<'all' | 'in' | 'out'>('all')
  const list = events.data?.pages[0]?.events ?? []
  const got = list.filter((e) => slug in e.deliveries)
  const sent = list.filter((e) => e.source === 'agent:' + slug)
  const shown = tab === 'in' ? got : tab === 'out' ? sent : list
  const tabs = [
    ['all', t('All'), list.length],
    ['in', t('Received'), got.length],
    ['out', t('Emitted'), sent.length],
  ] as const
  return (
    <>
      <SheetHead kind={t('Events')} title={agent ? agent.name : t('All of Nexus')} slug={agent?.slug} onClose={onClose} />
      {agent && (
        <>
          <Subscriptions agent={agent} />
          <div className="flex gap-1 self-start rounded-full bg-ink-2 p-1" role="tablist">
            {tabs.map(([key, label, n]) => (
              <button
                key={key}
                type="button"
                role="tab"
                aria-selected={tab === key}
                onClick={() => setTab(key)}
                className={cn('h-7 rounded-full px-3 text-[13px] font-medium', tab === key ? 'bg-paper text-ink-0' : 'text-paper-dim hover:text-paper')}
              >
                {label} {n}
              </button>
            ))}
          </div>
        </>
      )}
      <div className="-mx-1 min-h-0 flex-1 overflow-y-auto px-1">
        {events.isPending ? null : shown.length === 0 ? (
          <p className="text-xs text-muted-foreground">{t('no events')}</p>
        ) : (
          <ul className="glass-list divide-y divide-ink-4 px-4">
            {shown.slice(0, 40).map((e) => {
              const mine = slug ? e.deliveries[slug] : undefined
              return (
                <li key={e.id} className="grid gap-1 py-3">
                  <div className="flex min-w-0 items-center gap-3">
                    <span className="min-w-0 flex-1 truncate text-sm">{e.event_type}</span>
                    {mine ? (
                      <Status status={mine.status} reading={mine.reading} waiting={mine.waiting} stopped={mine.reason?.startsWith('stopped by')} />
                    ) : (
                      <Status status={e.status} />
                    )}
                  </div>
                  <div className="flex min-w-0 items-center gap-2 text-xs text-muted-foreground">
                    <Source source={e.source} person={e.person} size={18} />
                    <span className="shrink-0">{new Date(e.created_at).toLocaleString(locale(), { dateStyle: 'short', timeStyle: 'short' })}</span>
                  </div>
                  {e.context && <p className="line-clamp-2 text-[13px] leading-[18px] break-words text-paper-dim">{preview(e.context)}</p>}
                </li>
              )
            })}
          </ul>
        )}
      </div>
      <div className="flex flex-wrap items-center justify-between gap-2 text-xs text-muted-foreground">
        <span>{agent ? t('Its latest 100') : t("Nexus's latest 100")}</span>
        <Open to="/events">{t('Open in Events')}</Open>
      </div>
    </>
  )
}

// Subscriptions are the kinds of event an agent's pipe brings it: each
// comes off with its x, and a new one goes in by its name, or a pattern like
// order.* (* alone is every event), of anyone or of one profile.
function Subscriptions({ agent }: { agent: Agent }) {
  const links = useLinks()
  const [adding, setAdding] = useState('')
  const [whose, setWhose] = useState('')
  const heard = useHeard()
  const save = (types: string[]) => links.mutate(() => api('PUT', `/agents/${agent.slug}`, agentBody(agent, { event_types: types })))
  return (
    <div>
      <h3 className="mb-2 text-xs font-medium text-muted-foreground">{t('Listens to')}</h3>
      <div className="flex flex-wrap items-center gap-1">
        {agent.event_types.map((type) => (
          <Badge key={type} variant="secondary" className="gap-0.5 pr-0.5">
            {heard(type)}
            <button
              type="button"
              aria-label={t('Stop listening to {type}', { type: heard(type) })}
              disabled={links.isPending}
              onClick={() => save(agent.event_types.filter((x) => x !== type))}
              className="grid size-4 place-items-center rounded-full text-muted-foreground hover:bg-ink-5 hover:text-paper"
            >
              <X className="size-3" />
            </button>
          </Badge>
        ))}
        <form
          className="flex w-full min-w-0 items-center gap-1.5"
          onSubmit={(e) => {
            e.preventDefault()
            const add = adding
              .split(/[\s,]+/)
              .filter(Boolean)
              .map((type) => listensTo({ type, who: whose }))
              .filter((x) => !agent.event_types.includes(x))
            if (!add.length) return
            save([...agent.event_types, ...add])
            setAdding('')
          }}
        >
          <Input
            value={adding}
            onChange={(e) => setAdding(e.target.value)}
            disabled={links.isPending}
            placeholder={t('order.*')}
            aria-label={t('Event')}
            className="h-7 flex-1 text-xs"
          />
          <Whose size="sm" className="w-28 shrink-0" value={whose} onChange={setWhose} disabled={links.isPending} />
          <IconButton type="submit" label={t('Listen to it')} icon={Plus} className="size-7" disabled={links.isPending || !adding.trim()} />
        </form>
      </div>
    </div>
  )
}

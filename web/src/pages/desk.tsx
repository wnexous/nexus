import { useQuery, useQueryClient } from '@tanstack/react-query'
import {
  Background,
  BackgroundVariant,
  type Node,
  type NodeProps,
  NodeResizer,
  NodeToolbar,
  Panel,
  Position,
  ReactFlow,
  ReactFlowProvider,
  useReactFlow,
  useViewport,
  type Viewport,
  ViewportPortal,
} from '@xyflow/react'
import '@xyflow/react/dist/base.css'
import {
  Bot,
  Globe,
  Loader2,
  Maximize2,
  Minimize2,
  MousePointer2,
  Plus,
  Scan,
  Server,
  Settings,
  Smartphone,
  StickyNote,
  Trash2,
  UserCheck,
  X,
  ZoomIn,
  ZoomOut,
} from 'lucide-react'
import { Popover } from 'radix-ui'
import { createContext, type ReactNode, useContext, useEffect, useLayoutEffect, useRef, useState } from 'react'
import { useLocation, useNavigate } from 'react-router'
import { toast } from 'sonner'
import { Mark, Sign, type SignKind } from '@/components/brand'
import { ask } from '@/components/confirm'
import { IconButton } from '@/components/icon-button'
import { Modal } from '@/components/modal'
import type { Section } from '@/components/settings-window'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { NativeSelect } from '@/components/ui/native-select'
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip'
import { useIsMobile } from '@/hooks/use-mobile'
import { type Agent, api, type Browsers, type Canvas, type CanvasItem, type CanvasPeer, type Environment, type Phones } from '@/lib/api'
import { t } from '@/lib/i18n'
import { useVersion } from '@/lib/version'
import { hash, Looks, markColors } from '@/lib/marks'
import { fullAt, fullHash, onOpenWindow, openWindow, thingOf } from '@/lib/places'
import { turnState, useNow } from '@/lib/turns'

// The desk is Nexus: one endless canvas that everyone shares, with windows,
// each a thing of Nexus in a frame of its own, and notes, where someone put
// them. What isn't a window is set in the settings, over it.
// Everyone sees the same, live, with the others' mice; each one goes about
// it as they like, or follows someone. Agents given it see it, and those
// given it to change also arrange it.

type ItemNode = Node<{ item: CanvasItem }, 'window' | 'note'>
type Rect = { x: number; y: number; width: number; height: number }
type Patch = Partial<Pick<CanvasItem, 'path' | 'text' | 'color' | 'x' | 'y' | 'w' | 'h'>> & { front?: boolean }

// How big the window of a thing opens, by the first part of its address.
const sizes: Record<string, [number, number]> = {
  agents: [760, 720],
  browsers: [1080, 800],
  phones: [400, 820],
  environments: [720, 720],
  chat: [460, 700],
  control: [1080, 760],
  map: [1080, 720],
}
const sizeOf = (path: string) => sizes[path.split(/[/?#]/)[1]] ?? [840, 640]

const VIEW = 'nexus.canvas.view' // where this browser was looking
const noteColors: CanvasItem['color'][] = ['', 'yellow', 'green', 'blue', 'pink', 'purple']

// Board is what the windows and notes do through the canvas.
type Board = {
  names: (path: string) => string
  save: (id: number, patch: Patch) => void
  remove: (id: number) => void
  sizing: (id: number, rect: Rect | null, done?: boolean) => void
  pointer: (screen: { x: number; y: number } | null) => void
  moving: boolean
  full: number | null // the window that takes the whole screen, only here
  fill: (id: number | null) => void
  go: (path: string) => void // to anything of Nexus, from a window
}
const BoardOf = createContext<Board | null>(null)
const useBoard = () => useContext(BoardOf)!

type Known = { windows: Section[]; sections: Section[] }

export default function Desk(props: Known) {
  return (
    <ReactFlowProvider>
      <Stage {...props} />
    </ReactFlowProvider>
  )
}

function Stage({ windows, sections }: Known) {
  const client = useQueryClient()
  const navigate = useNavigate()
  const { hash: at } = useLocation()
  const mobile = useIsMobile()
  const flow = useReactFlow<ItemNode>()
  const looks = useContext(Looks)
  const stage = useRef<HTMLDivElement>(null)
  const canvas = useQuery({ queryKey: ['canvas'], queryFn: () => api<Canvas>('GET', '/canvas') })
  const agents = useQuery({ queryKey: ['agents'], queryFn: () => api<Agent[]>('GET', '/agents') })
  const browsers = useQuery({ queryKey: ['browsers'], queryFn: () => api<Browsers>('GET', '/browsers') })
  const phones = useQuery({ queryKey: ['phones'], queryFn: () => api<Phones>('GET', '/phones') })
  const environments = useQuery({ queryKey: ['environments'], queryFn: () => api<Environment[]>('GET', '/environments') })
  const news = useVersion().data?.outdated
  const [items, setItems] = useState<Map<number, CanvasItem>>(new Map())
  const [nodes, setNodes] = useState<ItemNode[]>([])
  const [peers, setPeers] = useState<Map<string, CanvasPeer>>(new Map())
  const [acted, setActed] = useState<{ key: number; who: string; x: number; y: number }[]>([])
  const [following, setFollowing] = useState('')
  const [moving, setMoving] = useState(false)
  const [access, setAccess] = useState(false)
  const busy = useRef(new Set<string>()) // what this browser drags or resizes now
  const socket = useRef<WebSocket | null>(null)
  const follow = useRef('')
  useEffect(() => {
    follow.current = following
  })

  const names = (path: string) => {
    const [, first, slug] = path.split('?')[0].split('/')
    const of = (list: { slug: string; name: string }[] | undefined) => list?.find((x) => x.slug === slug)?.name ?? slug
    if (slug && first === 'agents') return of(agents.data)
    if (slug && first === 'browsers') return of(browsers.data?.browsers)
    if (slug && first === 'phones') return of(phones.data?.phones)
    if (slug && first === 'environments') return of(environments.data)
    const page = [...windows, ...sections].find((p) => p.path === '/' + first)
    return page ? t(page.name) : path
  }
  const nameOf = (who: string) =>
    who.startsWith('agent:') ? (agents.data?.find((a) => 'agent:' + a.slug === who)?.name ?? who.slice(6)) : who
  const colorOf = (who: string) => {
    const handle = who.replace(/^agent:/, '')
    return `var(--mark-${looks.get(handle)?.color ?? (hash(handle) >>> 13) % markColors})`
  }

  // What the server has, as it changes.
  useEffect(() => {
    if (canvas.data) setItems(new Map(canvas.data.items.map((i) => [i.id, i])))
  }, [canvas.data])
  useEffect(() => {
    setNodes((before) => {
      const was = new Map(before.map((n) => [n.id, n]))
      return [...items.values()].map((item) => {
        const id = String(item.id)
        const old = was.get(id)
        const mine = busy.current.has(id) && old
        return {
          id,
          type: item.kind,
          data: { item },
          position: mine ? old.position : { x: item.x, y: item.y },
          width: mine ? old.width : item.w,
          height: mine ? old.height : item.h,
          zIndex: mine ? old.zIndex : item.z,
          selected: old?.selected,
          dragHandle: item.kind === 'window' ? '.canvas-handle' : undefined,
        }
      })
    })
  }, [items])

  // Where this browser looked last, or all there is the first time.
  const fitted = useRef(false)
  useEffect(() => {
    if (fitted.current || !canvas.data) return
    fitted.current = true
    const kept = localStorage.getItem(VIEW)
    if (kept) {
      try {
        flow.setViewport(JSON.parse(kept) as Viewport)
        return
      } catch {
        /* a view that can't be read: all there is, then */
      }
    }
    if (canvas.data.items.length) window.requestAnimationFrame(() => flow.fitView({ padding: 0.15, maxZoom: 1 }))
  }, [canvas.data, flow])

  // An agent that acted shows its mouse there for a while.
  const mark = (who: string, x: number, y: number) => {
    const key = Date.now() + Math.random()
    setActed((all) => [...all.filter((a) => a.who !== who), { key, who, x, y }])
    window.setTimeout(() => setActed((all) => all.filter((a) => a.key !== key)), 6000)
  }

  // look shows what someone followed shows.
  const look = (view: CanvasPeer['view']) => {
    if (!view) return
    const box = stage.current?.getBoundingClientRect()
    flow.setViewport({ x: (box?.width ?? 0) / 2 - view.x * view.zoom, y: (box?.height ?? 0) / 2 - view.y * view.zoom, zoom: view.zoom }, { duration: 150 })
  }

  // The live canvas: the others, their mice and drags, and what changes.
  const send = (message: object) => {
    if (socket.current?.readyState === WebSocket.OPEN) socket.current.send(JSON.stringify(message))
  }
  const handler = useRef<(m: Record<string, unknown>) => void>(() => {})
  const handle = (m: Record<string, unknown>) => {
    switch (m.type) {
      case 'hello': {
        const you = m.you as string
        setPeers(new Map((m.peers as CanvasPeer[]).filter((p) => p.id !== you).map((p) => [p.id, p])))
        client.invalidateQueries({ queryKey: ['canvas'] }) // what changed while it was away
        break
      }
      case 'join': {
        const p = m.peer as CanvasPeer
        setPeers((all) => new Map(all).set(p.id, p))
        break
      }
      case 'leave':
        setPeers((all) => {
          const next = new Map(all)
          next.delete(m.id as string)
          return next
        })
        if (follow.current === m.id) setFollowing('')
        break
      case 'cursor':
      case 'view': {
        const id = m.id as string
        setPeers((all) => {
          const p = all.get(id)
          return p ? new Map(all).set(id, { ...p, [m.type as string]: m[m.type as string] as never }) : all
        })
        if (m.type === 'view' && follow.current === id) look(m.view as CanvasPeer['view'])
        break
      }
      case 'drag': {
        const id = String(m.item)
        if (busy.current.has(id)) break
        setNodes((all) =>
          all.map((n) => (n.id === id ? { ...n, position: { x: m.x as number, y: m.y as number }, width: m.w as number, height: m.h as number } : n)),
        )
        break
      }
      case 'item': {
        const item = m.item as CanvasItem
        setItems((all) => new Map(all).set(item.id, item))
        if (String(m.by).startsWith('agent:')) mark(m.by as string, item.x + item.w / 2, item.y)
        break
      }
      case 'removed':
        setItems((all) => {
          const next = new Map(all)
          next.delete(m.id as number)
          return next
        })
        if (String(m.by).startsWith('agent:')) mark(m.by as string, m.x as number, m.y as number)
        break
      case 'agents':
        client.invalidateQueries({ queryKey: ['canvas'] })
        break
    }
  }
  useEffect(() => {
    handler.current = handle
  })
  useEffect(() => {
    let retry = 0
    let closed = false
    const open = () => {
      const ws = new WebSocket(`${location.protocol === 'https:' ? 'wss' : 'ws'}://${location.host}/ws/canvas`)
      socket.current = ws
      ws.onmessage = (e) => {
        try {
          handler.current(JSON.parse(e.data as string))
        } catch {
          /* not for us */
        }
      }
      ws.onclose = () => {
        if (!closed) retry = window.setTimeout(open, 2000)
      }
    }
    open()
    return () => {
      closed = true
      window.clearTimeout(retry)
      socket.current?.close()
    }
  }, [])

  // A few times a second at most: what this browser tells the others.
  const [throttled] = useState(() => new Map<string, Throttle>())
  const often = (key: string, f: () => void, every = 50) => throttle(throttled, key, f, every)
  const pointer = (screen: { x: number; y: number } | null) => {
    if (!screen) return often('cursor', () => send({ type: 'cursor' }))
    const at = flow.screenToFlowPosition(screen)
    often('cursor', () => send({ type: 'cursor', x: at.x, y: at.y }))
  }
  const middle = (v: Viewport) => {
    const box = stage.current?.getBoundingClientRect()
    const w = box?.width ?? 0
    const h = box?.height ?? 0
    return { x: (w / 2 - v.x) / v.zoom, y: (h / 2 - v.y) / v.zoom, zoom: v.zoom }
  }
  const save = (id: number, patch: Patch) => {
    setItems((all) => {
      const item = all.get(id)
      if (!item) return all
      const { front, ...rest } = patch
      const z = front ? Math.max(0, ...[...all.values()].map((i) => i.z)) + 1 : item.z
      return new Map(all).set(id, { ...item, ...rest, z })
    })
    api<CanvasItem>('PUT', `/canvas/items/${id}`, patch)
      .then((item) => setItems((all) => new Map(all).set(item.id, item)))
      .catch((e: Error) => {
        toast.error(e.message)
        client.invalidateQueries({ queryKey: ['canvas'] })
      })
  }
  const remove = (id: number) => {
    setItems((all) => {
      const next = new Map(all)
      next.delete(id)
      return next
    })
    api('DELETE', `/canvas/items/${id}`).catch((e: Error) => {
      toast.error(e.message)
      client.invalidateQueries({ queryKey: ['canvas'] })
    })
  }
  const create = (body: Patch & { kind: CanvasItem['kind'] }) =>
    api<CanvasItem>('POST', '/canvas/items', body)
      .then((item) => {
        setItems((all) => new Map(all).set(item.id, item))
        return item
      })
      .catch((e: Error) => {
        toast.error(e.message)
        return null
      })
  const top = () => Math.max(0, ...[...items.values()].map((i) => i.z))
  const raise = (id: string) => setNodes((all) => all.map((n) => (n.id === id ? { ...n, zIndex: top() + 1 } : n)))
  const sizing = (id: number, rect: Rect | null, done = false) => {
    const key = String(id)
    if (!rect) {
      busy.current.add(key)
      setMoving(true)
      raise(key)
      return
    }
    if (!done) return often('drag', () => send({ type: 'drag', item: id, x: rect.x, y: rect.y, w: rect.width, h: rect.height }))
    busy.current.delete(key)
    setMoving(false)
    const item = items.get(id)
    save(id, { x: rect.x, y: rect.y, w: rect.width, h: rect.height, front: !!item && item.z < top() })
  }
  const note = (at: { x: number; y: number } = middle(flow.getViewport())) => create({ kind: 'note', text: '', x: at.x - 130, y: at.y - 90 })

  // A window that takes the whole screen does it only for who asked: it is
  // in the address, and going back leaves it.
  const full = fullAt(at)
  const fill = (id: number | null) => navigate(id === null ? '/' : { pathname: '/', hash: fullHash(id) })

  // show brings a window to the front and into view, or to the whole screen
  // where that is how windows are seen: on a phone, or while another is so.
  const show = (item: CanvasItem) => {
    if (mobile || full) return fill(item.id)
    if (at) navigate('/') // the settings, over the canvas
    setFollowing('')
    setNodes((all) => all.map((n) => ({ ...n, selected: n.id === String(item.id) })))
    const box = stage.current?.getBoundingClientRect()
    const zoom = Math.min(1, ((box?.width ?? 1280) - 160) / item.w, ((box?.height ?? 800) - 140) / item.h)
    flow.setCenter(item.x + item.w / 2, item.y + item.h / 2, { zoom, duration: 350 })
  }
  const opened = useRef(new Set<string>()) // on their way: asked twice, they open once
  const open = (path: string) => {
    const thing = thingOf(path)
    const there = [...items.values()].find((i) => i.kind === 'window' && thingOf(i.path) === thing)
    if (there) {
      const elsewhere = path !== thing && path !== there.path
      if (elsewhere || there.z < top()) save(there.id, { front: true, ...(elsewhere && { path }) })
      return show(there)
    }
    if (opened.current.has(thing)) return
    opened.current.add(thing)
    const center = middle(flow.getViewport())
    const [w, h] = sizeOf(path)
    let [x, y] = [center.x - w / 2, center.y - h / 2]
    while ([...items.values()].some((i) => Math.hypot(i.x - x, i.y - y) < 24)) [x, y] = [x + 40, y + 40]
    create({ kind: 'window', path, x, y, w, h })
      .then((item) => item && show(item))
      .finally(() => opened.current.delete(thing))
  }
  const opens = useRef(open)
  useEffect(() => {
    opens.current = open
  })
  const ready = canvas.isSuccess && (items.size > 0 || canvas.data.items.length === 0)
  useEffect(() => (ready ? onOpenWindow((path) => opens.current(path)) : undefined), [ready])
  // The window that took the screen was closed, here or by someone else.
  const gone = full !== null && ready && !items.has(full)
  useEffect(() => {
    if (gone) navigate('/', { replace: true })
  }, [gone, navigate])

  const board: Board = { names, save, remove, sizing, pointer, moving, full, fill, go: (path) => navigate(path) }
  const others = [...peers.values()]
  const given = canvas.data?.agents ?? []
  const empty = canvas.isSuccess && items.size === 0

  return (
    <div
      ref={stage}
      className={`desk absolute inset-0 overflow-hidden ${moving ? 'canvas-moving' : ''}`}
      onPointerMove={(e) => pointer({ x: e.clientX, y: e.clientY })}
      onPointerLeave={() => pointer(null)}
      onDoubleClick={(e) => {
        if ((e.target as HTMLElement).classList.contains('react-flow__pane')) note(flow.screenToFlowPosition({ x: e.clientX, y: e.clientY }))
      }}
    >
      <BoardOf.Provider value={board}>
        <ReactFlow<ItemNode>
          nodes={nodes}
          nodeTypes={nodeTypes}
          onNodesChange={(changes) => setNodes((all) => changes.applyTo(all))}
          onNodeClick={(_, node) => {
            if (node.data.item.z < top()) save(node.data.item.id, { front: true })
          }}
          onNodeDragStart={(_, node) => {
            busy.current.add(node.id)
            setMoving(true)
            raise(node.id)
          }}
          onNodeDrag={(_, node) =>
            often('drag', () => send({ type: 'drag', item: node.data.item.id, x: node.position.x, y: node.position.y, w: node.width, h: node.height }))
          }
          onNodeDragStop={(_, node) => {
            busy.current.delete(node.id)
            setMoving(false)
            const item = node.data.item
            if (item.x !== node.position.x || item.y !== node.position.y || item.z < top())
              save(item.id, { x: node.position.x, y: node.position.y, front: item.z < top() })
          }}
          onMoveStart={(e) => {
            setMoving(true)
            if (e && follow.current) setFollowing('') // who moves on their own stops following
          }}
          onMove={(_, v) => often('view', () => send({ type: 'view', ...middle(v) }), 120)}
          onMoveEnd={(_, v) => {
            setMoving(false)
            localStorage.setItem(VIEW, JSON.stringify(v))
          }}
          minZoom={0.05}
          maxZoom={2}
          deleteKeyCode={null}
          zoomOnDoubleClick={false}
          elevateNodesOnSelect={false}
          nodesConnectable={false}
          panOnScroll={false}
          proOptions={{ hideAttribution: true }}
          forceColorMode="dark"
        >
          <Background variant={BackgroundVariant.Dots} gap={28} size={1.4} color="rgb(255 255 255 / 0.13)" />
          <ViewportPortal>
            <div className="pointer-events-none absolute top-0 left-0" style={{ zIndex: 2147483000 }}>
              {others
                .filter((p) => p.cursor)
                .map((p) => (
                  <Cursor key={p.id} x={p.cursor!.x} y={p.cursor!.y} name={p.name} color={colorOf(p.who)} />
                ))}
              {acted.map((a) => (
                <Cursor key={a.key} x={a.x} y={a.y} name={nameOf(a.who)} color={colorOf(a.who)} agent />
              ))}
            </div>
          </ViewportPortal>

          <Panel position="bottom-center" className="canvas-tools">
            <div className="glass-float flex items-center gap-1 rounded-full p-1.5">
              <WindowMenu
                groups={[
                  { name: '', things: windows.map((w) => ({ path: w.path, name: t(w.name), face: <w.icon className="size-4" /> })) },
                  { name: t('Agents'), things: (agents.data ?? []).map((a) => ({ path: '/agents/' + a.slug, name: a.name, face: <Mark name={a.slug} size={18} /> })) },
                  {
                    name: t('Browsers'),
                    things: (browsers.data?.browsers ?? []).map((b) => ({
                      path: '/browsers/' + b.slug,
                      name: b.name,
                      face: <Globe className="size-4" />,
                      sign: b.request ? 'waiting' : b.state ? 'live' : 'off',
                    })),
                  },
                  {
                    name: t('Phones'),
                    things: (phones.data?.phones ?? []).map((p) => ({
                      path: '/phones/' + p.slug,
                      name: p.name,
                      face: <Smartphone className="size-4" />,
                      sign: p.state.booting ? 'waiting' : p.state.running ? 'live' : 'off',
                    })),
                  },
                  {
                    name: t('Environments'),
                    things: (environments.data ?? []).map((e) => ({
                      path: '/environments/' + e.slug,
                      name: e.name,
                      face: <Server className="size-4" />,
                      sign: e.enabled ? 'live' : 'off',
                    })),
                  },
                ]}
                there={new Set([...items.values()].filter((i) => i.kind === 'window').map((i) => thingOf(i.path)))}
              />
              <Button size="sm" variant="ghost" className="rounded-full" onClick={() => note()}>
                <StickyNote /> {t('Note')}
              </Button>
              <span className="mx-1 h-5 w-px bg-border" />
              <IconButton label={t('Zoom out')} icon={ZoomOut} onClick={() => flow.zoomOut({ duration: 150 })} />
              <IconButton label={t('Zoom in')} icon={ZoomIn} onClick={() => flow.zoomIn({ duration: 150 })} />
              <IconButton label={t('See everything')} icon={Scan} onClick={() => flow.fitView({ padding: 0.15, maxZoom: 1, duration: 250 })} />
              <span className="mx-1 h-5 w-px bg-border" />
              <IconButton label={t('Agents on the desk')} icon={Bot} onClick={() => setAccess(true)} />
              <span className="relative inline-flex">
                <IconButton label={t('Settings')} icon={Settings} to="/settings" hint={news ? t('Settings: a newer Nexus is out') : undefined} />
                {news && <span className="pointer-events-none absolute top-0.5 right-0.5 size-2 rounded-full bg-paper" />}
              </span>
            </div>
          </Panel>

          <Panel position="top-right" className="canvas-people">
            <div className="flex flex-col items-end gap-1.5">
              {others.length > 0 && (
                <div className="glass-pill flex items-center gap-1 p-1">
                  {others.map((p) => (
                    <button
                      key={p.id}
                      type="button"
                      title={following === p.id ? t('Stop following {name}', { name: p.name }) : t('Follow {name}', { name: p.name })}
                      aria-pressed={following === p.id}
                      className="rounded-[30%] p-0.5 outline-offset-2 aria-pressed:outline-2"
                      style={{ outlineColor: colorOf(p.who) }}
                      onClick={() => {
                        if (following === p.id) return setFollowing('')
                        setFollowing(p.id)
                        look(p.view)
                      }}
                    >
                      <Mark name={p.who} size={24} />
                    </button>
                  ))}
                </div>
              )}
              {following && peers.get(following) && (
                <span className="glass-pill flex items-center gap-1.5 py-1 pr-1 pl-3 text-xs">
                  <UserCheck className="size-3.5" />
                  {t('Following {name}', { name: peers.get(following)!.name })}
                  <IconButton label={t('Stop following')} icon={X} className="size-6" onClick={() => setFollowing('')} />
                </span>
              )}
            </div>
          </Panel>

          {empty && (
            <Panel position="top-center" className="pointer-events-none" style={{ marginTop: '30vh' }}>
              <p className="text-center text-sm text-muted-foreground">
                {t('The desk is empty. Open a window or put a note, below; a double click puts a note there.')}
              </p>
            </Panel>
          )}
        </ReactFlow>
      </BoardOf.Provider>
      <AgentsBar agents={agents.data ?? []} />
      {access && <Access agents={agents.data ?? []} given={given} onClose={() => setAccess(false)} />}
    </div>
  )
}

type Throttle = { at: number; timer: number }

// throttle runs f now if it didn't run in the last every milliseconds, or
// then, with the last f given.
function throttle(kept: Map<string, Throttle>, key: string, f: () => void, every: number) {
  const was = kept.get(key) ?? { at: 0, timer: 0 }
  window.clearTimeout(was.timer)
  const wait = was.at + every - Date.now()
  if (wait <= 0) {
    f()
    kept.set(key, { at: Date.now(), timer: 0 })
  } else {
    kept.set(key, { at: was.at, timer: window.setTimeout(() => throttle(kept, key, f, every), wait) })
  }
}

// Cursor is someone's mouse, the same size at any zoom.
function Cursor({ x, y, name, color, agent }: { x: number; y: number; name: string; color: string; agent?: boolean }) {
  const { zoom } = useViewport()
  return (
    <div className="absolute top-0 left-0 transition-transform duration-75 ease-linear" style={{ transform: `translate(${x}px, ${y}px) scale(${1 / zoom})`, transformOrigin: '0 0' }}>
      <MousePointer2 className="size-5 drop-shadow" style={{ color, fill: color }} />
      <span
        className="absolute top-4 left-4 flex items-center gap-1 rounded-full px-2 py-0.5 text-xs font-medium whitespace-nowrap text-ink-1 shadow"
        style={{ background: color }}
      >
        {agent && <Bot className="size-3" />}
        {name}
      </span>
    </div>
  )
}

// Window is a page of Nexus in a frame. Where its page goes, the window
// goes for everyone.
function WindowNode({ data, selected }: NodeProps<ItemNode>) {
  const board = useBoard()
  const item = data.item
  const frame = useRef<HTMLIFrameElement>(null)
  const [src] = useState(item.path)
  const [there, setThere] = useState(false) // what it shows has come
  const shown = useRef(item.path) // where the frame is now
  const latest = useRef(item)
  useEffect(() => {
    latest.current = item
    // Someone took the window to another page: the frame goes there too.
    if (item.path !== shown.current && frame.current) {
      shown.current = item.path
      frame.current.contentWindow?.location.replace(item.path)
    }
  }, [item])
  const full = board.full === item.id
  const save = useRef(board.save)
  const go = useRef(board.go)
  const pointer = useRef(board.pointer)
  useEffect(() => {
    save.current = board.save
    go.current = board.go
    // On the whole screen, the mouse isn't on the canvas.
    pointer.current = full ? () => board.pointer(null) : board.pointer
  })
  // The whole screen is the browser's top layer, which takes the window as it
  // is, out of the canvas's zoom, without loading its page again.
  const shell = useRef<HTMLDivElement>(null)
  useLayoutEffect(() => {
    const el = shell.current
    if (!full || !el) return
    el.setAttribute('popover', 'manual')
    el.showPopover()
    return () => el.removeAttribute('popover')
  }, [full])
  useEffect(() => {
    if (!full) return
    const leave = (e: KeyboardEvent) => e.key === 'Escape' && go.current('/')
    window.addEventListener('keydown', leave)
    return () => window.removeEventListener('keydown', leave)
  }, [full])
  useEffect(() => {
    const told = (e: MessageEvent) => {
      if (e.source !== frame.current?.contentWindow || e.origin !== location.origin) return
      const d = e.data as { nexus?: string; path?: string }
      if (d?.nexus === 'open' && d.path) return go.current(d.path)
      if (d?.nexus !== 'route' || !d.path) return
      setThere(true)
      shown.current = d.path
      if (d.path !== latest.current.path) save.current(latest.current.id, { path: d.path })
    }
    window.addEventListener('message', told)
    return () => window.removeEventListener('message', told)
  }, [])
  // The mouse over the page is the mouse on the canvas too.
  const watch = () => {
    const doc = frame.current?.contentDocument
    doc?.addEventListener('pointermove', (e) => {
      const f = frame.current
      if (!f) return
      const box = f.getBoundingClientRect()
      const scale = box.width / (f.offsetWidth || 1)
      pointer.current({ x: box.left + e.clientX * scale, y: box.top + e.clientY * scale })
    })
  }
  return (
    <>
    <NodeResizer
      minWidth={280}
      minHeight={180}
      onResizeStart={() => board.sizing(item.id, null)}
      onResize={(_, p) => board.sizing(item.id, p)}
      onResizeEnd={(_, p) => board.sizing(item.id, p, true)}
    />
    <div
      ref={shell}
      className={`canvas-window glass-float flex size-full flex-col overflow-hidden rounded-2xl text-foreground ${selected ? 'ring-1 ring-paper/40' : ''}`}
    >
      <div
        className={`flex h-9 shrink-0 items-center gap-2 border-b pr-1 pl-3 ${full ? 'nodrag' : 'canvas-handle cursor-grab active:cursor-grabbing'}`}
        onDoubleClick={() => board.fill(full ? null : item.id)}
      >
        <span className="min-w-0 truncate text-sm font-medium">{board.names(item.path)}</span>
        <span className="nodrag ml-auto flex shrink-0 items-center">
          <IconButton
            label={full ? t('Leave full screen') : t('Full screen')}
            icon={full ? Minimize2 : Maximize2}
            className="size-7"
            onClick={() => board.fill(full ? null : item.id)}
          />
          <IconButton label={t('Close the window')} icon={X} className="size-7" onClick={() => board.remove(item.id)} />
        </span>
      </div>
      <div className="relative min-h-0 flex-1">
        <iframe ref={frame} src={src} loading="lazy" title={board.names(item.path)} onLoad={watch} className="nodrag nowheel size-full border-0 bg-transparent" />
        {!there && <Loader2 className="pointer-events-none absolute top-1/2 left-1/2 -mt-2.5 -ml-2.5 size-5 animate-spin text-muted-foreground" />}
      </div>
    </div>
    </>
  )
}

// Note is text on the canvas, saved as it is written.
function NoteNode({ data, selected }: NodeProps<ItemNode>) {
  const board = useBoard()
  const item = data.item
  const [text, setText] = useState(item.text)
  const [focused, setFocused] = useState(false)
  const writing = useRef(false)
  const timer = useRef(0)
  useEffect(() => {
    if (!writing.current) setText(item.text)
  }, [item.text])
  const change = (value: string) => {
    setText(value)
    window.clearTimeout(timer.current)
    timer.current = window.setTimeout(() => board.save(item.id, { text: value }), 400)
  }
  return (
    <div className={`canvas-note note-${item.color || 'plain'} flex size-full flex-col rounded-2xl px-1 pb-1 shadow-lg ${selected ? 'ring-1 ring-paper/50' : ''}`}>
      <NodeResizer
        minWidth={120}
        minHeight={80}
        onResizeStart={() => board.sizing(item.id, null)}
        onResize={(_, p) => board.sizing(item.id, p)}
        onResizeEnd={(_, p) => board.sizing(item.id, p, true)}
      />
      <NodeToolbar isVisible={selected || focused} position={Position.Top} className="glass-pill flex items-center gap-1 p-1">
        {noteColors.map((c) => (
          <button
            key={c || 'plain'}
            type="button"
            title={t(c || 'plain')}
            aria-pressed={item.color === c}
            className={`note-${c || 'plain'} size-5 rounded-full border border-paper/20 aria-pressed:outline-2 aria-pressed:outline-offset-1 aria-pressed:outline-paper/70`}
            onClick={() => board.save(item.id, { color: c })}
          />
        ))}
        <IconButton
          label={t('Delete the note')}
          icon={Trash2}
          className="size-7"
          onClick={() => (item.text.trim() ? ask(t('Delete this note?')) : Promise.resolve(true)).then((yes) => yes && board.remove(item.id))}
        />
      </NodeToolbar>
      <div className="h-4 shrink-0 cursor-grab active:cursor-grabbing" aria-hidden />
      <textarea
        aria-label={t('Note')}
        placeholder={t('Write here')}
        value={text}
        onChange={(e) => change(e.target.value)}
        onFocus={() => {
          writing.current = true
          setFocused(true)
        }}
        onBlur={() => {
          writing.current = false
          window.setTimeout(() => setFocused(false), 200) // a click on the colors comes first
          window.clearTimeout(timer.current)
          if (text !== item.text) board.save(item.id, { text })
        }}
        className="nodrag nowheel min-h-0 flex-1 resize-none rounded-xl bg-transparent px-2.5 pb-2.5 text-sm leading-relaxed outline-none placeholder:text-current/40"
      />
    </div>
  )
}

const nodeTypes = { window: WindowNode, note: NoteNode }

// Access is which agents see the desk, and which also change it.
function Access({ agents, given, onClose }: { agents: Agent[]; given: Canvas['agents']; onClose: () => void }) {
  const client = useQueryClient()
  const [access, setAccess] = useState<Record<string, '' | 'see' | 'change'>>(() =>
    Object.fromEntries(given.map((g) => [g.agent_slug, g.can_change ? 'change' : 'see'])),
  )
  const [saving, setSaving] = useState(false)
  const save = () => {
    setSaving(true)
    api('PUT', '/canvas/agents', {
      agents: Object.entries(access)
        .filter(([, v]) => v)
        .map(([agent, v]) => ({ agent, change: v === 'change' })),
    })
      .then(() => {
        client.invalidateQueries({ queryKey: ['canvas'] })
        onClose()
      })
      .catch((e: Error) => toast.error(e.message))
      .finally(() => setSaving(false))
  }
  return (
    <Modal
      title={t('Agents on the desk')}
      description={t('Who sees it knows what is open and where; who changes it also opens, moves and closes windows and notes. People always do both.')}
      onClose={onClose}
    >
      <div className="grid gap-1">
        {agents.map((a) => (
          <label key={a.slug} className="flex items-center gap-3 border-b py-2">
            <Mark name={a.slug} size={24} />
            <span className="min-w-0 flex-1 truncate text-sm">{a.name}</span>
            <NativeSelect size="sm" value={access[a.slug] ?? ''} onChange={(e) => setAccess({ ...access, [a.slug]: e.target.value as '' | 'see' | 'change' })}>
              <option value="">{t('Nothing')}</option>
              <option value="see">{t('Sees')}</option>
              <option value="change">{t('Sees and changes')}</option>
            </NativeSelect>
          </label>
        ))}
        {agents.length === 0 && <p className="text-sm text-muted-foreground">{t('No agents yet.')}</p>}
      </div>
      <div className="flex justify-end gap-2">
        <Button variant="ghost" onClick={onClose}>
          {t('Cancel')}
        </Button>
        <Button onClick={save} disabled={saving}>
          {t('Save')}
        </Button>
      </div>
    </Modal>
  )
}

type Thing = { path: string; name: string; face: ReactNode; sign?: SignKind }

// WindowMenu is what can open in a window: the things of Nexus that are one
// each, and every agent, browser, phone and environment. One that is open
// already is gone to.
function WindowMenu({ groups, there }: { groups: { name: string; things: Thing[] }[]; there: Set<string> }) {
  const [open, setOpen] = useState(false)
  const [find, setFind] = useState('')
  const wanted = find.trim().toLowerCase()
  const shown = groups.map((g) => ({ ...g, things: g.things.filter((x) => x.name.toLowerCase().includes(wanted)) })).filter((g) => g.things.length > 0)
  const choose = (path: string) => {
    setOpen(false)
    openWindow(path)
  }
  return (
    <Popover.Root
      open={open}
      onOpenChange={(now) => {
        setOpen(now)
        setFind('')
      }}
    >
      <Popover.Trigger asChild>
        <Button size="sm" className="rounded-full">
          <Plus /> {t('Window')}
        </Button>
      </Popover.Trigger>
      <Popover.Portal>
        <Popover.Content
          side="top"
          sideOffset={14}
          collisionPadding={12}
          aria-label={t('Open a window')}
          className="glass-float z-40 flex max-h-[min(34rem,var(--radix-popover-content-available-height))] w-[min(34rem,calc(100vw-1.5rem))] flex-col rounded-3xl p-3 text-sm text-paper duration-150 outline-none data-[state=closed]:animate-out data-[state=closed]:fade-out-0 data-[state=open]:animate-in data-[state=open]:fade-in-0 data-[state=open]:slide-in-from-bottom-2"
        >
          <Input
            autoFocus
            placeholder={t('Find')}
            aria-label={t('Find')}
            value={find}
            onChange={(e) => setFind(e.target.value)}
            onKeyDown={(e) => e.key === 'Enter' && shown[0] && choose(shown[0].things[0].path)}
          />
          <div className="mt-2 grid min-h-0 gap-3 overflow-y-auto">
            {shown.map((group) => (
              <section key={group.name} className="grid gap-1">
                {group.name && <h3 className="label-caps px-2 pt-1 text-muted-foreground">{group.name}</h3>}
                <div className="grid grid-cols-2 gap-0.5 sm:grid-cols-3">
                  {group.things.map((x) => (
                    <button key={x.path} type="button" onClick={() => choose(x.path)} className="flex h-9 min-w-0 items-center gap-2.5 rounded-xl px-2 text-left outline-none hover:bg-ink-3 focus-visible:bg-ink-3">
                      <span className="grid w-5 shrink-0 place-items-center text-muted-foreground">{x.face}</span>
                      <span className="min-w-0 truncate">{x.name}</span>
                      <span className="ml-auto flex shrink-0 items-center gap-1.5 text-xs text-muted-foreground">
                        {there.has(x.path) && t('is open')}
                        {x.sign && <Sign kind={x.sign} />}
                      </span>
                    </button>
                  ))}
                </div>
              </section>
            ))}
            {shown.length === 0 && <p className="px-2 py-3 text-muted-foreground">{t('Nothing with that name.')}</p>}
          </div>
        </Popover.Content>
      </Popover.Portal>
    </Popover.Root>
  )
}

// AgentsBar is the agents, always at hand, each with how it is: a click goes
// to its window.
function AgentsBar({ agents }: { agents: Agent[] }) {
  const now = useNow(30_000)
  const mobile = useIsMobile()
  if (agents.length === 0) return null
  return (
    <nav
      aria-label={t('Agents')}
      className="glass-float absolute inset-x-0 top-3 z-20 mx-auto flex w-fit max-w-[calc(100%-1.5rem)] gap-1 overflow-auto rounded-3xl p-1.5 [scrollbar-width:none] md:inset-x-auto md:top-1/2 md:left-3 md:mx-0 md:max-h-[calc(100%-8rem)] md:-translate-y-1/2 md:flex-col"
    >
      {agents.map((a) => {
        const state = turnState(a, now)
        return (
          <Tooltip key={a.slug}>
            <TooltipTrigger asChild>
              <button
                type="button"
                aria-label={`${a.name}: ${state.word}`}
                onClick={() => openWindow('/agents/' + a.slug)}
                className="relative shrink-0 rounded-2xl p-1 outline-none hover:bg-ink-3 focus-visible:bg-ink-3"
              >
                <Mark name={a.slug} size={34} className={a.enabled ? undefined : 'opacity-40'} />
                {state.sign !== 'off' && (
                  <span className="absolute right-0 bottom-0 grid size-4 place-items-center rounded-full bg-ink-1">
                    <Sign kind={state.sign} />
                  </span>
                )}
              </button>
            </TooltipTrigger>
            <TooltipContent side={mobile ? 'bottom' : 'right'} className="max-w-72">
              <span className="font-medium">{a.name}</span> · {state.word}
              {state.detail && ` · ${state.detail}`}
            </TooltipContent>
          </Tooltip>
        )
      })}
    </nav>
  )
}

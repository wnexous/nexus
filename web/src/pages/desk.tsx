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
  type LucideIcon,
  MessageSquare,
  MousePointer2,
  Plus,
  Scan,
  Smartphone,
  SquareArrowOutUpRight,
  StickyNote,
  Trash2,
  UserCheck,
  X,
  ZoomIn,
  ZoomOut,
} from 'lucide-react'
import { createContext, useContext, useEffect, useRef, useState } from 'react'
import { toast } from 'sonner'
import { Mark } from '@/components/brand'
import { ask } from '@/components/confirm'
import { IconButton } from '@/components/icon-button'
import { Modal } from '@/components/modal'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { NativeSelect } from '@/components/ui/native-select'
import { type Agent, api, type Browsers, type Canvas, type CanvasItem, type CanvasPeer, type Phones } from '@/lib/api'
import { t } from '@/lib/i18n'
import { hash, Looks, markColors } from '@/lib/marks'

// The desk is one endless canvas that everyone shares: windows, each a page
// of Nexus in a frame of its own, and notes, each where someone put it.
// Everyone sees the same, live, with the others' mice; each one goes about
// it as they like, or follows someone. Agents given it see it, and those
// given it to change also arrange it.

export type DeskPage = { path: string; name: string; icon: LucideIcon }

type ItemNode = Node<{ item: CanvasItem }, 'window' | 'note'>
type Rect = { x: number; y: number; width: number; height: number }
type Patch = Partial<Pick<CanvasItem, 'path' | 'text' | 'color' | 'x' | 'y' | 'w' | 'h'>> & { front?: boolean }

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
}
const BoardOf = createContext<Board | null>(null)
const useBoard = () => useContext(BoardOf)!

export default function Desk({ pages }: { pages: DeskPage[] }) {
  return (
    <ReactFlowProvider>
      <Stage pages={pages} />
    </ReactFlowProvider>
  )
}

function Stage({ pages }: { pages: DeskPage[] }) {
  const client = useQueryClient()
  const flow = useReactFlow<ItemNode>()
  const looks = useContext(Looks)
  const stage = useRef<HTMLDivElement>(null)
  const canvas = useQuery({ queryKey: ['canvas'], queryFn: () => api<Canvas>('GET', '/canvas') })
  const agents = useQuery({ queryKey: ['agents'], queryFn: () => api<Agent[]>('GET', '/agents') })
  const browsers = useQuery({ queryKey: ['browsers'], queryFn: () => api<Browsers>('GET', '/browsers') })
  const phones = useQuery({ queryKey: ['phones'], queryFn: () => api<Phones>('GET', '/phones') })
  const [items, setItems] = useState<Map<number, CanvasItem>>(new Map())
  const [nodes, setNodes] = useState<ItemNode[]>([])
  const [peers, setPeers] = useState<Map<string, CanvasPeer>>(new Map())
  const [acted, setActed] = useState<{ key: number; who: string; x: number; y: number }[]>([])
  const [following, setFollowing] = useState('')
  const [moving, setMoving] = useState(false)
  const [choosing, setChoosing] = useState(false)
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
    if (first === 'chat') return t('Chat')
    const page = pages.find((p) => p.path === '/' + first)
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
      .then((item) => setItems((all) => new Map(all).set(item.id, item)))
      .catch((e: Error) => toast.error(e.message))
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
  const opening = (kind: CanvasItem['kind'], path = '', at?: { x: number; y: number }) => {
    const center = at ?? middle(flow.getViewport())
    const [w, h] = kind === 'window' ? [640, 480] : [260, 180]
    create(kind === 'window' ? { kind, path, x: center.x - w / 2, y: center.y - h / 2 } : { kind, text: '', x: center.x - w / 2, y: center.y - h / 2 })
    setChoosing(false)
  }

  const board: Board = { names, save, remove, sizing, pointer, moving }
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
        if ((e.target as HTMLElement).classList.contains('react-flow__pane')) opening('note', '', flow.screenToFlowPosition({ x: e.clientX, y: e.clientY }))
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
              <Button size="sm" className="rounded-full" onClick={() => setChoosing(true)}>
                <Plus /> {t('Window')}
              </Button>
              <Button size="sm" variant="ghost" className="rounded-full" onClick={() => opening('note')}>
                <StickyNote /> {t('Note')}
              </Button>
              <span className="mx-1 h-5 w-px bg-border" />
              <IconButton label={t('Zoom out')} icon={ZoomOut} onClick={() => flow.zoomOut({ duration: 150 })} />
              <IconButton label={t('Zoom in')} icon={ZoomIn} onClick={() => flow.zoomIn({ duration: 150 })} />
              <IconButton label={t('See everything')} icon={Scan} onClick={() => flow.fitView({ padding: 0.15, maxZoom: 1, duration: 250 })} />
              <span className="mx-1 h-5 w-px bg-border" />
              <IconButton label={t('Agents on the desk')} icon={Bot} onClick={() => setAccess(true)} />
            </div>
          </Panel>

          <Panel position="top-right" style={{ marginTop: 64 }}>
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
      {choosing && (
        <Chooser
          pages={pages}
          agents={agents.data ?? []}
          browsers={browsers.data}
          phones={phones.data}
          onOpen={(path) => opening('window', path)}
          onClose={() => setChoosing(false)}
        />
      )}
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
  const save = useRef(board.save)
  const pointer = useRef(board.pointer)
  useEffect(() => {
    save.current = board.save
    pointer.current = board.pointer
  })
  useEffect(() => {
    const told = (e: MessageEvent) => {
      if (e.source !== frame.current?.contentWindow || e.origin !== location.origin) return
      const d = e.data as { nexus?: string; path?: string }
      if (d?.nexus !== 'route' || !d.path) return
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
    <div className={`glass-float flex size-full flex-col overflow-hidden rounded-2xl ${selected ? 'ring-1 ring-paper/40' : ''}`}>
      <div className="canvas-handle flex h-9 shrink-0 cursor-grab items-center gap-2 border-b pr-1 pl-3 active:cursor-grabbing">
        <span className="min-w-0 truncate text-sm font-medium">{board.names(item.path)}</span>
        <span className="nodrag ml-auto flex shrink-0 items-center">
          <IconButton label={t('Open in a new tab')} icon={SquareArrowOutUpRight} className="size-7" onClick={() => window.open(shown.current, '_blank')} />
          <IconButton label={t('Close the window')} icon={X} className="size-7" onClick={() => board.remove(item.id)} />
        </span>
      </div>
      <iframe ref={frame} src={src} title={board.names(item.path)} onLoad={watch} className="nodrag nowheel min-h-0 flex-1 border-0 bg-transparent" />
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

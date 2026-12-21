import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Circle, Loader2, MonitorPlay, Pencil, Play, Plus, Power, Send, Smartphone, Square, SquareStack, Trash2, Triangle } from 'lucide-react'
import { type KeyboardEvent, type PointerEvent, useEffect, useRef, useState } from 'react'
import { Link, useParams } from 'react-router'
import { toast } from 'sonner'
import { Sign, type SignKind } from '@/components/brand'
import { Choice } from '@/components/choices'
import { ask } from '@/components/confirm'
import { Empty, Field, FormDialog, NameSlug, PageTitle } from '@/components/form'
import { IconButton } from '@/components/icon-button'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { NativeSelect, NativeSelectOption } from '@/components/ui/native-select'
import { Switch } from '@/components/ui/switch'
import { Textarea } from '@/components/ui/textarea'
import { type Agent, api, type Environment, type Phone, type Phones, type PhoneState } from '@/lib/api'
import { t } from '@/lib/i18n'
import { toggle } from '@/lib/utils'

// who names a driver in the words of the page.
function who(actor: string, agents: Agent[]) {
  if (actor === 'user') return t('you')
  const slug = actor.replace(/^agent:/, '')
  return agents.find((a) => a.slug === slug)?.name ?? slug
}

// how a phone is, in a sign and a few words.
function condition(p: Phone, agents: Agent[]): { sign: SignKind; text: string } {
  if (p.state.booting) return { sign: 'waiting', text: t('starting') }
  if (!p.state.running) return { sign: 'off', text: t('stopped') }
  if (p.state.driver === 'user') return { sign: 'live', text: t('on · you are using it') }
  if (p.state.driver) return { sign: 'reading', text: t('on · {name} is using it', { name: who(p.state.driver, agents) }) }
  return { sign: 'live', text: t('on · free') }
}

// body is what saving a phone sends.
function body(p: Phone, changes: Partial<Phone>) {
  const { name, description, agents, all_agents, enabled } = { ...p, ...changes }
  return { name, description, agents, all_agents, enabled }
}

const usePhones = () => useQuery({ queryKey: ['phones'], queryFn: () => api<Phones>('GET', '/phones') })

// usePower turns a phone on and off.
function usePower() {
  const client = useQueryClient()
  const refresh = () => client.invalidateQueries({ queryKey: ['phones'] })
  const start = useMutation({ mutationFn: (slug: string) => api('POST', `/phones/${slug}/start`), onSettled: refresh })
  const stop = useMutation({ mutationFn: (slug: string) => api('POST', `/phones/${slug}/stop`), onSettled: refresh })
  return { start, stop }
}

// PhoneList is every phone, with its picture, to turn on and off and to
// change: a part of the control.
export function PhoneList() {
  const client = useQueryClient()
  const [editing, setEditing] = useState<Phone | 'new'>()
  const agents = useQuery({ queryKey: ['agents'], queryFn: () => api<Agent[]>('GET', '/agents') })
  const environments = useQuery({ queryKey: ['environments'], queryFn: () => api<Environment[]>('GET', '/environments') })
  const phones = usePhones()
  const refresh = () => client.invalidateQueries({ queryKey: ['phones'] })
  const enable = useMutation({
    mutationFn: ({ p, enabled }: { p: Phone; enabled: boolean }) => api('PUT', '/phones/' + p.slug, body(p, { enabled })),
    onSettled: refresh,
  })
  const { start, stop } = usePower()
  const remove = useMutation({
    mutationFn: (slug: string) => api('DELETE', '/phones/' + slug),
    onSuccess: () => toast.success(t('Phone deleted')),
    onSettled: refresh,
  })
  const data = phones.data
  const names = agents.data ?? []

  return (
    <>
      <PageTitle
        title={t('Phones')}
        info={
          <>
            <p>
              {t(
                'Each phone is a real Android (redroid, Android 14) in a container on one of the environments, with its apps, logins and files kept in a volume of its own: they stay after stopping, restarting and a deploy. The agent reads the screen as text, with what can be touched numbered, so it works with a model that cannot see images; it also sees the screen as a picture when it needs to. You watch it live and touch it with the mouse: a click is a tap, holding is a long press, dragging is a swipe.',
              )}
            </p>
            <p>
              {t(
                'Limits: there is no Play Store; apps come from APKs, of the files or from an address. Typing only takes letters without accents, digits and the signs of an English keyboard. Apps that refuse emulators or rooted phones (some banks) may not open. A phone uses up to {memory} of its server memory while on, and stops by itself after 30 minutes with nobody using or watching it. The environment needs Docker, adb and the binder module of the kernel; the first phone of a server downloads Android (about 2 GB).',
                { memory: data?.memory ?? '4g' },
              )}
            </p>
            <p>
              {t(
                "Security: the phone's container runs privileged on its server, which Android needs: whoever controls an app in it is close to that server. Its port is only on the server itself, never published. Do not give agents the phone where your bank is.",
              )}
            </p>
          </>
        }
      >
        <Button onClick={() => setEditing('new')} disabled={!agents.data || !environments.data}>
          <Plus /> {t('New phone')}
        </Button>
      </PageTitle>
      <div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-3 xl:grid-cols-4">
        {data?.phones.map((p) => {
          const state = condition(p, names)
          return (
            <article key={p.slug} className="glass flex min-w-0 flex-col overflow-hidden rounded-3xl">
              <Link to={'/phones/' + p.slug} className="block p-2 pb-0" aria-label={t('Watch live')}>
                <Preview phone={p} />
              </Link>
              <div className="flex min-w-0 flex-1 flex-col gap-2 p-4 pt-3">
                <Link to={'/phones/' + p.slug} className="truncate font-medium hover:underline">
                  {p.name}
                </Link>
                <span className="flex items-center gap-2 text-sm">
                  <Sign kind={state.sign} /> {state.text}
                </span>
                {p.description && <p className="line-clamp-2 text-xs text-muted-foreground">{p.description}</p>}
                <p className="truncate text-xs text-muted-foreground">
                  {t('on {environment}', { environment: p.environment })} · {p.width}×{p.height}
                </p>
                <p className="truncate text-xs">
                  <span className="text-muted-foreground">{t('Agents')}: </span>
                  {p.all_agents ? t('All') : p.agents.join(', ') || t('only you')}
                </p>
                <div className="mt-auto flex items-center gap-1 pt-1">
                  <IconButton label={t('Watch live')} icon={MonitorPlay} to={'/phones/' + p.slug} />
                  {p.state.running || p.state.booting ? (
                    <IconButton label={t('Stop (the apps stay)')} icon={Square} disabled={stop.isPending || p.state.booting} onClick={() => stop.mutate(p.slug)} />
                  ) : (
                    <IconButton label={t('Turn on')} icon={Play} disabled={start.isPending || !p.enabled} onClick={() => start.mutate(p.slug)} />
                  )}
                  <IconButton label={t('Edit')} icon={Pencil} disabled={!agents.data} onClick={() => setEditing(p)} />
                  <IconButton
                    label={t('Delete')}
                    icon={Trash2}
                    danger
                    disabled={remove.isPending}
                    onClick={() => ask(t('Delete {name}, with its apps and logins?', { name: p.name })).then((yes) => yes && remove.mutate(p.slug))}
                  />
                  <Switch className="ml-auto" aria-label={p.name} checked={p.enabled} disabled={enable.isPending} onCheckedChange={(enabled) => enable.mutate({ p, enabled })} />
                </div>
              </div>
            </article>
          )
        })}
      </div>
      {data?.phones.length === 0 && <Empty>{t('No phones yet. Create one, turn it on, install and sign in to what the agents will need, and say which agents can use it.')}</Empty>}
      {editing && agents.data && environments.data && (
        <PhoneForm
          phone={editing === 'new' ? undefined : editing}
          agents={agents.data}
          environments={environments.data.filter((e) => e.kind === 'ssh')}
          onSaved={() => {
            refresh()
            toast.success(t('Phone saved'))
            setEditing(undefined)
          }}
          onClose={() => setEditing(undefined)}
        />
      )}
    </>
  )
}

// Preview is a phone's screen in a picture, taken again every 20 seconds
// while the page is in view.
function Preview({ phone }: { phone: Phone }) {
  const [at, setAt] = useState(() => Date.now())
  const [failed, setFailed] = useState('')
  useEffect(() => {
    const every = window.setInterval(() => document.hidden || setAt(Date.now()), 20_000)
    return () => clearInterval(every)
  }, [])
  const src = `/api/phones/${phone.slug}/screenshot?at=${at}`
  const on = phone.state.running && !phone.state.booting
  return (
    <div className="relative mx-auto aspect-[9/16] max-h-80 overflow-hidden rounded-2xl bg-ink-1">
      {on && failed !== src ? (
        <img src={src} alt="" loading="lazy" className="size-full object-cover object-top" onError={() => setFailed(src)} />
      ) : (
        <div className="grid size-full place-items-center text-sm text-muted-foreground">
          <span className="flex items-center gap-2">
            {phone.state.booting ? <Loader2 className="size-4 animate-spin" /> : <Sign kind="off" />}
            {phone.state.booting ? t('starting') : t('stopped')}
          </span>
        </div>
      )}
    </div>
  )
}

// PhoneForm edits a phone, or makes a new one.
export function PhoneForm(props: { phone?: Phone; agents: Agent[]; environments: Environment[]; onSaved: (slug: string) => void; onClose: () => void }) {
  const { phone } = props
  const [agents, setAgents] = useState(phone?.agents ?? [])
  const [all, setAll] = useState(phone?.all_agents ?? false)
  const save = useMutation({
    mutationFn: (fields: Record<string, string>) => {
      const common = { name: fields.name, description: fields.description, agents, all_agents: all }
      if (phone) return api('PUT', '/phones/' + phone.slug, { ...common, enabled: phone.enabled })
      const [width, height] = (fields.size || '720x1440').split('x').map(Number)
      return api('POST', '/phones', { ...common, slug: fields.slug, environment: fields.environment, width, height, dpi: 320 })
    },
    onSuccess: (_, fields) => props.onSaved(fields.slug),
  })
  return (
    <FormDialog title={phone ? phone.name : t('New phone')} submit={t('Save')} pending={save.isPending} onSubmit={save.mutate} onClose={props.onClose}>
      <NameSlug isNew={!phone} name={phone?.name} slugMax={40} slugHint={t("It doesn't change later. It is what agents call the phone.")} />
      <Field label={t('What it is for')} hint={t('Agents read this: say which apps are installed, which accounts are signed in and what can be done in it.')}>
        <Textarea name="description" defaultValue={phone?.description} rows={3} />
      </Field>
      {!phone && (
        <>
          <Field label={t('Environment')} hint={t('The server it runs on. It needs Docker, adb and the binder module.')}>
            <NativeSelect name="environment" required defaultValue={props.environments[0]?.slug}>
              {props.environments.map((e) => (
                <NativeSelectOption key={e.slug} value={e.slug}>
                  {e.name}
                </NativeSelectOption>
              ))}
            </NativeSelect>
          </Field>
          <Field label={t('Screen')} hint={t("It doesn't change later.")}>
            <NativeSelect name="size" defaultValue="720x1440">
              <NativeSelectOption value="720x1440">{t('Phone, 720×1440')}</NativeSelectOption>
              <NativeSelectOption value="720x1280">{t('Small phone, 720×1280')}</NativeSelectOption>
              <NativeSelectOption value="1080x1920">{t('Large phone, 1080×1920')}</NativeSelectOption>
            </NativeSelect>
          </Field>
        </>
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
          {all ? t('Including agents created later.') : agents.length === 0 ? t('With no agent, the phone is only yours.') : ''}
        </p>
      </div>
    </FormDialog>
  )
}

// PhoneWindow is one phone, live: the window is the phone.
export function PhoneWindow() {
  const { slug = '' } = useParams()
  const agents = useQuery({ queryKey: ['agents'], queryFn: () => api<Agent[]>('GET', '/agents') })
  const phones = usePhones()
  const { start, stop } = usePower()
  const phone = phones.data?.phones.find((p) => p.slug === slug)
  if (phones.isSuccess && !phone) return <div className="p-4"><Empty>{t('There is no phone {slug}.', { slug })}</Empty></div>
  if (!phone) return null
  if (phone.state.running && !phone.state.booting) {
    return <Live key={slug} phone={phone} agents={agents.data ?? []} stopping={stop.isPending} onStop={() => stop.mutate(slug)} />
  }
  const starting = phone.state.booting || start.isPending
  return (
    <div className="grid h-dvh place-items-center p-6">
      <div className="grid justify-items-center gap-4 text-center text-sm">
        <Smartphone className="size-10 text-muted-foreground" strokeWidth={1.25} />
        <p className="text-muted-foreground">
          {starting ? t('Android is starting: it takes up to a minute.') : t('Stopped. The apps and logins are kept.')}
        </p>
        {phone.enabled ? (
          <Button disabled={starting} onClick={() => start.mutate(slug)}>
            {starting ? <Loader2 className="animate-spin" /> : <Play />} {t('Turn on')}
          </Button>
        ) : (
          <Link to="/control" className="text-muted-foreground underline">
            {t('It is switched off: switch it on in the control to turn it on.')}
          </Link>
        )}
      </div>
    </div>
  )
}

// Live shows a phone as it is now and passes on what the person does on its
// picture: a click is a tap, holding is a long press, dragging is a swipe.
// Touching it while an agent uses it asks first.
function Live({ phone, agents, stopping, onStop }: { phone: Phone; agents: Agent[]; stopping: boolean; onStop: () => void }) {
  const client = useQueryClient()
  const canvas = useRef<HTMLCanvasElement>(null)
  const socket = useRef<WebSocket>(null)
  const pressed = useRef<{ x: number; y: number; at: number } | null>(null)
  const [state, setState] = useState<PhoneState>(phone.state)
  const [connected, setConnected] = useState(false)
  const [drawn, setDrawn] = useState(false)
  const [text, setText] = useState('')
  const slug = phone.slug

  useEffect(() => {
    let ws: WebSocket
    let retry: number
    let stopped = false
    let shown = 0
    let arrived = 0
    const connect = () => {
      ws = new WebSocket(`${location.protocol === 'https:' ? 'wss' : 'ws'}://${location.host}/ws/phones/${slug}`)
      ws.binaryType = 'blob'
      socket.current = ws
      ws.onopen = () => setConnected(true)
      ws.onmessage = async (message) => {
        if (typeof message.data === 'string') {
          const told = JSON.parse(message.data) as PhoneState | { error: string }
          if ('error' in told) toast.error(told.error)
          else setState(told)
          return
        }
        const n = ++arrived
        const picture = await createImageBitmap(message.data as Blob)
        const c = canvas.current
        if (c && n > shown) {
          shown = n // a picture that was slow to open doesn't cover a newer one
          if (c.width !== picture.width || c.height !== picture.height) {
            c.width = picture.width
            c.height = picture.height
          }
          c.getContext('2d')?.drawImage(picture, 0, 0)
          setDrawn(true)
        }
        picture.close()
      }
      ws.onclose = () => {
        setConnected(false)
        client.invalidateQueries({ queryKey: ['phones'] }) // maybe it stopped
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

  const driver = state.driver
  const agent = driver && driver !== 'user' ? driver : ''
  const send = (input: Record<string, unknown>) => {
    if (socket.current?.readyState === WebSocket.OPEN) socket.current.send(JSON.stringify(input))
  }
  // guard does something at once, unless an agent is using the phone: then
  // it asks first.
  const guard = async (then: () => void) => {
    if (agent && !(await ask(t('{name} is using this phone. Take over?', { name: who(agent, agents) })))) return
    then()
  }
  // Where on the screen a point of the picture is, whatever size it is shown at.
  const point = (e: { clientX: number; clientY: number }) => {
    const c = canvas.current!
    const box = c.getBoundingClientRect()
    return { x: Math.round(((e.clientX - box.left) * phone.width) / box.width), y: Math.round(((e.clientY - box.top) * phone.height) / box.height) }
  }
  const down = (e: PointerEvent<HTMLCanvasElement>) => {
    e.preventDefault()
    e.currentTarget.setPointerCapture(e.pointerId)
    e.currentTarget.focus({ preventScroll: true })
    pressed.current = { ...point(e), at: Date.now() }
  }
  const up = (e: PointerEvent<HTMLCanvasElement>) => {
    const from = pressed.current
    pressed.current = null
    if (!from) return
    const to = point(e)
    const ms = Date.now() - from.at
    const far = Math.hypot(to.x - from.x, to.y - from.y) > 12
    const input = far ? { t: 'swipe', x: from.x, y: from.y, x2: to.x, y2: to.y, ms } : { t: ms > 500 ? 'long' : 'tap', x: from.x, y: from.y }
    guard(() => send(input))
  }
  const key = (name: string) => guard(() => send({ t: 'key', key: name }))
  // The keys of the computer, while the picture has the focus.
  const keyDown = (e: KeyboardEvent<HTMLCanvasElement>) => {
    const named: Record<string, string> = { Enter: 'enter', Backspace: 'delete', Escape: 'back', Tab: 'tab', ArrowUp: 'up', ArrowDown: 'down', ArrowLeft: 'left', ArrowRight: 'right' }
    if (e.ctrlKey || e.metaKey || e.altKey) return
    if (named[e.key]) {
      e.preventDefault()
      key(named[e.key])
    } else if (e.key.length === 1) {
      e.preventDefault()
      guard(() => send({ t: 'text', text: e.key }))
    }
  }
  const type = () => {
    if (!text) return
    guard(() => {
      send({ t: 'text', text })
      setText('')
    })
  }

  return (
    <div className="flex h-dvh flex-col">
      <div className="flex shrink-0 items-center gap-2 border-b py-1 pr-2 pl-3 text-sm">
        <div className="flex min-h-8 min-w-0 flex-1 items-center gap-2" role="status">
        {!connected ? (
          <>
            <Loader2 className="size-4 animate-spin" /> {t('connecting…')}
          </>
        ) : driver === 'user' ? (
          <>
            <Sign kind="live" /> {t('You are using it. An agent waits 2 minutes after your last touch.')}
          </>
        ) : agent ? (
          <>
            <Sign kind="reading" /> {t('{name} is using it. Touching it takes over.', { name: who(agent, agents) })}
          </>
        ) : (
          <>
            <Sign kind="new" /> <span className="text-muted-foreground">{t('No one is using it. Click the screen to touch it.')}</span>
          </>
        )}
        </div>
        <IconButton label={t('Stop (the apps stay)')} icon={Power} disabled={stopping} onClick={onStop} />
      </div>
      {/* The screen is as large as it fits whole in the window. */}
      <div className="grid min-h-0 flex-1 place-items-center p-2 [container-type:size]">
        <div
          className="relative overflow-hidden rounded-[1.5rem] border border-[var(--glass-border)] bg-ink-1"
          style={{ width: `min(100cqw, calc(100cqh * ${phone.width / phone.height}))`, aspectRatio: `${phone.width} / ${phone.height}` }}
        >
          <canvas
            ref={canvas}
            width={phone.width}
            height={phone.height}
            tabIndex={0}
            aria-label={t('Phone screen')}
            className="block size-full cursor-pointer touch-none outline-none"
            onPointerDown={down}
            onPointerUp={up}
            onPointerCancel={() => (pressed.current = null)}
            onKeyDown={keyDown}
            onContextMenu={(e) => e.preventDefault()}
          />
          {!drawn && (
            <div className="absolute inset-0 grid place-items-center text-sm text-muted-foreground">
              <Loader2 className="size-5 animate-spin" />
            </div>
          )}
        </div>
      </div>
      <div className="flex shrink-0 items-center justify-center gap-8 pb-1">
        <IconButton label={t('Back')} icon={Triangle} className="-rotate-90" onClick={() => key('back')} />
        <IconButton label={t('Home')} icon={Circle} onClick={() => key('home')} />
        <IconButton label={t('Open apps')} icon={SquareStack} onClick={() => key('recents')} />
      </div>
      <form
        className="mx-auto flex w-full max-w-sm shrink-0 items-center gap-1 px-3 pb-3"
        onSubmit={(e) => {
          e.preventDefault()
          type()
        }}
      >
        <Input value={text} onChange={(e) => setText(e.target.value)} placeholder={t('Type on the phone (no accents)')} aria-label={t('Type on the phone')} />
        <IconButton type="submit" label={t('Send the text')} icon={Send} disabled={!text} />
      </form>
    </div>
  )
}

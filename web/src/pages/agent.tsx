import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { AlarmClock, Brain, ChevronRight, ListChecks, Map as MapIcon, MessageSquare, Pencil, X } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { Link, useNavigate, useParams, useSearchParams } from 'react-router'
import { toast } from 'sonner'
import { Mark, Sign } from '@/components/brand'
import { AgentChat } from '@/components/chat'
import { Empty, Info } from '@/components/form'
import { IconButton } from '@/components/icon-button'
import { DeleteAgent } from '@/components/delete-agent'
import { Memory } from '@/components/memory'
import { AgentForm } from '@/components/agent-form'
import { useProfiles } from '@/lib/profiles'
import { TurnControls, TurnLine } from '@/components/turn'
import { NativeSelect, NativeSelectOption } from '@/components/ui/native-select'
import { type Agent, api, type Task, type Turn, type TurnMessage } from '@/lib/api'
import { useTall } from '@/lib/frame'
import { locale, T, t } from '@/lib/i18n'
import { clock, doingText, isOpen, reasonText, span, useNow } from '@/lib/turns'
import { cn } from '@/lib/utils'

// What the window of an agent shows, by its address: the conversation with
// it, unless ?tab= says another.
const tabs = [
  { tab: 'chat', name: 'Conversation', icon: MessageSquare },
  { tab: 'work', name: 'Work', icon: ListChecks },
  { tab: 'memory', name: 'Memory', icon: Brain },
]

// The window of an agent: who it is and how it is now, the conversation with
// it, and a tab away what it plans and did, and what it remembers.
export default function AgentPage() {
  const { slug = '' } = useParams()
  const [search] = useSearchParams()
  const navigate = useNavigate()
  const agents = useQuery({ queryKey: ['agents'], queryFn: () => api<Agent[]>('GET', '/agents') })
  const agent = agents.data?.find((a) => a.slug === slug)
  const [editing, setEditing] = useState(false)
  const at = tabs.find((x) => x.tab === search.get('tab'))?.tab ?? 'chat'
  const tall = useTall()

  if (agents.isSuccess && !agent) return <Empty>{t('There is no agent {slug}.', { slug })}</Empty>
  if (!agent) return null
  const head = (
    <header className="sticky top-0 z-10 flex flex-wrap items-center gap-x-3 gap-y-2 border-b bg-[var(--glass-float)] px-4 py-2.5">
      <Mark name={agent.slug} size={36} />
      {/* On a narrow window the tabs and buttons go to a line of their own. */}
      <div className="grid min-w-40 flex-1 gap-0.5">
        <h1 className="flex min-w-0 items-baseline gap-x-2 text-base leading-tight">
          <span className="truncate">{agent.name}</span>
          <span className="mono truncate text-xs font-normal text-muted-foreground">{agent.slug}</span>
        </h1>
        <TurnLine agent={agent} />
      </div>
      <nav aria-label={t('What to see of it')} className="flex gap-0.5 rounded-full bg-ink-2 p-0.5">
        {tabs.map((x) => (
          <Link
            key={x.tab}
            to={`/agents/${agent.slug}${x.tab === 'chat' ? '' : '?tab=' + x.tab}`}
            replace
            aria-current={x.tab === at ? 'page' : undefined}
            className="flex h-7 items-center gap-1.5 rounded-full px-2.5 text-xs text-muted-foreground hover:text-paper aria-[current]:bg-ink-4 aria-[current]:text-paper"
          >
            <x.icon className="size-3.5" />
            {t(x.name)}
          </Link>
        ))}
      </nav>
      <div className="ml-auto flex">
        <TurnControls agent={agent} />
        <IconButton label={t('Map')} icon={MapIcon} to={`/map?sel=${encodeURIComponent('agent:' + agent.slug)}`} />
        <IconButton label={t('Edit')} icon={Pencil} onClick={() => setEditing(true)} />
        <DeleteAgent agent={agent} onDeleted={() => navigate('/agents')} />
      </div>
      {editing && <AgentForm agent={agent} onClose={() => setEditing(false)} />}
    </header>
  )
  if (at === 'chat')
    return (
      <div className="flex h-dvh flex-col">
        {head}
        <section aria-label={t('Conversation')} className="flex min-h-0 flex-1 flex-col">
          <AgentChat key={agent.slug} slug={agent.slug} />
        </section>
      </div>
    )
  return (
    <div ref={tall}>
      {head}
      <div className="mx-auto w-full max-w-6xl px-4 pt-5 pb-8 sm:px-6">{at === 'memory' ? <Memory agent={agent} /> : <Work agent={agent} />}</div>
    </div>
  )
}

// Work is what an agent is at: where it thinks and works, when it wakes, its
// plan, its tasks, and the journal of its turns, each step as it happened.
function Work({ agent }: { agent: Agent }) {
  const slug = agent.slug
  const turns = useQuery({ queryKey: ['turns', slug], queryFn: () => api<Turn[]>('GET', `/agents/${slug}/turns`) })
  const [chosen, setChosen] = useState<string>()
  const profile = useProfiles().data?.find((p) => p.handle === slug)
  const tasks = useQuery({ queryKey: ['tasks'], queryFn: () => api<Task[]>('GET', '/tasks') })
  const mine = tasks.data?.filter((t) => t.owner === slug && t.status !== 'done') ?? []
  // The open turn, or the last one, unless another was chosen.
  const turn = turns.data?.find((t) => t.id === chosen) ?? turns.data?.[0]
  return (
    <>
      <div className="mb-6 grid gap-1">
        <p className="text-xs text-muted-foreground">
          <Link to="/engines" className="hover:underline">
            {t('Engine: {name}', { name: agent.engine_name ?? t('none, unplugged') })}
          </Link>
          {' · '}
          <Link to="/environments" className="hover:underline">
            {agent.environment_slug
              ? t('Environment: {environment}, in {dir}', { environment: agent.environment_slug, dir: agent.workdir || '~' })
              : t('No environment')}
          </Link>
        </p>
        {profile?.bio && <p className="max-w-[68ch] text-sm text-paper-dim">{profile.bio}</p>}
      </div>
      <Wake agent={agent} />
      <Plan agent={agent} />
      {mine.length > 0 && (
        <section className="mb-8">
          <h2 className="label-caps mb-2 text-muted-foreground">{t('Its tasks')}</h2>
          <ul className="border-t">
            {mine.map((task) => (
              <li key={task.id} className="border-b">
                <Link to="/tasks" className="flex items-center gap-3 py-2 text-sm hover:bg-ink-2">
                  <span className="mono w-10 shrink-0 text-muted-foreground">T-{task.id}</span>
                  <span className="min-w-0 flex-1 truncate">{task.title}</span>
                  <span className={cn('shrink-0 text-xs', task.status === 'todo' ? 'text-muted-foreground' : 'text-ocre')}>
                    {task.status === 'todo' ? t('to do') : task.status === 'doing' ? t('doing') : t('waiting: {what}', { what: task.waiting_for })}
                  </span>
                </Link>
              </li>
            ))}
          </ul>
        </section>
      )}

      <div className="mb-3 flex flex-wrap items-center justify-between gap-2">
        <span className="flex items-center gap-1">
          <h2 className="label-caps text-muted-foreground">{t('What it did, step by step')}</h2>
          <Info title={t('Turns')}>
            <p>
              <T
                text="Each line is a step of the turn, recorded when it happened: what Nexus delivered, what the model answered, each tool and its result. Shows the first 200 steps of each turn. The {rules} are on the agents page."
                nodes={{
                  rules: (
                    <Link to="/agents" className="underline">
                      {t('engine rules')}
                    </Link>
                  ),
                }}
              />
            </p>
          </Info>
        </span>
        {turns.data && turns.data.length > 1 && (
          <NativeSelect aria-label={t('Turn')} value={turn?.id} onChange={(e) => setChosen(e.target.value)}>
            {turns.data.map((one) => (
              <NativeSelectOption key={one.id} value={one.id}>
                {new Date(one.started_at).toLocaleString(locale(), { dateStyle: 'short', timeStyle: 'short' })} · {turnWord(one)}
              </NativeSelectOption>
            ))}
          </NativeSelect>
        )}
      </div>
      {turns.isSuccess && !turn && <Empty>{t('{name} has had no turn yet. A turn starts when an event arrives for it.', { name: agent.name })}</Empty>}
      {turn && <Journal key={turn.id} turn={turn} />}
    </>
  )
}

// Wake says when the agent asked to be called again, and lets a person
// cancel it.
function Wake({ agent }: { agent: Agent }) {
  const client = useQueryClient()
  const cancel = useMutation({
    mutationFn: () => api('DELETE', `/agents/${agent.slug}/wake`),
    onSettled: () => client.invalidateQueries({ queryKey: ['agents'] }),
    onSuccess: () => toast.success(t('{name} will no longer wake up by itself', { name: agent.name })),
  })
  const now = useNow(60_000)
  if (!agent.wake) return null
  const at = new Date(agent.wake.at)
  const today = at.toDateString() === new Date(now).toDateString()
  return (
    <section className="mb-8 flex items-center gap-3 border-y py-2.5">
      <AlarmClock className="size-4 shrink-0 text-ocre" aria-hidden />
      <p className="min-w-0 flex-1 text-sm">
        <span className="font-medium">
          {today
            ? t('Asked to be woken at {time}', { time: clock(agent.wake.at) })
            : t('Asked to be woken {date} at {time}', {
                date: at.toLocaleDateString(locale(), { weekday: 'short', day: '2-digit', month: '2-digit' }),
                time: clock(agent.wake.at),
              })}
        </span>{' '}
        <span className="text-paper-dim [overflow-wrap:anywhere]">{agent.wake.note}</span>
        <span className="block text-xs text-muted-foreground">
          {t('The agent sets this, instead of waiting inside a turn. One at a time, at most a week ahead; at that time it gets an event with this note.')}
        </span>
      </p>
      <IconButton label={t('Cancel')} icon={X} danger onClick={() => cancel.mutate()} disabled={cancel.isPending} />
    </section>
  )
}

// Plan draws the plan the agent keeps: a line from what it did, through what
// it is doing, to what it will do.
function Plan({ agent }: { agent: Agent }) {
  if (agent.plan.length === 0) return null
  const working = isOpen(agent.turn) || agent.jobs.length > 0
  const done = agent.plan.filter((s) => s.status === 'done').length
  return (
    <section className="mb-8">
      <div className="mb-3 flex items-baseline justify-between gap-2">
        <h2 className="label-caps text-muted-foreground">{t("The agent's plan")}</h2>
        <span className="text-xs text-muted-foreground">
          {t('{done} of {total} done', { done, total: agent.plan.length })}
          {agent.plan_at && ` · ${t('changed at {time}', { time: clock(agent.plan_at) })}`}
        </span>
      </div>
      <ol>
        {agent.plan.map((step, i) => {
          const last = i === agent.plan.length - 1
          const doing = step.status === 'doing'
          return (
            <li key={i} className="grid grid-cols-[1.25rem_minmax(0,1fr)] gap-x-3">
              <span className="flex flex-col items-center">
                <span className="flex h-6 items-center">
                  <Sign kind={step.status === 'done' ? 'done' : doing ? (working ? 'reading' : 'waiting') : 'new'} />
                </span>
                {!last && <span className={cn('w-px flex-1', step.status === 'done' ? 'bg-ink-6' : 'bg-ink-4')} />}
              </span>
              <span className={cn('pb-3 text-sm leading-6', !last && 'min-h-9')}>
                <span className={cn(step.status === 'done' && 'text-muted-foreground', doing && 'font-medium text-paper')}>{step.text}</span>
                {doing && (
                  <span className="ml-2 text-xs text-ocre">
                    {step.since
                      ? t(working ? 'doing since {time}' : 'stopped here since {time}', { time: clock(step.since) })
                      : t(working ? 'doing' : 'stopped here')}
                  </span>
                )}
                {step.status === 'done' && step.since && <span className="ml-2 text-xs text-muted-foreground">{clock(step.since)}</span>}
              </span>
            </li>
          )
        })}
      </ol>
      <p className="mt-1 text-xs text-muted-foreground">
        {t('The agent itself writes and updates this plan (up to 30 steps). The times are when Nexus saw each change.')}
      </p>
    </section>
  )
}

function turnWord(turn: Turn) {
  return { running: t('working'), waiting: t('waiting for the provider'), done: t('finished'), failed: t('failed'), stopped: t('stopped') }[turn.status]
}

type JournalData = { turn: Turn; messages: TurnMessage[]; more: boolean }

// Journal shows a turn's steps, and follows it while it goes.
function Journal({ turn }: { turn: Turn }) {
  const journal = useQuery({
    queryKey: ['turn', turn.id],
    queryFn: () => api<JournalData>('GET', `/turns/${turn.id}/messages`),
  })
  const end = useRef<HTMLDivElement>(null)
  const count = journal.data?.messages.length ?? 0
  const live = isOpen(journal.data?.turn ?? turn)
  // While it goes, keep the last step in sight, if the reader is at the end.
  useEffect(() => {
    const el = end.current
    if (!live || !el) return
    if (el.getBoundingClientRect().top < window.innerHeight + 240) el.scrollIntoView({ block: 'end' })
  }, [count, live])

  const current = journal.data?.turn ?? turn
  const results = new Map<string, TurnMessage>()
  for (const m of journal.data?.messages ?? []) {
    if (m.message.role === 'tool' && m.message.tool_call_id) results.set(m.message.tool_call_id, m)
  }
  return (
    <div className="border-t">
      {journal.data?.more && <p className="border-b py-2 text-xs text-muted-foreground">{t('Long turn: here are the first 200 steps.')}</p>}
      {journal.data?.messages.map((m) => <Step key={m.at} step={m} results={results} />)}
      {current.status !== 'running' && current.status !== 'done' && (
        <p className="border-b py-3 text-sm">
          <span className={current.status === 'waiting' ? 'text-ocre' : 'text-tijolo'}>{turnWord(current)}</span>
          {current.reason && <span className="text-muted-foreground"> · {reasonText(current.reason)}</span>}
          {current.retry_at && <span className="text-muted-foreground"> · {t('tries again at {time}', { time: clock(current.retry_at) })}</span>}
        </p>
      )}
      <div ref={end} />
    </div>
  )
}

function text(content: TurnMessage['message']['content']) {
  if (typeof content === 'string') return content
  if (content == null) return ''
  return JSON.stringify(content)
}

function pretty(json: string) {
  try {
    return JSON.stringify(JSON.parse(json), null, 2)
  } catch {
    return json
  }
}

// Step is one message of the journal, in words: what arrived, what the model
// said, each tool it called with its result.
function Step({ step, results }: { step: TurnMessage; results: Map<string, TurnMessage> }) {
  const m = step.message
  if (m.role === 'tool') return null // shown with its call
  const fromNexus = m.role === 'user'
  const said = text(m.content)
  return (
    <div className="grid gap-2 border-b py-3 text-sm sm:grid-cols-[4.5rem_minmax(0,1fr)]">
      <div className="mono text-muted-foreground">
        {clock(step.created_at)}
        {step.took_ms != null && <span className="block">{span(step.took_ms)}</span>}
      </div>
      <div className="grid min-w-0 gap-2">
        {fromNexus ? (
          <Fold label={t('Nexus delivered')} body={said} open />
        ) : (
          <>
            {said && said !== '(end of turn)' && (
              <Fold label={m.tool_calls?.length ? t('Said while working') : t('Wrote at the end (not a message: it reaches no one)')} body={said} open />
            )}
            {m.tool_calls?.map((call) => {
              const result = results.get(call.id)
              const line = doingText(briefOf(call))
              return (
                <Fold
                  key={call.id}
                  label={line}
                  strong
                  note={result ? (result.took_ms != null ? span(result.took_ms) : undefined) : t('running…')}
                  body={`${pretty(call.function.arguments)}${result ? '\n\n→ ' + text(result.message.content) : ''}`}
                />
              )
            })}
            {!m.tool_calls?.length && <p className="text-muted-foreground">{t('End of turn.')}</p>}
            {step.tokens_in != null && step.tokens_in > 0 && (
              <p className="text-xs text-muted-foreground">
                {step.tokens_cached
                  ? t('{in} tokens read ({cached} from the cache), {out} written', {
                      in: step.tokens_in.toLocaleString(locale()),
                      cached: step.tokens_cached.toLocaleString(locale()),
                      out: (step.tokens_out ?? 0).toLocaleString(locale()),
                    })
                  : t('{in} tokens read, {out} written', {
                      in: step.tokens_in.toLocaleString(locale()),
                      out: (step.tokens_out ?? 0).toLocaleString(locale()),
                    })}
              </p>
            )}
          </>
        )}
      </div>
    </div>
  )
}

// briefOf is a call as the server's "doing" says it: the tool and its main
// arguments, in the same order.
function briefOf(call: { function: { name: string; arguments: string } }) {
  let args: Record<string, unknown> = {}
  try {
    args = JSON.parse(call.function.arguments)
  } catch {
    // as it came
  }
  const parts = [call.function.name]
  for (const name of ['connection', 'method', 'command', 'path', 'url', 'file', 'prefix', 'event_type', 'event_id']) {
    const v = args[name]
    if (typeof v === 'string' && v) parts.push(v)
  }
  return parts.join(' ').replace(/\s+/g, ' ')
}

// Fold shows a line, and under it a longer text that opens.
function Fold(props: { label: string; body: string; note?: string; open?: boolean; strong?: boolean }) {
  const long = props.body.length > 320 || props.body.split('\n').length > 6
  const [open, setOpen] = useState(!!props.open && !long)
  return (
    <div className="min-w-0">
      <button
        type="button"
        className="flex max-w-full items-center gap-1.5 text-left"
        aria-expanded={open}
        onClick={() => setOpen(!open)}
      >
        <ChevronRight className={cn('size-3.5 shrink-0 text-muted-foreground transition-transform duration-150', open && 'rotate-90')} />
        <span className={cn('truncate', props.strong ? 'text-paper' : 'text-muted-foreground')}>{props.label}</span>
        {props.note && <span className="mono shrink-0 text-muted-foreground">{props.note}</span>}
      </button>
      {open ? (
        <pre className="mt-1.5 ml-5 max-h-96 overflow-auto rounded-xl bg-ink-0/60 p-3 text-xs break-words whitespace-pre-wrap text-paper-dim">
          {props.body}
        </pre>
      ) : (
        !props.strong && <p className="mt-0.5 ml-5 line-clamp-2 break-words text-paper-dim">{props.body}</p>
      )}
    </div>
  )
}

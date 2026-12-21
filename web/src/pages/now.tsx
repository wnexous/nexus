import { useQuery } from '@tanstack/react-query'
import { Link } from 'react-router'
import { Mark } from '@/components/brand'
import { TurnControls, TurnLine } from '@/components/turn'
import { type Agent, api, type Event, type Task } from '@/lib/api'
import { preview } from '@/lib/attachments'
import { locale, T, t, tn } from '@/lib/i18n'
import { isOpen, turnState, useNow } from '@/lib/turns'

// Now is what every agent is at, those at work first, and the latest notices
// of Nexus. It is the one window with all the agents: turning one on and off
// is in its own window, and in the settings.
export default function Now() {
  const agents = useQuery({ queryKey: ['agents'], queryFn: () => api<Agent[]>('GET', '/agents') })
  const tasks = useQuery({ queryKey: ['tasks'], queryFn: () => api<Task[]>('GET', '/tasks') })
  const notices = useQuery({
    queryKey: ['notices'],
    queryFn: () => api<Event[]>('GET', '/events?type=nexus.*'),
    refetchInterval: 30_000,
  })
  const now = useNow(30_000)
  const all = agents.data ?? []
  const atWork = (a: Agent) => isOpen(a.turn) || a.jobs.length > 0 || turnState(a, now).needsYou
  const groups = [
    { name: t('At work'), agents: all.filter((a) => a.enabled && atWork(a)) },
    { name: t('Free'), agents: all.filter((a) => a.enabled && !atWork(a)) },
    { name: t('Switched off'), agents: all.filter((a) => !a.enabled) },
  ].filter((g) => g.agents.length > 0)
  const open = (a: Agent) => (tasks.data ?? []).filter((task) => task.owner === a.slug && task.status !== 'done').length
  return (
    <div className="grid gap-8">
      <h1 className="sr-only">{t('Now')}</h1>
      {groups.map((g) => (
        <section key={g.name}>
          <h2 className="label-caps mb-2 text-muted-foreground">{g.name}</h2>
          <ul className="glass-list">
            {g.agents.map((a) => (
              <AgentRow key={a.slug} agent={a} tasks={open(a)} />
            ))}
          </ul>
        </section>
      ))}
      {agents.isSuccess && all.length === 0 && (
        <p className="text-sm text-muted-foreground">
          <T
            text="No agents yet. Create the first one in {agents}."
            nodes={{
              agents: (
                <Link to="/agents" className="underline">
                  {t('Agents')}
                </Link>
              ),
            }}
          />
        </p>
      )}

      <section>
        <h2 className="label-caps mb-2 text-muted-foreground">{t('Latest notices from Nexus')}</h2>
        <div className="glass-list">
          {notices.data?.slice(0, 10).map((e) => (
            <p key={e.id} className="flex gap-3 border-b py-2 text-sm">
              <span className="mono shrink-0 text-muted-foreground">
                {new Date(e.created_at).toLocaleString(locale(), { day: '2-digit', month: '2-digit', hour: '2-digit', minute: '2-digit' })}
              </span>
              <span className="min-w-0 [overflow-wrap:anywhere] text-paper-dim">{preview(e.context)}</span>
            </p>
          ))}
          {notices.isSuccess && notices.data.length === 0 && (
            <p className="border-b py-3 text-sm text-muted-foreground">
              {t('No notices yet. Nexus posts here when an agent asks for approval, waits for the provider, fails or stops by itself.')}
            </p>
          )}
        </div>
      </section>
    </div>
  )
}

// AgentRow is an agent in a line: how it is, and the step of its plan it is
// on. It opens its window.
function AgentRow({ agent: a, tasks }: { agent: Agent; tasks: number }) {
  const step = a.plan.find((s) => s.status === 'doing')
  const done = a.plan.filter((s) => s.status === 'done').length
  return (
    <li className="flex items-center gap-3 py-2.5">
      <Link to={`/agents/${a.slug}`} className="group flex min-w-0 flex-1 items-center gap-3">
        <Mark name={a.slug} size={32} className={a.enabled ? undefined : 'opacity-40'} />
        <span className="grid min-w-0 flex-1 gap-0.5">
          <span className="truncate text-sm font-medium group-hover:underline">{a.name}</span>
          <TurnLine agent={a} />
          {step && (
            <span className="truncate text-xs text-paper-dim">
              {t('plan: {step} ({n} of {total})', { step: step.text, n: done + 1, total: a.plan.length })}
            </span>
          )}
        </span>
        {tasks > 0 && <span className="shrink-0 text-xs text-muted-foreground">{tn(tasks, '1 task', '{n} tasks')}</span>}
      </Link>
      <TurnControls agent={a} />
    </li>
  )
}

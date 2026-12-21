import { useQuery } from '@tanstack/react-query'
import { Link } from 'react-router'
import { Mark } from '@/components/brand'
import { PageTitle } from '@/components/form'
import { TurnLine } from '@/components/turn'
import { type Agent, api, type Event, type Task } from '@/lib/api'
import { locale, T, t, tn } from '@/lib/i18n'
import { preview } from '@/lib/attachments'

// Agora: what each agent is at right now, and the latest notices of Nexus.
// It lives in a window of the desk.
export default function Now() {
  const agents = useQuery({ queryKey: ['agents'], queryFn: () => api<Agent[]>('GET', '/agents') })
  const tasks = useQuery({ queryKey: ['tasks'], queryFn: () => api<Task[]>('GET', '/tasks') })
  const notices = useQuery({
    queryKey: ['notices'],
    queryFn: () => api<Event[]>('GET', '/events?type=nexus.*'),
    refetchInterval: 30_000,
  })
  return (
    <>
      <PageTitle title={t('Now')} />

      <section className="mb-10">
        <div className="glass-list">
          {agents.data?.map((a) => {
            const step = a.plan.find((s) => s.status === 'doing')
            const done = a.plan.filter((s) => s.status === 'done').length
            const open = (tasks.data ?? []).filter((t) => t.owner === a.slug && t.status !== 'done').length
            return (
              <Link key={a.slug} to={`/agents/${a.slug}`} className="flex items-center gap-3 border-b py-2.5 hover:bg-ink-2">
                <Mark name={a.slug} size={28} />
                <span className="grid min-w-0 flex-1 gap-0.5">
                  <span className="text-sm font-medium">{a.name}</span>
                  <TurnLine agent={a} />
                  {step && (
                    <span className="truncate text-xs text-paper-dim">
                      {t('plan: {step} ({n} of {total})', { step: step.text, n: done + 1, total: a.plan.length })}
                    </span>
                  )}
                </span>
                {open > 0 && <span className="shrink-0 text-xs text-muted-foreground">{tn(open, '1 task', '{n} tasks')}</span>}
              </Link>
            )
          })}
          {agents.isSuccess && agents.data.length === 0 && (
            <p className="border-b py-3 text-sm text-muted-foreground">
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
        </div>
      </section>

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
    </>
  )
}

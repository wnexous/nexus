import { useQuery } from '@tanstack/react-query'
import { Link, useParams } from 'react-router'
import { Mark } from '@/components/brand'
import { Empty, WindowHead } from '@/components/form'
import { type Agent, api, type Environment, type Usage } from '@/lib/api'
import { megabytes } from '@/lib/browser-memory'
import { locale, t, tn } from '@/lib/i18n'
import { span } from '@/lib/turns'
import { EnvironmentControls } from './index'
import { kinds } from './kinds'
import { Meter, of, useUsage } from './usage'

// EnvironmentWindow is one environment: what its machine uses, live, and who
// works there.
export function EnvironmentWindow() {
  const { slug = '' } = useParams()
  // Its name and address change in the canvas around this window.
  const environments = useQuery({ queryKey: ['environments'], queryFn: () => api<Environment[]>('GET', '/environments'), refetchInterval: 20_000 })
  const environment = environments.data?.find((e) => e.slug === slug)
  if (environments.isSuccess && !environment) return <Empty>{t('There is no environment {slug}.', { slug })}</Empty>
  return environment ? <Machine environment={environment} /> : null
}

function Machine({ environment }: { environment: Environment }) {
  const agents = useQuery({ queryKey: ['agents'], queryFn: () => api<Agent[]>('GET', '/agents') })
  const usage = useUsage(environment, 6_000)
  const now = usage.data?.now
  const kind = kinds[environment.kind]
  return (
    <div className="grid gap-4 [&>:first-child]:mb-0">
      <WindowHead title={environment.name} left={<span className="mono break-all text-muted-foreground">{kind?.summary(environment)}</span>}>
        <EnvironmentControls environment={environment} edits={false} />
      </WindowHead>

      {!environment.enabled ? (
        <Empty>{t('Off: no agent works in it. The switch above turns it on.')}</Empty>
      ) : usage.error ? (
        <p className="glass px-5 py-4 text-sm break-words text-destructive">{t("Didn't answer: {error}", { error: usage.error.message })}</p>
      ) : !now ? (
        <p className="py-6 text-sm text-muted-foreground">{t('Asking the machine…')}</p>
      ) : (
        <>
          <div className="grid gap-4 sm:grid-cols-2">
            <section className="glass grid content-start gap-3 p-4">
              <Meter label={t('Processor')} part={now.cpu / 100} detail={t('{n} cores', { n: now.cpus })} />
              <Line points={usage.data!.history.map((h) => [h.at, h.cpu / 100])} label={t('Processor')} />
            </section>
            <section className="glass grid content-start gap-3 p-4">
              <Meter label={t('Memory')} part={now.memory / now.memory_of} detail={of(now.memory, now.memory_of)} />
              <Line points={usage.data!.history.map((h) => [h.at, h.memory / now.memory_of])} label={t('Memory')} />
            </section>
          </div>
          <section className="glass grid gap-3 p-4">
            {now.disks.map((d) => (
              <Meter key={d.mount} label={t('Disk {mount}', { mount: d.mount })} part={d.used / d.of} detail={of(d.used, d.of)} />
            ))}
            {now.swap_of > 0 && <Meter label={t('Swap')} part={now.swap / now.swap_of} detail={of(now.swap, now.swap_of)} />}
          </section>
          <div className="grid gap-4 sm:grid-cols-2">
            <section className="glass p-4">
              <h2 className="label-caps mb-2 text-muted-foreground">{t('What takes the most memory')}</h2>
              <ul className="text-sm">
                {now.processes.map((p) => (
                  <li key={p.name} className="flex items-baseline justify-between gap-3 border-b py-1.5 last:border-b-0">
                    <span className="min-w-0 truncate">
                      {p.name} {p.count > 1 && <span className="text-xs text-muted-foreground">×{p.count}</span>}
                    </span>
                    <span className="shrink-0 text-muted-foreground tabular-nums">{megabytes(p.memory)}</span>
                  </li>
                ))}
                {now.processes.length === 0 && <li className="text-muted-foreground">{t("This machine doesn't tell.")}</li>}
              </ul>
            </section>
            <Facts now={now} />
          </div>
        </>
      )}

      <section>
        <h2 className="label-caps mb-2 text-muted-foreground">{t('Who works here')}</h2>
        {environment.homes.length === 0 ? (
          <p className="text-sm text-muted-foreground">{t('No agent yet.')}</p>
        ) : (
          <ul className="glass-list">
            {environment.homes.map((h) => (
              <li key={h.agent}>
                <Link to={'/agents/' + h.agent} className="flex items-center gap-3 py-2.5 text-sm">
                  <Mark name={h.agent} size={24} />
                  <span className="shrink-0">{agents.data?.find((a) => a.slug === h.agent)?.name ?? h.agent}</span>
                  <span className="mono min-w-0 flex-1 truncate text-right text-muted-foreground" title={h.dir}>
                    {h.dir || '~'}
                  </span>
                </Link>
              </li>
            ))}
          </ul>
        )}
      </section>
      {kind && <kind.Info environment={environment} />}
    </div>
  )
}

function Facts({ now }: { now: Usage['now'] }) {
  const facts: [string, string][] = [
    [t('Machine'), now.host],
    [t('System'), now.system || '-'],
    ['Kernel', now.kernel],
    [t('On for'), now.uptime >= 86_400 ? tn(Math.floor(now.uptime / 86_400), '1 day', '{n} days') : span(now.uptime * 1000)],
    [t('Load in 1, 5 and 15 min'), now.load.map((n) => n.toLocaleString(locale(), { maximumFractionDigits: 2 })).join(' · ')],
  ]
  return (
    <section className="glass p-4">
      <h2 className="label-caps mb-2 text-muted-foreground">{t('The machine')}</h2>
      <dl className="text-sm">
        {facts.map(([name, value]) => (
          <div key={name} className="flex items-baseline justify-between gap-4 border-b py-1.5 last:border-b-0">
            <dt className="shrink-0 text-muted-foreground">{name}</dt>
            <dd className="min-w-0 truncate" title={value}>
              {value}
            </dd>
          </div>
        ))}
      </dl>
    </section>
  )
}

// Line is a part of a whole over the last readings, from 0 to 100%, broken
// where nobody was looking.
function Line({ points, label }: { points: [number, number][]; label: string }) {
  if (points.length < 2) return <div className="h-14" />
  const from = points[0][0]
  const long = Math.max(1, points[points.length - 1][0] - from)
  const d = points
    .map(([at, part], i) => `${i === 0 || at - points[i - 1][0] > 60 ? 'M' : 'L'}${(((at - from) / long) * 100).toFixed(2)},${(39 - part * 38).toFixed(2)}`)
    .join('')
  return (
    <svg viewBox="0 0 100 40" preserveAspectRatio="none" className="h-14 w-full" role="img" aria-label={label}>
      <line x1={0} x2={100} y1={39.5} y2={39.5} className="stroke-ink-4" vectorEffect="non-scaling-stroke" />
      <path d={d} className="fill-none stroke-paper" strokeWidth={1.5} strokeLinejoin="round" vectorEffect="non-scaling-stroke" />
    </svg>
  )
}

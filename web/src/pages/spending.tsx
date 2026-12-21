import { useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { Link } from 'react-router'
import { Mark } from '@/components/brand'
import { Empty, SectionTitle, WindowHead } from '@/components/form'
import { type Agent, api, type Provider, type ProviderKind, type Spent } from '@/lib/api'
import { locale, t, tn } from '@/lib/i18n'
import { useNow } from '@/lib/turns'
import { cn } from '@/lib/utils'
import { Meter } from '@/pages/environments/usage'

type Line = Spent['agents'][number]
type Limit = Spent['limits'][number]

const short = (n: number) => new Intl.NumberFormat(locale(), { notation: 'compact', maximumFractionDigits: 1 }).format(n)
// What is new to the model: what it read outside the cache, and what it wrote.
const fresh = (lines: Line[]) => lines.reduce((sum, l) => sum + Math.max(0, l.read - l.cached) + l.written, 0)
const total = (lines: Line[], of: 'turns' | 'calls' | 'cached') => lines.reduce((sum, l) => sum + l[of], 0)

// Spending is what was spent of the models: how each subscription's limits
// are, and how much each agent used, today or in the last days.
export default function Spending() {
  const [days, setDays] = useState(1)
  const spent = useQuery({
    queryKey: ['spent', days],
    queryFn: () => api<Spent>('GET', `/usage?days=${days}`),
    refetchInterval: 60_000,
    placeholderData: (last) => last,
  })
  const agents = useQuery({ queryKey: ['agents'], queryFn: () => api<Agent[]>('GET', '/agents') })
  const providers = useQuery({ queryKey: ['providers'], queryFn: () => api<Provider[]>('GET', '/providers') })
  const kinds = useQuery({ queryKey: ['provider-kinds'], queryFn: () => api<ProviderKind[]>('GET', '/provider-kinds') })
  const lines = spent.data?.agents ?? []
  const plans = (providers.data ?? []).flatMap((p) => {
    const kind = kinds.data?.find((k) => k.kind === p.kind)
    return p.connected && kind?.auth === 'subscription' ? [{ provider: p, kind }] : []
  })
  const each = [...new Set(lines.map((l) => l.agent))]
    .map((slug) => ({ slug, lines: lines.filter((l) => l.agent === slug) }))
    .sort((a, b) => fresh(b.lines) - fresh(a.lines))
  const most = Math.max(1, ...each.map((a) => fresh(a.lines)))
  const periods = [
    [1, t('Today')],
    [7, t('7 days')],
    [30, t('30 days')],
  ] as const
  return (
    <div>
      <WindowHead
        title={t('Spending')}
        info={
          <>
            <p>{t('The numbers are tokens that were new to the model: what it read outside the cache and what it wrote. What came from the cache is apart, since it costs a tenth or less.')}</p>
            <p>{t("The limits are the ones each subscription tells during the agents' turns; Nexus spends nothing to ask. They may come without the part used: then it only says whether there is room, and when the limit starts over. A subscription may be used outside Nexus too, and that counts in its limit but not in the tokens here.")}</p>
            <p>{t("A Google AI plan never tells: Google allows its limits to be seen only in its own app. A ChatGPT plan's aren't read yet.")}</p>
          </>
        }
        left={
          <div className="flex gap-1 rounded-full bg-ink-2 p-1" role="tablist" aria-label={t('Period')}>
            {periods.map(([n, name]) => (
              <button
                key={n}
                type="button"
                role="tab"
                aria-selected={days === n}
                onClick={() => setDays(n)}
                className={cn('h-7 rounded-full px-3 text-[13px] font-medium', days === n ? 'bg-paper text-ink-0' : 'text-paper-dim hover:text-paper')}
              >
                {name}
              </button>
            ))}
          </div>
        }
      />
      <div className="grid gap-8">
        {plans.length > 0 && (
          <section>
            <SectionTitle title={t('Plans')} />
            <div className="grid gap-3 [grid-template-columns:repeat(auto-fill,minmax(min(100%,20rem),1fr))]">
              {plans.map(({ provider, kind }) => (
                <article key={provider.slug} className="glass flex min-w-0 flex-col gap-3 rounded-3xl p-4">
                  <div className="flex min-w-0 items-baseline justify-between gap-3">
                    <span className="truncate font-medium">{provider.name}</span>
                    <span className="shrink-0 text-xs text-muted-foreground">{kind.name}</span>
                  </div>
                  <Limits limits={(spent.data?.limits ?? []).filter((l) => l.provider_slug === provider.slug)} />
                  <Facts lines={lines.filter((l) => l.provider === provider.slug)} />
                </article>
              ))}
            </div>
          </section>
        )}
        <section>
          <SectionTitle title={t('Agents')} />
          {each.length > 0 ? (
            <ul className="glass-list">
              {each.map(({ slug, lines }) => {
                const agent = agents.data?.find((a) => a.slug === slug)
                const part = fresh(lines)
                return (
                  <li key={slug} className="py-2.5">
                    <Link to={`/agents/${slug}`} className="group flex min-w-0 items-center gap-3">
                      <Mark name={slug} size={32} />
                      <span className="grid min-w-0 flex-1 gap-1">
                        <span className="flex items-baseline justify-between gap-3 text-sm">
                          <span className="truncate font-medium group-hover:underline">{agent?.name ?? slug}</span>
                          <span className="shrink-0 font-medium tabular-nums">{short(part)}</span>
                        </span>
                        <span className="h-1 overflow-hidden rounded-full bg-ink-3" aria-hidden>
                          <span className="block h-full rounded-full bg-paper-dim" style={{ width: `${(part / most) * 100}%` }} />
                        </span>
                        <Facts lines={lines} models />
                      </span>
                    </Link>
                  </li>
                )
              })}
            </ul>
          ) : (
            spent.isSuccess && <Empty>{t('No agent called a model in this period.')}</Empty>
          )}
        </section>
      </div>
    </div>
  )
}

// Facts is what some lines add up to, in words: with models, on which models
// it was spent; without, how much.
function Facts({ lines, models }: { lines: Line[]; models?: boolean }) {
  if (lines.length === 0) return <p className="mt-auto text-xs text-muted-foreground">{t('Not used by agents in this period.')}</p>
  const facts = [
    !models && t('{n} tokens', { n: short(fresh(lines)) }),
    tn(total(lines, 'turns'), '1 turn', '{n} turns'),
    tn(total(lines, 'calls'), '1 call', '{n} calls'),
    t('{n} from the cache', { n: short(total(lines, 'cached')) }),
    models && [...new Set(lines.map((l) => l.model))].join(', '),
  ]
  return <span className="mt-auto text-xs [overflow-wrap:anywhere] text-muted-foreground">{facts.filter(Boolean).join(' · ')}</span>
}

const order = ['five_hour', 'seven_day']
function nameOf(limit: string) {
  switch (limit) {
    case 'five_hour':
      return t('5 hours')
    case 'seven_day':
      return t('Week')
  }
  const model = limit.replace(/^(seven_day_|model:)/, '')
  return t('Week, {model}', { model: model.charAt(0).toUpperCase() + model.slice(1) })
}

// Limits are what a subscription said of its limits: a bar where it told the
// part used, or only whether there is room. One that started over since then
// says so, since what was told is of before.
function Limits({ limits }: { limits: Limit[] }) {
  const now = useNow(60_000)
  if (limits.length === 0) return <p className="text-sm text-muted-foreground">{t("It hasn't told its limits.")}</p>
  const rank = (l: Limit) => (order.indexOf(l.name) + order.length + 1) % (order.length + 1)
  const when = (at: string) => {
    const date = new Date(at)
    const today = date.toDateString() === new Date(now).toDateString()
    return date.toLocaleString(locale(), today ? { hour: '2-digit', minute: '2-digit' } : { weekday: 'short', hour: '2-digit', minute: '2-digit' })
  }
  return (
    <div className="grid gap-3">
      {[...limits]
        .sort((a, b) => rank(a) - rank(b) || a.name.localeCompare(b.name))
        .map((l) => {
          const over = l.resets_at !== null && Date.parse(l.resets_at) <= now
          const detail = l.resets_at ? (over ? t('started over {when}', { when: when(l.resets_at) }) : t('starts over {when}', { when: when(l.resets_at) })) : ''
          if (l.used !== null && !over) return <Meter key={l.name} label={nameOf(l.name)} part={l.used} detail={detail} />
          const said = over
            ? t('no news yet')
            : l.status === 'rejected'
              ? t('Limit reached')
              : l.status === 'allowed_warning'
                ? t('Near the limit')
                : t('Within the limit')
          return (
            <div key={l.name} className="flex items-baseline justify-between gap-3 text-sm">
              <span className="truncate text-muted-foreground">{nameOf(l.name)}</span>
              <span className="flex shrink-0 items-baseline gap-2">
                <span className="text-xs text-muted-foreground tabular-nums">{detail}</span>
                <span className={cn('font-medium', !over && l.status === 'rejected' && 'text-tijolo')}>{said}</span>
              </span>
            </div>
          )
        })}
    </div>
  )
}

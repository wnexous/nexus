import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { LogIn, LogOut } from 'lucide-react'
import { useState } from 'react'
import { Link } from 'react-router'
import { Mark } from '@/components/brand'
import { ask } from '@/components/confirm'
import { Empty, SectionTitle, WindowHead } from '@/components/form'
import { IconButton } from '@/components/icon-button'
import { SignInModal } from '@/components/sign-in'
import { Button } from '@/components/ui/button'
import { type Agent, api, type Provider, type ProviderKind, type Spent } from '@/lib/api'
import { locale, t, tn } from '@/lib/i18n'
import { useNow } from '@/lib/turns'
import { cn } from '@/lib/utils'
import { bars, level, tones } from '@/pages/environments/usage'

type Line = Spent['agents'][number]
type Limit = Spent['limits'][number]

const short = (n: number) => new Intl.NumberFormat(locale(), { notation: 'compact', maximumFractionDigits: 1 }).format(n)
// What is new to the model: what it read outside the cache, and what it wrote.
const fresh = (lines: Line[]) => lines.reduce((sum, l) => sum + Math.max(0, l.read - l.cached) + l.written, 0)
const total = (lines: Line[], of: 'turns' | 'calls' | 'cached') => lines.reduce((sum, l) => sum + l[of], 0)

// Spending is how much of each subscription is used, as its owner shows it,
// and then what each agent used, today or in the last days.
export default function Spending() {
  const client = useQueryClient()
  const [days, setDays] = useState(1)
  const [signing, setSigning] = useState<{ provider: Provider; account: string }>()
  const spent = useQuery({
    queryKey: ['spent', days],
    queryFn: () => api<Spent>('GET', `/usage?days=${days}`),
    // While a subscription is being asked, its answer is seconds away.
    refetchInterval: (q) => (q.state.data?.plans.some((p) => p.asking) ? 1500 : 60_000),
    placeholderData: (last) => last,
  })
  const agents = useQuery({ queryKey: ['agents'], queryFn: () => api<Agent[]>('GET', '/agents') })
  const providers = useQuery({ queryKey: ['providers'], queryFn: () => api<Provider[]>('GET', '/providers') })
  const kinds = useQuery({ queryKey: ['provider-kinds'], queryFn: () => api<ProviderKind[]>('GET', '/provider-kinds') })
  const again = () => client.invalidateQueries({ queryKey: ['spent'] })
  const signOut = useMutation({ mutationFn: (slug: string) => api('DELETE', `/providers/${slug}/login`), onSuccess: again })
  const lines = spent.data?.agents ?? []
  const plans = (providers.data ?? []).flatMap((p) => {
    const kind = kinds.data?.find((k) => k.kind === p.kind)
    return p.connected && kind?.auth === 'subscription' ? [{ provider: p, kind, plan: spent.data?.plans.find((x) => x.provider_slug === p.slug) }] : []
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
            <p>{t("How much of each subscription is used is what its owner says, the same as in Claude's or ChatGPT's own screens, with what was used outside Nexus too. Nexus asks while this window is open, every 5 minutes at most, and it spends nothing.")}</p>
            <p>{t("For a Claude subscription, a person signs in to the account once: the token that the agents run on isn't allowed to see it. The sign-in stays in the motor and only serves to show this.")}</p>
            <p>{t('Google shows the limits of its plan only in its own app.')}</p>
            <p>{t('For the agents, the numbers are tokens that were new to the model: what it read outside the cache and what it wrote. What came from the cache is apart, since it costs a tenth or less.')}</p>
          </>
        }
      />
      <div className="grid gap-8">
        {plans.length > 0 && spent.data && (
          <section>
            <SectionTitle title={t('Plans')} />
            <div className="grid gap-3 [grid-template-columns:repeat(auto-fill,minmax(min(100%,22rem),1fr))]">
              {plans.map(({ provider, kind, plan }) => (
                <article key={provider.slug} className="glass flex min-w-0 flex-col gap-4 rounded-3xl p-5">
                  <div className="flex min-h-7 min-w-0 items-center justify-between gap-3">
                    <span className="grid min-w-0">
                      <span className="truncate font-medium">{provider.name}</span>
                      {plan?.account && <span className="truncate text-xs text-muted-foreground">{plan.account}</span>}
                    </span>
                    {/* Only of an account that serves for this alone: the agents don't stop. */}
                    {plan?.signed_in && !kind.sign_in && (
                      <IconButton
                        label={t('Disconnect the account')}
                        icon={LogOut}
                        disabled={signOut.isPending}
                        onClick={() =>
                          ask(t('Disconnect the account of {name}? The agents go on working; only how much is used stops showing.', { name: provider.name })).then((yes) => yes && signOut.mutate(provider.slug))
                        }
                      />
                    )}
                  </div>
                  <Limits limits={spent.data.limits.filter((l) => l.provider_slug === provider.slug)} />
                  {!plan ? (
                    <p className="text-sm text-muted-foreground">{t('{account} shows it only in its own app.', { account: kind.sign_in_with })}</p>
                  ) : plan.error ? (
                    <p className="text-xs break-words text-destructive">{t("Couldn't ask how much is used: {error}", { error: plan.error })}</p>
                  ) : plan.asking && !plan.signed_in ? (
                    <p className="text-xs text-muted-foreground">{t('Asking...')}</p>
                  ) : null}
                  {plan && !plan.asking && (!plan.signed_in || plan.error) && !kind.sign_in && (
                    <div className="mt-auto grid gap-3">
                      {!plan.error && <p className="text-sm text-muted-foreground">{t('To see how much of the session and of the week is used, connect the account once.')}</p>}
                      <Button className="justify-self-start" onClick={() => setSigning({ provider, account: kind.sign_in_with })}>
                        <LogIn /> {t('Connect to {account}', { account: kind.sign_in_with })}
                      </Button>
                    </div>
                  )}
                </article>
              ))}
            </div>
          </section>
        )}
        <section>
          <SectionTitle title={t('Tokens by agent')}>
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
          </SectionTitle>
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
                        <Facts lines={lines} />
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
      {signing && (
        <SignInModal
          provider={signing.provider}
          account={signing.account}
          onClose={() => {
            setSigning(undefined)
            again()
          }}
        />
      )}
    </div>
  )
}

// Facts is what some lines add up to, in words.
function Facts({ lines }: { lines: Line[] }) {
  const facts = [
    tn(total(lines, 'turns'), '1 turn', '{n} turns'),
    tn(total(lines, 'calls'), '1 call', '{n} calls'),
    t('{n} from the cache', { n: short(total(lines, 'cached')) }),
    [...new Set(lines.map((l) => l.model))].join(', '),
  ]
  return <span className="text-xs [overflow-wrap:anywhere] text-muted-foreground">{facts.join(' · ')}</span>
}

// nameOf is a limit's name, in the words of the subscriptions' own screens:
// five_hour, seven_day, a week of one model (seven_day_opus, model:<name>),
// or a window of another length (minutes:<n>), of one model too.
const order = ['five_hour', 'seven_day']
function nameOf(limit: string) {
  if (limit === 'five_hour') return t('Current session')
  if (limit === 'seven_day') return t('Week, all models')
  const [, minutes, of] = limit.match(/^minutes:(\d+)(?::(.*))?$/) ?? []
  if (minutes) return [t('{n} hours', { n: Math.round(Number(minutes) / 60) }), of].filter(Boolean).join(', ')
  const [, window, its] = limit.match(/^(five_hour|seven_day):(.*)$/) ?? []
  if (window === 'five_hour') return t('Session, {model}', { model: its })
  const model = its ?? limit.replace(/^(seven_day_|model:)/, '')
  return t('Week, {model}', { model: model.charAt(0).toUpperCase() + model.slice(1) })
}

// Limits are how much of a subscription is used: a bar for each limit, and
// when it starts over. Where the part used wasn't told, only whether there is
// room. One that started over since then is empty again.
function Limits({ limits }: { limits: Limit[] }) {
  const now = useNow(60_000)
  if (limits.length === 0) return null
  const rank = (l: Limit) => (order.indexOf(l.name) + order.length + 1) % (order.length + 1)
  const when = (at: string) => {
    const minutes = Math.max(1, Math.round((Date.parse(at) - now) / 60_000))
    if (minutes < 60) return t('starts over in {m} min', { m: minutes })
    if (minutes < 24 * 60) return t('starts over in {h} h {m} min', { h: Math.floor(minutes / 60), m: minutes % 60 })
    return t('starts over {when}', { when: new Date(at).toLocaleString(locale(), { weekday: 'short', day: 'numeric', month: 'short', hour: '2-digit', minute: '2-digit' }) })
  }
  return (
    <div className="grid gap-4">
      {[...limits]
        .sort((a, b) => rank(a) - rank(b) || a.name.localeCompare(b.name))
        .map((l) => {
          const over = l.resets_at !== null && Date.parse(l.resets_at) <= now
          const part = over ? 0 : l.used
          const percent = Math.round(Math.min(1, Math.max(0, part ?? 0)) * 100)
          const said = l.status === 'rejected' ? t('Limit reached') : l.status === 'allowed_warning' ? t('Near the limit') : t('Within the limit')
          return (
            <div key={l.name} className="grid min-w-0 gap-1.5">
              <div className="flex items-baseline justify-between gap-3 text-sm">
                <span className="truncate font-medium">{nameOf(l.name)}</span>
                <span className={cn('shrink-0 tabular-nums', part !== null ? tones[level(part)] : l.status === 'rejected' && 'text-tijolo')}>
                  {part !== null ? t('{n}% used', { n: percent }) : said}
                </span>
              </div>
              {part !== null && (
                <div className="h-2 overflow-hidden rounded-full bg-ink-3" role="meter" aria-label={nameOf(l.name)} aria-valuenow={percent} aria-valuemin={0} aria-valuemax={100}>
                  <div className={cn('h-full rounded-full transition-[width] duration-500', bars[level(part)])} style={{ width: `${percent}%` }} />
                </div>
              )}
              {l.resets_at && <span className="text-xs text-muted-foreground">{over ? t('started over') : when(l.resets_at)}</span>}
            </div>
          )
        })}
    </div>
  )
}

import { useMutation } from '@tanstack/react-query'
import { toast } from 'sonner'
import { Mark, Sign } from '@/components/brand'
import { api, type DeliveryStatus, type Event } from '@/lib/api'
import { locale, t, tn } from '@/lib/i18n'
import { statusNames } from '@/lib/events'
import { useProfiles } from '@/lib/profiles'
import { reasonText } from '@/lib/turns'
import { cn } from '@/lib/utils'
import { Camera, Clock, Eye, Globe, Headset, Mail, Megaphone, MessageCircle, RotateCw, SquareTerminal, UserRound, Webhook, type LucideIcon } from 'lucide-react'
import { IconButton } from '@/components/icon-button'

// reading: an agent's turn has the event and has not finished; it is still new
// or pending until then.
// waiting: that turn waits for its provider, and will go on. stopped: the
// event is done because someone stopped its turn.
export function Status(props: { status: DeliveryStatus; reading?: boolean; waiting?: boolean; stopped?: boolean; prefix?: string; className?: string }) {
  const { status, prefix = '' } = props
  const open = status !== 'done'
  const kind = open && props.waiting ? 'waiting' : open && props.reading ? 'reading' : status
  const tones = { new: 'text-paper', reading: 'text-ocre', waiting: 'text-ocre', pending: 'text-tijolo', done: 'text-muted-foreground' }
  const words = { ...statusNames, reading: t('reading'), waiting: t('waiting'), done: props.stopped ? t('stopped') : t('done') }
  return (
    <span className={cn('inline-flex items-center gap-1.5 text-sm font-medium whitespace-nowrap', tones[kind], props.className)}>
      <Sign kind={kind} />
      {prefix + words[kind]}
    </span>
  )
}

const sourceIcons: Record<string, LucideIcon> = {
  user: UserRound,
  nexus: Megaphone,
  cron: Clock,
  sentinel: Eye,
  whatsapp: MessageCircle,
  instagram: Camera,
  chatwoot: Headset,
  ssh: SquareTerminal,
  webhook: Webhook,
  account: Mail,
  browser: Globe,
}

// Source shows who created an event: an agent by its mark, the others by
// the icon of their kind.
export function Source({ source, person: who, size = 20, bare }: { source: string; person?: string; size?: number; bare?: boolean }) {
  const profiles = useProfiles().data
  const at = source.indexOf(':')
  const kind = at < 0 ? source : source.slice(0, at)
  let name = at < 0 ? source : source.slice(at + 1)
  const Icon = sourceIcons[kind]
  // An event of a person says who it was; one that came by the API, with a
  // token, is of no person.
  const person = kind === 'user' ? who : undefined
  if (person) name = person
  else if (kind === 'user') name = t('user')
  // bare: the icon alone, for a picture of its own.
  if (bare) {
    return Icon ? <Icon className="size-[45%]" aria-label={source} /> : <span className="text-[10px] font-semibold uppercase">{kind.slice(0, 1)}</span>
  }
  return (
    <span className="inline-flex max-w-full min-w-0 items-center gap-2 align-middle" title={source}>
      {kind === 'agent' || person ? (
        <Mark name={name} size={size} />
      ) : (
        <span
          className="inline-flex shrink-0 items-center justify-center rounded-[26%] bg-ink-2 text-muted-foreground"
          style={{ width: size, height: size }}
        >
          {Icon && <Icon className="size-3.5" aria-hidden />}
        </span>
      )}
      <span className="truncate">{kind === 'agent' || person ? (profiles?.find((p) => p.handle === name)?.name ?? name) : name}</span>
    </span>
  )
}

// Deliveries shows how each agent is doing with the event.
export function Deliveries({ event }: { event: Event }) {
  const retry = useMutation({
    mutationFn: (agent: string) => api('POST', `/events/${event.id}/retry`, { agent }),
    onSuccess: () => toast.success(t('The agent will try again')),
  })
  if (event.status_context) {
    return (
      <p className="text-muted-foreground">
        {event.status_context !== 'no agent to receive it'
          ? event.status_context
          : event.source === 'nexus'
            ? t('A notice from Nexus: no agent listens to this type.')
            : t('No agent to receive it')}
      </p>
    )
  }
  return Object.entries(event.deliveries).map(([agent, delivery]) => (
    <div key={agent} className="flex flex-wrap items-center gap-2">
      <Status
        status={delivery.status}
        reading={delivery.reading}
        waiting={delivery.waiting}
        stopped={delivery.reason?.startsWith('stopped by')}
        prefix={agent + ': '}
      />
      {delivery.reason && <span className="break-words">{reasonText(delivery.reason)}</span>}
      {delivery.attempts && (
        <span className="text-muted-foreground">
          {delivery.retry_at
            ? tn(delivery.attempts, '(1 failure, tries again at {time})', '({n} failures, tries again at {time})', {
                time: new Date(delivery.retry_at * 1000).toLocaleTimeString(locale()),
              })
            : tn(delivery.attempts, '(1 failure)', '({n} failures)')}
        </span>
      )}
      {(delivery.status === 'pending' || delivery.attempts) && (
        <IconButton label={t('Try again')} icon={RotateCw} onClick={() => retry.mutate(agent)} disabled={retry.isPending} />
      )}
    </div>
  ))
}

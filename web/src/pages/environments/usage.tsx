import { useQuery } from '@tanstack/react-query'
import { api, type Environment, type Usage } from '@/lib/api'
import { megabytes } from '@/lib/browser-memory'
import { t } from '@/lib/i18n'
import { cn } from '@/lib/utils'

// useUsage is what an environment uses of its machine, asked again while
// someone looks: Nexus asks the machine only then.
export function useUsage(environment: Environment, every: number) {
  return useQuery({
    queryKey: ['usage', environment.slug],
    queryFn: () => api<Usage>('GET', `/environments/${environment.slug}/usage`),
    enabled: environment.enabled,
    refetchInterval: every,
    retry: false,
    meta: { quiet: true }, // said where it shows
  })
}

// A lot shows brighter and too much in red, as in the memory of browsers.
export const level = (part: number) => (part >= 0.9 ? 2 : part >= 0.75 ? 1 : 0)
export const bars = ['bg-paper-dim', 'bg-paper', 'bg-tijolo']
export const tones = ['', 'text-paper', 'text-tijolo']

export function Meter({ label, part, detail }: { label: string; part: number; detail: string }) {
  const percent = Math.round(Math.min(1, Math.max(0, part)) * 100)
  return (
    <div className="grid min-w-0 gap-1.5">
      <div className="flex items-baseline justify-between gap-3 text-sm">
        <span className="truncate text-muted-foreground">{label}</span>
        <span className="flex shrink-0 items-baseline gap-2 tabular-nums">
          <span className="text-xs text-muted-foreground">{detail}</span>
          <span className={cn('font-medium', tones[level(part)])}>{percent}%</span>
        </span>
      </div>
      <div className="h-1.5 overflow-hidden rounded-full bg-ink-3" role="meter" aria-label={label} aria-valuenow={percent} aria-valuemin={0} aria-valuemax={100}>
        <div className={cn('h-full rounded-full transition-[width] duration-500', bars[level(part)])} style={{ width: `${percent}%` }} />
      </div>
    </div>
  )
}

export const of = (used: number, all: number) => t('{used} of {limit}', { used: megabytes(used), limit: megabytes(all) })

// Meters are an environment's processor, memory and disks, in a few lines.
export function Meters({ environment }: { environment: Environment }) {
  const usage = useUsage(environment, 15_000)
  if (!environment.enabled) return <p className="text-sm text-muted-foreground">{t('Off: no agent works in it.')}</p>
  if (usage.error) return <p className="text-sm break-words text-destructive">{t("Didn't answer: {error}", { error: usage.error.message })}</p>
  if (!usage.data) return <p className="text-sm text-muted-foreground">{t('Asking the machine…')}</p>
  const now = usage.data.now
  return (
    <div className="grid gap-3">
      <Meter label={t('Processor')} part={now.cpu / 100} detail={t('{n} cores', { n: now.cpus })} />
      <Meter label={t('Memory')} part={now.memory / now.memory_of} detail={of(now.memory, now.memory_of)} />
      {now.disks.map((d) => (
        <Meter key={d.mount} label={t('Disk {mount}', { mount: d.mount })} part={d.used / d.of} detail={of(d.used, d.of)} />
      ))}
    </div>
  )
}

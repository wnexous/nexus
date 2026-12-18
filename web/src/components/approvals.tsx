import { useMutation } from '@tanstack/react-query'
import { Check, ChevronRight, X } from 'lucide-react'
import { useState } from 'react'
import { toast } from 'sonner'
import { Mark } from '@/components/brand'
import { IconButton } from '@/components/icon-button'
import { type Agent, api, type Approval } from '@/lib/api'
import { t } from '@/lib/i18n'
import { cn } from '@/lib/utils'
import { askText } from '@/components/confirm'

// pretty shows the JSON an agent sent with its fields on lines, long texts
// as they are.
function pretty(body: string) {
  try {
    return JSON.stringify(JSON.parse(body), null, 2).replaceAll('\\n', '\n')
  } catch {
    return body
  }
}

// ApprovalRow is one call an agent asked for, with what it sends exactly,
// and the two answers a person can give.
export function ApprovalRow({ approval, agents }: { approval: Approval; agents: Agent[] }) {
  const [open, setOpen] = useState(false)
  const name = agents.find((a) => a.slug === approval.agent_slug)?.name ?? approval.agent_slug
  const approve = useMutation({
    mutationFn: () => api<Approval>('POST', `/approvals/${approval.id}/approve`),
    onSuccess: (a) => {
      const ok = (a.answer_code ?? 500) < 400
      const say = ok ? toast.success : toast.error
      say(
        ok
          ? t('Approved: it ran, and {name} was told', { name })
          : t('Approved, but the call answered {code}. {name} was told and sees the error.', { code: String(a.answer_code), name }),
      )
    },
  })
  const deny = useMutation({
    mutationFn: (note: string) => api('POST', `/approvals/${approval.id}/deny`, { note }),
    onSuccess: () => toast.success(t('Denied: {name} was told', { name })),
  })
  const busy = approve.isPending || deny.isPending
  return (
    <div className="border-b py-2.5">
      <div className="flex items-center gap-3">
        <Mark name={approval.agent_slug} size={28} />
        <button type="button" className="grid min-w-0 flex-1 gap-0.5 text-left" aria-expanded={open} onClick={() => setOpen(!open)}>
          <span className="text-sm">
            <span className="font-medium">{name}</span> <span className="text-ocre">{t('wants to')}</span> {approval.what}
          </span>
          <span className="flex min-w-0 items-center gap-1 text-xs text-muted-foreground">
            <ChevronRight className={cn('size-3.5 shrink-0 transition-transform duration-150', open && 'rotate-90')} />
            <span className="mono truncate">
              A-{approval.id} · {approval.method} {approval.path}
            </span>
          </span>
        </button>
        <span className="flex shrink-0 gap-1">
          <IconButton label={t('Approve: it runs now, as the agent wrote it')} icon={Check} onClick={() => approve.mutate()} disabled={busy} />
          <IconButton
            label={t('Deny')}
            icon={X}
            danger
            disabled={busy}
            onClick={() =>
              askText(t("Deny {name}'s request", { name }), { label: t('Want to say why? (optional)'), submit: t('Deny'), optional: true }).then(
                (note) => note !== null && deny.mutate(note),
              )
            }
          />
        </span>
      </div>
      {open && (
        <pre className="mono mt-2 ml-10 max-h-80 overflow-auto border-l border-ink-4 pl-3 text-xs whitespace-pre-wrap text-paper-dim [overflow-wrap:anywhere]">
          {approval.body ? pretty(approval.body) : t('(no body)')}
        </pre>
      )}
    </div>
  )
}

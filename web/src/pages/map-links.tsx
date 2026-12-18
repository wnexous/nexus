import { useState } from 'react'
import { toast } from 'sonner'
import { Modal } from '@/components/modal'
import { Button } from '@/components/ui/button'
import { t } from '@/lib/i18n'
import { type Choice, useLinks } from '@/lib/map/links'
import { cn } from '@/lib/utils'

// LinkDialog is a cable let go on a piece when there is a choice to make, or
// something it changes besides: it says so, and connects when told.
export function LinkDialog({ options, onClose }: { options: Choice[]; onClose: () => void }) {
  const [key, setKey] = useState(options[0]?.key)
  const links = useLinks()
  const chosen = options.find((o) => o.key === key) ?? options[0]
  return (
    <Modal title={t('Connect')} size="sm" locked={links.isPending} onClose={onClose}>
      <div className="grid gap-2">
        {options.length > 1 ? (
          options.map((o) => (
            <button
              key={o.key}
              type="button"
              aria-pressed={o.key === chosen.key}
              onClick={() => setKey(o.key)}
              className={cn(
                'rounded-2xl border px-4 py-3 text-left text-sm',
                o.key === chosen.key ? 'border-paper/60 bg-ink-3 text-paper' : 'border-ink-4 text-paper-dim hover:bg-ink-2',
              )}
            >
              {o.label}
            </button>
          ))
        ) : (
          <p className="text-sm">{chosen.label}</p>
        )}
        {chosen.note && <p className="text-xs text-muted-foreground">{chosen.note}</p>}
      </div>
      <div className="mt-4 flex justify-end gap-2">
        <Button variant="ghost" onClick={onClose} disabled={links.isPending}>
          {t('Cancel')}
        </Button>
        <Button
          disabled={links.isPending}
          onClick={() =>
            links.mutate(chosen.run, {
              onSuccess: () => {
                toast.success(t('Cable connected'))
                onClose()
              },
            })
          }
        >
          {t('Connect')}
        </Button>
      </div>
    </Modal>
  )
}

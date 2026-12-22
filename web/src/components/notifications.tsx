import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { BellRing } from 'lucide-react'
import { toast } from 'sonner'
import { Info } from '@/components/form'
import { IconButton } from '@/components/icon-button'
import { Switch } from '@/components/ui/switch'
import type { User } from '@/lib/api'
import { t } from '@/lib/i18n'
import { isOn, tryOut, turnOff, turnOn, whyNot } from '@/lib/push'

// Notifications is whether this device, the one in the person's hands, is
// told of what happens, with Nexus closed too.
export function Notifications() {
  const client = useQueryClient()
  const handle = client.getQueryData<User | null>(['me'])?.handle ?? ''
  const on = useQuery({ queryKey: ['notifications', handle], queryFn: () => isOn(handle) })
  const why = whyNot()
  const test = useMutation({
    mutationFn: tryOut,
    onSuccess: () => toast.success(t('Sent: it shows up in a moment.')),
    onSettled: () => client.invalidateQueries({ queryKey: ['notifications'] }),
  })
  const change = useMutation({
    mutationFn: async (to: boolean) => (to ? await turnOn(handle) : (await turnOff(), true)),
    // One goes at once, so that who turned it on sees it work.
    onSuccess: (done, to) => {
      if (!done) toast.warning(t("You didn't allow notifications, so they stay off."))
      else if (to) test.mutate()
    },
    onSettled: () => client.invalidateQueries({ queryKey: ['notifications'] }),
  })
  return (
    <section className="glass mb-6 flex items-center gap-3 rounded-3xl px-4 py-3">
      <span className="grid min-w-0 flex-1 gap-0.5">
        <span className="flex items-center gap-1 text-sm font-medium">
          {t('Notifications on this device')}
          <Info title={t('Notifications on this device')}>
            <p>{t('When an agent answers you, or needs you: asks you a question, for approval, for help in a browser, or fails. They come with Nexus closed too, and a touch opens the place.')}</p>
            <p>{t('Each device is turned on by itself, and stops when you log out of it. The text goes by the maker of the browser (Google, Apple or Mozilla), encrypted so that only this device reads it.')}</p>
          </Info>
        </span>
        {why && (
          <span className="text-xs text-muted-foreground">
            {
              {
                insecure: t('Only at an address that starts with https://.'),
                install: t('On an iPhone, first put Nexus on the home screen: Share, then Add to Home Screen. Open it from there and come back here.'),
                unsupported: t("This browser doesn't have them."),
                denied: t("They are blocked for Nexus in this device's settings. Allow them there, and come back here."),
              }[why]
            }
          </span>
        )}
      </span>
      {on.data && !why && <IconButton label={t('Send a test')} icon={BellRing} disabled={test.isPending} onClick={() => test.mutate()} />}
      <Switch
        aria-label={t('Notifications on this device')}
        checked={on.data === true && !why}
        disabled={!!why || on.isPending || change.isPending}
        onCheckedChange={(to) => change.mutate(to)}
      />
    </section>
  )
}

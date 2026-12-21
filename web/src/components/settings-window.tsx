import { useMutation, useQueryClient } from '@tanstack/react-query'
import { ArrowLeft, ArrowUpCircle, ChevronRight, LogOut, type LucideIcon } from 'lucide-react'
import { type ReactNode, useRef, useState } from 'react'
import { Link, useNavigate } from 'react-router'
import { Mark } from '@/components/brand'
import { IconButton } from '@/components/icon-button'
import { PersonDialog } from '@/components/profile'
import { Dialog, DialogContent, DialogTitle } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Sheet, SheetContent } from '@/components/ui/sheet'
import { useIsMobile } from '@/hooks/use-mobile'
import { api, type User } from '@/lib/api'
import { t } from '@/lib/i18n'
import { general } from '@/lib/places'
import { cn } from '@/lib/utils'
import { useVersion } from '@/lib/version'

// A section of the settings, or a thing that opens in a window: where it is,
// and how it is shown in a menu.
export type Section = { path: string; name: string; icon: LucideIcon }

// SettingsWindow is what is set in Nexus, over the canvas: the sections at
// the left, and the one that is open. On a phone it is a drawer, as every
// window, with the sections first and then the one that was touched, with a
// way back.
export function SettingsWindow(props: { groups: Section[][]; at: string; user: User; onClose: () => void; children: ReactNode }) {
  const { groups, at, user } = props
  const navigate = useNavigate()
  const mobile = useIsMobile()
  const [find, setFind] = useState('')
  const [profile, setProfile] = useState(false)
  const from = useRef('') // the section that was touched in the list
  const listed = at === '/settings'
  const [, first, deeper] = at.split(/[/?]/)
  const chosen = first === 'settings' ? general : '/' + first
  const wanted = find.trim().toLowerCase()
  const shown = groups.map((group) => group.filter((s) => t(s.name).toLowerCase().includes(wanted))).filter((group) => group.length > 0)
  // To the section, from something in it; from the section, to the list, by
  // where it came from if it did.
  const back = () => {
    if (from.current === at) navigate(-1)
    else navigate(first !== 'settings' && deeper ? chosen : '/settings', { replace: true })
  }
  const touched = (path: string) => void (from.current = listed ? path : '')
  const inside = (
    <>
      <header className="flex h-14 shrink-0 items-center gap-1 border-b px-5 max-md:has-[button]:pl-3 md:h-12">
        {!listed && <IconButton label={t('Back')} icon={ArrowLeft} className="md:hidden" onClick={back} />}
        <DialogTitle>{t('Settings')}</DialogTitle>
      </header>
      <div className="flex min-h-0 flex-1">
        <nav aria-label={t('Settings')} className={cn('flex min-h-0 w-full shrink-0 flex-col md:w-56 md:border-r', !listed && 'max-md:hidden')}>
          <div className="min-h-0 flex-1 overflow-y-auto p-4 max-md:space-y-4 md:p-3">
            <Input
              placeholder={t('Find')}
              aria-label={t('Find')}
              value={find}
              onChange={(e) => setFind(e.target.value)}
              onKeyDown={(e) => {
                if (e.key !== 'Enter' || !shown[0]) return
                touched(shown[0][0].path)
                navigate(shown[0][0].path)
              }}
            />
            {shown.map((group, i) => (
              <div
                key={group[0].path}
                className={cn('grid max-md:divide-y max-md:overflow-hidden max-md:rounded-3xl max-md:border max-md:bg-ink-2 md:gap-0.5 md:py-2.5', i > 0 && 'md:border-t')}
              >
                {group.map((s) => (
                  <Link
                    key={s.path}
                    to={s.path}
                    onClick={() => touched(s.path)}
                    aria-current={s.path === chosen ? 'page' : undefined}
                    className="flex h-13 items-center gap-3.5 px-4 text-left text-base hover:bg-ink-3 md:h-8 md:gap-2.5 md:rounded-lg md:px-2.5 md:text-sm md:text-muted-foreground md:hover:bg-ink-2 md:hover:text-paper md:aria-[current]:bg-ink-3 md:aria-[current]:text-paper"
                  >
                    <s.icon className="size-5 shrink-0 text-muted-foreground md:size-4 md:text-inherit" />
                    <span className="min-w-0 flex-1 truncate">{t(s.name)}</span>
                    <ChevronRight className="size-4 shrink-0 text-muted-foreground md:hidden" />
                  </Link>
                ))}
              </div>
            ))}
            {shown.length === 0 && <p className="px-2.5 py-4 text-sm text-muted-foreground">{t('Nothing with that name.')}</p>}
          </div>
          <Foot user={user} onProfile={() => setProfile(true)} />
        </nav>
        <div
          key={chosen}
          className={cn('page min-h-0 min-w-0 flex-1 overflow-y-auto px-4 pt-5 pb-[max(2.5rem,env(safe-area-inset-bottom))] sm:px-6', listed && 'max-md:hidden')}
        >
          {props.children}
        </div>
      </div>
      {profile && <PersonDialog handle={user.handle} onClose={() => setProfile(false)} />}
    </>
  )
  const change = (open: boolean) => !open && props.onClose()
  if (mobile)
    return (
      <Sheet open onOpenChange={change}>
        <SheetContent
          side="bottom"
          className="gap-0 overflow-hidden outline-none data-[side=bottom]:h-[92dvh]"
          aria-describedby={undefined}
          // A field in focus would bring the keyboard up.
          onOpenAutoFocus={(e) => {
            e.preventDefault()
            ;(e.currentTarget as HTMLElement).focus()
          }}
        >
          {inside}
        </SheetContent>
      </Sheet>
    )
  return (
    <Dialog open onOpenChange={change}>
      <DialogContent className="flex h-[min(88dvh,56rem)] flex-col gap-0 overflow-hidden p-0 sm:max-w-[min(76rem,calc(100%-4rem))]" aria-describedby={undefined}>
        {inside}
      </DialogContent>
    </Dialog>
  )
}

// Foot is who is in, their profile and the way out, and the version of this
// Nexus, or the news that a newer one was released.
function Foot({ user, onProfile }: { user: User; onProfile: () => void }) {
  const client = useQueryClient()
  const version = useVersion().data
  const logout = useMutation({
    mutationFn: () => api('POST', '/logout'),
    onSuccess: () => {
      client.clear()
      location.assign('/')
    },
  })
  return (
    <div className="grid gap-1 border-t p-3">
      {version?.outdated && (
        <a href={version.latest.url} target="_blank" rel="noreferrer" className="flex items-center gap-2 rounded-lg bg-ink-3 px-2.5 py-2 text-ocre hover:bg-ink-5">
          <ArrowUpCircle className="size-4 shrink-0" />
          <span className="grid min-w-0 leading-tight">
            <span className="truncate text-sm font-medium">{t('Nexus {version} is out', { version: version.latest.version })}</span>
            <span className="truncate text-xs text-paper-dim">{t('You have {version}: see what changed', { version: version.version })}</span>
          </span>
        </a>
      )}
      <div className="flex items-center gap-1">
        <button type="button" onClick={onProfile} title={t('My profile')} className="flex min-w-0 flex-1 items-center gap-2.5 rounded-lg px-2.5 py-1.5 text-left hover:bg-ink-2">
          <Mark name={user.handle} size={24} />
          <span className="grid min-w-0 leading-tight">
            <span className="truncate text-sm">{user.name}</span>
            {version && <span className="mono truncate text-muted-foreground">Nexus {version.version}</span>}
          </span>
        </button>
        <IconButton label={t('Log out')} icon={LogOut} disabled={logout.isPending} onClick={() => logout.mutate()} />
      </div>
    </div>
  )
}

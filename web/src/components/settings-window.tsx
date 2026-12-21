import { useMutation, useQueryClient } from '@tanstack/react-query'
import { ArrowUpCircle, LogOut, type LucideIcon } from 'lucide-react'
import { type ReactNode, useState } from 'react'
import { Link, useNavigate } from 'react-router'
import { Mark } from '@/components/brand'
import { IconButton } from '@/components/icon-button'
import { PersonDialog } from '@/components/profile'
import { Dialog, DialogContent, DialogTitle } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { NativeSelect, NativeSelectOption } from '@/components/ui/native-select'
import { api, type User } from '@/lib/api'
import { t } from '@/lib/i18n'
import { cn } from '@/lib/utils'
import { useVersion } from '@/lib/version'

// A section of the settings, or a thing that opens in a window: where it is,
// and how it is shown in a menu.
export type Section = { path: string; name: string; icon: LucideIcon }

// SettingsWindow is what is set in Nexus, over the canvas: the sections at
// the left, and the one that is open.
export function SettingsWindow(props: { groups: Section[][]; at: string; user: User; onClose: () => void; children: ReactNode }) {
  const { groups, at, user } = props
  const navigate = useNavigate()
  const [find, setFind] = useState('')
  const [profile, setProfile] = useState(false)
  const chosen = '/' + at.split(/[/?]/)[1]
  const wanted = find.trim().toLowerCase()
  const shown = groups.map((group) => group.filter((s) => t(s.name).toLowerCase().includes(wanted))).filter((group) => group.length > 0)
  return (
    <Dialog open onOpenChange={(open) => !open && props.onClose()}>
      <DialogContent
        className="flex h-[92dvh] flex-col gap-0 overflow-hidden p-0 sm:h-[min(88dvh,56rem)] sm:max-w-[min(76rem,calc(100%-4rem))]"
        aria-describedby={undefined}
      >
        <header className="flex h-12 shrink-0 items-center border-b px-5">
          <DialogTitle>{t('Settings')}</DialogTitle>
        </header>
        <div className="flex min-h-0 flex-1 flex-col md:flex-row">
          <div className="border-b p-3 md:hidden">
            <NativeSelect className="w-full" aria-label={t('Section')} value={chosen} onChange={(e) => navigate(e.target.value)}>
              {groups.flat().map((s) => (
                <NativeSelectOption key={s.path} value={s.path}>
                  {t(s.name)}
                </NativeSelectOption>
              ))}
            </NativeSelect>
          </div>
          <nav aria-label={t('Settings')} className="hidden w-56 shrink-0 flex-col border-r md:flex">
            <div className="min-h-0 flex-1 overflow-y-auto p-3">
              <Input
                placeholder={t('Find')}
                aria-label={t('Find')}
                value={find}
                onChange={(e) => setFind(e.target.value)}
                onKeyDown={(e) => e.key === 'Enter' && shown[0] && navigate(shown[0][0].path)}
              />
              {shown.map((group, i) => (
                <div key={group[0].path} className={cn('grid gap-0.5 py-2.5', i > 0 && 'border-t')}>
                  {group.map((s) => (
                    <Link
                      key={s.path}
                      to={s.path}
                      aria-current={s.path === chosen ? 'page' : undefined}
                      className="flex h-8 items-center gap-2.5 rounded-lg px-2.5 text-sm text-muted-foreground hover:bg-ink-2 hover:text-paper aria-[current]:bg-ink-3 aria-[current]:text-paper"
                    >
                      <s.icon className="size-4 shrink-0" />
                      <span className="truncate">{t(s.name)}</span>
                    </Link>
                  ))}
                </div>
              ))}
              {shown.length === 0 && <p className="px-2.5 py-4 text-sm text-muted-foreground">{t('Nothing with that name.')}</p>}
            </div>
            <Foot user={user} onProfile={() => setProfile(true)} />
          </nav>
          <div key={chosen} className="page min-h-0 min-w-0 flex-1 overflow-y-auto px-4 pt-5 pb-10 sm:px-6">
            {props.children}
          </div>
          <div className="border-t md:hidden">
            <Foot user={user} onProfile={() => setProfile(true)} />
          </div>
        </div>
        {profile && <PersonDialog handle={user.handle} onClose={() => setProfile(false)} />}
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
    <div className="grid gap-1 p-3 md:border-t">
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

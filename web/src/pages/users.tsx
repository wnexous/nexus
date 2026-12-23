import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Check, Copy, Dices, KeyRound, LogOut, Pencil, Plus, ShieldCheck, ShieldOff } from 'lucide-react'
import { QRCodeSVG } from 'qrcode.react'
import { useState } from 'react'
import { toast } from 'sonner'
import { Mark } from '@/components/brand'
import { ask } from '@/components/confirm'
import { Field, FormDialog, PageTitle } from '@/components/form'
import { Modal } from '@/components/modal'
import { PersonDialog } from '@/components/profile'
import { IconButton } from '@/components/icon-button'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Switch } from '@/components/ui/switch'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { api, type LoginAttempt, type Person, type User } from '@/lib/api'
import { locale, T, t, tn } from '@/lib/i18n'

function formatTime(time: string | null) {
  return time ? new Date(time).toLocaleString(locale(), { dateStyle: 'short', timeStyle: 'short' }) : t('never')
}

// What a dialog of this page is about.
type Doing =
  | { what: 'new' }
  | { what: 'edit' | 'give'; person: Person } // give: a password, to someone else
  | { what: 'password' | 'two-step-on' | 'two-step-off' } // one's own

export default function Users() {
  const client = useQueryClient()
  const [doing, setDoing] = useState<Doing>()
  const me = useQuery({ queryKey: ['me'], queryFn: () => api<User>('GET', '/me') }).data
  const users = useQuery({ queryKey: ['users'], queryFn: () => api<Person[]>('GET', '/users') })
  const logins = useQuery({ queryKey: ['logins'], queryFn: () => api<LoginAttempt[]>('GET', '/logins') })
  const refresh = () => {
    client.invalidateQueries({ queryKey: ['users'] })
    client.invalidateQueries({ queryKey: ['me'] })
    client.invalidateQueries({ queryKey: ['profiles'] })
  }
  const close = () => setDoing(undefined)
  const save = useMutation({
    mutationFn: ({ person, ...changes }: { person: Person } & Partial<Person>) => {
      const { email, name, enabled } = { ...person, ...changes }
      return api('PUT', '/users/' + person.handle, { email, name, enabled })
    },
    onSuccess: close,
    onSettled: refresh,
  })
  const create = useMutation({
    mutationFn: (fields: Record<string, string>) => api('POST', '/users', fields),
    onSuccess: () => {
      close()
      refresh()
      toast.success(t('User created. Pass the password on to the person: at the first login they choose their own.'))
    },
  })
  const give = useMutation({
    mutationFn: ({ person, password }: { person: Person; password: string }) =>
      api('POST', `/users/${person.handle}/password`, { password }),
    onSuccess: () => {
      close()
      refresh()
      toast.success(t('Password changed. The person was signed out everywhere and chooses another when signing in.'))
    },
  })
  const noTwoStep = useMutation({
    mutationFn: (person: Person) => api('DELETE', `/users/${person.handle}/two-step`),
    onSuccess: () => {
      refresh()
      toast.success(t('Two-step login turned off: they sign in with just the password until it is turned on again'))
    },
  })
  const logOut = useMutation({
    mutationFn: (person: Person) => api('DELETE', `/users/${person.handle}/sessions`),
    onSuccess: () => {
      refresh()
      toast.success(t('Signed out of all devices'))
    },
  })
  const password = useMutation({
    mutationFn: ({ current, password }: Record<string, string>) => api('PUT', '/me/password', { current, password }),
    onSuccess: () => {
      close()
      refresh()
      toast.success(t('Password changed. The other devices were signed out.'))
    },
  })
  const twoStepOff = useMutation({
    mutationFn: ({ password }: Record<string, string>) => api('POST', '/me/two-step/off', { password }),
    onSuccess: () => {
      close()
      refresh()
      toast.success(t('Two-step login turned off'))
    },
  })
  const nameOf = (l: LoginAttempt) => users.data?.find((u) => u.handle === l.handle)?.name

  return (
    <>
      <PageTitle title={t('Users')} info={<About />}>
        <Button onClick={() => setDoing({ what: 'new' })}>
          <Plus /> {t('New user')}
        </Button>
      </PageTitle>
      <Table>
        <TableHeader>
          <TableRow>
            <TableHead>{t('Person')}</TableHead>
            <TableHead>{t('Email')}</TableHead>
            <TableHead>{t('How they sign in')}</TableHead>
            <TableHead>{t('Last login')}</TableHead>
            <TableHead />
            <TableHead>{t('Active')}</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {users.data?.map((u) => {
            const mine = u.handle === me?.handle
            return (
              <TableRow key={u.handle} className={u.enabled ? undefined : 'opacity-60'}>
                <TableCell>
                  <span className="flex min-w-0 items-center gap-2">
                    <Mark name={u.handle} size={20} />
                    <span className="truncate">{u.name}</span>
                    <span className="mono text-xs text-muted-foreground">@{u.handle}</span>
                    {mine && <Badge variant="secondary">{t('you')}</Badge>}
                  </span>
                </TableCell>
                <TableCell className="break-all whitespace-normal">{u.email}</TableCell>
                <TableCell className="whitespace-normal">
                  <span className="flex flex-wrap items-center gap-1.5">
                    {u.two_step ? (
                      <Badge variant="outline">
                        <ShieldCheck /> {t('password + code')}
                      </Badge>
                    ) : (
                      <Badge variant="outline" className="text-muted-foreground">
                        {t('password only')}
                      </Badge>
                    )}
                    {u.must_change && <Badge variant="outline" className="text-ocre">{t('temporary password')}</Badge>}
                  </span>
                </TableCell>
                <TableCell className="whitespace-normal">
                  {formatTime(u.last_login)}
                  {u.sessions > 0 && (
                    <span className="text-muted-foreground"> · {tn(u.sessions, '1 device', '{n} devices')}</span>
                  )}
                </TableCell>
                <TableCell>
                  <div className="flex justify-end gap-1">
                    <IconButton label={t('Edit')} icon={Pencil} onClick={() => setDoing({ what: 'edit', person: u })} />
                    {mine ? (
                      <>
                        <IconButton label={t('Change my password')} icon={KeyRound} onClick={() => setDoing({ what: 'password' })} />
                        {u.two_step ? (
                          <IconButton label={t('Turn off my two-step login')} icon={ShieldOff} onClick={() => setDoing({ what: 'two-step-off' })} />
                        ) : (
                          <IconButton label={t('Turn on two-step login')} icon={ShieldCheck} onClick={() => setDoing({ what: 'two-step-on' })} />
                        )}
                      </>
                    ) : (
                      <>
                        <IconButton label={t('Give a new password')} icon={KeyRound} onClick={() => setDoing({ what: 'give', person: u })} />
                        {u.two_step && (
                          <IconButton
                            label={t('Turn off their two-step login')}
                            icon={ShieldOff}
                            danger
                            disabled={noTwoStep.isPending}
                            onClick={() =>
                              ask(t("Turn off {name}'s two-step login? It is for someone who lost their phone: they will sign in with just the password.", { name: u.name })).then(
                                (yes) => yes && noTwoStep.mutate(u),
                              )
                            }
                          />
                        )}
                      </>
                    )}
                    <IconButton
                      label={t('Sign out of all devices')}
                      icon={LogOut}
                      danger
                      disabled={logOut.isPending || u.sessions === 0}
                      onClick={() =>
                        ask(mine ? t('Sign out of all devices? You are signed out of this one too.') : t('Sign {name} out of all devices?', { name: u.name })).then(
                          (yes) => yes && logOut.mutate(u),
                        )
                      }
                    />
                  </div>
                </TableCell>
                <TableCell>
                  <Switch
                    aria-label={t('{name} active', { name: u.name })}
                    checked={u.enabled}
                    disabled={save.isPending || mine}
                    title={mine ? t("You can't deactivate yourself") : undefined}
                    onCheckedChange={(enabled) =>
                      (enabled ? Promise.resolve(true) : ask(t('Deactivate {name}? They are signed out everywhere and can no longer sign in, until someone activates them again.', { name: u.name }))).then(
                        (yes) => yes && save.mutate({ person: u, enabled }),
                      )
                    }
                  />
                </TableCell>
              </TableRow>
            )
          })}
        </TableBody>
      </Table>

      <section className="mt-10 space-y-3">
        <h2 className="font-medium">{t('Login attempts')}</h2>
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead>{t('When')}</TableHead>
              <TableHead>{t('Who')}</TableHead>
              <TableHead>{t('Outcome')}</TableHead>
              <TableHead>{t('From where')}</TableHead>
              <TableHead>{t('Browser')}</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {logins.data?.map((l) => (
              <TableRow key={l.id}>
                <TableCell>{formatTime(l.at)}</TableCell>
                <TableCell className="break-all whitespace-normal">
                  {nameOf(l) ?? l.email}
                  {!l.handle && <span className="text-muted-foreground"> · {t("nobody's email")}</span>}
                </TableCell>
                <TableCell className={l.ok ? undefined : 'text-destructive'}>{t(outcomes[l.why])}</TableCell>
                <TableCell className="font-mono text-xs">{l.ip}</TableCell>
                <TableCell className="max-w-[28ch] truncate text-xs text-muted-foreground" title={l.agent}>
                  {browserOf(l.agent)}
                </TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
      </section>

      {doing?.what === 'new' && (
        <FormDialog title={t('New user')} submit={t('Create')} pending={create.isPending} onSubmit={create.mutate} onClose={close}>
          <Field label={t('Name')}>
            <Input name="name" maxLength={100} required autoFocus />
          </Field>
          <Field label={t('Email')} hint={t('It is what the person signs in with.')}>
            <Input name="email" type="email" required />
          </Field>
          <FirstPassword hint={t('You pass this password on to the person. At the first login they have to choose their own.')} />
        </FormDialog>
      )}
      {doing?.what === 'edit' && <PersonDialog handle={doing.person.handle} onClose={close} />}
      {doing?.what === 'give' && (
        <FormDialog
          title={t('New password for {name}', { name: doing.person.name })}
          submit={t('Change password')}
          pending={give.isPending}
          onSubmit={({ password }) => give.mutate({ person: doing.person, password })}
          onClose={close}
        >
          <FirstPassword hint={t('For someone who forgot their password. The person is signed out everywhere, signs in with this one and has to choose another.')} />
        </FormDialog>
      )}
      {doing?.what === 'password' && (
        <FormDialog title={t('Change my password')} submit={t('Change password')} pending={password.isPending} onSubmit={password.mutate} onClose={close}>
          <Field label={t('Current password')}>
            <Input name="current" type="password" autoComplete="current-password" required autoFocus />
          </Field>
          <Field label={t('New password')} hint={t('12 characters or more. The other devices you are signed in on are signed out.')}>
            <Input name="password" type="password" autoComplete="new-password" minLength={12} required />
          </Field>
        </FormDialog>
      )}
      {doing?.what === 'two-step-off' && (
        <FormDialog
          title={t('Turn off my two-step login')}
          submit={t('Turn off')}
          pending={twoStepOff.isPending}
          onSubmit={twoStepOff.mutate}
          onClose={close}
        >
          <Field label={t('Your password')} hint={t('You go back to signing in with just the password.')}>
            <Input name="password" type="password" autoComplete="current-password" required autoFocus />
          </Field>
        </FormDialog>
      )}
      {doing?.what === 'two-step-on' && (
        <TwoStep
          onClose={() => {
            close()
            refresh()
          }}
        />
      )}
    </>
  )
}

const outcomes: Record<LoginAttempt['why'], string> = {
  '': 'Signed in',
  password: 'Bad password',
  code: 'Bad code',
  off: 'User deactivated',
}

// browserOf says a browser's User-Agent in two words, as far as it tells.
function browserOf(agent: string) {
  const browser = [/Edg\//, /OPR\//, /Firefox\//, /Chrome\//, /Safari\//].findIndex((r) => r.test(agent))
  const system = [/iPhone|iPad/, /Android/, /Windows/, /Mac OS X/, /Linux/].findIndex((r) => r.test(agent))
  const names = [['Edge', 'Opera', 'Firefox', 'Chrome', 'Safari'][browser], ['iOS', 'Android', 'Windows', 'macOS', 'Linux'][system]]
  return names.filter(Boolean).join(' · ') || agent || '-'
}

// randomPassword makes a password to pass on: 16 letters and digits that
// aren't mistaken for one another, in groups of four.
function randomPassword(): string {
  const letters = 'abcdefghjkmnpqrstuvwxyz23456789'
  let text = ''
  while (text.length < 16) {
    // A byte of 248 or more is left out: 248 is 8 × 31, so no letter is more likely.
    for (const b of crypto.getRandomValues(new Uint8Array(32))) {
      if (b < 248 && text.length < 16) text += letters[b % letters.length]
    }
  }
  return text.match(/.{4}/g)!.join('-')
}

// FirstPassword is a password that one person chooses for another, who
// changes it at the next login: it is shown, to be passed on.
function FirstPassword({ hint }: { hint: string }) {
  const [password, setPassword] = useState('')
  const [copied, setCopied] = useState(false)
  return (
    <Field label={t('Temporary password')} hint={hint + ' ' + t('12 characters or more.')}>
      <span className="flex items-center gap-2">
        <Input
          name="password"
          className="font-mono"
          autoComplete="off"
          minLength={12}
          required
          value={password}
          onChange={(e) => {
            setPassword(e.target.value)
            setCopied(false)
          }}
        />
        <IconButton
          type="button"
          label={t('Generate one')}
          icon={Dices}
          onClick={() => {
            setPassword(randomPassword())
            setCopied(false)
          }}
        />
        <IconButton
          type="button"
          label={copied ? t('Password copied') : t('Copy')}
          icon={copied ? Check : Copy}
          disabled={!password}
          onClick={() => navigator.clipboard.writeText(password).then(() => setCopied(true))}
        />
      </span>
    </Field>
  )
}

// TwoStep turns one's own two-step login on: the password, then the secret
// to put in an authenticator app, as a QR code, and a code of the app to
// show that it got there.
function TwoStep({ onClose }: { onClose: () => void }) {
  const [setting, setSetting] = useState<{ secret: string; uri: string }>()
  const start = useMutation({
    mutationFn: (password: string) => api<{ secret: string; uri: string }>('POST', '/me/two-step', { password }),
    onSuccess: setSetting,
  })
  const check = useMutation({
    mutationFn: (code: string) => api('PUT', '/me/two-step', { code }),
    onSuccess: () => {
      toast.success(t('Two-step login turned on: the next login asks for the code from the app'))
      onClose()
    },
  })
  return (
    <Modal title={t('Turn on two-step login')} size="sm" onClose={onClose}>
      {!setting ? (
        <form
          className="grid gap-4"
          onSubmit={(e) => {
            e.preventDefault()
            start.mutate(String(new FormData(e.currentTarget).get('password')))
          }}
        >
          <p className="text-sm text-muted-foreground">
            {t(
              "Besides the password, login will ask for a 6-digit code from an authenticator app on your phone (Google Authenticator, Authy, 1Password and the like). Whoever finds out your password can't get in without the phone.",
            )}
          </p>
          <Field label={t('Your password')}>
            <Input name="password" type="password" autoComplete="current-password" required autoFocus />
          </Field>
          <Button type="submit" disabled={start.isPending}>
            {t('Continue')}
          </Button>
        </form>
      ) : (
        <form
          className="grid gap-4"
          onSubmit={(e) => {
            e.preventDefault()
            check.mutate(String(new FormData(e.currentTarget).get('code')))
          }}
        >
          <p className="text-sm text-muted-foreground">{t('1. In the authenticator app, add an account by scanning this QR code.')}</p>
          <div className="justify-self-center rounded-2xl bg-white p-3">
            <QRCodeSVG value={setting.uri} size={184} marginSize={0} />
          </div>
          <Field label={t('Or type the key in the app')} hint={t("Don't keep this key anywhere else: whoever has it makes your codes.")}>
            <Input readOnly value={setting.secret.match(/.{4}/g)?.join(' ')} className="font-mono text-xs" onFocus={(e) => e.target.select()} />
          </Field>
          <Field label={t('2. Type the code the app shows')} hint={t('It only turns on after this code: if you close now, nothing changes.')}>
            <Input
              name="code"
              inputMode="numeric"
              autoComplete="one-time-code"
              pattern="[0-9 ]{6,7}"
              maxLength={7}
              className="font-mono text-lg tracking-[0.3em]"
              required
              autoFocus
            />
          </Field>
          <Button type="submit" disabled={check.isPending}>
            {t('Turn on')}
          </Button>
        </form>
      )}
    </Modal>
  )
}

function About() {
  return (
    <>
      <p>
        <T
          text="Who gets into Nexus. {equal}: each user sees and changes everything the others see (agents, providers, environments, wallets, files) and also creates, edits and deactivates users. There are no roles and no separate areas per person."
          nodes={{ equal: <strong>{t('Everyone is equal')}</strong> }}
        />
      </p>
      <p>
        <strong>{t('New user.')}</strong>{' '}
        {t(
          'Whoever creates it chooses a temporary password and passes it on to the person. At the first login they have to choose their own, and until then they see nothing. The same goes when someone gives a new password to someone who forgot theirs.',
        )}
      </p>
      <p>
        <strong>{t('Two-step login.')}</strong>{' '}
        <T
          text="Each person turns on their own: login then asks, besides the password, for the code from an authenticator app. Recommended for everyone, because Nexus keeps keys and access to servers. Lost your phone: another user turns off your two-step login here. If nobody can get in anymore, the {command} command on the server gives a new password and turns off two-step login."
          nodes={{ command: <code className="font-mono text-xs">nexus user add</code> }}
        />
      </p>
      <p>
        <strong>{t('Deactivate.')}</strong>{' '}
        {t(
          'A user is not deleted: deactivated, they are signed out everywhere and can no longer sign in, and what they did keeps their name. Nobody deactivates themselves, so there is always someone left who can sign in.',
        )}
      </p>
      <p>
        <strong>{t('Limits.')}</strong>{' '}
        {t(
          "A password has 12 to 72 characters. A login lasts 30 days on each device. In 15 minutes, each address gets 10 wrong attempts, and each user gets 20 coming from addresses they haven't signed in from in the last 90 days; past that, wait. An address you have already signed in from isn't locked by attempts from other places. These counts reset when Nexus restarts. An app code works once, and the phone's clock can be up to 30 seconds off.",
        )}
      </p>
      <p>
        <strong>{t('Login attempts.')}</strong>{' '}
        {t("The 100 newest, kept for 90 days. Those refused for being too many aren't on the list. There is no automatic notice of a new login.")}
      </p>
      <p>
        <T
          text="{subject} don't touch users or passwords: only a person signed in on the browser does. An API token can still do everything else without a password or code, so look after it like a password."
          nodes={{ subject: <strong>{t('Agents and API tokens')}</strong> }}
        />
      </p>
    </>
  )
}

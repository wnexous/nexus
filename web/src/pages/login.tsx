import { useMutation, useQueryClient } from '@tanstack/react-query'
import { type ReactNode, useState } from 'react'
import { Composition, Logo, Wordmark } from '@/components/brand'
import { Field } from '@/components/form'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { api, ApiError, codeNeeded, type User } from '@/lib/api'
import { t } from '@/lib/i18n'

// Door is the page of who is not in yet: the login, and the choice of a
// password by who got one from someone else.
function Door({ title, children }: { title: string; children: ReactNode }) {
  return (
    <div className="relative grid min-h-dvh place-items-center overflow-hidden px-6 py-10">
      {/* The marks of the agents, far behind and fading out, as the ground of the door. */}
      <Composition
        cols={16}
        rows={12}
        className="pointer-events-none absolute inset-0 size-full opacity-25 [mask-image:radial-gradient(ellipse_at_center,transparent_18%,black_78%)]"
      />
      <main className="relative w-full max-w-sm">
        <div className="mb-8 grid justify-items-center gap-4 text-center">
          <Logo size={56} />
          <Wordmark className="text-3xl" />
          <h1 className="text-[2.5rem] leading-[1.05] tracking-[-0.04em]">{title}</h1>
        </div>
        {children}
      </main>
    </div>
  )
}

export default function Login() {
  const client = useQueryClient()
  // Whether the server asked for the code of the authenticator app.
  const [code, setCode] = useState(false)
  const login = useMutation({
    mutationFn: (fields: object) =>
      api<User>('POST', '/login', fields).catch((error) => {
        if (error instanceof ApiError && error.raw === codeNeeded) return 'code' as const
        throw error
      }),
    onSuccess: (out) => (out === 'code' ? setCode(true) : client.setQueryData(['me'], out)),
  })
  return (
    <Door title={t('Sign in')}>
      <form
        className="glass grid gap-4 p-5"
        onSubmit={(e) => {
          e.preventDefault()
          login.mutate(Object.fromEntries(new FormData(e.currentTarget)))
        }}
      >
        <Field label={t('Email')}>
          <Input name="email" type="email" autoComplete="username" className="h-11" required autoFocus readOnly={code} />
        </Field>
        <Field label={t('Password')}>
          <Input name="password" type="password" autoComplete="current-password" className="h-11" required readOnly={code} />
        </Field>
        {code && (
          <Field label={t('Authenticator app code')} hint={t('The 6 digits the app shows now. Each code works once.')}>
            <Input
              name="code"
              inputMode="numeric"
              autoComplete="one-time-code"
              pattern="[0-9 ]{6,7}"
              maxLength={7}
              className="h-11 font-mono text-lg tracking-[0.3em]"
              required
              autoFocus
            />
          </Field>
        )}
        <Button type="submit" size="lg" className="h-12 rounded-2xl text-base" disabled={login.isPending}>
          {t('Sign in')}
        </Button>
        {code && (
          <button type="button" className="text-sm text-muted-foreground underline" onClick={() => setCode(false)}>
            {t('Sign in with another account')}
          </button>
        )}
      </form>
    </Door>
  )
}

// ChoosePassword is all that someone sees whose password was chosen by
// someone else, until it chooses its own.
export function ChoosePassword({ user }: { user: User }) {
  const client = useQueryClient()
  const [again, setAgain] = useState('')
  const [password, setPassword] = useState('')
  const change = useMutation({
    mutationFn: (current: string) => api('PUT', '/me/password', { current, password }),
    onSuccess: () => client.invalidateQueries({ queryKey: ['me'] }),
  })
  const logout = useMutation({
    mutationFn: () => api('POST', '/logout'),
    onSuccess: () => {
      client.clear()
      location.assign('/')
    },
  })
  const differs = again !== '' && again !== password
  return (
    <Door title={t('Your password')}>
      <form
        className="glass grid gap-4 p-5"
        onSubmit={(e) => {
          e.preventDefault()
          if (!differs) change.mutate(String(new FormData(e.currentTarget).get('current')))
        }}
      >
        <p className="text-sm text-muted-foreground">
          {t('{name}, the password you used was chosen by someone else. Choose your own to go on: 12 characters or more.', { name: user.name })}
        </p>
        <Field label={t('Password you received')}>
          <Input name="current" type="password" autoComplete="current-password" className="h-11" required autoFocus />
        </Field>
        <Field label={t('New password')}>
          <Input
            type="password"
            autoComplete="new-password"
            minLength={12}
            className="h-11"
            required
            value={password}
            onChange={(e) => setPassword(e.target.value)}
          />
        </Field>
        <Field label={t('New password, again')} hint={differs ? t("The two don't match.") : undefined}>
          <Input
            type="password"
            autoComplete="new-password"
            className="h-11"
            required
            aria-invalid={differs}
            value={again}
            onChange={(e) => setAgain(e.target.value)}
          />
        </Field>
        <Button type="submit" size="lg" className="h-12 rounded-2xl text-base" disabled={change.isPending || differs}>
          {t('Save and sign in')}
        </Button>
        <button type="button" className="text-sm text-muted-foreground underline" onClick={() => logout.mutate()}>
          {t('Sign out')}
        </button>
      </form>
    </Door>
  )
}

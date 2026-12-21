import { useMutation, useQuery } from '@tanstack/react-query'
import { Check, Copy } from 'lucide-react'
import { useState } from 'react'
import { IconButton } from '@/components/icon-button'
import { Modal } from '@/components/modal'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { api, type Provider, type SignIn, type SignInStart } from '@/lib/api'
import { T, t } from '@/lib/i18n'

// SignInModal signs a provider's plan in. ChatGPT's way: Nexus shows a code
// with OpenAI's page, and waits for the person to type it there. Google's
// and Claude's way: Nexus shows their page, and the person pastes back the
// code that page ends on.
export function SignInModal({ provider, account, onClose }: { provider: Provider; account: string; onClose: () => void }) {
  const code = useQuery({
    queryKey: ['provider-sign-in', provider.slug],
    queryFn: () => api<SignInStart>('POST', `/providers/${provider.slug}/login`),
    staleTime: Infinity,
    gcTime: 0,
    retry: false,
    meta: { quiet: true },
  })
  return (
    <Modal title={t('Sign in with {account} on {name}', { account, name: provider.name })} size="sm" onClose={onClose}>
      {code.isPending && <p className="text-sm text-muted-foreground">{t('Starting the sign-in...')}</p>}
      {code.isError && <p className="text-sm text-destructive">{t("Couldn't start the sign-in: {error}", { error: code.error.message })}</p>}
      {code.data &&
        (code.data.paste ? (
          <PasteCode provider={provider} url={code.data.url} onClose={onClose} />
        ) : (
          <TypeCode provider={provider} url={code.data.url} code={code.data.code} onClose={onClose} />
        ))}
    </Modal>
  )
}

// TypeCode shows the code to type on the plan owner's page, and waits for it.
function TypeCode({ provider, url, code, onClose }: { provider: Provider; url: string; code: string; onClose: () => void }) {
  const [copied, setCopied] = useState(false)
  const state = useQuery({
    queryKey: ['provider-signed-in', provider.slug],
    queryFn: () => api<SignIn>('GET', `/providers/${provider.slug}/login`),
    refetchInterval: (q) => (q.state.data?.signed_in ? false : 3000),
    gcTime: 0,
    meta: { quiet: true },
  })
  if (state.data?.signed_in) return <SignedIn status={state.data.status} onClose={onClose} />
  // The sign-in ended without the person: the code ran out, or it was refused.
  const lost = state.data && !state.data.signing
  return (
    <>
      <ol className="grid gap-3 text-sm">
        <li>
          <T text="1. Open this page and sign in to your account: {link}" nodes={{ link: <PageLink url={url} /> }} />
        </li>
        <li>{t('2. Type this code there. It is valid for 15 minutes.')}</li>
      </ol>
      <div className="flex items-center justify-center gap-2">
        <span className="rounded-2xl bg-ink-0/60 px-4 py-3 font-mono text-2xl tracking-[0.2em]">{code}</span>
        <IconButton label={copied ? t('Copied') : t('Copy')} icon={copied ? Check : Copy} onClick={() => navigator.clipboard.writeText(code).then(() => setCopied(true))} />
      </div>
      <p className="text-xs text-muted-foreground" role="status">
        {lost
          ? t('The sign-in ended without signing in. The engine said: {status}. Close and try again.', { status: state.data?.status || t('nothing') })
          : t(
              "Waiting for you to type the code... Only go on if you are the one who started this sign-in. The account has to allow sign-in by device code, in ChatGPT's security settings.",
            )}
      </p>
    </>
  )
}

// PasteCode shows the plan owner's page, and takes the code it ends on.
function PasteCode({ provider, url, onClose }: { provider: Provider; url: string; onClose: () => void }) {
  const [text, setText] = useState('')
  const paste = useMutation({
    mutationFn: () => api<SignIn>('POST', `/providers/${provider.slug}/login/code`, { code: text }),
    meta: { quiet: true },
  })
  if (paste.data?.signed_in) return <SignedIn status={paste.data.status} onClose={onClose} />
  return (
    <form
      className="grid gap-3"
      onSubmit={(e) => {
        e.preventDefault()
        paste.mutate()
      }}
    >
      <ol className="grid gap-3 text-sm">
        <li>
          <T text="1. Open this page and sign in to your account: {link}" nodes={{ link: <PageLink url={url} /> }} />
        </li>
        <li>{t('2. Copy the code the page ends on (or, if it shows none, the address of the page) and paste it here.')}</li>
      </ol>
      <Input aria-label={t('Code')} placeholder={t('Code')} autoComplete="off" value={text} onChange={(e) => setText(e.target.value)} required />
      <p className="text-xs text-muted-foreground" role="status">
        {paste.isError
          ? t('The sign-in didn\'t take it: {error}. Close and try again.', { error: paste.error.message })
          : paste.data
            ? t('The sign-in ended without signing in. The engine said: {status}. Close and try again.', { status: paste.data.status || t('nothing') })
            : t('Only go on if you are the one who started this sign-in. The page is valid for a few minutes.')}
      </p>
      <Button type="submit" disabled={paste.isPending || !text.trim() || paste.isError || !!paste.data}>
        {t('Sign in')}
      </Button>
    </form>
  )
}

function PageLink({ url }: { url: string }) {
  return (
    <a className="break-all underline" href={url} target="_blank" rel="noreferrer">
      {url}
    </a>
  )
}

function SignedIn({ status, onClose }: { status: string; onClose: () => void }) {
  return (
    <>
      <p className="text-sm">{t('Signed in. {status}', { status })}</p>
      <Button onClick={onClose}>{t('Done')}</Button>
    </>
  )
}

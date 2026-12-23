import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Pencil, Plus, Trash2 } from 'lucide-react'
import { useState } from 'react'
import { toast } from 'sonner'
import { UsersField } from '@/components/choices'
import { ask } from '@/components/confirm'
import { Empty, Field, FormDialog, NameSlug, PageTitle } from '@/components/form'
import { IconButton } from '@/components/icon-button'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { WalletFace } from '@/components/wallet-card'
import { type Agent, api, type Wallet, type WalletSecret } from '@/lib/api'
import { locale, t, tn } from '@/lib/i18n'
import { useProfiles } from '@/lib/profiles'
import { says } from '@/lib/words'

// Wallets are where the keys of other services are kept, each with the
// agents that may use them.
export default function Wallets() {
  const client = useQueryClient()
  const [editing, setEditing] = useState<Wallet | 'new'>()
  const [key, setKey] = useState<{ wallet: Wallet; secret?: WalletSecret }>()
  const wallets = useQuery({ queryKey: ['wallets'], queryFn: () => api<Wallet[]>('GET', '/wallets'), refetchInterval: 15_000 })
  const agents = useQuery({ queryKey: ['agents'], queryFn: () => api<Agent[]>('GET', '/agents') })
  const [words, setWords] = useState('')
  const nameOf = (slug: string) => agents.data?.find((a) => a.slug === slug)?.name ?? slug
  const shown = wallets.data?.filter((w) => says([w.name, w.slug, w.description, ...w.secrets.map((k) => k.key), ...w.agents.map(nameOf)].join(' '), words))
  const refresh = () => client.invalidateQueries({ queryKey: ['wallets'] })
  const remove = useMutation({
    mutationFn: (slug: string) => api('DELETE', '/wallets/' + slug),
    onSuccess: () => {
      refresh()
      toast.success(t('Wallet deleted'))
    },
  })
  return (
    <>
      <PageTitle title={t('Wallets')} info={<About />}>
        <Button onClick={() => setEditing('new')} disabled={!agents.data}>
          <Plus /> {t('New wallet')}
        </Button>
      </PageTitle>
      {wallets.isError && <p className="text-sm text-destructive">{wallets.error.message}</p>}
      {(wallets.data?.length ?? 0) > 6 && (
        <Input
          type="search"
          className="mb-6 w-full sm:w-72"
          placeholder={t('Wallet, key or agent')}
          aria-label={t('Search the wallets')}
          value={words}
          onChange={(e) => setWords(e.target.value)}
        />
      )}
      <div className="grid grid-cols-[repeat(auto-fill,minmax(min(17rem,100%),1fr))] gap-x-4 gap-y-6">
        {shown?.map((w) => (
          <WalletFace key={w.slug} wallet={w} agents={agents.data ?? []} onKey={(secret) => setKey({ wallet: w, secret })} onNewKey={() => setKey({ wallet: w })}>
            <IconButton label={t('Edit')} icon={Pencil} disabled={!agents.data} onClick={() => setEditing(w)} />
            <IconButton
              label={t('Delete')}
              icon={Trash2}
              danger
              disabled={remove.isPending}
              onClick={() =>
                ask(
                  w.secrets.length
                    ? tn(
                        w.secrets.length,
                        'Delete the wallet {name}, with its 1 key? There is no undo, and who uses it stops working.',
                        'Delete the wallet {name}, with its {n} keys? There is no undo, and who uses them stops working.',
                        { name: w.name },
                      )
                    : t('Delete the wallet {name}?', { name: w.name }),
                ).then((yes) => yes && remove.mutate(w.slug))
              }
            />
          </WalletFace>
        ))}
      </div>
      {!!wallets.data?.length && shown?.length === 0 && <p className="text-sm text-muted-foreground">{t('Nothing found.')}</p>}
      {wallets.data?.length === 0 && (
        <Empty>{t('No wallets yet. A wallet keeps the keys of other services, and you put in it the agents that may use them.')}</Empty>
      )}
      {editing && agents.data && (
        <WalletForm
          wallet={editing === 'new' ? undefined : editing}
          agents={agents.data}
          onSaved={() => {
            refresh()
            toast.success(t('Wallet saved'))
            setEditing(undefined)
          }}
          onClose={() => setEditing(undefined)}
        />
      )}
      {key && (
        <KeyForm
          {...key}
          onSaved={(said) => {
            refresh()
            toast.success(said)
            setKey(undefined)
          }}
          onClose={() => setKey(undefined)}
        />
      )}
    </>
  )
}

function WalletForm({ wallet, agents, onSaved, onClose }: { wallet?: Wallet; agents: Agent[]; onSaved: () => void; onClose: () => void }) {
  const [inside, setInside] = useState(wallet?.agents ?? [])
  const save = useMutation({
    mutationFn: ({ slug, name, description }: Record<string, string>) => {
      const body = { name, description, agents: inside }
      return wallet ? api('PUT', '/wallets/' + wallet.slug, body) : api('POST', '/wallets', { ...body, slug })
    },
    onSuccess: onSaved,
  })
  return (
    <FormDialog title={wallet ? wallet.name : t('New wallet')} submit={t('Save')} pending={save.isPending} onSubmit={save.mutate} onClose={onClose}>
      <NameSlug isNew={!wallet} name={wallet?.name} namePlaceholder={t('Store')} slugHint={t("It goes in front of its keys' names, and doesn't change later.")} />
      <Field label={t('Description (optional)')} hint={t('The agents read it too: say what its keys are for.')}>
        <Input name="description" defaultValue={wallet?.description} maxLength={300} />
      </Field>
      <UsersField
        agents={agents}
        selected={inside}
        onChange={setInside}
        none={t('None: only the sentinels you give a key to use it.')}
        hint={t('Who is in the wallet uses its keys for anything they allow. Put in only who needs them.')}
      />
    </FormDialog>
  )
}

function KeyForm({ wallet, secret, onSaved, onClose }: { wallet: Wallet; secret?: WalletSecret; onSaved: (said: string) => void; onClose: () => void }) {
  const profiles = useProfiles().data ?? []
  const path = (key: string) => `/wallets/${wallet.slug}/secrets/${encodeURIComponent(key)}`
  const save = useMutation({
    mutationFn: async ({ key, value }: Record<string, string>) => {
      if (!secret && wallet.secrets.some((s) => s.key === key)) throw new Error(t('This wallet already has the key {name}: open it to change its value.', { name: key }))
      await api('PUT', path(key), { value })
    },
    onSuccess: () => onSaved(t('Key saved')),
  })
  const remove = useMutation({ mutationFn: () => api('DELETE', path(secret!.key)), onSuccess: () => onSaved(t('Key deleted')) })
  const when = (at: string) => new Date(at).toLocaleString(locale(), { dateStyle: 'short', timeStyle: 'short' })
  const by = secret?.used_by.replace(/^[^:]*:/, '') ?? ''
  return (
    <FormDialog
      title={secret ? secret.key : t('New key in {name}', { name: wallet.name })}
      submit={t('Save')}
      pending={save.isPending}
      onSubmit={save.mutate}
      onClose={onClose}
    >
      {secret ? (
        <>
          <input type="hidden" name="key" value={secret.key} />
          <dl className="grid grid-cols-2 gap-2 text-sm">
            <div className="min-w-0">
              <dt className="text-xs text-muted-foreground">{t('Saved')}</dt>
              <dd className="text-paper">{when(secret.updated_at)}</dd>
            </div>
            <div className="min-w-0">
              <dt className="text-xs text-muted-foreground">{t('Last use')}</dt>
              <dd className="text-paper">
                {secret.used_at ? `${when(secret.used_at)} · ${profiles.find((p) => p.handle === by)?.name ?? by}` : t('Never')}
              </dd>
            </div>
          </dl>
        </>
      ) : (
        <Field label={t('Name')} hint={t('Letters, digits and _, as in API_KEY. It is the name of the variable that who uses it gets.')}>
          <Input name="key" className="font-mono" pattern="[A-Za-z_][A-Za-z0-9_]*" maxLength={100} autoComplete="off" required autoFocus />
        </Field>
      )}
      <Field label={secret ? t('New value') : t('Value')} hint={t("After saving, it isn't shown again.")}>
        <Input name="value" type="password" autoComplete="off" required autoFocus={!!secret} />
      </Field>
      {secret && (
        <Button
          type="button"
          variant="outline"
          className="order-last hover:bg-destructive/10 hover:text-destructive"
          disabled={remove.isPending}
          onClick={() =>
            ask(t('Delete the key {name}? There is no undo, and who uses it stops working.', { name: secret.key })).then((yes) => yes && remove.mutate())
          }
        >
          <Trash2 /> {t('Delete key')}
        </Button>
      )}
    </FormDialog>
  )
}

// About says what a wallet is and where it stops.
function About() {
  const items: [string, string][] = [
    [
      t('What it is'),
      t("A place for the keys of other services: an API's key, a token, a password. You say what the wallet is for, put the keys in it and choose which agents may use them. The models' keys aren't here: they are in Providers."),
    ],
    [
      t('How an agent uses a key'),
      t("It sees the names of the keys of its wallets, never the values. When it runs a command on a server, it says which keys the command needs, and Nexus gives them to that command as environment variables. So an agent needs a server to use a key. In Claude Code's own terminal the keys aren't there: the agent runs the command through Nexus's ssh."),
    ],
    [
      t('How a sentinel uses a key'),
      t('Keys are chosen one by one on the sentinel, from any wallet, and its script reads them as secrets.NAME. It is not put in the wallet.'),
    ],
    [
      t('Who gets in'),
      t("You put agents in a wallet and take them out here, at any time, and it counts from their next command. An agent can't put itself in one, nor delete one that has keys: that waits for you to approve."),
    ],
    [
      t('Limits'),
      t("What comes back from a command or a script has the value hidden, as [secret NAME], if it has 6 characters or more. But who may use a key can do with it all that the key allows, and a value that was cut or encoded on the way isn't recognized. The whole output of a command stays on the server, where the value isn't hidden. The values are kept in Nexus's database, as the providers' keys are."),
    ],
  ]
  return (
    <dl className="grid gap-y-5">
      {items.map(([title, text]) => (
        <div key={title}>
          <dt className="mb-1 font-medium text-paper">{title}</dt>
          <dd>{text}</dd>
        </div>
      ))}
    </dl>
  )
}

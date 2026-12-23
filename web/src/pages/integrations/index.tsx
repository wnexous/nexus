import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { ChevronLeft, ChevronRight, type LucideIcon, Pencil, Plus, Trash2 } from 'lucide-react'
import { type ComponentType, useState } from 'react'
import { Link, Navigate, useNavigate, useParams } from 'react-router'
import { toast } from 'sonner'
import { ask } from '@/components/confirm'
import { Empty, Field, FormDialog, NameSlug, PageTitle } from '@/components/form'
import { IconButton } from '@/components/icon-button'
import { Modal } from '@/components/modal'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { api, type Integration } from '@/lib/api'
import { t } from '@/lib/i18n'
import { google, microsoft } from './accounts'
import { chatwoot } from './chatwoot'
import { instagram } from './instagram'
import { whatsapp } from './whatsapp'

// IntegrationKind is what the pages need of a kind of integration: a kind
// of outside server, of which Nexus may be joined to as many as wanted. What
// happens there becomes events, and agents answer with events. A new kind is
// a file like whatsapp.tsx, added to kinds.
export type IntegrationKind = {
  kind: string // as the API names it
  name: string // what it brings, as WhatsApp
  by: string // what it goes through, as Evolution Go
  icon: LucideIcon
  summary: string // what it does, in a sentence
  url?: string // an example of its address; none for one whose address is known, as Meta's
  key: string // what its key is called
  keyHint: string
  Fields?: ComponentType<{ integration?: Integration }> // what else its form asks
  Info: ComponentType // what its page explains, and its limits
  Status: ComponentType<{ integration: Integration }> // how it is now, in a line
  Page: ComponentType<{ integration: Integration }> // what it has
}

export const kinds: IntegrationKind[] = [whatsapp, instagram, chatwoot, google, microsoft]

const kindOf = (i: Integration) => kinds.find((k) => k.kind === i.kind)

// Integrations is every integration as a card, a button that adds one of
// any kind, and each one on a page of its own: /integrations/<slug>.
export default function Integrations() {
  const { slug } = useParams()
  const list = useQuery({ queryKey: ['integrations'], queryFn: () => api<Integration[]>('GET', '/integrations') })
  const [choosing, setChoosing] = useState(false)
  const [adding, setAdding] = useState<IntegrationKind>()
  const navigate = useNavigate()
  if (!list.data) return null
  if (slug) {
    const chosen = list.data.find((i) => i.slug === slug)
    const kind = chosen && kindOf(chosen)
    if (!chosen || !kind) return <Navigate to="/integrations" replace />
    return <IntegrationPage integration={chosen} kind={kind} />
  }
  return (
    <>
      <PageTitle
        title={t('Integrations')}
        info={
          <p>
            {t(
              'Each integration joins Nexus to an outside server. What happens there becomes events, like everything in Nexus, and agents answer by creating events. There may be as many as you want of each kind, each with its own page, with what it needs and its limits. Removing one takes it out of Nexus only.',
            )}
          </p>
        }
      >
        <Button onClick={() => setChoosing(true)}>
          <Plus /> {t('Add integration')}
        </Button>
      </PageTitle>
      {list.data.length === 0 ? (
        <Empty>{t('No integration yet.')}</Empty>
      ) : (
        <ul className="grid gap-3 sm:grid-cols-2 lg:grid-cols-3">
          {list.data.map((i) => {
            const kind = kindOf(i)
            if (!kind) return null
            return (
              <li key={i.slug}>
                <Link to={`/integrations/${i.slug}`} className="glass group flex h-full flex-col gap-3 p-5 transition-colors hover:bg-ink-3">
                  <span className="flex items-center gap-3">
                    <span className="grid size-10 shrink-0 place-items-center rounded-[26%] bg-ink-3 text-paper-dim" aria-hidden>
                      <kind.icon className="size-5" />
                    </span>
                    <span className="grid min-w-0 flex-1">
                      <span className="truncate text-base font-semibold">{i.name}</span>
                      <span className="truncate text-xs text-muted-foreground">
                        {t(kind.name)} · {kind.by}
                      </span>
                    </span>
                    <ChevronRight className="size-4 shrink-0 text-muted-foreground transition-transform group-hover:translate-x-0.5" />
                  </span>
                  <span className="truncate font-mono text-xs text-paper-dim">{i.url}</span>
                  <span className="mt-auto text-xs">
                    <kind.Status integration={i} />
                  </span>
                </Link>
              </li>
            )
          })}
        </ul>
      )}
      {choosing && (
        <Modal title={t('Add integration')} description={t('Choose what to join Nexus to.')} onClose={() => setChoosing(false)}>
          <ul className="grid gap-2">
            {kinds.map((k) => (
              <li key={k.kind}>
                <button
                  type="button"
                  className="glass flex w-full items-start gap-3 p-4 text-left transition-colors hover:bg-ink-3"
                  onClick={() => {
                    setChoosing(false)
                    setAdding(k)
                  }}
                >
                  <span className="grid size-10 shrink-0 place-items-center rounded-[26%] bg-ink-3 text-paper-dim" aria-hidden>
                    <k.icon className="size-5" />
                  </span>
                  <span className="grid min-w-0 flex-1 gap-1">
                    <span className="text-sm font-semibold">
                      {t(k.name)} <span className="font-normal text-muted-foreground">· {k.by}</span>
                    </span>
                    <span className="text-sm text-paper-dim">{t(k.summary)}</span>
                  </span>
                  <ChevronRight className="mt-3 size-4 shrink-0 text-muted-foreground" />
                </button>
              </li>
            ))}
          </ul>
        </Modal>
      )}
      {adding && <IntegrationForm kind={adding} onClose={() => setAdding(undefined)} onSaved={(saved) => navigate(`/integrations/${saved.slug}`)} />}
    </>
  )
}

// IntegrationPage is one integration: its name, its server, how to change
// or remove it, and what it has.
function IntegrationPage({ integration, kind }: { integration: Integration; kind: IntegrationKind }) {
  const client = useQueryClient()
  const navigate = useNavigate()
  const [editing, setEditing] = useState(false)
  const remove = useMutation({
    mutationFn: () => api('DELETE', '/integrations/' + integration.slug),
    onSuccess: () => {
      for (const key of ['integrations', 'whatsapps', 'instagrams', 'chatwoots', 'accounts']) client.invalidateQueries({ queryKey: [key] })
      toast.success(t('Integration removed from Nexus'))
      navigate('/integrations')
    },
  })
  return (
    <section className="space-y-4">
      <Link to="/integrations" className="inline-flex items-center gap-1 text-sm text-muted-foreground hover:text-paper">
        <ChevronLeft className="size-4" /> {t('Integrations')}
      </Link>
      <PageTitle title={integration.name} info={<kind.Info />}>
        <span className="flex gap-1">
          <IconButton label={t('Edit')} icon={Pencil} onClick={() => setEditing(true)} />
          <IconButton
            label={t('Remove from Nexus')}
            icon={Trash2}
            danger
            disabled={remove.isPending}
            onClick={() =>
              ask(t('Remove {name} from Nexus, with what it has here? On the server, everything stays as it is.', { name: integration.name })).then(
                (yes) => yes && remove.mutate(),
              )
            }
          />
        </span>
      </PageTitle>
      <p className="flex min-w-0 items-center gap-2 text-sm text-muted-foreground">
        <kind.icon className="size-4 shrink-0" aria-hidden />
        <span className="shrink-0">
          {t(kind.name)} · {kind.by}
        </span>
        <span className="truncate font-mono text-xs">{integration.url}</span>
      </p>
      <kind.Page integration={integration} />
      {editing && <IntegrationForm kind={kind} integration={integration} onClose={() => setEditing(false)} onSaved={() => setEditing(false)} />}
    </section>
  )
}

// IntegrationForm adds an integration of a kind, or changes one: its name,
// its address and its key, which Nexus tests before saving.
function IntegrationForm(props: { kind: IntegrationKind; integration?: Integration; onClose: () => void; onSaved: (saved: Integration) => void }) {
  const client = useQueryClient()
  const old = props.integration
  const save = useMutation({
    mutationFn: (fields: Record<string, string>) =>
      old ? api<Integration>('PUT', '/integrations/' + old.slug, fields) : api<Integration>('POST', '/integrations', { ...fields, kind: props.kind.kind }),
    onSuccess: (saved) => {
      client.invalidateQueries({ queryKey: ['integrations'] })
      toast.success(t('Integration saved'))
      props.onSaved(saved)
    },
  })
  return (
    <FormDialog
      title={old ? old.name : `${t(props.kind.name)} · ${props.kind.by}`}
      submit={old ? t('Save') : t('Add')}
      pending={save.isPending}
      onSubmit={save.mutate}
      onClose={props.onClose}
    >
      <NameSlug
        isNew={!old}
        name={old?.name}
        namePlaceholder={props.kind.by}
        nameHint={t('How it shows in Nexus, to tell it from the others.')}
        slugHint={t("Its address in Nexus, as in /integrations/<slug>, and doesn't change later.")}
      />
      {props.kind.url && (
        <Field label="URL">
          <Input name="url" type="url" defaultValue={old?.url} placeholder={props.kind.url} required />
        </Field>
      )}
      {props.kind.Fields && <props.kind.Fields integration={old} />}
      <Field label={t(props.kind.key)} hint={old ? t('Empty keeps the current one, unless the URL changes: then type it again. It is never shown.') : t(props.kind.keyHint)}>
        <Input name="api_key" type="password" autoComplete="off" required={!old} />
      </Field>
    </FormDialog>
  )
}

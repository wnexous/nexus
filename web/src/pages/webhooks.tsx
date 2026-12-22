import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Pencil, Plus, Send, Trash2, X } from 'lucide-react'
import { useState } from 'react'
import { toast } from 'sonner'
import { Empty, Field, FormDialog, NameSlug, PageTitle } from '@/components/form'
import { IconButton } from '@/components/icon-button'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Switch } from '@/components/ui/switch'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { api, type Webhook } from '@/lib/api'
import { locale, T, t, tn } from '@/lib/i18n'
import { ask } from '@/components/confirm'
import { Listens, useHeard } from '@/components/listens'

function formatTime(time: string | null) {
  return time ? new Date(time).toLocaleString(locale(), { dateStyle: 'short', timeStyle: 'short' }) : '-'
}

// body is what saving a webhook sends, without changing its headers.
function body(w: Webhook, changes: Partial<Webhook>) {
  const { name, url, event_types, enabled } = { ...w, ...changes }
  return { name, url, event_types, enabled }
}

export default function Webhooks() {
  const client = useQueryClient()
  const [editing, setEditing] = useState<Webhook | 'new'>()
  const heard = useHeard()
  const webhooks = useQuery({
    queryKey: ['webhooks'],
    queryFn: () => api<Webhook[]>('GET', '/webhooks'),
    refetchInterval: 15_000, // for the last sends
  })
  const refresh = () => client.invalidateQueries({ queryKey: ['webhooks'] })
  const enable = useMutation({
    mutationFn: ({ w, enabled }: { w: Webhook; enabled: boolean }) => api('PUT', '/webhooks/' + w.slug, body(w, { enabled })),
    onSettled: refresh,
  })
  const test = useMutation({
    mutationFn: (slug: string) => api<{ ok: boolean; status: number | null; error?: string }>('POST', `/webhooks/${slug}/test`),
    onSuccess: ({ ok, status, error }) => {
      if (ok) toast.success(t('Test sent: it answered {status}', { status: String(status) }))
      else toast.error(t('The test failed: {error}', { error: String(error) }))
      refresh()
    },
  })
  const remove = useMutation({
    mutationFn: (slug: string) => api('DELETE', '/webhooks/' + slug),
    onSuccess: () => {
      refresh()
      toast.success(t('Webhook deleted'))
    },
  })
  return (
    <>
      <PageTitle
        title="Webhooks"
        info={
          <>
          <p>
            <T
              text="Each event of the types the webhook listens to goes in a POST, as JSON, to its URL. Not answering within 15 seconds, or answering with a status outside 2xx, counts as a failure. If it fails, it tries again after 1, 2, 4 and 8 minutes. On the fifth failure, it gives up on that event. Webhooks don't change the status of events. Details in {docs}."
              nodes={{
                docs: (
                  <a className="underline" href="/api/docs" target="_blank" rel="noreferrer">
                    /api/docs
                  </a>
                ),
              }}
            />
          </p>
          </>
        }
      >
        <Button onClick={() => setEditing('new')}>
          <Plus /> {t('New webhook')}
        </Button>
      </PageTitle>
      <Table>
        <TableHeader>
          <TableRow>
            <TableHead>{t('Name')}</TableHead>
            <TableHead>{t('Listens to')}</TableHead>
            <TableHead>{t('Last send')}</TableHead>
            <TableHead />
            <TableHead>{t('Active')}</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {webhooks.data?.map((w) => (
            <TableRow key={w.slug}>
              <TableCell className="max-w-md space-y-1 whitespace-normal">
                <p>{w.name}</p>
                <p className="font-mono text-xs break-all text-muted-foreground">{w.url}</p>
                {w.headers.length > 0 && <p className="font-mono text-xs break-all text-muted-foreground">{w.headers.join(' · ')}</p>}
              </TableCell>
              <TableCell data-wide className="font-mono text-xs whitespace-normal">{w.event_types.map(heard).join(', ') || '-'}</TableCell>
              <TableCell className="max-w-xs space-y-1 whitespace-normal">
                <p>
                  {formatTime(w.last_sent_at)}{' '}
                  {w.last_sent_at &&
                    (w.last_error ? (
                      <Badge variant="destructive">{w.last_status ?? t('failed')}</Badge>
                    ) : (
                      <Badge variant="secondary">{w.last_status}</Badge>
                    ))}
                </p>
                {w.last_error && <p className="line-clamp-2 text-xs break-words text-destructive">{w.last_error}</p>}
                {w.waiting > 0 && (
                  <p className="text-xs text-muted-foreground">
                    {tn(w.waiting, '1 event waiting', '{n} events waiting')}
                  </p>
                )}
              </TableCell>
              <TableCell>
                <div className="flex justify-end gap-1">
                  <IconButton label={t('Send test')} icon={Send} disabled={test.isPending} onClick={() => test.mutate(w.slug)} />
                  <IconButton label={t('Edit')} icon={Pencil} onClick={() => setEditing(w)} />
                  <IconButton
                    label={t('Delete')}
                    icon={Trash2}
                    danger
                    disabled={remove.isPending}
                    onClick={() => ask(t('Delete {name}?', { name: w.name })).then((yes) => yes && remove.mutate(w.slug))}
                  />
                </div>
              </TableCell>
              <TableCell>
                <Switch
                  aria-label={w.name}
                  checked={w.enabled}
                  disabled={enable.isPending}
                  onCheckedChange={(enabled) => enable.mutate({ w, enabled })}
                />
              </TableCell>
            </TableRow>
          ))}
        </TableBody>
      </Table>
      {webhooks.data?.length === 0 && <Empty>{t('No webhooks yet. A webhook sends each event of the chosen types to a URL.')}</Empty>}
      {editing && (
        <WebhookForm
          webhook={editing === 'new' ? undefined : editing}
          onSaved={() => {
            refresh()
            toast.success(t('Webhook saved'))
            setEditing(undefined)
          }}
          onClose={() => setEditing(undefined)}
        />
      )}
    </>
  )
}

// A header of a webhook, as the form has it: a value left empty, on a header
// it already had, keeps what it was.
type Header = { id: number; name: string; value: string; had: boolean }

function WebhookForm(props: { webhook?: Webhook; onSaved: () => void; onClose: () => void }) {
  const { webhook } = props
  const [headers, setHeaders] = useState<Header[]>(() => (webhook?.headers ?? []).map((name, id) => ({ id, name, value: '', had: true })))
  // To another URL, the headers' values must be typed again: kept ones don't follow the webhook.
  const [url, setUrl] = useState(webhook?.url ?? '')
  const moved = !!webhook && url.trim() !== webhook.url
  const change = (id: number, to: Partial<Header>) => setHeaders(headers.map((h) => (h.id === id ? { ...h, ...to } : h)))
  const save = useMutation({
    mutationFn: ({ slug, event_types, ...rest }: Record<string, string>) => {
      const fields = {
        ...rest,
        event_types: event_types.split(/[\s,]+/).filter(Boolean),
        headers: Object.fromEntries(headers.filter((h) => h.name.trim()).map((h) => [h.name.trim(), h.value])),
      }
      return webhook ? api('PUT', '/webhooks/' + webhook.slug, { ...fields, enabled: webhook.enabled }) : api('POST', '/webhooks', { ...fields, slug })
    },
    onSuccess: props.onSaved,
  })
  return (
    <FormDialog
      title={webhook ? webhook.name : t('New webhook')}
      submit={t('Save')}
      pending={save.isPending}
      onSubmit={save.mutate}
      onClose={props.onClose}
    >
      <NameSlug isNew={!webhook} name={webhook?.name} slugHint={t("Identifies the webhook and doesn't change later.")} />
      <Field label="URL">
        <Input
          name="url"
          type="url"
          value={url}
          onChange={(e) => setUrl(e.target.value)}
          placeholder={t('https://example.com/webhook')}
          pattern="https?://.+"
          required
        />
      </Field>
      <Field label={t('Listens to')} info={t('The events it gets, of anyone or of one person or agent only. Takes *, as in order.*, or just *.')}>
        <Listens listens={webhook?.event_types} required />
      </Field>
      <div className="grid gap-1.5">
        <p className="text-sm font-medium">{t('Headers')}</p>
        {headers.map((h) => (
          <div key={h.id} className="flex items-center gap-1.5">
            <Input
              aria-label={t('Header name')}
              className="w-2/5 font-mono text-xs"
              value={h.name}
              placeholder="Authorization"
              required
              onChange={(e) => change(h.id, { name: e.target.value })}
            />
            <Input
              aria-label={t('Value of {name}', { name: h.name || t('the header') })}
              className="min-w-0 flex-1 font-mono text-xs"
              value={h.value}
              placeholder={h.had && moved ? t('type it again: the URL changed') : h.had ? t('keeps the current one') : 'Bearer …'}
              autoComplete="off"
              required={!h.had || moved}
              onChange={(e) => change(h.id, { value: e.target.value })}
            />
            <IconButton label={t('Remove header')} icon={X} onClick={() => setHeaders(headers.filter((x) => x.id !== h.id))} />
          </div>
        ))}
        <Button
          type="button"
          variant="outline"
          size="sm"
          className="justify-self-start"
          onClick={() => setHeaders([...headers, { id: Math.max(-1, ...headers.map((h) => h.id)) + 1, name: '', value: '', had: false }])}
        >
          <Plus /> {t('Add header')}
        </Button>
        <p className="text-xs text-muted-foreground">
          {t('Sent with each event, as the place it posts to wants them: an Authorization, an API key. Their values are never shown again.')}
        </p>
      </div>
    </FormDialog>
  )
}

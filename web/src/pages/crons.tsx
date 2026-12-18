import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { toast } from 'sonner'
import { Empty, Field, FormDialog, NameSlug, PageTitle } from '@/components/form'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Switch } from '@/components/ui/switch'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { Textarea } from '@/components/ui/textarea'
import { type Agent, api, type Cron, type Sentinel } from '@/lib/api'
import { locale, t } from '@/lib/i18n'
import { matchesType } from '@/lib/utils'
import { Pencil, Play, Plus, Trash2 } from 'lucide-react'
import { IconButton } from '@/components/icon-button'
import { ask } from '@/components/confirm'

function formatTime(time: string | null) {
  return time ? new Date(time).toLocaleString(locale(), { dateStyle: 'short', timeStyle: 'short' }) : '-'
}

export default function Crons() {
  const client = useQueryClient()
  const [editing, setEditing] = useState<Cron | 'new'>()
  const agents = useQuery({ queryKey: ['agents'], queryFn: () => api<Agent[]>('GET', '/agents') })
  const crons = useQuery({
    queryKey: ['crons'],
    queryFn: () => api<Cron[]>('GET', '/crons'),
    refetchInterval: 60_000, // for the next and last runs
  })
  const done = (message: string) => {
    client.invalidateQueries({ queryKey: ['crons'] })
    toast.success(message)
  }
  const enable = useMutation({
    mutationFn: ({ c, enabled }: { c: Cron; enabled: boolean }) => {
      const { name, description, expression, event_type } = c
      return api('PUT', '/crons/' + c.slug, { name, description, expression, event_type, enabled })
    },
    onSettled: () => client.invalidateQueries({ queryKey: ['crons'] }),
  })
  const run = useMutation({
    mutationFn: (slug: string) => api('POST', `/crons/${slug}/run`),
    onSuccess: () => done(t('Event created')),
  })
  const remove = useMutation({
    mutationFn: (slug: string) => api('DELETE', '/crons/' + slug),
    onSuccess: () => done(t('Cron deleted')),
  })
  return (
    <>
      <PageTitle title="Crons">
        <Button onClick={() => setEditing('new')} disabled={!agents.data}>
          <Plus /> {t('New cron')}
        </Button>
      </PageTitle>
      <Table>
        <TableHeader>
          <TableRow>
            <TableHead>{t('Name')}</TableHead>
            <TableHead>{t('Schedule')}</TableHead>
            <TableHead>{t('Event')}</TableHead>
            <TableHead>{t('Last run')}</TableHead>
            <TableHead>{t('Next run')}</TableHead>
            <TableHead />
            <TableHead>{t('Active')}</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {crons.data?.map((c) => (
            <TableRow key={c.slug}>
              <TableCell>{c.name}</TableCell>
              <TableCell className="font-mono text-xs">{c.expression}</TableCell>
              <TableCell className="font-mono text-xs">{c.event_type}</TableCell>
              <TableCell>{formatTime(c.last_run_at)}</TableCell>
              <TableCell>{formatTime(c.next_run_at)}</TableCell>
              <TableCell>
                <div className="flex justify-end gap-1">
                  <IconButton label={t('Run now')} icon={Play} disabled={run.isPending} onClick={() => run.mutate(c.slug)} />
                  <IconButton label={t('Edit')} icon={Pencil} disabled={!agents.data} onClick={() => setEditing(c)} />
                  <IconButton
                    label={t('Delete')}
                    icon={Trash2}
                    danger
                    disabled={remove.isPending}
                    onClick={() => ask(t('Delete {name}?', { name: c.name })).then((yes) => yes && remove.mutate(c.slug))}
                  />
                </div>
              </TableCell>
              <TableCell>
                <Switch
                  aria-label={c.name}
                  checked={c.enabled}
                  disabled={enable.isPending}
                  onCheckedChange={(enabled) => enable.mutate({ c, enabled })}
                />
              </TableCell>
            </TableRow>
          ))}
        </TableBody>
      </Table>
      {crons.data?.length === 0 && <Empty>{t('No crons yet. A cron creates an event at the set times.')}</Empty>}
      {editing && agents.data && (
        <CronForm
          cron={editing === 'new' ? undefined : editing}
          agents={agents.data}
          onSaved={() => {
            done(t('Cron saved'))
            setEditing(undefined)
          }}
          onClose={() => setEditing(undefined)}
        />
      )}
    </>
  )
}

function CronForm(props: { cron?: Cron; agents: Agent[]; onSaved: () => void; onClose: () => void }) {
  const { cron } = props
  const [type, setType] = useState(cron?.event_type ?? '')
  const sentinels = useQuery({ queryKey: ['sentinels'], queryFn: () => api<Sentinel[]>('GET', '/sentinels') })
  const receivers = [
    ...props.agents.filter((a) => a.enabled && a.event_types.some((p) => matchesType(type, p))).map((a) => a.name),
    ...(sentinels.data ?? [])
      .filter((s) => s.enabled && s.event_types.some((p) => matchesType(type, p)))
      .map((s) => t('{name} (sentinel)', { name: s.name })),
  ]
  const save = useMutation({
    mutationFn: ({ slug, ...rest }: Record<string, string>) =>
      cron
        ? api('PUT', '/crons/' + cron.slug, { ...rest, enabled: cron.enabled })
        : api('POST', '/crons', { ...rest, slug }),
    onSuccess: props.onSaved,
  })
  return (
    <FormDialog
      title={cron ? cron.name : t('New cron')}
      submit={t('Save')}
      pending={save.isPending}
      onSubmit={save.mutate}
      onClose={props.onClose}
    >
      <NameSlug isNew={!cron} name={cron?.name} slugHint={t("Doesn't change later.")} />
      <Field
        label={t('Event type')}
        hint={
          !type
            ? t('Goes to the agents subscribed to this type and to the sentinels that listen to it.')
            : receivers.length
              ? t('Goes to: {names}', { names: receivers.join(', ') })
              : t('Nobody active listens to this type yet. Subscribe an agent or a sentinel to it.')
        }
      >
        <Input
          name="event_type"
          className="font-mono"
          value={type}
          onChange={(e) => setType(e.target.value)}
          placeholder={t('summary.daily')}
          pattern="[a-z0-9][a-z0-9._\-]*"
          required
        />
      </Field>
      <Field
        label={t('Schedule')}
        hint={t('Minute, hour, day, month and day of the week, in Brasília time. E.g. 0 9 * * 1-5 is Monday to Friday at 9 a.m.')}
      >
        <Input name="expression" className="font-mono" defaultValue={cron?.expression} placeholder="0 9 * * 1-5" required />
      </Field>
      <Field label={t('Event content')} hint={t('Whoever gets it carries it out as if it were a request from you.')}>
        <Textarea name="description" defaultValue={cron?.description} rows={4} required />
      </Field>
    </FormDialog>
  )
}

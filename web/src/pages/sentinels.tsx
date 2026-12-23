import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { lazy, Suspense, useState } from 'react'
import { toast } from 'sonner'
import { Choice } from '@/components/choices'
import { Empty, Field, FormDialog, NameSlug, PageTitle } from '@/components/form'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { NativeSelect, NativeSelectOption } from '@/components/ui/native-select'
import { Switch } from '@/components/ui/switch'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { type Agent, api, type Sentinel, type Wallet } from '@/lib/api'
import { locale, t } from '@/lib/i18n'
import { matchesType, toggle } from '@/lib/utils'
import { says as saysIt } from '@/lib/words'
import { Pencil, Plus, Trash2 } from 'lucide-react'
import { IconButton } from '@/components/icon-button'
import { ask } from '@/components/confirm'
import { Listens, useHeard } from '@/components/listens'

// Loaded when needed: it is most of the size of the page.
const CodeEditor = lazy(() => import('@/components/code-editor'))

const fires = { change: 'the output changes', output: 'there is output' }

const example = `// Runs on each event of the types it listens to. Gets { event, last, secrets }:
// the event, the last output (null the 1st time) and the chosen secrets.
// What it returns is the output: a text, or JSON if it is something else. Nothing = no output.
export default async function ({ event, last, secrets }) {
  const res = await fetch("https://example.com");
  return \`example.com answered \${res.status}\`;
}
`

function formatTime(time: string | null) {
  return time ? new Date(time).toLocaleString(locale(), { dateStyle: 'short', timeStyle: 'short' }) : '-'
}

// body is what saving a sentinel sends.
function body(s: Sentinel, changes: Partial<Sentinel>) {
  const { name, description, code, fires, event_type, secrets, event_types, enabled } = { ...s, ...changes }
  return { name, description, code, fires, event_type, secrets, event_types, enabled }
}

export default function Sentinels() {
  const client = useQueryClient()
  const [editing, setEditing] = useState<Sentinel | 'new'>()
  const heard = useHeard()
  const sentinels = useQuery({
    queryKey: ['sentinels'],
    queryFn: () => api<Sentinel[]>('GET', '/sentinels'),
    refetchInterval: 30_000, // for the last runs
  })
  const refresh = () => client.invalidateQueries({ queryKey: ['sentinels'] })
  const enable = useMutation({
    mutationFn: ({ s, enabled }: { s: Sentinel; enabled: boolean }) =>
      api('PUT', '/sentinels/' + s.slug, body(s, { enabled })),
    onSettled: refresh,
  })
  const remove = useMutation({
    mutationFn: (slug: string) => api('DELETE', '/sentinels/' + slug),
    onSuccess: () => {
      refresh()
      toast.success(t('Sentinel deleted'))
    },
  })
  return (
    <>
      <PageTitle
        title={t('Sentinels')}
        info={
          <>
          <p>
            {t(
              'A sentinel is a script, with no model, that runs on each event of the types it listens to and creates an event with the output. To run from time to time, it listens to the events of a cron.',
            )}
          </p>
          <p>
            {t(
              "Limits: each run can last up to 1 minute, use up to 256 MB of memory and return up to 1 MB. Of what the script prints, only the first 16 KB are kept. If it fails, it runs again after 1 and 2 minutes; on the third failure the event is left pending for it, and you can try again on the events page. The script reaches the internet, but not the disk, the environment variables or the local network. It is blocked on purpose: that is where Nexus's keys, the database and the other services are. To use a key, save it in Wallets and choose it on the sentinel: in what the script returns or prints, the value of a secret (of 6 characters or more) comes out as [secret NAME].",
            )}
          </p>
          </>
        }
      >
        <Button onClick={() => setEditing('new')}>
          <Plus /> {t('New sentinel')}
        </Button>
      </PageTitle>
      <Table>
        <TableHeader>
          <TableRow>
            <TableHead>{t('Name')}</TableHead>
            <TableHead>{t('Listens to')}</TableHead>
            <TableHead>{t('Fires when')}</TableHead>
            <TableHead>{t('Creates')}</TableHead>
            <TableHead>{t('Last run')}</TableHead>
            <TableHead />
            <TableHead>{t('Enabled')}</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {sentinels.data?.map((s) => (
            <TableRow key={s.slug}>
              <TableCell className="max-w-md space-y-1 whitespace-normal">
                <p>{s.name}</p>
                {s.description && <p className="text-sm text-muted-foreground">{s.description}</p>}
                {s.last_error && (
                  <p className="line-clamp-3 font-mono text-xs break-words text-destructive">{s.last_error}</p>
                )}
              </TableCell>
              <TableCell className="font-mono text-xs whitespace-normal">{s.event_types.map(heard).join(', ') || '-'}</TableCell>
              <TableCell>{t(fires[s.fires])}</TableCell>
              <TableCell className="font-mono text-xs">{s.event_type}</TableCell>
              <TableCell>
                {formatTime(s.last_run_at)} {s.last_error && <Badge variant="destructive">{t('failed')}</Badge>}
              </TableCell>
              <TableCell>
                <div className="flex justify-end gap-1">
                  <IconButton label={t('Edit')} icon={Pencil} onClick={() => setEditing(s)} />
                  <IconButton
                    label={t('Delete')}
                    icon={Trash2}
                    danger
                    disabled={remove.isPending}
                    onClick={() => ask(t('Delete {name}?', { name: s.name })).then((yes) => yes && remove.mutate(s.slug))}
                  />
                </div>
              </TableCell>
              <TableCell>
                <Switch
                  aria-label={s.name}
                  checked={s.enabled}
                  disabled={enable.isPending}
                  onCheckedChange={(enabled) => enable.mutate({ s, enabled })}
                />
              </TableCell>
            </TableRow>
          ))}
        </TableBody>
      </Table>
      {sentinels.data?.length === 0 && <Empty>{t('No sentinels yet. A sentinel runs a script on each event and tells you when something changes.')}</Empty>}
      {editing && (
        <SentinelForm
          sentinel={editing === 'new' ? undefined : editing}
          onSaved={() => {
            refresh()
            toast.success(t('Sentinel saved'))
            setEditing(undefined)
          }}
          onClose={() => setEditing(undefined)}
        />
      )}
    </>
  )
}

type TestResult = { output: string; log: string; error?: string }

function SentinelForm(props: { sentinel?: Sentinel; onSaved: () => void; onClose: () => void }) {
  const { sentinel } = props
  const client = useQueryClient()
  const [code, setCode] = useState(sentinel?.code ?? t(example))
  const [secrets, setSecrets] = useState(sentinel?.secrets ?? [])
  const [slug, setSlug] = useState('')
  const [type, setType] = useState(sentinel?.event_type ?? '')
  const agents = useQuery({ queryKey: ['agents'], queryFn: () => api<Agent[]>('GET', '/agents') })
  const typeOrDefault = type || 'sentinel.' + (sentinel?.slug ?? slug)
  const names = (agents.data ?? [])
    .filter((a) => a.enabled && a.event_types.some((p) => matchesType(typeOrDefault, p)))
    .map((a) => a.name)
  const receivers =
    t('Empty: sentinel.<slug>.') +
    ' ' +
    (names.length ? t('Goes to: {names}', { names: names.join(', ') }) : t('No active agent subscribed to this type yet.'))
  const wallets = useQuery({ queryKey: ['wallets'], queryFn: () => api<Wallet[]>('GET', '/wallets') })
  // The keys of every wallet, and those chosen that are gone, to let go of.
  const there = wallets.data?.flatMap((w) => w.secrets.map((s) => ({ key: `${w.slug}/${s.key}`, says: `${w.name} · ${s.key}` }))) ?? []
  const keys = [...there, ...(wallets.data ? secrets.filter((s) => !there.some((k) => k.key === s)).map((key) => ({ key, says: t('{name} (deleted)', { name: key }) })) : [])]
  // With many keys, those chosen are shown, and the others when looked for.
  const [words, setWords] = useState('')
  const many = keys.length > 12
  const shown = many ? keys.filter((k) => secrets.includes(k.key) || (words.trim() && saysIt(`${k.says} ${k.key}`, words))) : keys
  const save = useMutation({
    mutationFn: ({ slug, event_types, ...rest }: Record<string, string>) => {
      const fields = { ...rest, code, secrets, event_types: event_types.split(/[\s,]+/).filter(Boolean) }
      return sentinel
        ? api('PUT', '/sentinels/' + sentinel.slug, { ...fields, enabled: sentinel.enabled })
        : api('POST', '/sentinels', { ...fields, slug })
    },
    onSuccess: props.onSaved,
  })
  const test = useMutation({
    mutationFn: () => api<TestResult>('POST', '/sentinels/test', { slug: sentinel?.slug, code, secrets }),
  })
  const forget = useMutation({
    mutationFn: () => api('DELETE', `/sentinels/${sentinel?.slug}/state`),
    onSuccess: () => {
      client.invalidateQueries({ queryKey: ['sentinels'] })
      toast.success(t('Last output forgotten: the next one will only be stored'))
    },
  })
  return (
    <FormDialog
      title={sentinel ? sentinel.name : t('New sentinel')}
      submit={t('Save')}
      pending={save.isPending}
      onSubmit={save.mutate}
      onClose={props.onClose}
      wide
    >
      <NameSlug isNew={!sentinel} name={sentinel?.name} slugHint={t("Identifies the sentinel and doesn't change later.")} onSlug={setSlug} />
      <Field label={t('Description (optional)')}>
        <Input name="description" defaultValue={sentinel?.description} />
      </Field>
      <Field
        label={t('Listens to')}
        info={t('The events that make it run, of anyone or of one person or agent only. Takes *, as in cron.*.')}
      >
        <Listens listens={sentinel?.event_types} required />
      </Field>
      <Field
        label={t('Fires when')}
        hint={t('Changes: compares with the last output; the 1st time it only stores it. An empty output never fires.')}
      >
        <NativeSelect name="fires" className="w-full" defaultValue={sentinel?.fires ?? 'change'}>
          {Object.entries(fires).map(([value, name]) => (
            <NativeSelectOption key={value} value={value}>
              {t(name)}
            </NativeSelectOption>
          ))}
        </NativeSelect>
      </Field>
      <Field label={t('Type of the event it creates')} hint={receivers}>
        <Input
          name="event_type"
          value={type}
          onChange={(e) => setType(e.target.value)}
          placeholder={'sentinel.' + (sentinel?.slug ?? (slug || '<slug>'))}
          pattern="[a-z0-9][a-z0-9._\-]*"
        />
      </Field>
      <div className="grid gap-1.5">
        <span className="text-sm leading-none font-medium">{t('Keys it reads')}</span>
        {many && (
          <Input
            type="search"
            className="w-full sm:w-72"
            placeholder={t('Wallet or key')}
            aria-label={t('Search the keys')}
            value={words}
            onChange={(e) => setWords(e.target.value)}
            onKeyDown={(e) => e.key === 'Enter' && e.preventDefault()}
          />
        )}
        <div role="group" aria-label={t('Keys it reads')} className="flex flex-wrap gap-2">
          {shown.map(({ key, says }) => (
            <Choice key={key} selected={secrets.includes(key)} onClick={() => setSecrets(toggle(secrets, key))}>
              {says}
            </Choice>
          ))}
          {wallets.data && keys.length === 0 && <p className="text-sm text-muted-foreground">{t('No keys yet: save them in Wallets.')}</p>}
          {many && words.trim() && !shown.some((k) => !secrets.includes(k.key)) && <p className="text-sm text-muted-foreground">{t('Nothing found.')}</p>}
        </div>
      </div>
      <div className="grid gap-1.5">
        <span className="text-sm leading-none font-medium">{t('Code')}</span>
        <Suspense fallback={<div className="h-64 rounded-lg border bg-muted" />}>
          <CodeEditor label={t('Code')} value={code} onChange={setCode} />
        </Suspense>
        <p className="text-xs text-muted-foreground">
          {t("TypeScript or JavaScript, on Deno. It only reaches the internet: no disk, local network or variables. Packages: import x from 'npm:package@1'.")}
        </p>
      </div>
      <div className="grid gap-2">
        <div className="flex flex-wrap gap-2">
          <Button type="button" variant="outline" disabled={test.isPending} onClick={() => test.mutate()}>
            {test.isPending ? t('Running...') : t('Test')}
          </Button>
          {sentinel?.last_output != null && (
            <Button type="button" variant="outline" disabled={forget.isPending} onClick={() => forget.mutate()}>
              {t('Forget last output')}
            </Button>
          )}
        </div>
        <p className="text-xs text-muted-foreground">
          {t('Test runs the code above with a test event, without saving anything or creating an event.')}
        </p>
        {test.data && <TestOutput result={test.data} />}
      </div>
      {sentinel && (
        <>
          {sentinel.last_output != null && <Output title={t('Last output')} text={sentinel.last_output || t('(empty output)')} />}
          {sentinel.last_log && <Output title={t('What it printed last time')} text={sentinel.last_log} />}
        </>
      )}
    </FormDialog>
  )
}

function TestOutput({ result }: { result: TestResult }) {
  return (
    <>
      {result.error ? (
        <Output title={t('Error')} text={result.error} error />
      ) : (
        <Output title={t('Output')} text={result.output || t("(empty: doesn't fire)")} />
      )}
      {result.log && <Output title={t('What it printed')} text={result.log} />}
    </>
  )
}

function Output({ title, text, error }: { title: string; text: string; error?: boolean }) {
  return (
    <div className="grid gap-1">
      <span className="text-sm font-medium">{title}</span>
      <pre
        className={`max-h-60 overflow-auto rounded-xl border bg-muted p-3 text-xs whitespace-pre-wrap ${error ? 'text-destructive' : ''}`}
      >
        {text}
      </pre>
    </div>
  )
}

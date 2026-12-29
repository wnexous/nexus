import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { ChevronRight, Copy, CopyPlus, CornerLeftUp, Download, Ellipsis, FilePlus, FileText, Folder, FolderInput, FolderOpen, FolderPlus, Globe, Link2, Link2Off, Pencil, PencilLine, Plus, Search as SearchIcon, Trash2, Upload, X } from 'lucide-react'
import { createContext, useContext, useRef, useState, type ReactNode } from 'react'
import { Link, type To, useNavigate, useSearchParams } from 'react-router'
import { toast } from 'sonner'
import { Empty, Field, FormDialog } from '@/components/form'
import { IconButton } from '@/components/icon-button'
import { Picture } from '@/components/viewer'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { ContextMenu, DropdownMenu, type MenuAction } from '@/components/ui/menu'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { Textarea } from '@/components/ui/textarea'
import { api, type Dir, type PublicFile } from '@/lib/api'
import { locale, t, tn } from '@/lib/i18n'
import { saveFile } from '@/lib/viewer'
import { Cancelled, fileSize, maxUpload, upload as send, useUploads } from '@/lib/uploads'
import { cn } from '@/lib/utils'
import { ask } from '@/components/confirm'

const maxEntries = 500 // like the server

type FileData = { content: string; author: string; version: string }

// What a browser is: where it starts, what it calls that place, which files
// go in a prompt, and if files can be made public.
type Place = {
  root: string // a folder ending in /, like files/ or a memory's
  label: string
  inPrompt: (path: string) => boolean
  share: boolean
  href: (dir: string, file?: string, isNew?: boolean) => To
}

const PlaceContext = createContext<Place | null>(null)
const usePlace = () => useContext(PlaceContext)!

export function filePath(path: string) {
  return '/files/' + path.split('/').map(encodeURIComponent).join('/')
}

// The files of a folder that are part of the agents' prompts, as the server
// knows them, to suggest when one is missing.
function promptFiles(dir: string) {
  if (/^memory\/[^/]+\/$/.test(dir)) return ['MEMORY.md']
  if (/^files\/skills\/[^/]+\/$/.test(dir)) return ['SKILL.md']
  return []
}

// name is the last part of a path, without the / of a folder.
function name(path: string) {
  return path.replace(/\/$/, '').split('/').pop()!
}

// parent is the folder a path is in: "" for the top.
function parent(path: string) {
  return path.replace(/[^/]*\/?$/, '')
}

function time(iso: string) {
  return new Date(iso).toLocaleString(locale(), { dateStyle: 'short', timeStyle: 'short' })
}

// The full address of a public link, which the server may give as a path.
export const publicLink = (url: string) => new URL(url, window.location.origin).href

// FileBrowser shows a folder of the files as a bucket of its own: its
// folders and files, to open, write, send, rename, move, copy and delete,
// from root down, by the right button or the ⋯ of each row. The folder and
// the open file are in the address, so going back works.
export function FileBrowser(props: {
  root: string
  label: string
  inPrompt?: (path: string) => boolean
  share?: boolean
  narrow?: boolean // a file opens under the list, not beside it
  info?: ReactNode // the (i) of the page it is on
}) {
  const [params] = useSearchParams()
  const navigate = useNavigate()
  const asked = params.get('dir') ?? props.root
  const dir = asked.startsWith(props.root) ? asked : props.root
  const file = params.get('file') ?? undefined
  const place: Place = {
    root: props.root,
    label: props.label,
    inPrompt: props.inPrompt ?? (() => false),
    share: !!props.share,
    // Keeps what else is in the address, like the memory that is open.
    href: (dir, file, isNew) => {
      const next = new URLSearchParams(params)
      for (const key of ['dir', 'file', 'new']) next.delete(key)
      if (dir && dir !== props.root) next.set('dir', dir)
      if (file) next.set('file', file)
      if (isNew) next.set('new', '1')
      return { search: next.toString() }
    },
  }
  const [creating, setCreating] = useState(false)
  const [asking, setAsking] = useState<Question>()
  const [dropping, setDropping] = useState(false)
  const list = useQuery({
    queryKey: ['files', dir],
    queryFn: () => api<Dir>('GET', '/files?' + new URLSearchParams({ dir })),
    refetchInterval: 10_000, // agents change them
  })
  const shown = list.data && {
    ...list.data,
    files: list.data.files.filter((f) => name(f.path) !== keep),
  }
  const shared = usePublic(place.share)
  const client = useQueryClient()
  const changed = () => {
    client.invalidateQueries({ queryKey: ['files'] })
    client.invalidateQueries({ queryKey: ['memories'] })
    client.invalidateQueries({ queryKey: ['public'] })
  }
  // Media goes as it is, which the JSON of a text file can't carry.
  const picker = useRef<HTMLInputElement>(null)
  const upload = useMutation({
    mutationFn: async ({ picked, to }: { picked: File[]; to: string }) => {
      for (const one of picked) {
        if (one.size > maxUpload) throw new Error(t('{name} is over 5 GB, the most a file can have', { name: one.name }))
      }
      let sent = 0
      for (const one of picked) {
        try {
          await send(to + one.name, one, { name: one.name })
          sent++
          changed()
        } catch (e) {
          if (!(e instanceof Cancelled)) throw new Error(`${one.name}: ${e instanceof Error ? e.message : e}`)
        }
      }
      return sent
    },
    onSuccess: (n) => n > 0 && toast.success(tn(n, 'File uploaded', '{n} files uploaded')),
    onSettled: changed,
  })
  const act = useMutation({
    mutationFn: (job: () => Promise<string>) => job(),
    onSuccess: (done) => done && toast.success(done),
    onSettled: changed,
  })
  const relative = (path: string) => path.slice(props.root.length)
  const open = (path: string) => navigate(place.href(dir, path))

  // What can be done with a file, or a folder, ending in /.
  const actionsFor = (path: string): MenuAction[] => {
    const isFolder = path.endsWith('/')
    const base = name(path)
    const here = parent(path)
    const pub = shared.data?.find((p) => p.path === path)
    const move = (to: string, done: string) =>
      act.mutate(async () => {
        await api('POST', '/file-moves', { from: path, to })
        if (file === path || (isFolder && file?.startsWith(path))) navigate(place.href(dir), { replace: true })
        return done
      })
    return [
      { label: t('Open'), icon: isFolder ? FolderOpen : FileText, onSelect: () => navigate(isFolder ? place.href(path) : place.href(dir, path)) },
      'separator',
      {
        label: t('Rename'),
        icon: PencilLine,
        onSelect: () =>
          setAsking({
            title: t('Rename {name}', { name: base }),
            label: t('Name'),
            value: base,
            submit: t('Rename'),
            check: (v) => (v.includes('/') ? t('The name has no /: to take it to another folder, use Move') : ''),
            then: (v) => v !== base && move(here + v + (isFolder ? '/' : ''), t('Renamed')),
          }),
      },
      {
        label: t('Move'),
        icon: FolderInput,
        onSelect: () =>
          setAsking({
            title: t('Move {name}', { name: base }),
            label: t('To folder'),
            value: relative(here),
            hint: t('The destination folder, from {place}/: like deliveries/2026/. Empty is the top. If it does not exist, it is created.', {
              place: props.label,
            }),
            submit: t('Move'),
            then: (v) => {
              const to = v.trim().replace(/^\/+/, '').replace(/\/*$/, v.trim() ? '/' : '')
              if (props.root + to !== here) move(props.root + to + base + (isFolder ? '/' : ''), t('Moved'))
            },
          }),
      },
      {
        label: t('Duplicate'),
        icon: CopyPlus,
        onSelect: () =>
          act.mutate(async () => {
            await api('POST', '/file-copies', { from: path, to: here + copyName(base) + (isFolder ? '/' : '') })
            return t('Duplicated')
          }),
      },
      ...(isFolder
        ? []
        : [
            { label: t('Download'), icon: Download, onSelect: () => saveFile({ file: path }) },
            ...(place.share
              ? pub
                ? [
                    { label: t('Copy the public link'), icon: Link2, onSelect: () => copy(publicLink(pub.url), t('Link copied')) },
                    {
                      label: t('Stop sharing'),
                      icon: Link2Off,
                      onSelect: () =>
                        act.mutate(async () => {
                          await api('DELETE', '/public/' + pub.token)
                          return t('No longer public')
                        }),
                    },
                  ]
                : [
                    {
                      label: t('Make public'),
                      icon: Globe,
                      onSelect: () =>
                        ask(t('Share {name} publicly? Anyone with the link can open it, without logging in to Nexus.', { name: base }), { keep: true }).then((yes) => yes && act.mutate(async () => {
                          const made = await api<PublicFile>('POST', '/public', { path })
                          await copy(publicLink(made.url))
                          return t('Public: the link was copied')
                        })),
                    },
                  ]
              : []),
          ]),
      { label: t('Copy the path'), icon: Copy, onSelect: () => copy(path, t('Path copied')) },
      'separator',
      {
        label: t('Delete'),
        icon: Trash2,
        danger: true,
        onSelect: () =>
          ask(
            isFolder
              ? t('Delete the folder {name}, with everything in it? There is no undo.', { name: base })
              : t('Delete {name}? There is no undo.', { name: base }),
          ).then((yes) => yes && act.mutate(async () => {
            if (isFolder) {
              const gone = await api<{ files: number }>('DELETE', '/folders/' + path.split('/').map(encodeURIComponent).join('/'))
              if (file?.startsWith(path)) navigate(place.href(dir), { replace: true })
              return tn(gone.files, 'Folder deleted, with 1 file', 'Folder deleted, with {n} files')
            }
            await api('DELETE', filePath(path))
            if (file === path) navigate(place.href(dir), { replace: true })
            return t('Deleted')
          })),
      },
    ]
  }
  // What can be done in the folder itself.
  const here: MenuAction[] = [
    { label: t('New folder'), icon: FolderPlus, onSelect: () => newFolder() },
    { label: t('New file'), icon: FilePlus, onSelect: () => setCreating(true) },
    { label: t('Upload files'), icon: Upload, onSelect: () => picker.current?.click() },
  ]
  const newFolder = () =>
    setAsking({
      title: t('New folder'),
      label: t('Name'),
      value: '',
      hint: t('It goes in {path}.', { path: `${props.label}/${relative(dir)}` }),
      submit: t('Create'),
      check: (v) => (v.includes('/') ? t('Just one name, without /') : list.data?.folders.includes(dir + v + '/') ? t('It already exists') : ''),
      then: (v) =>
        act.mutate(async () => {
          // A folder exists while it has a file: an empty one keeps it.
          await api('PUT', filePath(dir + v + '/' + keep), { content: '', version: '' })
          navigate(place.href(dir + v + '/'))
          return ''
        }),
    })
  const busy = act.isPending // files go on their own, and don't hold the rest
  return (
    <PlaceContext.Provider value={place}>
      <div className="mb-4 flex flex-wrap items-start justify-between gap-2">
        <Search dir={dir} />
        <div className="ml-auto flex items-center gap-1">
          {props.info}
          <input
            ref={picker}
            type="file"
            multiple
            className="hidden"
            onChange={(e) => {
              const picked = [...(e.target.files ?? [])]
              if (picked.length) upload.mutate({ picked, to: dir })
              e.target.value = ''
            }}
          />
          <IconButton label={t('New folder')} icon={FolderPlus} disabled={busy} onClick={newFolder} />
          <IconButton
            label={t('Upload files to this folder')}
            hint={t(
              'Uploads files from the computer to this folder, or drag them onto the list: image, video, PDF, anything, up to 5 GB each. Replaces what has the same name.',
            )}
            icon={Upload}
            onClick={() => picker.current?.click()}
          />
          <Button variant="outline" onClick={() => setCreating(true)}>
            <Plus /> {t('New file')}
          </Button>
        </div>
      </div>
      <Path dir={dir} />
      <Uploads />
      {creating && <NewFile dir={dir} taken={list.data?.files.map((f) => f.path) ?? []} onClose={() => setCreating(false)} />}
      {asking && <Ask question={asking} onClose={() => setAsking(undefined)} />}
      <div className={cn('grid gap-4', file && !props.narrow && 'lg:grid-cols-2')}>
        <ContextMenu actions={here}>
          <div
            className={cn('min-h-40 min-w-0 rounded-[var(--radius-card)] transition-shadow', file && 'hidden lg:block', dropping && 'ring-2 ring-paper-dim')}
            onDragOver={(e) => {
              if (!e.dataTransfer.types.includes('Files')) return
              e.preventDefault()
              setDropping(true)
            }}
            onDragLeave={() => setDropping(false)}
            onDrop={(e) => {
              e.preventDefault()
              setDropping(false)
              const picked = [...e.dataTransfer.files]
              if (picked.length) upload.mutate({ picked, to: dir })
            }}
          >
            <Table data-compact>
              <TableHeader>
                <TableRow>
                  <TableHead>{t('Name')}</TableHead>
                  <TableHead className="text-right">{t('Size')}</TableHead>
                  <TableHead className="hidden text-right sm:table-cell">{t('Changed on')}</TableHead>
                  <TableHead className="w-10" />
                </TableRow>
              </TableHeader>
              <TableBody>
                {dir !== props.root && (
                  <TableRow>
                    <TableCell colSpan={4}>
                      <Link to={place.href(parent(dir))} className="flex items-center gap-2 text-muted-foreground hover:underline">
                        <CornerLeftUp className="size-4" /> ..
                      </Link>
                    </TableCell>
                  </TableRow>
                )}
                {shown?.folders.map((folder) => (
                  <ContextMenu key={folder} actions={actionsFor(folder)} onContextMenu={(e) => e.stopPropagation()}>
                    <TableRow>
                      <TableCell colSpan={3}>
                        <Link to={place.href(folder)} className="flex items-center gap-2 font-medium hover:underline">
                          <Folder className="size-4 shrink-0 text-muted-foreground" />
                          <span className="break-all">{name(folder)}</span>
                        </Link>
                      </TableCell>
                      <TableCell className="text-right">
                        <More actions={actionsFor(folder)} label={name(folder)} />
                      </TableCell>
                    </TableRow>
                  </ContextMenu>
                ))}
                {shown?.files.map((f) => (
                  <ContextMenu key={f.path} actions={actionsFor(f.path)} onContextMenu={(e) => e.stopPropagation()}>
                    <TableRow data-state={f.path === file ? 'selected' : undefined} onDoubleClick={() => open(f.path)}>
                      <TableCell className="whitespace-normal">
                        <Link to={place.href(dir, f.path)} className="flex items-center gap-2 hover:underline">
                          <FileText className="size-4 shrink-0 text-muted-foreground" />
                          <span className="break-all">{name(f.path)}</span>
                          {place.inPrompt(f.path) && <Badge variant="outline">{t('in the prompt')}</Badge>}
                          {shared.data?.some((p) => p.path === f.path) && <Globe className="size-3.5 shrink-0 text-paper-dim" aria-label={t('public')} />}
                        </Link>
                      </TableCell>
                      <TableCell className="text-right text-muted-foreground">
                        {fileSize(f.size)}
                      </TableCell>
                      <TableCell className="hidden text-right text-muted-foreground sm:table-cell">{time(f.modified)}</TableCell>
                      <TableCell className="text-right">
                        <More actions={actionsFor(f.path)} label={name(f.path)} />
                      </TableCell>
                    </TableRow>
                  </ContextMenu>
                ))}
              </TableBody>
            </Table>
            {list.isError && <p className="py-4 text-sm text-destructive">{list.error.message}</p>}
            {shown && shown.folders.length + shown.files.length === 0 && <Empty>{t('Empty folder. Drag files here, or right-click.')}</Empty>}
            {list.data?.more && <p className="py-4 text-center text-sm text-muted-foreground">{t('Showing only the first {n}.', { n: maxEntries })}</p>}
          </div>
        </ContextMenu>
        {file && <FileView key={file + params.has('new')} path={file} dir={dir} isNew={params.has('new')} />}
      </div>
    </PlaceContext.Provider>
  )
}

// Uploads are the files on their way, each with how much went and a way to
// give it up. data-unsent keeps the window from being put to rest.
function Uploads() {
  const list = useUploads()
  if (list.length === 0) return null
  return (
    <div data-unsent className="glass mb-3 grid gap-2.5 px-3 py-2.5 text-sm">
      {list.map((u) => {
        const percent = Math.floor((100 * u.sent) / u.size)
        return (
          <div key={u.id} className="flex items-center gap-2">
            <div className="grid min-w-0 flex-1 gap-1.5">
              <div className="flex items-baseline justify-between gap-3">
                <span className="truncate">{u.name}</span>
                <span className="shrink-0 text-xs text-muted-foreground tabular-nums">
                  {t('{sent} of {size}', { sent: fileSize(u.sent), size: fileSize(u.size) })} · {percent}%
                </span>
              </div>
              <div className="h-1 overflow-hidden rounded-full bg-ink-3" role="progressbar" aria-label={u.name} aria-valuenow={percent} aria-valuemin={0} aria-valuemax={100}>
                <div className="h-full rounded-full bg-paper" style={{ width: `${percent}%` }} />
              </div>
            </div>
            <IconButton label={t('Cancel {name}', { name: u.name })} icon={X} onClick={u.cancel} />
          </div>
        )
      })}
      <p className="text-xs text-muted-foreground">{t('Keep this window open until it ends.')}</p>
    </div>
  )
}

// keep is the empty file that keeps a folder that has nothing else.
const keep = '.keep'

// copyName is the name of a copy: "a.md" gives "a (cópia).md".
function copyName(base: string) {
  const dot = base.lastIndexOf('.')
  return dot > 0 ? t('{name} (copy)', { name: base.slice(0, dot) }) + base.slice(dot) : t('{name} (copy)', { name: base })
}

function copy(text: string, done?: string) {
  return (navigator.clipboard?.writeText(text) ?? Promise.reject()).then(
    () => done && toast.success(done),
    () => toast.error(t("Couldn't copy: {text}", { text })),
  )
}


// More is the ⋯ of a row: the same actions as its right button.
function More({ actions, label }: { actions: MenuAction[]; label: string }) {
  return (
    <DropdownMenu actions={actions}>
      <Button size="icon-sm" variant="ghost" aria-label={t('Actions for {name}', { name: label })} onClick={(e) => e.stopPropagation()}>
        <Ellipsis />
      </Button>
    </DropdownMenu>
  )
}

// A question with one answer, like a new name.
type Question = {
  title: string
  label: string
  value: string
  hint?: string
  submit: string
  check?: (value: string) => string // what is wrong with it, or ""
  then: (value: string) => unknown
}

function Ask({ question: q, onClose }: { question: Question; onClose: () => void }) {
  return (
    <FormDialog
      title={q.title}
      submit={q.submit}
      pending={false}
      onClose={onClose}
      onSubmit={({ value }) => {
        const v = value.trim()
        const wrong = q.check?.(v)
        if (wrong) return toast.error(wrong)
        onClose()
        q.then(v)
      }}
    >
      <Field label={q.label} hint={q.hint}>
        <Input
          name="value"
          defaultValue={q.value}
          required={!q.hint}
          autoFocus
          autoComplete="off"
          className="font-mono"
          onFocus={(e) => {
            // The name without its extension, ready to change.
            const dot = e.target.value.lastIndexOf('.')
            e.target.setSelectionRange(0, dot > 0 ? dot : e.target.value.length)
          }}
        />
      </Field>
    </FormDialog>
  )
}

// usePublic is the list of public files, when files can be made public.
export function usePublic(enabled = true) {
  return useQuery({ queryKey: ['public'], queryFn: () => api<PublicFile[]>('GET', '/public'), enabled })
}

type Found = {
  results: { path: string; lines: string; match: string; title?: string; author?: string; modified?: string; text: string }[]
  index: string
}
type IndexStatus = { files: number; skipped: number; waiting: number; chunks: number; with_vector: number; model: string }

// How the server rates a result, said by t where it is shown.
const matches = ['strong', 'fair', 'weak', 'has the words']

// Search finds files by what they say, in the place or in this folder.
function Search({ dir }: { dir: string }) {
  const place = usePlace()
  const [text, setText] = useState('')
  const [asked, setAsked] = useState('')
  const [here, setHere] = useState(false)
  const folder = here ? dir : place.root
  const status = useQuery({ queryKey: ['search-status'], queryFn: () => api<IndexStatus>('GET', '/search'), meta: { quiet: true }, retry: false })
  const found = useQuery({
    queryKey: ['search', asked, folder],
    queryFn: () => api<Found>('GET', '/search?' + new URLSearchParams({ q: asked, folder, limit: '10' })),
    enabled: asked !== '',
  })
  if (status.isError) return <span /> // the index isn't set up
  const s = status.data
  const results = found.data?.results ?? []
  return (
    <div className="min-w-0 flex-1 basis-full sm:basis-auto">
      <form
        className="flex flex-wrap items-center gap-2"
        onSubmit={(e) => {
          e.preventDefault()
          setAsked(text.trim())
        }}
      >
        <Input
          className="min-w-0 flex-1 sm:max-w-md"
          placeholder={
            place.root.startsWith('memory/')
              ? t('Search by what the files of {name} say', { name: place.label })
              : t('Search by what the files say: how the bakery prefers to get quotes')
          }
          aria-label={t('Search the files')}
          value={text}
          onChange={(e) => setText(e.target.value)}
        />
        <Button type="submit" variant="outline" disabled={!text.trim() || found.isFetching} aria-label={t('Search')}>
          <SearchIcon /> <span className="hidden sm:inline">{t('Search')}</span>
        </Button>
        {dir !== place.root && (
          <label className="flex items-center gap-1.5 text-sm text-muted-foreground">
            <input type="checkbox" checked={here} onChange={(e) => setHere(e.target.checked)} /> {t('only in {folder}', { folder: dir.slice(place.root.length) })}
          </label>
        )}
        {asked && (
          <IconButton
            label={t('Close the search')}
            icon={X}
            onClick={() => {
              setAsked('')
              setText('')
            }}
          />
        )}
      </form>
      {s && !place.root && (
        <p className="mt-1.5 text-xs text-muted-foreground">
          {tn(s.files, '1 file indexed in {chunks} chunks', '{n} files indexed in {chunks} chunks', { chunks: s.chunks })}
          {s.skipped > 0 && `, ${t('{n} left out', { n: s.skipped })}`}
          {s.waiting > 0 && `, ${t('{n} in line', { n: s.waiting })}`}.{' '}
          {s.model
            ? s.with_vector < s.chunks
              ? t('Search by meaning: {ready} of {chunks} chunks ready ({model}); the others, only by words.', {
                  ready: s.with_vector,
                  chunks: s.chunks,
                  model: s.model,
                })
              : t('Search by meaning and by words ({model}).', { model: s.model })
            : t('Search only by words: no meaning model is set up.')}
        </p>
      )}
      {asked && found.data && (
        <div className="mt-3 border-t">
          {results.length === 0 && <p className="border-b py-3 text-sm text-muted-foreground">{t('Nothing found. Try other words.')}</p>}
          {results.map((r) => (
            <Link key={r.path + r.lines} to={place.href(parent(r.path), r.path)} className="grid gap-1 border-b py-2.5 text-sm hover:bg-ink-2">
              <span className="flex flex-wrap items-baseline gap-x-2">
                <span className="mono text-paper">{r.path.slice(place.root.length)}</span>
                <span className="text-xs text-muted-foreground">
                  {t('lines {lines}', { lines: r.lines })} · {matches.includes(r.match) ? t(r.match) : r.match}
                  {r.author && ` · ${r.author}`}
                  {r.modified && ` · ${r.modified}`}
                </span>
              </span>
              <span className="line-clamp-2 text-paper-dim [overflow-wrap:anywhere]">{r.text}</span>
            </Link>
          ))}
          {found.data.index !== 'by meaning and words' && (
            <p className="py-2 text-xs text-muted-foreground">{t('Found only by words, without the meaning model.')}</p>
          )}
        </div>
      )}
    </div>
  )
}

// Path shows where the folder is, from the place down, each part a link.
function Path({ dir }: { dir: string }) {
  const place = usePlace()
  const parts = dir.slice(place.root.length).split('/').filter(Boolean)
  return (
    <nav aria-label={t('Folder')} className="mb-3 flex flex-wrap items-center gap-1 text-sm">
      <Link to={place.href(place.root)} className={cn('hover:underline', parts.length > 0 && 'text-muted-foreground')}>
        {place.label}
      </Link>
      {parts.map((part, i) => (
        <span key={i} className="flex items-center gap-1">
          <ChevronRight className="size-3.5 text-muted-foreground" />
          <Link
            to={place.href(place.root + parts.slice(0, i + 1).join('/') + '/')}
            className={cn('break-all hover:underline', i < parts.length - 1 && 'text-muted-foreground')}
          >
            {part}
          </Link>
        </span>
      ))}
    </nav>
  )
}

// NewFile asks for a name, which may have folders, and opens it to write.
function NewFile({ dir, taken, onClose }: { dir: string; taken: string[]; onClose: () => void }) {
  const place = usePlace()
  const navigate = useNavigate()
  const suggestions = promptFiles(dir).filter((n) => !taken.includes(dir + n))
  return (
    <FormDialog
      title={t('New file')}
      submit={t('Create')}
      pending={false}
      onClose={onClose}
      onSubmit={({ name }) => {
        const path = dir + name.trim().replace(/^\/+/, '')
        if (!name.trim() || path.endsWith('/')) return toast.error(t('Give the file a name'))
        if (taken.includes(path)) return toast.error(t('It already exists'))
        onClose()
        navigate(place.href(dir, path, true))
      }}
    >
      <Field
        label={t('Name')}
        hint={
          suggestions.length
            ? t("It goes in {path}. It may have folders, like notes/today.md. The suggested ones go into the agents' prompt.", {
                path: `${place.label}/${dir.slice(place.root.length)}`,
              })
            : t('It goes in {path}. It may have folders, like notes/today.md.', { path: `${place.label}/${dir.slice(place.root.length)}` })
        }
      >
        <Input name="name" required autoFocus list="prompt-files" className="font-mono" />
      </Field>
      <datalist id="prompt-files">
        {suggestions.map((n) => (
          <option key={n} value={n} />
        ))}
      </datalist>
    </FormDialog>
  )
}

function mediaOf(path: string): 'image' | 'audio' | 'video' | 'other' | undefined {
  const ext = path.split('.').pop()?.toLowerCase() ?? ''
  if (['jpg', 'jpeg', 'png', 'webp', 'gif'].includes(ext)) return 'image'
  if (['ogg', 'oga', 'opus', 'mp3', 'm4a', 'aac', 'wav'].includes(ext)) return 'audio'
  if (['mp4', '3gp', 'webm', 'mov'].includes(ext)) return 'video'
  if (['pdf', 'bin', 'zip', 'docx', 'xlsx', 'pptx'].includes(ext)) return 'other'
}

function FileView({ path, dir, isNew }: { path: string; dir: string; isNew: boolean }) {
  const place = usePlace()
  const client = useQueryClient()
  const navigate = useNavigate()
  const [draft, setDraft] = useState<string | undefined>(isNew ? '' : undefined) // while editing
  const media = isNew ? undefined : mediaOf(path)
  const raw = '/api' + filePath(path) + '?raw'
  const file = useQuery({
    queryKey: ['file', path],
    queryFn: () => api<FileData>('GET', filePath(path)),
    enabled: !isNew && !media,
    refetchInterval: draft === undefined ? 10_000 : false, // not while editing
  })
  const changed = () => {
    client.invalidateQueries({ queryKey: ['files'] })
    client.invalidateQueries({ queryKey: ['memories'] })
    client.invalidateQueries({ queryKey: ['public'] })
  }
  const save = useMutation({
    mutationFn: (content: string) => api<{ version: string }>('PUT', filePath(path), { content, version: isNew ? '' : file.data?.version }),
    onSuccess: () => {
      toast.success(t('File saved'))
      setDraft(undefined)
      client.invalidateQueries({ queryKey: ['file', path] })
      changed()
      if (isNew) navigate(place.href(dir, path), { replace: true })
    },
  })
  const remove = useMutation({
    mutationFn: () => api('DELETE', filePath(path)),
    onSuccess: () => {
      toast.success(t('File deleted'))
      client.removeQueries({ queryKey: ['file', path] })
      changed()
      navigate(place.href(dir), { replace: true })
    },
  })
  const label = path.slice(place.root.length)
  return (
    <section aria-label={name(path)} className="glass min-w-0">
      <div className="flex items-center justify-between gap-2 border-b border-ink-4 px-3 py-2">
        <div className="min-w-0">
          <p className="font-mono text-sm break-all">{isNew ? label : name(path)}</p>
          {isNew && <p className="text-xs text-muted-foreground">{t('New: it only exists once saved')}</p>}
          {file.data && <p className="text-xs text-muted-foreground">{t('Last changed by: {name}', { name: file.data.author || t('unknown') })}</p>}
        </div>
        <div className="flex shrink-0 items-center gap-1">
          {(media || file.isError) && <IconButton label={t('Download')} icon={Download} onClick={() => saveFile({ file: path })} />}
          {draft === undefined && (file.data || file.isError || media) && (
            <>
              {file.data && <IconButton label={t('Edit')} icon={Pencil} onClick={() => setDraft(file.data.content)} />}
              <IconButton
                label={t('Delete')}
                icon={Trash2}
                danger
                disabled={remove.isPending}
                onClick={() => ask(t('Delete {name}?', { name: name(path) })).then((yes) => yes && remove.mutate())}
              />
            </>
          )}
          <IconButton label={t('Close')} icon={X} to={place.href(dir)} />
        </div>
      </div>
      {place.share && !isNew && <Share path={path} />}
      {draft !== undefined ? (
        <form
          className="grid gap-2 p-3"
          onSubmit={(e) => {
            e.preventDefault()
            save.mutate(draft)
          }}
        >
          <Textarea aria-label={t('Content')} value={draft} onChange={(e) => setDraft(e.target.value)} autoFocus className="min-h-[50vh] font-mono text-xs" />
          <div className="flex justify-end gap-2">
            {isNew ? (
              <Button type="button" variant="ghost" asChild>
                <Link to={place.href(dir)}>{t('Cancel')}</Link>
              </Button>
            ) : (
              <Button
                type="button"
                variant="ghost"
                onClick={() => {
                  setDraft(undefined)
                  file.refetch() // someone may have changed it meanwhile
                }}
              >
                {t('Cancel')}
              </Button>
            )}
            <Button type="submit" disabled={save.isPending}>
              {t('Save')}
            </Button>
          </div>
        </form>
      ) : media ? (
        <div className="p-3">
          {media === 'image' && (
            <Picture file={path} className="rounded">
              <img src={raw} alt={name(path)} className="max-h-[70vh] max-w-full rounded" />
            </Picture>
          )}
          {media === 'audio' && <audio src={raw} controls className="w-full" />}
          {media === 'video' && <video src={raw} controls className="max-h-[70vh] max-w-full" />}
          {media === 'other' && <p className="text-sm text-muted-foreground">{t("It isn't text: download it to open it.")}</p>}
        </div>
      ) : (
        <>
          {file.isPending && <p className="p-3 text-sm text-muted-foreground">{t('Loading...')}</p>}
          {file.isError && <p className="p-3 text-sm text-destructive">{file.error.message}</p>}
          {file.data && (
            <pre className="max-h-[70vh] overflow-y-auto p-3 text-xs [overflow-wrap:anywhere] whitespace-pre-wrap">{file.data.content || t('(empty)')}</pre>
          )}
        </>
      )}
    </section>
  )
}

// Share makes a file public, with a link anyone opens without logging in,
// and stops sharing it.
function Share({ path }: { path: string }) {
  const client = useQueryClient()
  const list = usePublic()
  const shared = list.data?.find((p) => p.path === path)
  const done = () => client.invalidateQueries({ queryKey: ['public'] })
  const make = useMutation({
    mutationFn: () => api<PublicFile>('POST', '/public', { path }),
    onSuccess: (p) => {
      done()
      navigator.clipboard?.writeText(publicLink(p.url)).then(
        () => toast.success(t('Public: the link was copied')),
        () => toast.success(t('Public')),
      )
    },
  })
  const stop = useMutation({ mutationFn: (token: string) => api('DELETE', '/public/' + token), onSuccess: done })
  if (!list.data) return null
  return (
    <div className="flex min-h-11 items-center gap-2 border-b border-ink-4 px-3 py-1.5 text-sm">
      <Globe className={cn('size-4 shrink-0', shared ? 'text-paper' : 'text-muted-foreground')} />
      {shared ? (
        <>
          <a href={publicLink(shared.url)} target="_blank" rel="noreferrer" className="mono min-w-0 flex-1 truncate text-paper hover:underline">
            {publicLink(shared.url)}
          </a>
          <IconButton
            label={t('Copy the link')}
            icon={Copy}
            onClick={() => navigator.clipboard?.writeText(publicLink(shared.url)).then(() => toast.success(t('Link copied')))}
          />
          <IconButton label={t('Stop sharing')} icon={Link2Off} danger disabled={stop.isPending} onClick={() => stop.mutate(shared.token)} />
        </>
      ) : (
        <>
          <span className="min-w-0 flex-1 text-muted-foreground">{t('Only people who log in to Nexus see it.')}</span>
          <Button
            variant="outline"
            size="sm"
            disabled={make.isPending}
            onClick={() =>
              ask(t('Share {name} publicly? Anyone with the link can open it, without logging in to Nexus.', { name: name(path) }), { keep: true }).then(
                (yes) => yes && make.mutate(),
              )
            }
          >
            {t('Make public')}
          </Button>
        </>
      )}
    </div>
  )
}

import { Copy, Globe, Link2Off } from 'lucide-react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { Link, useSearchParams } from 'react-router'
import { toast } from 'sonner'
import { FileBrowser, publicLink, usePublic } from '@/components/file-browser'
import { PageTitle } from '@/components/form'
import { IconButton } from '@/components/icon-button'
import { api, memoryOf, workDir } from '@/lib/api'
import { locale, T, t } from '@/lib/i18n'
import { cn } from '@/lib/utils'

// Files is Arquivos, the folder files/: the files of work, which can be made
// public with a link. Memory, memory/, isn't here: it is on the Memórias page.
export default function Files() {
  const [params] = useSearchParams()
  const dir = params.get('dir') ?? ''
  const memory = memoryOf(dir)
  return (
    <>
      <PageTitle title={t('Files')} info={<About />} />
      {memory ? (
        <p className="text-sm text-muted-foreground">
          <T
            text="{dir} is memory: it is in {link}."
            vars={{ dir }}
            nodes={{
              link: (
                <Link to={{ pathname: '/memories', search: new URLSearchParams({ m: memory }).toString() }} className="text-paper underline">
                  {t('Memories')}
                </Link>
              ),
            }}
          />
        </p>
      ) : (
        <FileBrowser root={workDir} label={t('files')} share />
      )}
      <Public />
    </>
  )
}

// Public lists the files with a link, to copy or stop sharing.
function Public() {
  const client = useQueryClient()
  const list = usePublic()
  const stop = useMutation({
    mutationFn: (token: string) => api('DELETE', '/public/' + token),
    onSuccess: () => client.invalidateQueries({ queryKey: ['public'] }),
  })
  if (!list.data?.length) return null
  return (
    <section className="mt-8">
      <h2 className="label-caps mb-2 text-muted-foreground">{t('Public files')}</h2>
      <ul className="glass-list">
        {list.data.map((p) => (
          <li key={p.token} className="flex min-h-12 min-w-0 items-center gap-2 py-2 text-sm">
            <Globe className={cn('size-4 shrink-0', p.exists ? 'text-paper' : 'text-muted-foreground')} />
            <span className="min-w-0 flex-1">
              <Link
                to={{ search: new URLSearchParams({ dir: p.path.replace(/[^/]*$/, ''), file: p.path }).toString() }}
                className="mono block truncate text-paper hover:underline"
              >
                {p.path}
              </Link>
              <span className="block truncate text-xs text-muted-foreground">
                {p.exists
                  ? t('by {name}, on {date}', { name: p.made_by, date: new Date(p.created_at).toLocaleDateString(locale()) })
                  : t("the file no longer exists: the link doesn't open")}
              </span>
            </span>
            {p.exists && (
              <IconButton
                label={t('Copy the link')}
                icon={Copy}
                onClick={() => navigator.clipboard?.writeText(publicLink(p.url)).then(() => toast.success(t('Link copied')))}
              />
            )}
            <IconButton label={t('Stop sharing')} icon={Link2Off} danger disabled={stop.isPending} onClick={() => stop.mutate(p.token)} />
          </li>
        ))}
      </ul>
    </section>
  )
}

function About() {
  return (
    <>
      <p>
        <strong>{t('What it is.')}</strong>{' '}
        {t(
          'The work files: what you and the agents make to deliver or share, like images, PDFs, reports and documents. They are in the folder files/. Agents and people read, write and delete in any folder of it.',
        )}
      </p>
      <p>
        <strong>{t('Actions.')}</strong>{' '}
        {t(
          'Right-click a file or folder (or its ⋯, or a long press on a phone): open, rename, move, duplicate, download, make public, copy the path, delete. Right-click an empty spot: new folder, new file, upload files. You can drag files from the computer onto the list. Moving or duplicating a folder takes everything in it, up to 2000 files, and nothing is replaced: if a file already exists at the destination, nothing happens.',
        )}
      </p>
      <p>
        <strong>{t('Public files.')}</strong>{' '}
        {t(
          'Open a file and tap "Make public": it gets a link anyone can open, without logging in to Nexus. Agents can too (POST /api/public). "Stop sharing" undoes it. Deleting or moving the file through Nexus removes the link; a new file in the same place is not public. An HTML page is downloaded, not opened.',
        )}
      </p>
      <p>
        <strong>{t("Memory isn't here.")}</strong>{' '}
        {t(
          'It is in the folder memory/, in Memories. Memory is never public: copy here what you want to share. Names that look like secrets (.env, *.key, *.pem, id_*) are not either.',
        )}
      </p>
      <p>
        <strong>{t('Limits.')}</strong>{' '}
        {t(
          'Each text file can be up to 100 KB, and a file of any type up to 20 MB. Search finds files by what they say, in chunks of up to about 1,200 characters, and agents use the same search (tool fs_search). Left out of search: what is not text, the folder files/tmp/, names that look like secrets, files over 1 MB and data (.json, .csv, .log) over 20 KB.',
        )}
      </p>
    </>
  )
}

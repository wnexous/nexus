import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Download, FolderOpen, Plus, Trash2 } from 'lucide-react'
import { useState } from 'react'
import { useNavigate } from 'react-router'
import { toast } from 'sonner'
import { Empty, Field, FormDialog, PageTitle } from '@/components/form'
import { IconButton } from '@/components/icon-button'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { Textarea } from '@/components/ui/textarea'
import { api, type Skill } from '@/lib/api'
import { T, t, tn } from '@/lib/i18n'
import { ask } from '@/components/confirm'

export default function Skills() {
  const client = useQueryClient()
  const navigate = useNavigate()
  const [creating, setCreating] = useState(false)
  const [importing, setImporting] = useState(false)
  const skills = useQuery({ queryKey: ['skills'], queryFn: () => api<Skill[]>('GET', '/skills') })
  const done = () => client.invalidateQueries({ queryKey: ['skills'] })
  const create = useMutation({
    mutationFn: (fields: Record<string, string>) => api('POST', '/skills', fields),
    onSuccess: () => {
      done()
      setCreating(false)
      toast.success(t('Skill created'))
    },
  })
  const load = useMutation({
    mutationFn: (fields: Record<string, string>) => api<Skill>('POST', '/skills/import', fields),
    onSuccess: (skill) => {
      done()
      setImporting(false)
      toast.success(tn(skill.files, 'Skill {name} imported, with 1 file', 'Skill {name} imported, with {n} files', { name: skill.name }))
    },
  })
  const remove = useMutation({
    mutationFn: (name: string) => api('DELETE', '/skills/' + name),
    onSuccess: () => {
      done()
      toast.success(t('Skill deleted'))
    },
  })
  return (
    <>
      <PageTitle
        title={t('Skills')}
        info={
          <>
          <p>
            <T
              text="Skills are instructions for kinds of task, in the format of Anthropic's Agent Skills: each one is a folder {folder} in the files, with a {file} that starts with a name and a description and then has the instructions. The agent reads the other files of the folder, like scripts and references, when the instructions say so. Scripts run on an SSH server: the agent uploads them with ssh_upload and runs them with ssh."
              nodes={{
                folder: <span className="font-mono">files/skills/&lt;{t('name')}&gt;/</span>,
                file: <span className="font-mono">SKILL.md</span>,
              }}
            />
          </p>
          <p>
            <T
              text="Every agent has every skill. Its prompt lists the name and description of each one (up to 1,024 characters per description), and it reads the rest when one fits. A new or changed skill reaches open sessions along with the next events. Agents also create and improve skills, by writing in {folder}. To edit, open the folder in the files. Import copies a folder from a GitHub repository, with up to 200 files and 50 MB; without a key, GitHub allows listing folders 60 times an hour."
              nodes={{ folder: <span className="font-mono">files/skills/</span> }}
            />
          </p>
          </>
        }
      >
        <div className="flex gap-2">
          <Button variant="outline" onClick={() => setImporting(true)}>
            <Download /> {t('Import')}
          </Button>
          <Button onClick={() => setCreating(true)}>
            <Plus /> {t('New skill')}
          </Button>
        </div>
      </PageTitle>
      <Table>
        <TableHeader>
          <TableRow>
            <TableHead>{t('Name')}</TableHead>
            <TableHead>{t('Description')}</TableHead>
            <TableHead className="hidden sm:table-cell">{t('Files')}</TableHead>
            <TableHead />
          </TableRow>
        </TableHeader>
        <TableBody>
          {skills.data?.map((s) => (
            <TableRow key={s.name}>
              <TableCell className="align-top font-mono">
                {s.name}
                {s.title && <p className="font-sans text-xs text-muted-foreground">{s.title}</p>}
              </TableCell>
              <TableCell data-wide className="max-w-xl min-w-40 whitespace-normal align-top">
                {s.missing ? <Badge variant="outline">{t("no SKILL.md: agents don't see it")}</Badge> : s.description}
              </TableCell>
              <TableCell className="hidden align-top sm:table-cell">{s.files}</TableCell>
              <TableCell className="align-top">
                <div className="flex justify-end gap-1">
                  <IconButton
                    label={t('Open in Files')}
                    icon={FolderOpen}
                    onClick={() => navigate('/files?' + new URLSearchParams({ dir: `files/skills/${s.name}/` }))}
                  />
                  <IconButton
                    label={t('Delete')}
                    icon={Trash2}
                    danger
                    disabled={remove.isPending}
                    onClick={() =>
                      ask(tn(s.files, 'Delete the skill {name}, with its 1 file?', 'Delete the skill {name}, with its {n} files?', { name: s.name })).then(
                        (yes) => yes && remove.mutate(s.name),
                      )
                    }
                  />
                </div>
              </TableCell>
            </TableRow>
          ))}
        </TableBody>
      </Table>
      {skills.data?.length === 0 && <Empty>{t('No skills yet. Create one, import one from GitHub, or ask an agent to write one.')}</Empty>}
      {creating && (
        <FormDialog
          title={t('New skill')}
          submit={t('Create')}
          wide
          pending={create.isPending}
          onSubmit={create.mutate}
          onClose={() => setCreating(false)}
        >
          <Field label={t('Name')} hint={t('Lowercase letters, numbers and -, up to 64. It is the name of the folder.')}>
            <Input name="name" placeholder={t('edit-video')} pattern="[a-z0-9][a-z0-9\-]{0,63}" required autoFocus />
          </Field>
          <Field label={t('Description')} hint={t('What it does and when to use it: this is what agents see to decide.')}>
            <Textarea name="description" rows={2} required />
          </Field>
          <Field label={t('Instructions')} hint={t('The steps, in Markdown. You create extra files in the folder afterwards.')}>
            <Textarea name="instructions" rows={12} className="font-mono text-xs" />
          </Field>
        </FormDialog>
      )}
      {importing && (
        <FormDialog
          title={t('Import skill from GitHub')}
          submit={t('Import')}
          pending={load.isPending}
          onSubmit={load.mutate}
          onClose={() => setImporting(false)}
        >
          <Field label="URL" hint={t('Of a folder with SKILL.md, or of the SKILL.md itself.')}>
            <Input
              name="url"
              type="url"
              placeholder="https://github.com/anthropics/skills/tree/main/skills/pdf"
              required
              autoFocus
            />
          </Field>
          <Field label={t('Name')} hint={t("Optional: without it, the name in SKILL.md or the folder's is used.")}>
            <Input name="name" pattern="[a-z0-9][a-z0-9\-]{0,63}" />
          </Field>
        </FormDialog>
      )}
    </>
  )
}

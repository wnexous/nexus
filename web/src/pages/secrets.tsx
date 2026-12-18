import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { toast } from 'sonner'
import { Empty, Field, FormDialog, PageTitle } from '@/components/form'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { api } from '@/lib/api'
import { t } from '@/lib/i18n'
import { Pencil, Plus, Trash2 } from 'lucide-react'
import { IconButton } from '@/components/icon-button'
import { ask } from '@/components/confirm'

export default function Secrets() {
  const client = useQueryClient()
  const [editing, setEditing] = useState<string>() // empty for a new one
  const secrets = useQuery({ queryKey: ['secrets'], queryFn: () => api<string[]>('GET', '/secrets') })
  const done = (message: string) => {
    client.invalidateQueries({ queryKey: ['secrets'] })
    toast.success(message)
    setEditing(undefined)
  }
  const save = useMutation({
    mutationFn: ({ key, value }: Record<string, string>) =>
      api('PUT', '/secrets/' + encodeURIComponent(key), { value }),
    onSuccess: () => done(t('Secret saved')),
  })
  const remove = useMutation({
    mutationFn: (key: string) => api('DELETE', '/secrets/' + encodeURIComponent(key)),
    onSuccess: () => done(t('Secret deleted')),
  })

  return (
    <>
      <PageTitle
        title="Secrets"
        info={
          <>
          <p>
            {t("Values that sentinels can read, such as keys to other services. The models' keys are in Providers.")}
          </p>
          </>
        }
      >
        <Button onClick={() => setEditing('')}>
          <Plus /> {t('New secret')}
        </Button>
      </PageTitle>
      <Table>
        <TableHeader>
          <TableRow>
            <TableHead>{t('Name')}</TableHead>
            <TableHead />
          </TableRow>
        </TableHeader>
        <TableBody>
          {secrets.data?.map((key) => (
            <TableRow key={key}>
              <TableCell>{key}</TableCell>
              <TableCell>
                <div className="flex justify-end gap-1">
                  <IconButton label={t('Change value')} icon={Pencil} onClick={() => setEditing(key)} />
                  <IconButton
                    label={t('Delete')}
                    icon={Trash2}
                    danger
                    disabled={remove.isPending}
                    onClick={() => ask(t('Delete {name}?', { name: key })).then((yes) => yes && remove.mutate(key))}
                  />
                </div>
              </TableCell>
            </TableRow>
          ))}
        </TableBody>
      </Table>
      {secrets.data?.length === 0 && <Empty>{t('No secrets yet. A secret is a value that the chosen sentinels read.')}</Empty>}
      {editing !== undefined && (
        <FormDialog
          title={editing || t('New secret')}
          submit={t('Save')}
          pending={save.isPending}
          onSubmit={save.mutate}
          onClose={() => setEditing(undefined)}
        >
          <Field label={t('Name')}>
            <Input name="key" defaultValue={editing} readOnly={editing !== ''} pattern="[A-Za-z0-9_]+" required />
          </Field>
          <Field label={t('Value')} hint={t("After saving, it isn't shown again.")}>
            <Input name="value" type="password" autoComplete="off" required autoFocus={editing !== ''} />
          </Field>
        </FormDialog>
      )}
    </>
  )
}

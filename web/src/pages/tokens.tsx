import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Check, Copy, Plus, Trash2 } from 'lucide-react'
import { useState } from 'react'
import { toast } from 'sonner'
import { Empty, Field, FormDialog, PageTitle } from '@/components/form'
import { IconButton } from '@/components/icon-button'
import { Button } from '@/components/ui/button'
import { Modal } from '@/components/modal'
import { Input } from '@/components/ui/input'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { api, type Token } from '@/lib/api'
import { locale, T, t } from '@/lib/i18n'
import { ask } from '@/components/confirm'

function formatTime(time: string | null) {
  return time ? new Date(time).toLocaleString(locale(), { dateStyle: 'short', timeStyle: 'short' }) : t('never')
}

export default function Tokens() {
  const client = useQueryClient()
  const [creating, setCreating] = useState(false)
  const [created, setCreated] = useState<string>() // shown once
  const tokens = useQuery({ queryKey: ['tokens'], queryFn: () => api<Token[]>('GET', '/tokens') })
  const create = useMutation({
    mutationFn: ({ name }: Record<string, string>) => api<{ token: string }>('POST', '/tokens', { name }),
    onSuccess: ({ token }) => {
      client.invalidateQueries({ queryKey: ['tokens'] })
      setCreating(false)
      setCreated(token)
    },
  })
  const remove = useMutation({
    mutationFn: (id: number) => api('DELETE', '/tokens/' + id),
    onSuccess: () => {
      client.invalidateQueries({ queryKey: ['tokens'] })
      toast.success(t('Token deleted: it no longer works'))
    },
  })
  return (
    <>
      <PageTitle
        title={t('API tokens')}
        info={
          <>
          <p>
            <T
              text="To use the Nexus API from outside, as you: send the header {header}. What you can do is in {docs}."
              nodes={{
                header: <code className="font-mono text-xs">Authorization: Bearer &lt;token&gt;</code>,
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
        <Button onClick={() => setCreating(true)}>
          <Plus /> {t('New token')}
        </Button>
      </PageTitle>
      <Table>
        <TableHeader>
          <TableRow>
            <TableHead>{t('Name')}</TableHead>
            <TableHead>{t('Created')}</TableHead>
            <TableHead>{t('Last used')}</TableHead>
            <TableHead />
          </TableRow>
        </TableHeader>
        <TableBody>
          {tokens.data?.map((token) => (
            <TableRow key={token.id}>
              <TableCell>{token.name}</TableCell>
              <TableCell>{formatTime(token.created_at)}</TableCell>
              <TableCell>{formatTime(token.last_used_at)}</TableCell>
              <TableCell>
                <div className="flex justify-end gap-1">
                  <IconButton
                    label={t('Delete')}
                    icon={Trash2}
                    danger
                    disabled={remove.isPending}
                    onClick={() => ask(t('Delete {name}? Whoever uses this token loses access.', { name: token.name })).then((yes) => yes && remove.mutate(token.id))}
                  />
                </div>
              </TableCell>
            </TableRow>
          ))}
        </TableBody>
      </Table>
      {tokens.data?.length === 0 && <Empty>{t('No tokens yet. A token lets another program use the API as you.')}</Empty>}
      {creating && (
        <FormDialog
          title={t('New token')}
          submit={t('Create')}
          pending={create.isPending}
          onSubmit={create.mutate}
          onClose={() => setCreating(false)}
        >
          <Field label={t('Name')} hint={t('To remember where it is used.')}>
            <Input name="name" placeholder={t('n8n script')} required autoFocus />
          </Field>
        </FormDialog>
      )}
      {created && <NewToken token={created} onClose={() => setCreated(undefined)} />}
    </>
  )
}

function NewToken({ token, onClose }: { token: string; onClose: () => void }) {
  const [copied, setCopied] = useState(false)
  return (
    <Modal title={t('Token created')} onClose={onClose}>
      <p className="text-sm text-muted-foreground">{t("Copy it now: it won't show again.")}</p>
      <div className="flex items-center gap-2">
        <Input readOnly value={token} className="font-mono text-xs" onFocus={(e) => e.target.select()} />
        <IconButton
          label={copied ? t('Copied') : t('Copy')}
          icon={copied ? Check : Copy}
          onClick={() => navigator.clipboard.writeText(token).then(() => setCopied(true))}
        />
      </div>
      <Button onClick={onClose}>{t('Done')}</Button>
    </Modal>
  )
}

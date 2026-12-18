import { useMutation, useQueryClient } from '@tanstack/react-query'
import { Trash2 } from 'lucide-react'
import { useState } from 'react'
import { toast } from 'sonner'
import { IconButton } from '@/components/icon-button'
import { Button } from '@/components/ui/button'
import { Modal } from '@/components/modal'
import { type Agent, api } from '@/lib/api'
import { t, tn } from '@/lib/i18n'
import { isOpen } from '@/lib/turns'

// DeleteAgent is the button that deletes an agent, and the dialog that says
// what goes with it. An agent at work can't be deleted: its turn, and its
// commands on servers, end first.
export function DeleteAgent({ agent, onDeleted }: { agent: Pick<Agent, 'slug' | 'name' | 'turn' | 'jobs'>; onDeleted?: () => void }) {
  const client = useQueryClient()
  const [open, setOpen] = useState(false)
  const [files, setFiles] = useState(true)
  const busy = isOpen(agent.turn) || agent.jobs.length > 0
  const remove = useMutation({
    mutationFn: () => api<{ files: number }>('DELETE', '/agents/' + agent.slug, { files }),
    onSuccess: ({ files: gone }) => {
      setOpen(false)
      client.invalidateQueries({ queryKey: ['agents'] })
      client.invalidateQueries({ queryKey: ['profiles'] })
      client.invalidateQueries({ queryKey: ['engines'] })
      toast.success(
        gone
          ? tn(gone, '{name} was deleted, with 1 file', '{name} was deleted, with {n} files', { name: agent.name })
          : t('{name} was deleted', { name: agent.name }),
      )
      onDeleted?.()
    },
  })
  return (
    <>
      <IconButton
        label={t('Delete agent')}
        icon={Trash2}
        danger
        disabled={busy}
        hint={busy ? t('Working: stop its turn, and wait for its commands on servers, before deleting it') : undefined}
        onClick={() => setOpen(true)}
      />
      <Modal open={open} title={t('Delete {name}?', { name: agent.name })} size="sm" locked={remove.isPending} onClose={() => setOpen(false)}>
        <div className="grid gap-3 text-sm">
          <p>
            {t(
              'Gone with it: its conversations, turns, commands, browser and environment permissions, its alarm and its requests for approval. There is no undo.',
            )}
          </p>
          <p className="text-muted-foreground">{t('Kept: the events (only the delivery to it goes), its tasks, and what it wrote in the files of others.')}</p>
          <label className="flex items-start gap-2">
            <input type="checkbox" className="mt-0.5 size-4 accent-destructive" checked={files} onChange={(e) => setFiles(e.target.checked)} />
            <span>
              {t(
                'Also delete the memories plugged only into it, with all they hold. Those plugged into other agents stay. Unticked, all of them stay, plugged into no one.',
              )}
            </span>
          </label>
        </div>
        <div className="flex justify-end gap-2">
          <Button variant="ghost" onClick={() => setOpen(false)}>
            {t('Cancel')}
          </Button>
          <Button variant="destructive" onClick={() => remove.mutate()} disabled={remove.isPending}>
            {t('Delete')}
          </Button>
        </div>
      </Modal>
    </>
  )
}

import { Paperclip, SendHorizontal } from 'lucide-react'
import { type ReactNode, useEffect, useRef, useState } from 'react'
import { Chips, Recorder } from '@/components/attachments'
import { IconButton } from '@/components/icon-button'
import { Textarea } from '@/components/ui/textarea'
import { type Pending, pending, send } from '@/lib/attachments'
import { t } from '@/lib/i18n'
import { keepKept, readKept } from '@/lib/kept'
import { cancelUpload } from '@/lib/uploads'
import { cn } from '@/lib/utils'

// Where a person writes a message, the same in the chat and in a question:
// text, and files chosen, pasted, dropped or recorded.

// Drafts are what was written and not sent yet, for each conversation: the
// text is kept in this browser, the files while the page is open.
type Kept = { text: string; files: Pending[] }
const drafts = new Map<string, Kept>()
const draftTexts = (): Record<string, string> => {
  try {
    return JSON.parse(readKept('chat-drafts') ?? '{}')
  } catch {
    return {}
  }
}
function draftOf(key: string): Kept {
  return drafts.get(key) ?? { text: draftTexts()[key] ?? '', files: [] }
}
function keepDraft(key: string, draft: Kept) {
  drafts.set(key, draft)
  const texts = draftTexts()
  if (draft.text) texts[key] = draft.text
  else delete texts[key]
  keepKept('chat-drafts', JSON.stringify(texts))
}

export type Draft = ReturnType<typeof useDraft>

// useDraft is what is being written in a conversation. It stays when the
// conversation is left, or the page is closed, and comes back with it. Who
// uses it is drawn anew for another key.
export function useDraft(key: string) {
  const [text, setText] = useState(() => draftOf(key).text)
  const [files, setFiles] = useState<Pending[]>(() => draftOf(key).files)
  useEffect(() => keepDraft(key, { text, files }), [key, text, files])
  const add = (list: Iterable<File>) => {
    const more = [...list].map((f) => pending(f, f.name)).filter((p): p is Pending => !!p)
    if (more.length) setFiles((was) => [...was, ...more])
  }
  return {
    text,
    setText,
    files,
    add,
    push: (p: Pending) => setFiles((was) => [...was, p]),
    remove: (id: string) => {
      cancelUpload(id) // if it is on its way
      setFiles((was) =>
        was.filter((p) => {
          if (p.id === id) URL.revokeObjectURL(p.preview)
          return p.id !== id
        }),
      )
    },
    // The files go to Arquivos first, and the message names them.
    keep: async () => {
      const sent = []
      for (const p of files) sent.push((p.sent ??= await send(p)))
      return sent
    },
    // Once it was sent, even if the conversation was left meanwhile.
    clear: () => {
      keepDraft(key, { text: '', files: [] })
      setText('')
      for (const p of files) URL.revokeObjectURL(p.preview)
      setFiles([])
    },
    // What takes files that are dropped on it.
    drop: {
      onDragOver: (e: React.DragEvent) => {
        if (e.dataTransfer.types.includes('Files')) e.preventDefault()
      },
      onDrop: (e: React.DragEvent) => {
        if (!e.dataTransfer.files.length) return
        e.preventDefault()
        add(e.dataTransfer.files)
      },
    },
  }
}

// AttachButtons add files to a draft: from the device, or by voice.
export function AttachButtons({ draft, className }: { draft: Draft; className?: string }) {
  const picker = useRef<HTMLInputElement>(null)
  return (
    <>
      <input
        ref={picker}
        type="file"
        multiple
        hidden
        onChange={(e) => {
          draft.add(e.target.files ?? [])
          e.target.value = ''
        }}
      />
      <IconButton type="button" label={t('Attach files')} icon={Paperclip} className={className} onClick={() => picker.current?.click()} />
      <span className={className}>
        <Recorder onDone={draft.push} />
      </span>
    </>
  )
}

// pasting takes the files of what is pasted.
export const pasting = (draft: Draft) => (e: React.ClipboardEvent) => {
  if (!e.clipboardData.files.length) return
  e.preventDefault()
  draft.add(e.clipboardData.files)
}

// touch tells a phone or a tablet, whose keyboard has no Shift+Enter: there
// Enter breaks the line, and only the button sends.
const touch = () => window.matchMedia('(pointer: coarse)').matches

// Composer is the form under a conversation.
export function Composer(props: {
  draft: Draft
  placeholder: string
  sending: boolean
  disabled?: boolean
  onSend: () => void
  className?: string
  children?: ReactNode // under it
}) {
  const { draft, sending } = props
  return (
    <form
      {...draft.drop}
      className={cn('grid gap-2 border-t px-3 pt-2.5 pb-3', props.className)}
      onSubmit={(e) => {
        e.preventDefault()
        if (!sending && !props.disabled) props.onSend()
      }}
    >
      <Chips list={draft.files} onRemove={draft.remove} />
      <div className="flex items-end gap-1">
        <AttachButtons draft={draft} className="mb-1.5" />
        <Textarea
          className="max-h-40 min-h-11 rounded-[1.375rem]"
          aria-label={t('Content')}
          title={touch() ? undefined : t('Enter sends, Shift+Enter breaks the line.')}
          placeholder={props.placeholder}
          rows={1}
          value={draft.text}
          onChange={(e) => draft.setText(e.target.value)}
          onPaste={pasting(draft)}
          onKeyDown={(e) => {
            if (e.key !== 'Enter' || e.shiftKey || e.nativeEvent.isComposing) return
            if (!touch() || e.ctrlKey || e.metaKey) {
              e.preventDefault()
              e.currentTarget.form?.requestSubmit()
            }
          }}
          required={draft.files.length === 0}
        />
        <IconButton
          type="submit"
          label={sending && draft.files.length ? t('Sending the files...') : t('Send')}
          icon={SendHorizontal}
          className="mb-1.5"
          disabled={sending || props.disabled}
        />
      </div>
      {props.children}
    </form>
  )
}

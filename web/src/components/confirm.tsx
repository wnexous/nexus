import { useEffect, useState } from 'react'
import { Field } from '@/components/form'
import { Modal } from '@/components/modal'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { t } from '@/lib/i18n'

// A question shown by Asker: a yes or no, or one asking for a line of text.
type Question =
  | { kind: 'yes'; text: string; keep: boolean; answer: (yes: boolean) => void }
  | { kind: 'text'; title: string; label: string; submit: string; optional: boolean; answer: (text: string | null) => void }

let open: ((q: Question) => void) | null = null

// ask puts a question to the person before something is done, in the same
// window as everything else, and says whether they said yes. The text is a
// question, then what to know: "Apagar X? Não dá pra desfazer." Its first
// word is the button. keep: what it does takes nothing away, so the button
// is not the red one.
export function ask(text: string, o: { keep?: boolean } = {}): Promise<boolean> {
  return new Promise((answer) => {
    if (open) open({ kind: 'yes', text, keep: !!o.keep, answer })
    else answer(window.confirm(text))
  })
}

// askText asks for a line of text: null if the person gave up. optional: it
// may be left empty.
export function askText(title: string, o: { label: string; submit: string; optional?: boolean }): Promise<string | null> {
  return new Promise((answer) => {
    if (open) open({ kind: 'text', title, label: o.label, submit: o.submit, optional: !!o.optional, answer })
    else answer(window.prompt(title))
  })
}

// Asker is where the questions show: once, in the app.
export function Asker() {
  const [q, setQ] = useState<Question>()
  useEffect(() => {
    open = setQ
    return () => {
      open = null
    }
  }, [])
  if (!q) return null
  if (q.kind === 'text') {
    const done = (text: string | null) => {
      q.answer(text)
      setQ(undefined)
    }
    return (
      <Modal title={q.title} size="sm" onClose={() => done(null)}>
        <form
          className="grid gap-4"
          onSubmit={(e) => {
            e.preventDefault()
            done(String(new FormData(e.currentTarget).get('text') ?? '').trim())
          }}
        >
          <Field label={q.label}>
            <Input name="text" required={!q.optional} autoFocus maxLength={500} />
          </Field>
          <Button type="submit">{q.submit}</Button>
        </form>
      </Modal>
    )
  }
  const end = q.text.indexOf('?')
  const title = end < 0 ? q.text : q.text.slice(0, end + 1)
  const rest = end < 0 ? '' : q.text.slice(end + 1).trim()
  const done = (yes: boolean) => {
    q.answer(yes)
    setQ(undefined)
  }
  return (
    <Modal title={title} size="sm" onClose={() => done(false)}>
      {rest && <p className="text-sm text-muted-foreground">{rest}</p>}
      <div className="flex justify-end gap-2">
        <Button variant="ghost" onClick={() => done(false)}>
          {t('Cancel')}
        </Button>
        <Button variant={q.keep ? 'default' : 'destructive'} onClick={() => done(true)} autoFocus>
          {title.split(' ')[0].replace(/\?$/, '')}
        </Button>
      </div>
    </Modal>
  )
}

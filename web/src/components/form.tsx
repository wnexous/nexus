import { Info as InfoIcon } from 'lucide-react'
import { Slot } from 'radix-ui'
import { type ReactNode, useId, useState } from 'react'
import { Mark } from '@/components/brand'
import { IconButton } from '@/components/icon-button'
import { Sheet, SheetContent, SheetHeader, SheetTitle } from '@/components/ui/sheet'
import { useIsMobile } from '@/hooks/use-mobile'
import { Modal } from '@/components/modal'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { t } from '@/lib/i18n'
import { slugify } from '@/lib/utils'

// Field is a field with its label. A short hint shows under it; what takes a
// paragraph is info, behind an (i), and then the field is one element.
export function Field({ label, hint, info, children }: { label: string; hint?: string; info?: string; children: ReactNode }) {
  const id = useId()
  if (info)
    return (
      <div className="grid gap-1">
        <span className="flex items-center gap-1">
          <Label htmlFor={id}>{label}</Label>
          <Info title={label}>
            <p>{info}</p>
          </Info>
        </span>
        <Slot.Root id={id}>{children}</Slot.Root>
      </div>
    )
  return (
    <div className="grid gap-1.5">
      <Label className="grid gap-1.5">
        {label}
        {children}
      </Label>
      {hint && <p className="max-w-[68ch] text-xs text-muted-foreground">{hint}</p>}
    </div>
  )
}

// NameSlug is a thing's name and, while it is new, its slug: the slug writes
// itself from the name as it is typed, until it is changed by hand; emptied,
// it writes itself again as the name changes. A saved thing keeps its slug,
// and shows its name only. The fields are name and slug.
export function NameSlug(props: {
  isNew: boolean
  name?: string // the saved name, or a first one
  slugHint: string
  namePlaceholder?: string
  nameHint?: string
  nameMax?: number
  slugMax?: number
  onSlug?: (slug: string) => void
}) {
  const [name, setName] = useState(props.name ?? '')
  const [slug, setSlug] = useState(() => (props.isNew ? slugify(props.name ?? '', props.slugMax) : ''))
  const [own, setOwn] = useState(false) // changed by hand
  const changeSlug = (to: string) => {
    setSlug(to)
    props.onSlug?.(to)
  }
  return (
    <>
      <Field label={t('Name')} hint={props.nameHint}>
        <Input
          name="name"
          value={name}
          placeholder={props.namePlaceholder}
          maxLength={props.nameMax}
          required
          autoFocus={props.isNew}
          onChange={(e) => {
            setName(e.target.value)
            if (props.isNew && !own) changeSlug(slugify(e.target.value, props.slugMax))
          }}
        />
      </Field>
      {props.isNew && (
        <Field label="Slug" hint={`${props.slugHint} ${t('It fills in from the name; change it if you want.')}`}>
          <Input
            name="slug"
            className="font-mono"
            value={slug}
            pattern="[a-z0-9][a-z0-9_\-]*"
            maxLength={props.slugMax}
            required
            onChange={(e) => {
              setOwn(e.target.value !== '')
              changeSlug(e.target.value)
            }}
          />
        </Field>
      )}
    </>
  )
}

// FormDialog is a form in a Modal, open while it is rendered. onSubmit gets
// the form's fields.
export function FormDialog(props: {
  title: ReactNode
  submit: string
  pending: boolean
  onSubmit: (fields: Record<string, string>) => void
  onClose: () => void
  children: ReactNode
  wide?: boolean
}) {
  return (
    <Modal title={props.title} size={props.wide ? 'xl' : 'md'} onClose={props.onClose}>
      <form
        className="grid gap-4"
        onSubmit={(e) => {
          e.preventDefault()
          props.onSubmit(Object.fromEntries(new FormData(e.currentTarget)) as Record<string, string>)
        }}
      >
        {props.children}
        <Button type="submit" disabled={props.pending}>
          {props.submit}
        </Button>
      </form>
    </Modal>
  )
}

// Info keeps what a page explains, its limits above all, out of the way: an
// (i) button opens it, at the side on a wide screen and from the bottom on a
// phone. Everything stays said; it just doesn't stand between a person and
// the page.
export function Info({ title, children }: { title: string; children: ReactNode }) {
  const mobile = useIsMobile()
  const [open, setOpen] = useState(false)
  return (
    <>
      <IconButton label={t('How it works, and limits: {title}', { title })} icon={InfoIcon} className="text-muted-foreground" onClick={() => setOpen(true)} />
      <Sheet open={open} onOpenChange={setOpen}>
        <SheetContent
          side={mobile ? 'bottom' : 'right'}
          className={mobile ? 'max-h-[85dvh] gap-0 rounded-t-lg' : 'gap-0 data-[side=right]:w-full data-[side=right]:sm:max-w-md'}
          aria-describedby={undefined}
        >
          <SheetHeader>
            <SheetTitle>{title}</SheetTitle>
          </SheetHeader>
          <div className="info min-h-0 flex-1 space-y-3 overflow-y-auto px-4 pb-8 text-sm leading-relaxed text-paper-dim">{children}</div>
        </SheetContent>
      </Sheet>
    </>
  )
}

// PageTitle is a page's name, with what the page explains behind an (i), and
// its main action at the right.
export function PageTitle({ title, info, children }: { title: string; info?: ReactNode; children?: ReactNode }) {
  return (
    <div className="mb-6 flex min-h-9 flex-wrap items-center justify-between gap-x-4 gap-y-3">
      <span className="flex items-center gap-1">
        <h1 className="text-lg">{title}</h1>
        {info && <Info title={title}>{info}</Info>}
      </span>
      {children}
    </div>
  )
}

// SectionTitle is the name of a part of a window that has several, with the
// same (i) and action as a page's.
export function SectionTitle({ title, info, children }: { title: string; info?: ReactNode; children?: ReactNode }) {
  return (
    <div className="mb-3 flex min-h-9 flex-wrap items-center justify-between gap-x-4 gap-y-2">
      <span className="flex items-center gap-1">
        <h2 className="text-base">{title}</h2>
        {info && <Info title={title}>{info}</Info>}
      </span>
      {children}
    </div>
  )
}

// WindowHead is the first line of a window's content. The window's bar says
// its name already, so here it is only for a screen reader: at the left goes
// what chooses or says what is shown, at the right the (i) and the actions.
export function WindowHead({ title, info, left, children }: { title: string; info?: ReactNode; left?: ReactNode; children?: ReactNode }) {
  return (
    <div className="mb-4 flex min-h-9 flex-wrap items-center gap-x-4 gap-y-2">
      <h1 className="sr-only">{title}</h1>
      {left && <div className="flex min-w-0 flex-1 flex-wrap items-center gap-2">{left}</div>}
      <span className="ml-auto flex shrink-0 items-center gap-1">
        {info && <Info title={title}>{info}</Info>}
        {children}
      </span>
    </div>
  )
}

// Empty says that a list has nothing yet, with a mark that is still nobody's.
export function Empty({ children }: { children: ReactNode }) {
  return (
    <div className="glass flex items-center gap-3 px-5 py-5 text-sm text-muted-foreground">
      <Mark name="ninguém" quiet size={24} />
      <span>{children}</span>
    </div>
  )
}

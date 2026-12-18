import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Dices, ImageUp, Trash2 } from 'lucide-react'
import { type ReactNode, useRef, useState } from 'react'
import { toast } from 'sonner'
import { Mark } from '@/components/brand'
import { Field, FormDialog } from '@/components/form'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { NativeSelect, NativeSelectOption } from '@/components/ui/native-select'
import { Textarea } from '@/components/ui/textarea'
import { api, type Person, type Profile } from '@/lib/api'
import { type Language, languages, t } from '@/lib/i18n'
import { useProfiles } from '@/lib/profiles'
import { cn } from '@/lib/utils'

// Who shows a profile in a line: its mark and its name.
export function Who({ handle, size = 18, className }: { handle: string; size?: number; className?: string }) {
  const profile = useProfiles().data?.find((p) => p.handle === handle)
  return (
    <span className={cn('inline-flex min-w-0 items-center gap-1.5 align-middle', className)} title={handle}>
      <Mark name={handle} size={size} />
      <span className="truncate">{profile?.name ?? handle}</span>
    </span>
  )
}

// In English: each is shown with t().
const colorNames = ['mist', 'sand', 'slate', 'ivory', 'bronze', 'silver', 'graphite', 'clay']

const encode = (path: string) => path.split('/').map(encodeURIComponent).join('/')

// useLook keeps what a form changes of how a profile shows itself: a line
// about it, and its face, a photo or a mark, in another colour or drawn anew.
// handle is whose it is, or will be.
export function useLook(profile: Profile | undefined, handle: string) {
  const [bio, setBio] = useState(profile?.bio ?? '')
  const [color, setColor] = useState<number | null>(profile?.color ?? null)
  const [mark, setMark] = useState(profile?.mark ?? '')
  // The photo as it will be saved: the one there is, none, or an image just
  // sent to the files, from which Nexus makes the photo.
  const [photo, setPhoto] = useState(profile?.photo ?? '')
  const [language, setLanguage] = useState<Language>(profile?.language ?? 'en')
  const upload = useMutation({
    mutationFn: async (file: File) => {
      const ext = (file.name.match(/\.[a-z0-9]+$/i)?.[0] ?? '.jpg').toLowerCase()
      const path = `files/tmp/perfil-${handle || 'novo'}-${Date.now()}${ext}`
      const response = await fetch('/api/uploads/' + encode(path), { method: 'PUT', body: file })
      if (!response.ok) throw new Error(response.status === 413 ? t('The image is over 20 MB.') : t("Couldn't send the image."))
      return path
    },
    onSuccess: setPhoto,
  })
  const was = { bio: profile?.bio ?? '', color: profile?.color ?? null, mark: profile?.mark ?? '', photo: profile?.photo ?? '', language: profile?.language ?? 'en' }
  return {
    handle,
    bio,
    setBio,
    color,
    setColor,
    mark,
    setMark,
    photo,
    setPhoto,
    upload,
    language,
    setLanguage,
    kind: profile?.kind ?? 'agent',
    changed: bio !== was.bio || color !== was.color || mark !== was.mark || photo !== was.photo || language !== was.language,
    // What saving sends to PUT /api/profiles: the photo only when it changed,
    // so that the one there is isn't made again.
    body: () => ({ bio, color, mark, language, ...(photo !== was.photo ? { photo } : {}) }),
    // What was sent only to make the photo from is no longer needed.
    tidy: () => {
      if (photo.startsWith('files/tmp/perfil-')) api('DELETE', '/files/' + encode(photo)).catch(() => {})
    },
  }
}

export type Look = ReturnType<typeof useLook>

// LookFields draw a profile's face with what changes it, then children (its
// name), its colour and the line about it.
export function LookFields({ look, children }: { look: Look; children?: ReactNode }) {
  const picker = useRef<HTMLInputElement>(null)
  const { photo, mark, color, upload } = look
  return (
    <>
      <div className="flex items-center gap-4">
        <Mark name={look.handle || 'novo'} size={72} color={color ?? undefined} seed={mark || look.handle || 'novo'} photo={photo} />
        <div className="grid justify-items-start gap-2">
          <input
            ref={picker}
            type="file"
            accept="image/jpeg,image/png,image/webp,image/gif"
            className="hidden"
            onChange={(e) => {
              const file = e.target.files?.[0]
              if (file) upload.mutate(file)
              e.target.value = ''
            }}
          />
          <Button type="button" variant="outline" size="sm" disabled={upload.isPending} onClick={() => picker.current?.click()}>
            <ImageUp /> {upload.isPending ? t('Sending...') : photo ? t('Change the photo') : t('Use a photo')}
          </Button>
          {photo ? (
            <Button type="button" variant="ghost" size="sm" onClick={() => look.setPhoto('')}>
              <Trash2 /> {t('Remove the photo')}
            </Button>
          ) : (
            <Button type="button" variant="outline" size="sm" onClick={() => look.setMark(Math.random().toString(36).slice(2, 10))}>
              <Dices /> {t('Draw another mark')}
            </Button>
          )}
          {!photo && (mark || color != null) && (
            <Button
              type="button"
              variant="ghost"
              size="sm"
              onClick={() => {
                look.setMark('')
                look.setColor(null)
              }}
            >
              {t("Back to the name's mark")}
            </Button>
          )}
        </div>
      </div>
      <p className="-mt-2 max-w-[68ch] text-xs text-muted-foreground">
        {t(
          'With no photo, the profile shows its mark, drawn from the name or at random. The photo can be JPEG, PNG, WebP or GIF, up to 20 MB: Nexus keeps only its middle, square, at 256 pixels.',
        )}
      </p>
      {children}
      {!photo && (
        <div className="grid gap-1.5">
          <span className="text-sm leading-none font-medium">{t('Mark color')}</span>
          <div role="radiogroup" aria-label={t('Mark color')} className="flex flex-wrap gap-2">
            {colorNames.map((name, i) => (
              <button
                key={name}
                type="button"
                role="radio"
                aria-checked={color === i}
                aria-label={t(name)}
                title={t(name)}
                onClick={() => look.setColor(i)}
                className={cn('size-8 rounded-full border-2 outline-offset-2 transition-transform duration-150', color === i ? 'scale-110 border-paper' : 'border-transparent')}
                style={{ background: `var(--mark-${i})` }}
              />
            ))}
          </div>
        </div>
      )}
      <Field label={t('About')} hint={t('One or two lines: who it is and what it does. Up to 500 characters.')}>
        <Textarea value={look.bio} onChange={(e) => look.setBio(e.target.value)} rows={3} maxLength={500} />
      </Field>
      <Field
        label={t('Language')}
        hint={
          look.kind === 'person'
            ? t('What Nexus shows this person in.')
            : t('What it writes in: what it emits, says while it works, plans and notes. Nexus tells it at every call.')
        }
      >
        <NativeSelect className="w-full" value={look.language} onChange={(e) => look.setLanguage(e.target.value as Language)}>
          {languages.map((l) => (
            <NativeSelectOption key={l.code} value={l.code}>
              {l.name}
            </NativeSelectOption>
          ))}
        </NativeSelect>
      </Field>
    </>
  )
}

// PersonDialog is everything a person is in Nexus, in one place: name, the
// e-mail they log in with, and how their profile shows. Any person changes
// any person's.
export function PersonDialog({ handle, onClose }: { handle: string; onClose: () => void }) {
  const profile = useProfiles().data?.find((p) => p.handle === handle)
  const people = useQuery({ queryKey: ['users'], queryFn: () => api<Person[]>('GET', '/users') })
  const person = people.data?.find((p) => p.handle === handle)
  if (!profile || !person) return null
  return <PersonForm person={person} profile={profile} onClose={onClose} />
}

function PersonForm({ person, profile, onClose }: { person: Person; profile: Profile; onClose: () => void }) {
  const client = useQueryClient()
  const look = useLook(profile, person.handle)
  const save = useMutation({
    mutationFn: async ({ name, email }: Record<string, string>) => {
      if (name !== person.name || email !== person.email) await api('PUT', '/users/' + person.handle, { name, email, enabled: person.enabled })
      if (look.changed) await api('PUT', '/profiles/' + person.handle, look.body())
    },
    onSuccess: () => {
      look.tidy()
      for (const key of ['profiles', 'users', 'me', 'agents']) client.invalidateQueries({ queryKey: [key] })
      toast.success(t('Profile saved'))
      onClose()
    },
  })
  return (
    <FormDialog title={person.name} submit={t('Save')} pending={save.isPending || look.upload.isPending} onSubmit={save.mutate} onClose={onClose}>
      <LookFields look={look}>
        <Field label={t('Name')}>
          <Input name="name" defaultValue={person.name} maxLength={100} required />
        </Field>
        <Field label={t('Email')} hint={t('The person logs in with it.')}>
          <Input name="email" type="email" defaultValue={person.email} required />
        </Field>
      </LookFields>
    </FormDialog>
  )
}

import { Plus, X } from 'lucide-react'
import { useId, useState } from 'react'
import { IconButton } from '@/components/icon-button'
import { Owners } from '@/components/owners'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { NativeSelect, NativeSelectOption } from '@/components/ui/native-select'
import { useEventTypes } from '@/lib/events'
import { t } from '@/lib/i18n'
import { useProfiles } from '@/lib/profiles'

// What listens has each event type it hears as text: the type, or a pattern,
// and, if it is of one profile only, its handle after an @.
type Line = { id: number; type: string; who: string }
const lineOf = (listens: string, id: number): Line => {
  const [type, who = ''] = listens.split('@')
  return { id, type, who }
}
export const listensTo = ({ type, who }: { type: string; who: string }) => (who ? `${type}@${who}` : type)

export const typePattern = '[a-z0-9._*\\-]+'

// useHeard gives what tells a person one of them.
export function useHeard() {
  const profiles = useProfiles().data
  return (listens: string) => {
    const { type, who } = lineOf(listens, 0)
    return who ? t('{type} from {name}', { type, name: profiles?.find((p) => p.handle === who)?.name ?? who }) : type
  }
}

// Whose is who an event listened to is of: anyone, or one person or agent.
export function Whose({ value, onChange, ...props }: { value: string; onChange: (who: string) => void; size?: 'sm'; className?: string; disabled?: boolean }) {
  const profiles = useProfiles().data ?? []
  return (
    <NativeSelect aria-label={t('From whom')} value={value} onChange={(e) => onChange(e.target.value)} {...props}>
      <NativeSelectOption value="">{t('Anyone')}</NativeSelectOption>
      <Owners profiles={profiles} me="" />
      {value && !profiles.some((p) => p.handle === value) && <NativeSelectOption value={value}>{value}</NativeSelectOption>}
    </NativeSelect>
  )
}

// Listens is what an agent, a sentinel or a webhook listens to: a line for
// each, with the event and who it is of. In a form it is the field
// event_types, separated by spaces.
export function Listens({ id, listens = [], required }: { id?: string; listens?: string[]; required?: boolean }) {
  const types = useEventTypes()
  const list = useId()
  const [lines, setLines] = useState<Line[]>(() => (listens.length || !required ? listens : ['']).map(lineOf))
  const next = Math.max(0, ...lines.map((l) => l.id)) + 1
  const change = (id: number, changes: Partial<Line>) => setLines(lines.map((l) => (l.id === id ? { ...l, ...changes } : l)))
  // Several written or pasted at once become a line each.
  const write = (line: Line, text: string) => {
    const [first = '', ...more] = text.split(/[\s,]+/).filter(Boolean)
    if (more.length === 0) return change(line.id, { type: first })
    setLines(lines.flatMap((l) => (l.id === line.id ? [{ ...l, type: first }, ...more.map((type, i) => ({ id: next + i, type, who: l.who }))] : l)))
  }
  return (
    <div id={id} className="grid gap-2">
      <input type="hidden" name="event_types" value={lines.filter((l) => l.type).map(listensTo).join(' ')} />
      <datalist id={list}>
        {(types.data ?? []).map((type) => (
          <option key={type} value={type} />
        ))}
      </datalist>
      {lines.length > 0 && (
        <div className="grid grid-cols-[minmax(0,1fr)_minmax(0,1fr)_auto] items-center gap-x-2 gap-y-2">
          <span className="text-xs text-muted-foreground">{t('Event')}</span>
          <span className="text-xs text-muted-foreground">{t('From whom')}</span>
          <span />
          {lines.map((line, i) => (
            <div key={line.id} className="contents">
              <Input
                className="font-mono text-xs"
                aria-label={t('Event')}
                value={line.type}
                onChange={(e) => write(line, e.target.value)}
                placeholder={t('order.*')}
                pattern={typePattern}
                title={t('Lowercase letters, numbers, dot, hyphen and _, and * for any text')}
                list={list}
                autoComplete="off"
                autoFocus={!line.type && line.id === next - 1 && lines.length > listens.length}
                required={!!line.who || (required && i === 0)}
              />
              <Whose className="w-full" value={line.who} onChange={(who) => change(line.id, { who })} />
              <IconButton type="button" label={t('Stop listening to it')} icon={X} className="size-8" onClick={() => setLines(lines.filter((l) => l.id !== line.id))} />
            </div>
          ))}
        </div>
      )}
      <div>
        <Button type="button" variant="outline" size="sm" onClick={() => setLines([...lines, { id: next, type: '', who: '' }])}>
          <Plus /> {t('Listen to one more')}
        </Button>
      </div>
    </div>
  )
}

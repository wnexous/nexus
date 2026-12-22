import { NativeSelectOption } from '@/components/ui/native-select'
import type { Profile } from '@/lib/api'
import { t } from '@/lib/i18n'

// Owners are the profiles as the options of a list to choose one from.
export function Owners({ profiles, me }: { profiles: Profile[]; me: string }) {
  return profiles.map((p) => (
    <NativeSelectOption key={p.handle} value={p.handle}>
      {p.handle === me ? t('{name} (me)', { name: p.name }) : p.kind === 'agent' ? t('{name} (agent)', { name: p.name }) : p.name}
    </NativeSelectOption>
  ))
}

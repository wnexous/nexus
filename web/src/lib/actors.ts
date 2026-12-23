import { useQueryClient } from '@tanstack/react-query'
import type { Profile, User } from '@/lib/api'
import { t } from '@/lib/i18n'
import { useProfiles } from '@/lib/profiles'

// An actor is who does something in a browser or a phone: agent:<slug> or,
// a person, user:<handle>. Both are profiles, with a name and a face. In what
// was kept before people were told apart, a person is only user.

// handleOf is the handle of an actor's profile, "" for who has none.
export const handleOf = (actor: string) => (/^(agent|user):/.test(actor) ? actor.slice(actor.indexOf(':') + 1) : '')

export const isAgent = (actor: string) => actor.startsWith('agent:')

// Actors knows the profiles, and which of them is the person at the page.
export type Actors = ReturnType<typeof actorsOf>

export function actorsOf(profiles: Profile[], me: string) {
  // named is the name of a profile, by its handle.
  const named = (handle: string) => profiles.find((p) => p.handle === handle)?.name ?? handle
  return {
    named,
    // mine tells whether an actor is the person at the page.
    mine: (actor: string) => !!me && actor === 'user:' + me,
    name: (actor: string) => {
      if (actor === 'nexus') return 'Nexus'
      return named(handleOf(actor)) || t('a person')
    },
  }
}

export function useActors() {
  const profiles = useProfiles().data ?? []
  return actorsOf(profiles, useQueryClient().getQueryData<User | null>(['me'])?.handle ?? '')
}

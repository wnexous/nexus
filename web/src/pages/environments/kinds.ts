import type { ReactNode } from 'react'
import type { Environment } from '@/lib/api'
import { ssh } from './ssh'

// Kind is what the page needs from a kind of environment. A new kind is a
// file like ssh.tsx, added to kinds.
export type Kind = {
  name: string
  // where it connects, for the list
  summary: (c: Environment) => string
  // the form's fields for config and secret; environment is undefined when new
  Fields: (props: { environment?: Environment }) => ReactNode
  // turns the form's fields into config and secret
  read: (fields: Record<string, string>) => { config: Record<string, unknown>; secret: string }
  // what Nexus generated or learned, for the list
  Info: (props: { environment: Environment }) => ReactNode
}

export const kinds: Record<string, Kind> = { ssh }

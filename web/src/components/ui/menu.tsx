import type { LucideIcon } from 'lucide-react'
import type { ComponentProps, ReactNode } from 'react'
import { ContextMenu as Context, DropdownMenu as Dropdown } from 'radix-ui'
import { cn } from '@/lib/utils'

// A menu of actions, the same opened by the right button (ContextMenu) or by
// a button (DropdownMenu), as floating glass.
export type MenuAction = { label: string; icon: LucideIcon; keys?: string; onSelect: () => void; danger?: boolean; disabled?: boolean } | 'separator'

const content = 'glass-float z-50 min-w-48 overflow-hidden rounded-2xl p-1 text-sm text-paper duration-150 data-[state=open]:animate-in data-[state=open]:fade-in-0 data-[state=open]:zoom-in-95 data-[state=closed]:animate-out data-[state=closed]:fade-out-0 data-[state=closed]:zoom-out-95'
const item =
  'flex cursor-default items-center gap-2.5 rounded-xl px-2.5 py-1.5 outline-none select-none data-[disabled]:pointer-events-none data-[disabled]:opacity-45 data-[highlighted]:bg-ink-3 [&_svg]:size-4 [&_svg]:shrink-0 [&_svg]:text-muted-foreground'
const danger = 'text-destructive data-[highlighted]:bg-destructive/12 [&_svg]:text-destructive'

function Items({ actions, kind }: { actions: MenuAction[]; kind: 'context' | 'dropdown' }) {
  const Item = kind === 'context' ? Context.Item : Dropdown.Item
  const Separator = kind === 'context' ? Context.Separator : Dropdown.Separator
  return actions.map((a, i) =>
    a === 'separator' ? (
      <Separator key={i} className="my-1 h-px bg-ink-4" />
    ) : (
      <Item key={a.label} className={cn(item, a.danger && danger)} disabled={a.disabled} onSelect={a.onSelect}>
        <a.icon /> {a.label}
        {a.keys && <span className="ml-auto pl-6 text-xs text-muted-foreground">{a.keys}</span>}
      </Item>
    ),
  )
}

// ContextMenu opens its actions by the right button, or a long touch, on
// what it wraps. The focus goes back to where it was, unless focusBack is
// false, for actions that put it elsewhere.
export function ContextMenu({ actions, focusBack = true, children, ...props }: { actions: MenuAction[]; focusBack?: boolean; children: ReactNode } & ComponentProps<typeof Context.Trigger>) {
  return (
    <Context.Root modal={false}>
      <Context.Trigger asChild {...props}>
        {children}
      </Context.Trigger>
      <Context.Portal>
        <Context.Content className={content} collisionPadding={8} onCloseAutoFocus={focusBack ? undefined : (e) => e.preventDefault()}>
          <Items actions={actions} kind="context" />
        </Context.Content>
      </Context.Portal>
    </Context.Root>
  )
}

// DropdownMenu opens its actions from the button it wraps.
export function DropdownMenu({ actions, children }: { actions: MenuAction[]; children: ReactNode }) {
  return (
    <Dropdown.Root modal={false}>
      <Dropdown.Trigger asChild>{children}</Dropdown.Trigger>
      <Dropdown.Portal>
        <Dropdown.Content className={content} align="end" collisionPadding={8}>
          <Items actions={actions} kind="dropdown" />
        </Dropdown.Content>
      </Dropdown.Portal>
    </Dropdown.Root>
  )
}

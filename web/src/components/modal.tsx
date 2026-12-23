import { type ReactNode, useLayoutEffect, useRef } from 'react'
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Sheet, SheetContent, SheetDescription, SheetHeader, SheetTitle } from '@/components/ui/sheet'
import { useIsMobile } from '@/hooks/use-mobile'
import { cn } from '@/lib/utils'

const widths = { sm: 'sm:max-w-md', md: 'sm:max-w-lg', lg: 'sm:max-w-2xl', xl: 'sm:max-w-3xl' }

// useLeaving lets a window leave as it came, also when its page takes it
// away at once (after saving, say): a copy of it, and of what darkens the
// page behind it, plays the closing and goes. One that closed by itself
// already played it.
function useLeaving() {
  const ref = useRef<HTMLDivElement>(null)
  useLayoutEffect(() => {
    const content = ref
    return () => {
      const el = content.current
      if (!el || el.getAttribute('data-state') === 'closed') return
      const before = el.previousElementSibling
      const overlay = before?.matches('[data-slot$="-overlay"]') ? before : null
      for (const node of [overlay, el]) {
        if (!node) continue
        const ghost = node.cloneNode(true) as HTMLElement
        ghost.setAttribute('data-state', 'closed')
        ghost.removeAttribute('id')
        ghost.style.pointerEvents = 'none'
        ghost.setAttribute('aria-hidden', 'true')
        document.body.append(ghost)
        const done = () => ghost.remove()
        ghost.addEventListener('animationend', done, { once: true })
        window.setTimeout(done, 500)
      }
    }
  }, [])
  return ref
}

// Modal is every window over a page, the same everywhere: a dialog in the
// middle of a wide screen, a drawer from the bottom on a phone. It is open
// while it is rendered, unless open says otherwise. locked keeps it open
// while something it started is under way.
export function Modal(props: {
  title: ReactNode
  description?: ReactNode
  open?: boolean
  onClose: () => void
  locked?: boolean
  size?: keyof typeof widths
  children: ReactNode
}) {
  const mobile = useIsMobile()
  const leaving = useLeaving()
  const change = (open: boolean) => {
    if (!open && !props.locked) props.onClose()
  }
  if (mobile) {
    return (
      <Sheet open={props.open ?? true} onOpenChange={change}>
        <SheetContent ref={leaving} side="bottom" className="max-h-[92dvh] gap-0" aria-describedby={undefined}>
          <SheetHeader className="pr-12">
            <SheetTitle>{props.title}</SheetTitle>
            {props.description && <SheetDescription>{props.description}</SheetDescription>}
          </SheetHeader>
          <div className="grid min-h-0 flex-1 grid-cols-1 gap-4 overflow-y-auto px-4 pb-[max(1.5rem,env(safe-area-inset-bottom))]">{props.children}</div>
        </SheetContent>
      </Sheet>
    )
  }
  return (
    <Dialog open={props.open ?? true} onOpenChange={change}>
      <DialogContent ref={leaving} className={cn('max-h-[90vh] grid-cols-1 overflow-y-auto', widths[props.size ?? 'md'])} aria-describedby={undefined}>
        <DialogHeader>
          <DialogTitle>{props.title}</DialogTitle>
          {props.description && <DialogDescription>{props.description}</DialogDescription>}
        </DialogHeader>
        {props.children}
      </DialogContent>
    </Dialog>
  )
}

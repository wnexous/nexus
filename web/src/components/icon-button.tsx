import type { LucideIcon } from 'lucide-react'
import type { ComponentProps } from 'react'
import { Link, type To } from 'react-router'
import { Button } from '@/components/ui/button'
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip'
import { cn } from '@/lib/utils'

// IconButton is a button with only an icon, which says what it does on hover
// and to screen readers. With to, it is a link. hint replaces the label on
// hover, as to say why it is disabled.
export function IconButton({
  label,
  icon: Icon,
  to,
  hint,
  danger,
  side,
  className,
  ...props
}: { label: string; icon: LucideIcon; to?: To; hint?: string; danger?: boolean; side?: ComponentProps<typeof TooltipContent>['side'] } & ComponentProps<typeof Button>) {
  const button = (
    <Button
      size="icon-sm"
      variant="ghost"
      aria-label={label}
      className={cn(danger && 'hover:bg-destructive/10 hover:text-destructive', className)}
      asChild={!!to}
      {...props}
    >
      {to ? (
        <Link to={to}>
          <Icon />
        </Link>
      ) : (
        <Icon />
      )}
    </Button>
  )
  return (
    <Tooltip>
      <TooltipTrigger asChild>
        {/* A disabled button gets no hover: the span does. */}
        {props.disabled ? <span className="inline-flex">{button}</span> : button}
      </TooltipTrigger>
      <TooltipContent side={side}>{hint ?? label}</TooltipContent>
    </Tooltip>
  )
}

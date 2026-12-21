"use client"

import * as React from "react"
import { cn } from "cn"

// Where a table has no room for its columns side by side, scrolling sideways
// would hide half of each row: its texts take more lines (data-tight), and if
// that isn't enough, or on a phone, each row is a card (data-cards), with
// its first cell that shows as the title (data-title) and the others under
// it, each under the name of its column, which is read from the header
// (data-label). A cell with the class hidden doesn't show there. The card is
// in index.css.
function Table({ className, ...props }: React.ComponentProps<"table">) {
  const ref = React.useRef<HTMLTableElement>(null)
  React.useLayoutEffect(() => {
    const table = ref.current
    if (!table) return
    const label = () => {
      const heads = [...table.querySelectorAll(":scope > thead th")].map((th) => th.textContent?.trim() ?? "")
      for (const row of table.querySelectorAll(":scope > tbody > tr")) {
        const cells = [...row.children]
        const title = cells.findIndex((cell) => !cell.classList.contains("hidden"))
        cells.forEach((cell, i) => {
          const name = i !== title && cells.length === heads.length ? heads[i] : ""
          if (name && cell.getAttribute("data-label") !== name) cell.setAttribute("data-label", name)
          if (!name && cell.hasAttribute("data-label")) cell.removeAttribute("data-label")
          cell.toggleAttribute("data-title", i === title)
        })
      }
    }
    const box = table.parentElement!
    const narrow = window.matchMedia("(max-width: 767.98px)")
    const fit = () => {
      box.removeAttribute("data-tight")
      box.toggleAttribute("data-cards", narrow.matches)
      const over = () => box.scrollWidth > box.clientWidth + 1
      if (narrow.matches || !over()) return
      box.setAttribute("data-tight", "")
      if (over()) box.setAttribute("data-cards", "")
    }
    label()
    fit()
    const observer = new MutationObserver(() => {
      label()
      fit()
    })
    observer.observe(table, { childList: true, characterData: true, subtree: true })
    let width = box.clientWidth
    const sized = new ResizeObserver(() => {
      if (box.clientWidth === width) return
      width = box.clientWidth
      fit()
    })
    sized.observe(box)
    return () => {
      observer.disconnect()
      sized.disconnect()
    }
  }, [])
  return (
    <div
      data-slot="table-container"
      className="relative w-full overflow-x-auto"
    >
      <table
        ref={ref}
        data-slot="table"
        className={cn("w-full caption-bottom text-sm", className)}
        {...props}
      />
    </div>
  )
}

function TableHeader({ className, ...props }: React.ComponentProps<"thead">) {
  return (
    <thead
      data-slot="table-header"
      className={cn("[&_tr]:border-b [&_tr]:border-ink-5 [&_tr]:hover:bg-transparent", className)}
      {...props}
    />
  )
}

function TableBody({ className, ...props }: React.ComponentProps<"tbody">) {
  return (
    <tbody
      data-slot="table-body"
      className={cn("[&_tr:last-child]:border-0", className)}
      {...props}
    />
  )
}

function TableFooter({ className, ...props }: React.ComponentProps<"tfoot">) {
  return (
    <tfoot
      data-slot="table-footer"
      className={cn(
        "border-t bg-muted/50 font-medium [&>tr]:last:border-b-0",
        className
      )}
      {...props}
    />
  )
}

function TableRow({ className, ...props }: React.ComponentProps<"tr">) {
  return (
    <tr
      data-slot="table-row"
      className={cn(
        "border-b transition-colors duration-150 hover:bg-ink-2 has-aria-expanded:bg-ink-2 data-[state=selected]:bg-muted",
        className
      )}
      {...props}
    />
  )
}

function TableHead({ className, ...props }: React.ComponentProps<"th">) {
  return (
    <th
      data-slot="table-head"
      className={cn(
        "label-caps h-9 px-2 text-left align-middle whitespace-nowrap text-muted-foreground [&:has([role=checkbox])]:pr-0",
        className
      )}
      {...props}
    />
  )
}

function TableCell({ className, ...props }: React.ComponentProps<"td">) {
  return (
    <td
      data-slot="table-cell"
      className={cn(
        "p-2 align-middle whitespace-nowrap [&:has([role=checkbox])]:pr-0",
        className
      )}
      {...props}
    />
  )
}

function TableCaption({
  className,
  ...props
}: React.ComponentProps<"caption">) {
  return (
    <caption
      data-slot="table-caption"
      className={cn("mt-4 text-sm text-muted-foreground", className)}
      {...props}
    />
  )
}

export {
  Table,
  TableHeader,
  TableBody,
  TableFooter,
  TableHead,
  TableRow,
  TableCell,
  TableCaption,
}

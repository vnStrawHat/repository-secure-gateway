"use client"

import * as React from "react"

import { cn } from "@/lib/utils"

// Ours: every table is the data table, whether or not it has a toolbar,
// sorting or a pager bar around it: a 32px header on a muted ground,
// one-line 32px rows, the columns ruled apart, on the page colour
// whatever it sits in (the header is translucent, so the ground is part
// of how it looks).
// Ours (spec 057): borders are on the cells (border-separate), so a sticky
// head and a pinned last column keep their rules; the last row keeps its
// bottom rule and overlaps the one that follows; the first and last cell are
// on the page's 16px edge; the head is opaque. The container isolates the
// z-order of a stuck head and a pinned column from the page.
function Table({ className, ...props }: React.ComponentProps<"table">) {
  return (
    <div
      data-slot="table-container"
      className="relative isolate -mb-px w-full overflow-x-auto bg-background"
    >
      <table
        data-slot="table"
        className={cn("w-full caption-bottom border-separate border-spacing-0 text-sm", className)}
        {...props}
      />
    </div>
  )
}

// Ours: the bordered frame a table sits in with its toolbar and
// footer bars; its corners are --table-radius, set on /radius.
function TableFrame({ className, ...props }: React.ComponentProps<"div">) {
  return (
    <div
      data-slot="table-frame"
      className={cn(
        "overflow-hidden rounded-(--table-radius,0px) border bg-background",
        className
      )}
      {...props}
    />
  )
}

function TableHeader({ className, ...props }: React.ComponentProps<"thead">) {
  return (
    <thead
      data-slot="table-header"
      className={cn(
        "bg-(--table-head) [&_tr:hover]:bg-transparent",
        className
      )}
      {...props}
    />
  )
}

function TableBody({ className, ...props }: React.ComponentProps<"tbody">) {
  return (
    <tbody
      data-slot="table-body"
      className={className}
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
        "group/row transition-colors hover:bg-muted/50 has-aria-expanded:bg-muted/50 data-[state=selected]:bg-muted",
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
        "h-8 border-b px-2 text-left align-middle font-medium whitespace-nowrap text-muted-foreground first:pl-4 last:pr-4 [&:has([role=checkbox])]:pr-0 [&:not(:last-child)]:border-r",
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
        "h-8 border-b px-2 py-0 align-middle whitespace-nowrap first:pl-4 last:pr-4 in-[.border-b-0]:border-b-0 [&:has([role=checkbox])]:pr-0 [&:not(:last-child)]:border-r",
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
  TableFrame,
  TableHeader,
  TableBody,
  TableFooter,
  TableHead,
  TableRow,
  TableCell,
  TableCaption,
}

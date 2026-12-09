// A list as a data table (spec 065): the rows a page has already filtered, in
// a `ListFrame`, with heads that sort, a "Columns" menu that hides, heads that
// move by dragging, and pages. Built on @tanstack/react-table and @dnd-kit.
import { DndContext, KeyboardSensor, PointerSensor, closestCenter, useSensor, useSensors, type DragEndEvent } from "@dnd-kit/core";
import { SortableContext, arrayMove, horizontalListSortingStrategy, sortableKeyboardCoordinates, useSortable } from "@dnd-kit/sortable";
import { CSS } from "@dnd-kit/utilities";
import {
  flexRender,
  getCoreRowModel,
  getPaginationRowModel,
  getSortedRowModel,
  useReactTable,
  type Column,
  type ColumnDef,
  type Header,
  type SortingState,
  type VisibilityState,
} from "@tanstack/react-table";
import { ArrowDown, ArrowUp, ArrowUpDown, ChevronLeft, ChevronRight, Columns3, GripVertical } from "lucide-react";
import {
  Fragment,
  useEffect,
  useId,
  useMemo,
  useState,
  type ComponentProps,
  type ComponentType,
  type KeyboardEventHandler,
  type PointerEventHandler,
  type ReactNode,
} from "react";
import { ListFrame } from "@/components/ListFrame";
import { ActionsHead, RowActions } from "@/components/RowActions";
import { Button } from "@/components/ui/button";
import { DropdownMenu, DropdownMenuCheckboxItem, DropdownMenuContent, DropdownMenuTrigger } from "@/components/ui/dropdown-menu";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { cn } from "@/lib/utils";

type Sortable = string | number | boolean | null | undefined;

/** One column of a list. */
export type Col<T> = {
  id: string;
  /** The head's text and the column's name in the "Columns" menu. */
  label: string;
  /** The head's tooltip, when the label is short for something. */
  abbr?: string;
  /** What the column sorts by: the raw value (a time, a size), not the text shown. None: it does not sort. */
  value?: (row: T) => Sortable;
  cell: (row: T) => ReactNode;
  /** On the cell. */
  className?: string | ((row: T) => string | undefined);
  /** On the head. */
  head?: string;
  /** A figure: the head and the cell are set at the right. */
  right?: boolean;
  /** The cell's tooltip, for text that is cut. */
  title?: (row: T) => string | undefined;
  /** The column that names the row: it cannot be hidden. */
  fixed?: boolean;
};

type Meta<T> = Pick<Col<T>, "label" | "abbr" | "className" | "head" | "right" | "title">;

/** A row that opens (spec 065 #7). */
export type Expand<T> = {
  /** Whether the row has anything to open. */
  can: (row: T) => boolean;
  /** The chevron's accessible name. */
  label: (row: T) => string;
  content: (row: T) => ReactNode;
};

/** Text without regard to case and with numbers in order; an empty value last in both directions. */
export function compare(a: Sortable, b: Sortable): number {
  if (typeof a === "string" && typeof b === "string") return a.localeCompare(b, undefined, { numeric: true, sensitivity: "base" });
  return Number(a) - Number(b);
}
const empty = (v: Sortable) => v === null || v === undefined || v === "";

// The kit's sort head: the title at the cell's padding, the direction at its right edge. The text is the head's size, not the button's.
function SortHead<T>({ column, right, children }: { column: Column<T>; right?: boolean; children: ReactNode }) {
  const sorted = column.getIsSorted();
  const Icon = sorted === "asc" ? ArrowUp : sorted === "desc" ? ArrowDown : ArrowUpDown;
  return (
    <Button variant="ghost" size="sm" className={cn("-mx-2 w-[calc(100%+1rem)] justify-between px-2 text-sm text-muted-foreground", right && "flex-row-reverse")} onClick={column.getToggleSortingHandler()}>
      {children}
      <Icon data-icon="inline-end" aria-hidden="true" className={cn(!sorted && "text-muted-foreground/60")} />
    </Button>
  );
}

// A head that moves: drag it (a click still sorts), or Tab to its hidden grip and use Space, the arrows, Space.
function MovableHead<T>({ header }: { header: Header<T, unknown> }) {
  const meta = header.column.columnDef.meta as Meta<T>;
  const { attributes, listeners, setNodeRef, setActivatorNodeRef, transform, transition, isDragging } = useSortable({ id: header.column.id });
  const text = meta.abbr ? <abbr title={meta.abbr}>{meta.label}</abbr> : meta.label;
  const sorted = header.column.getIsSorted();
  return (
    <TableHead
      ref={setNodeRef}
      style={{ transform: CSS.Translate.toString(transform), transition }}
      aria-sort={sorted === "asc" ? "ascending" : sorted === "desc" ? "descending" : undefined}
      className={cn("relative cursor-grab active:cursor-grabbing", isDragging && "z-10 bg-muted", meta.right && "text-right", meta.head)}
      onPointerDown={listeners?.onPointerDown as PointerEventHandler | undefined}
    >
      {header.column.getCanSort() ? <SortHead column={header.column} right={meta.right}>{text}</SortHead> : text}
      <button
        ref={setActivatorNodeRef}
        type="button"
        aria-label={`Move the ${meta.label} column`}
        className="sr-only focus-visible:not-sr-only focus-visible:absolute focus-visible:top-1/2 focus-visible:left-0.5 focus-visible:flex focus-visible:size-5 focus-visible:-translate-y-1/2 focus-visible:items-center focus-visible:justify-center focus-visible:rounded-sm focus-visible:bg-background focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none"
        {...attributes}
        onKeyDown={listeners?.onKeyDown as KeyboardEventHandler | undefined}
      >
        <GripVertical className="size-3.5" />
      </button>
    </TableHead>
  );
}

const noRows: never[] = [];

export function DataTable<T>({
  rows,
  columns,
  rowId,
  bar,
  action,
  actions,
  expand,
  rowWrap: Wrap,
  rowProps,
  sort = true,
  pageSize = 50,
  resetKey,
  count,
  pager,
  note,
  empty: blank,
  inset,
  fill,
  className,
  "aria-label": label,
}: {
  /** The rows to show, already filtered by the page. */
  rows: T[] | undefined;
  columns: Col<T>[];
  rowId: (row: T) => string;
  /** The search and the filters. */
  bar?: ReactNode;
  /** The list's action, after "Columns" (spec 064). */
  action?: ReactNode;
  /** The row's actions: the pinned last column. Its content is `RowAction`s. */
  actions?: (row: T) => ReactNode;
  expand?: Expand<T>;
  /** Wraps a row that keeps its own state, to hand it to the row's cells; `children` is the row. Use with `pageSize={0}`. */
  rowWrap?: ComponentType<{ row: T; children: ReactNode }>;
  rowProps?: (row: T) => ComponentProps<"tr">;
  /** False for a list the server pages or searches: sorting would order one page only. */
  sort?: boolean;
  /** Rows to a page; 0: no pages (the server pages, or rows keep state). */
  pageSize?: number;
  /** A change (a new search) goes back to the first page. */
  resetKey?: string;
  /** The foot's count while the list is one page. */
  count?: ReactNode;
  /** The page's own pager, for a list the server pages. */
  pager?: ReactNode;
  note?: ReactNode;
  /** Under the head when there is no row: a `Blank`. */
  empty?: ReactNode;
  inset?: boolean;
  fill?: boolean;
  className?: string;
  "aria-label"?: string;
}) {
  const data = rows ?? noRows;
  const defs = useMemo<ColumnDef<T>[]>(
    () =>
      columns.map((c) => ({
        id: c.id,
        // An empty value is undefined, which sorts last.
        accessorFn: (row: T) => {
          const v = c.value?.(row);
          return empty(v) ? undefined : v;
        },
        enableSorting: sort && !!c.value,
        enableHiding: !c.fixed,
        sortingFn: (a, b, id) => compare(a.getValue(id), b.getValue(id)),
        // Whichever way the column sorts.
        sortUndefined: "last",
        cell: ({ row }) => c.cell(row.original),
        meta: { label: c.label, abbr: c.abbr, className: c.className, head: c.head, right: c.right, title: c.title } satisfies Meta<T>,
      })),
    [columns, sort],
  );
  const [sorting, setSorting] = useState<SortingState>([]);
  const [columnVisibility, setColumnVisibility] = useState<VisibilityState>({});
  const [columnOrder, setColumnOrder] = useState<string[]>([]);
  const [opened, setOpened] = useState<ReadonlySet<string>>(new Set());
  const paged = pageSize > 0;

  const table = useReactTable({
    data,
    columns: defs,
    getRowId: rowId,
    state: { sorting, columnVisibility, columnOrder },
    onSortingChange: setSorting,
    onColumnVisibilityChange: setColumnVisibility,
    sortDescFirst: false,
    // A reload (a switch, a delete) keeps the page; `resetKey` and the clamp below move it.
    autoResetPageIndex: false,
    initialState: { pagination: { pageSize: paged ? pageSize : 1 } },
    getCoreRowModel: getCoreRowModel(),
    getSortedRowModel: getSortedRowModel(),
    getPaginationRowModel: paged ? getPaginationRowModel() : undefined,
  });

  const pages = paged ? Math.max(1, table.getPageCount()) : 1;
  const page = Math.min(table.getState().pagination.pageIndex, pages - 1);
  useEffect(() => table.setPageIndex(0), [resetKey]);
  // A new page starts at its first row: the rows of a filled list scroll in the table's own container.
  function turn(to: number, from: HTMLElement) {
    table.setPageIndex(to);
    from.closest("[role=region]")?.querySelector("[data-slot=table-container]")?.scrollTo({ top: 0 });
  }
  // The last page emptied (a delete, a narrower search): show the one before.
  useEffect(() => {
    if (table.getState().pagination.pageIndex !== page) table.setPageIndex(page);
  });

  const visible = table.getVisibleLeafColumns();
  const colSpan = visible.length + (expand ? 1 : 0) + (actions ? 1 : 0);
  const ids = visible.map((c) => c.id);
  const sensors = useSensors(
    // A few pixels before a drag starts, so a click on a head still sorts.
    useSensor(PointerSensor, { activationConstraint: { distance: 4 } }),
    useSensor(KeyboardSensor, { coordinateGetter: sortableKeyboardCoordinates }),
  );
  const dnd = useId();
  function move({ active, over }: DragEndEvent) {
    if (!over || active.id === over.id) return;
    const all = table.getAllLeafColumns().map((c) => c.id);
    setColumnOrder(arrayMove(all, all.indexOf(String(active.id)), all.indexOf(String(over.id))));
  }
  const toggle = (id: string) =>
    setOpened((s) => {
      const next = new Set(s);
      if (!next.delete(id)) next.add(id);
      return next;
    });

  const shown = table.getRowModel().rows;
  const from = page * pageSize;
  return (
    <ListFrame
      aria-label={label}
      inset={inset}
      fill={fill}
      className={className}
      bar={
        <>
          {bar}
          <div className="ml-auto flex items-center gap-2">
            <DropdownMenu>
              <DropdownMenuTrigger render={<Button variant="outline" size="sm" />}>
                <Columns3 data-icon="inline-start" aria-hidden="true" />
                Columns
              </DropdownMenuTrigger>
              <DropdownMenuContent align="end">
                {table
                  .getAllLeafColumns()
                  .filter((c) => c.getCanHide())
                  .map((c) => (
                    <DropdownMenuCheckboxItem key={c.id} checked={c.getIsVisible()} onCheckedChange={(v) => c.toggleVisibility(v)}>
                      {(c.columnDef.meta as Meta<T>).label}
                    </DropdownMenuCheckboxItem>
                  ))}
              </DropdownMenuContent>
            </DropdownMenu>
            {action}
          </div>
        </>
      }
      count={pages > 1 ? `${from + 1}–${from + shown.length} of ${data.length}` : count}
      note={note}
      pager={
        pages > 1 ? (
          <nav aria-label="Pages" className="flex items-center gap-2">
            <span className="tabular-nums">
              Page {page + 1} of {pages}
            </span>
            <Button variant="outline" size="icon-sm" aria-label="Previous page" disabled={page <= 0} onClick={(e) => turn(page - 1, e.currentTarget)}>
              <ChevronLeft />
            </Button>
            <Button variant="outline" size="icon-sm" aria-label="Next page" disabled={page >= pages - 1} onClick={(e) => turn(page + 1, e.currentTarget)}>
              <ChevronRight />
            </Button>
          </nav>
        ) : (
          pager
        )
      }
    >
      <DndContext id={dnd} sensors={sensors} collisionDetection={closestCenter} onDragEnd={move}>
        <Table>
          <TableHeader>
            {table.getHeaderGroups().map((group) => (
              <TableRow key={group.id}>
                {expand && (
                  <TableHead className="w-10">
                    <span className="sr-only">Details</span>
                  </TableHead>
                )}
                <SortableContext items={ids} strategy={horizontalListSortingStrategy}>
                  {group.headers.map((header) => (
                    <MovableHead key={header.id} header={header} />
                  ))}
                </SortableContext>
                {actions && <ActionsHead />}
              </TableRow>
            ))}
          </TableHeader>
          <TableBody>
            {shown.map((row) => {
              const r = row.original;
              const open = !!expand && opened.has(row.id) && expand.can(r);
              const extra = rowProps?.(r);
              const line = (
                <TableRow {...extra} className={cn(open && "border-b-0", extra?.className)}>
                  {expand && (
                    <TableCell>
                      {expand.can(r) && (
                        <Button variant="ghost" size="icon-xs" aria-expanded={open} aria-label={expand.label(r)} onClick={() => toggle(row.id)}>
                          <ChevronRight aria-hidden="true" className={cn("transition-transform", open && "rotate-90")} />
                        </Button>
                      )}
                    </TableCell>
                  )}
                  {row.getVisibleCells().map((cell) => {
                    const meta = cell.column.columnDef.meta as Meta<T>;
                    return (
                      <TableCell key={cell.id} className={cn(meta.right && "text-right", typeof meta.className === "function" ? meta.className(r) : meta.className)} title={meta.title?.(r)}>
                        {flexRender(cell.column.columnDef.cell, cell.getContext())}
                      </TableCell>
                    );
                  })}
                  {actions && <RowActions>{actions(r)}</RowActions>}
                </TableRow>
              );
              return (
                <Fragment key={row.id}>
                  {Wrap ? (
                    <Wrap row={r}>{line}</Wrap>
                  ) : (
                    line
                  )}
                  {open && (
                    <TableRow className="hover:bg-transparent">
                      <TableCell colSpan={colSpan} className="h-auto py-2 pl-12 whitespace-normal">
                        {expand.content(r)}
                      </TableCell>
                    </TableRow>
                  )}
                </Fragment>
              );
            })}
          </TableBody>
        </Table>
      </DndContext>
      {data.length === 0 && blank}
    </ListFrame>
  );
}

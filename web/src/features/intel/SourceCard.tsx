import { Pencil, RefreshCw } from "lucide-react";
import { useState } from "react";
import type { IntelEcosystem, IntelSource } from "@/api/types";
import { DataTable, type Col } from "@/components/DataTable";
import { ListSearch } from "@/components/ListSearch";
import { StatusBadge } from "@/components/StatusBadge";
import { Blank, Cell, figure } from "@/components/panel";
import { Button } from "@/components/ui/button";
import { ago, stamp } from "@/lib/dates";
import { useSearch } from "@/lib/useSearch";
import { cn } from "@/lib/utils";
import { EcosystemActions, EcosystemRow, InUse, Result, SourceContext } from "./EcosystemRow";
import { EditSourceDialog } from "./EditSourceDialog";
import { describeSource, records, statusView } from "./model";

const columns: Col<IntelEcosystem>[] = [
  { id: "ecosystem", label: "Ecosystem", fixed: true, value: (e) => e.ecosystem, className: "font-medium", cell: (e) => e.ecosystem },
  { id: "in-use", label: "In use", value: (e) => e.enabled !== false, cell: (e) => <InUse e={e} /> },
  {
    id: "status",
    label: "Status",
    value: (e) => statusView(e.status).label,
    cell: (e) => {
      const s = statusView(e.status);
      return <StatusBadge tone={s.tone} label={s.label} />;
    },
  },
  {
    id: "loaded",
    label: "Last load",
    value: (e) => e.loaded_at,
    className: cn(figure, "text-muted-foreground"),
    cell: (e) => (e.loaded_at ? <time dateTime={e.loaded_at} title={stamp(e.loaded_at)}>{ago(e.loaded_at)}</time> : "—"),
  },
  { id: "records", label: "Records", value: (e) => e.records, right: true, className: figure, cell: (e) => records(e.records) },
  {
    id: "change",
    label: "Last change",
    abbr: "Added · updated · removed in the last load",
    value: (e) => e.added + e.updated + e.removed,
    className: figure,
    cell: (e) => <Change e={e} />,
  },
  {
    id: "result",
    label: "Result",
    className: "max-w-96",
    cell: (e) => <Result e={e} />,
  },
];

// What the last load did to the records. The sign says which figure it is; one that moved takes its tone.
const moved = [
  { key: "added", sign: "+", name: "Added", tone: "text-emerald-700 dark:text-emerald-400" },
  { key: "updated", sign: "~", name: "Updated", tone: "text-(--primary-ink,var(--primary))" },
  { key: "removed", sign: "−", name: "Removed", tone: "text-red-700 dark:text-destructive" },
] as const;

function Change({ e }: { e: IntelEcosystem }) {
  return (
    <span className="inline-flex gap-3">
      {moved.map(({ key, sign, name, tone }) => (
        <span key={key} title={`${name}: ${records(e[key])}`} className={cn("min-w-[5ch] text-right", e[key] ? tone : "text-muted-foreground/60")}>
          {sign}
          {records(e[key])}
        </span>
      ))}
    </span>
  );
}

/** One intel source (specs 064, 065): its name, a toolbar with the search and its actions, a row per ecosystem, and its settings in the foot. */
export function SourceCard({ source, canEdit, onChanged }: { source: IntelSource; canEdit: boolean; onChanged: () => void }) {
  const [editing, setEditing] = useState(false);
  const ecosystems = source.ecosystems ?? [];
  const found = useSearch(ecosystems, (e) => [e.ecosystem, statusView(e.status).label]);
  const facts = `${source.type} · ${describeSource(source).replace(/\.$/, "")}`;
  const baseURL = source.base_url || "No base URL";
  return (
    <Cell
      aria-label={`${source.name} ${source.type}`}
      title={source.name}
      flush
      fill
    >
      <SourceContext.Provider value={{ source: source.name, mode: source.mode, canEdit, onChanged }}>
        <DataTable
          fill
          inset
          className="flex-1"
          rows={found.shown}
          columns={columns}
          rowId={(e) => e.ecosystem}
          // No pages: a row keeps its upload, its sync and the outcome shown in its "Result".
          // ponytail: a row the search hides is unmounted, so it forgets a running upload's progress and that outcome
          // (the load itself goes on and the list reloads after it); keep the state in this card if that matters.
          pageSize={0}
          bar={<ListSearch value={found.q} onChange={found.setQ} label="Filter ecosystems" />}
          count={found.count}
          rowWrap={EcosystemRow}
          actions={canEdit ? (e) => <EcosystemActions e={e} /> : undefined}
          action={
            <>
              {canEdit && (
                <Button variant="outline" size="sm" onClick={() => setEditing(true)}>
                  <Pencil aria-hidden="true" />
                  Edit source
                </Button>
              )}
              <Button variant="outline" size="sm" onClick={onChanged}>
                <RefreshCw aria-hidden="true" />
                Refresh
              </Button>
            </>
          }
          // The foot is one line: the full text stays in the tooltip when it is cut.
          note={
            <span title={`${facts} · ${baseURL}`}>
              {facts} · <span className={source.base_url ? figure : undefined}>{baseURL}</span>
            </span>
          }
          empty={ecosystems.length === 0 ? <Blank>This source has no ecosystems</Blank> : <Blank>Nothing matches the search</Blank>}
        />
      </SourceContext.Provider>
      {editing && <EditSourceDialog source={source} onClose={() => setEditing(false)} onSaved={onChanged} />}
    </Cell>
  );
}

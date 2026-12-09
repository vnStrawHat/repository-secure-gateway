import { useState, type ReactNode } from "react";
import { Navigate, useSearchParams } from "react-router";
import { listAudit, listAuditActions } from "@/api/endpoints";
import type { AuditEntry } from "@/api/types";
import { useSession } from "@/auth/session";
import { CursorNav } from "@/components/CursorNav";
import { DataTable, type Col } from "@/components/DataTable";
import { PageHeader } from "@/components/PageHeader";
import { SearchSelect } from "@/components/SearchSelect";
import { Blank, Facts, figure, Fill, rowLink } from "@/components/panel";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { stamp } from "@/lib/dates";
import { useCursor } from "@/lib/useCursor";
import { useFetch } from "@/lib/useFetch";
import { cn } from "@/lib/utils";
import { detailsText, rfc3339 } from "./model";

const limit = 50;
const keys = ["actor", "action", "target", "from", "to"] as const;
type Filters = Record<(typeof keys)[number], string>;

/** S18 Audit log: newest first, filtered by actor, action, target and time; the selected entry beside the list. */
export function AuditPage() {
  const { can } = useSession();
  const [params, setParams] = useSearchParams();
  // Here, not in the keyed list below: the actions are fetched once, not on every filter.
  const actions = useFetch(() => (can("audit:read") ? listAuditActions() : Promise.resolve([])), []);
  if (!can("audit:read")) return <Navigate to="/" replace />;
  const f = Object.fromEntries(keys.map((k) => [k, params.get(k) ?? ""])) as Filters;

  function set(key: string, value: string) {
    const p = new URLSearchParams(params);
    if (value) p.set(key, value);
    else p.delete(key);
    setParams(p, { replace: true });
  }

  const filters = (
    <>
      <Input className="h-7 w-36" aria-label="Actor" placeholder="Actor" value={f.actor} onChange={(e) => set("actor", e.target.value)} />
      <SearchSelect mono className="w-52" aria-label="Action" all="All actions" search="Search actions" value={f.action} onChange={(v) => set("action", v)} options={actions.data ?? []} />
      <Input className="h-7 w-40 font-mono" aria-label="Target" placeholder="Exact target ID" value={f.target} onChange={(e) => set("target", e.target.value)} />
      <label className="flex items-center gap-2 text-sm text-muted-foreground">
        From
        <Input type="datetime-local" className="h-7 w-48" value={f.from} onChange={(e) => set("from", e.target.value)} />
      </label>
      <label className="flex items-center gap-2 text-sm text-muted-foreground">
        To
        <Input type="datetime-local" className="h-7 w-48" value={f.to} onChange={(e) => set("to", e.target.value)} />
      </label>
      {keys.some((k) => f[k]) && (
        <Button variant="ghost" size="sm" onClick={() => setParams({}, { replace: true })}>
          Clear filters
        </Button>
      )}
    </>
  );

  return (
    <Fill>
      <PageHeader title="Audit log" description="Every change and every blocked download · newest first · times in your browser's time zone" />
      <Entries f={f} filters={filters} />
    </Fill>
  );
}

function Entries({ f, filters }: { f: Filters; filters: ReactNode }) {
  // A new filter starts at the newest page. The list is not remounted for it: a filter field keeps its focus while typed in.
  const key = keys.map((k) => f[k]).join("\n");
  const cursor = useCursor(key);
  const list = useFetch(
    () =>
      listAudit({ ...f, from: rfc3339(f.from), to: rfc3339(f.to), before: cursor.before, limit: String(limit) }),
    [key, cursor.before],
  );
  const rows = list.data ?? [];
  // An entry of another page is not in `rows`: paging clears the selection by itself.
  const [picked, setPicked] = useState<number>();
  const entry = rows.find((e) => e.id === picked);
  const columns: Col<AuditEntry>[] = [
    {
      id: "time",
      label: "Time",
      fixed: true,
      cell: (e) => (
        // The row's click, for the keyboard.
        <button type="button" aria-label={`Details of entry ${e.id}`} className={cn(figure, rowLink, "font-normal")} onClick={() => setPicked(e.id)}>
          {stamp(e.ts)}
        </button>
      ),
    },
    { id: "actor", label: "Actor", className: figure, cell: (e) => e.actor },
    { id: "ip", label: "IP", className: cn(figure, "text-muted-foreground"), cell: (e) => e.client_ip || "—" },
    { id: "action", label: "Action", className: cn(figure, "font-medium"), cell: (e) => e.action },
    // Takes the width that is left, so the list never scrolls sideways beside the entry.
    { id: "target", label: "Target", className: "w-full max-w-0 truncate text-xs", cell: (e) => <Target e={e} /> },
  ];
  return (
    <>
      {list.error && (
        <Alert variant="destructive">
          <AlertDescription>{list.error.message}</AlertDescription>
        </Alert>
      )}
      <div className="flex min-h-0 flex-1 flex-col lg:flex-row">
        <DataTable
          fill
          aria-label="Audit entries"
          className="min-w-0 flex-1"
          rows={rows}
          columns={columns}
          rowId={(e) => String(e.id)}
          // The server pages: a sort would order one page only.
          sort={false}
          pageSize={0}
          rowProps={(e) => ({
            "aria-selected": e.id === picked,
            className: cn("cursor-pointer", e.id === picked && "bg-(--primary-ink,var(--primary))/10 hover:bg-(--primary-ink,var(--primary))/10"),
            onClick: () => setPicked(e.id),
          })}
          bar={filters}
          note="Click an entry for its details"
          pager={<CursorNav newest={cursor.newest} full={rows.length === limit} onNewer={cursor.newer} onOlder={() => cursor.older(rows[rows.length - 1].id)} />}
          empty={list.data && <Blank>{cursor.newest ? "No entries match these filters" : "No older entries"}</Blank>}
        />
        <EntryPane entry={entry} />
      </div>
    </>
  );
}

function Target({ e }: { e: AuditEntry }) {
  if (!e.target_type && !e.target_id) return "—";
  return (
    <>
      <span className="text-muted-foreground">{e.target_type}</span> <span className="font-mono">{e.target_id}</span>
    </>
  );
}

/** The selected entry beside the list (under it below lg): its fields, then its details as JSON. */
function EntryPane({ entry }: { entry?: AuditEntry }) {
  const details = entry ? detailsText(entry.details) : "";
  return (
    <aside aria-label="Entry details" className="flex min-h-0 shrink-0 flex-col border-t bg-(--panel) lg:w-80 lg:border-l xl:w-96 2xl:w-md">
      <h2 className="flex h-10 shrink-0 items-center gap-2 border-b bg-muted/30 px-4 text-sm font-medium">
        Entry {entry && <span className={cn(figure, "font-normal text-muted-foreground")}>#{entry.id}</span>}
      </h2>
      {!entry ? (
        <Blank>Select an entry to see its details</Blank>
      ) : (
        <div className="flex min-h-0 flex-1 flex-col overflow-y-auto">
          <Facts
            rows={[
              ["Time", <span className={figure}>{stamp(entry.ts)}</span>],
              ["Actor", <span className={figure}>{entry.actor}</span>],
              ["IP", <span className={figure}>{entry.client_ip || "—"}</span>],
              ["Action", <span className={cn(figure, "font-medium")}>{entry.action}</span>],
              ["Target", <span className="text-xs"><Target e={entry} /></span>],
            ]}
          />
          <h3 className="border-y px-4 py-2 text-sm font-medium">Details</h3>
          {details ? (
            <pre className="overflow-x-auto p-4 font-mono text-xs leading-relaxed">{details}</pre>
          ) : (
            <Blank>This entry has no details</Blank>
          )}
        </div>
      )}
    </aside>
  );
}

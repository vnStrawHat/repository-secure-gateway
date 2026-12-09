import type { ReactNode } from "react";
import { getNode } from "@/api/endpoints";
import type { NodeDetail, Repository } from "@/api/types";
import { Blank, Cell, Cells, Facts, stack } from "@/components/panel";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { bytes } from "@/lib/bytes";
import { stamp } from "@/lib/dates";
import { useFetch } from "@/lib/useFetch";
import { ComponentTabs } from "./ComponentTabs";
import { FileCells } from "./FileCells";
import { hasSel, selQuery, type Sel } from "./model";

const n = (v: number | undefined) => (v ?? 0).toLocaleString("en-US");

const key = (s: Sel) => JSON.stringify(selQuery(s));

/**
 * The detail column (spec 068): a band on the line of the tree's filter bar,
 * then the selection's own content: a package's tabs, or a node's facts. The
 * selection is the page's, shared with the tree: `onPick` selects a node
 * there, keeping the tab given.
 */
export function NodePane({
  repo,
  info,
  sel,
  tab,
  onPick,
  onTab,
  onGone,
  onChanged,
}: {
  repo: string;
  info?: Repository;
  sel: Sel;
  tab: string;
  onPick: (s: Sel, tab?: string) => void;
  onTab: (tab: string) => void;
  /** After a file was deleted (spec 069). */
  onGone: () => void;
  /** After an exception was saved (spec 071). */
  onChanged: () => void;
}) {
  if (!hasSel(sel)) {
    return (
      <Cell aria-label="Details">
        <Blank>Select a node in the tree to see its details</Blank>
      </Cell>
    );
  }
  if (!sel.name) {
    // A namespace, or a file of no package: its facts, no component.
    return (
      <Pane kind={sel.path ? "File" : "Namespace"} name={sel.path ? sel.path.split("/").pop() : sel.namespace}>
        <Cells grow className={stack}>
          {sel.path ? (
            <FileCells key={key(sel)} repo={repo} info={info} sel={sel} onGone={onGone} />
          ) : (
            <NodeCells key={key(sel)} repo={repo} sel={sel} />
          )}
        </Cells>
      </Pane>
    );
  }
  // Keyed by the package: see ComponentTabs.
  return <ComponentTabs key={key({ ...sel, version: "", path: "" })} repo={repo} info={info} sel={sel} tab={tab} onPick={onPick} onTab={onTab} onGone={onGone} onChanged={onChanged} />;
}

/**
 * The column's frame: the band (as tall as the filter bar beside it, so their
 * rules meet) and what is under it. The band and a tab list stay; from lg a
 * tab's content scrolls, or the whole body where there are no tabs. The body
 * is the container the tabs' columns are sized by.
 */
export function Pane({ kind, name, action, children }: { kind: string; name: ReactNode; action?: ReactNode; children: ReactNode }) {
  return (
    <Cell aria-label="Details" flush fill>
      <div className="flex min-h-10 shrink-0 items-center gap-2 border-b bg-muted/30 px-4 py-1 text-sm">
        <span className="font-medium">{kind}</span>
        <span className="min-w-0 flex-1 truncate font-mono text-xs text-muted-foreground" title={typeof name === "string" ? name : undefined}>
          {name}
        </span>
        {action}
      </div>
      <div className="@container flex min-h-0 flex-1 flex-col lg:overflow-y-auto [&_[data-slot=tabs-list]]:border-t-0 lg:[&_[data-slot=tabs-content]]:overflow-y-auto [&>[data-slot=alert]]:m-4 [&>[data-slot=alert]]:w-auto [&>[data-slot=alert]]:shrink-0 [&>[data-slot=tabs]]:min-h-0">
        {children}
      </div>
    </Cell>
  );
}

/**
 * The facts of a namespace, a package or a version as a cell (a file has
 * `FileCells`). Keyed by the caller: one node per mount. `lead` are rows the
 * caller knows, put before the node's own.
 */
export function NodeCells({ repo, sel, title, lead = [] }: { repo: string; sel: Sel; title?: string; lead?: Row[] }) {
  const detail = useFetch(() => getNode(repo, selQuery(sel)), []);
  const d = detail.data;
  return (
    <Cell title={title} flush>
      {detail.error && (
        <Alert variant="destructive" className="m-4 w-auto">
          <AlertDescription>{detail.error.message}</AlertDescription>
        </Alert>
      )}
      <Facts rows={[...lead, ...(d ? facts(d, repo) : [])]} />
    </Cell>
  );
}

type Row = [label: string, value: ReactNode];

const mono = "font-mono text-xs";

function facts(d: NodeDetail, repo: string): Row[] {
  const member: Row[] = d.repository && d.repository !== repo ? [["Served by", <span className={mono}>{d.repository}</span>]] : [];
  const downloads: Row[] = [
    [
      "Downloads",
      <span className={mono}>
        {n(d.downloads_7d)} in 7 d · {n(d.downloads_30d)} in 30 d · {n(d.downloads)} in all
      </span>,
    ],
    ["Last download", <span className={mono}>{stamp(d.last_downloaded, "never")}</span>],
  ];
  if (d.level === "version") {
    return [
      ...member,
      ["Files", <span className={mono}>{n(d.files)}</span>],
      ["Size", <span className={mono}>{bytes(d.bytes)}</span>],
      ["Stored", <span className={mono}>{stamp(d.created_at)}</span>],
      ...downloads,
    ];
  }
  return [
    ...(d.level === "namespace" ? ([["Names", <span className={mono}>{n(d.names)}</span>]] as Row[]) : []),
    ["Versions", <span className={mono}>{n(d.versions)}</span>],
    ["Files", <span className={mono}>{n(d.files)}</span>],
    ["Size", <span className={mono}>{bytes(d.bytes)}</span>],
  ];
}

import { RefreshCw } from "lucide-react";
import { Link, Navigate } from "react-router";
import { getRisk } from "@/api/endpoints";
import type { RepoRisk } from "@/api/types";
import { useSession } from "@/auth/session";
import { DataTable, type Col, type Expand } from "@/components/DataTable";
import { ListSearch } from "@/components/ListSearch";
import { PageHeader } from "@/components/PageHeader";
import { Blank, Cell, Cells, figure, Fill, Panel, rowLink } from "@/components/panel";
import { StatusBadge } from "@/components/StatusBadge";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { componentLink, packageName } from "@/features/components/model";
import { useFetch } from "@/lib/useFetch";
import { useSearch } from "@/lib/useSearch";
import { cn } from "@/lib/utils";
import { repoLink } from "@/features/repositories/model";
import { findingView, severityKeys, sortRisk } from "./model";
import { SeverityBar } from "./SeverityBar";

const n = (v: number) => v.toLocaleString("en-US");

const columns: Col<RepoRisk>[] = [
  {
    id: "repository",
    label: "Repository",
    fixed: true,
    value: (r) => r.repository,
    cell: (r) => (
      <Link to={repoLink(r.repository)} className={cn(figure, rowLink)}>
        {r.repository}
      </Link>
    ),
  },
  { id: "format", label: "Format", value: (r) => r.format, cell: (r) => r.format },
  { id: "stored", label: "Stored", value: (r) => r.components, right: true, className: figure, cell: (r) => n(r.components) },
  { id: "affected", label: "Affected", value: (r) => r.affected, right: true, className: figure, cell: (r) => n(r.affected) },
  ...severityKeys.map(
    (k): Col<RepoRisk> => ({
      id: k,
      label: findingView(k.toUpperCase()).label,
      value: (r) => r[k],
      cell: (r) =>
        r[k] > 0 ? (
          // The column header names the severity; the dot only repeats it.
          <StatusBadge tone={findingView(k.toUpperCase()).tone} label={n(r[k])} className="font-mono" />
        ) : (
          <span className={cn(figure, "text-muted-foreground")}>0</span>
        ),
    }),
  ),
];

/** S8 Risk overview: findings per hosted or proxy repository, riskiest first. */
export function RiskPage() {
  const { can } = useSession();
  return can("policy:read") ? <Risk /> : <Navigate to="/repositories" replace />;
}

function Risk() {
  const list = useFetch(getRisk, []);
  const rows = sortRisk(list.data);
  const found = useSearch(rows, (r) => [r.repository, r.format]);
  // Totals of the rows below: every finding belongs to one hosted or proxy repository.
  const total = (k: (typeof severityKeys)[number] | "components" | "affected") => rows.reduce((sum, r) => sum + r[k], 0);
  return (
    <Fill>
      <PageHeader
        title="Risk overview"
        description="Findings on stored components, from the loaded intel data · one finding per component and advisory"
      />
      {list.error && (
        <Alert variant="destructive">
          <AlertDescription>
            {list.error.message}{" "}
            <Button variant="link" size="xs" className="h-auto p-0" onClick={list.reload}>
              Try again
            </Button>
          </AlertDescription>
        </Alert>
      )}
      {list.data && (
        <Panel fill>
          <SeverityBar
            aria-label="Findings in all repositories"
            counts={Object.fromEntries(severityKeys.map((k) => [k, total(k)])) as Record<(typeof severityKeys)[number], number>}
            context={`findings on ${n(total("affected"))} of ${n(total("components"))} stored components`}
          />
          <Cells fill>
            <Cell title="Repositories" note="hosted and proxy, riskiest first · a group shows through its members" aria-label="Risk per repository" flush fill>
              <DataTable
                fill
                inset
                className="flex-1"
                rows={found.shown}
                columns={columns}
                rowId={(r) => r.repository}
                expand={expand}
                bar={<ListSearch value={found.q} onChange={found.setQ} label="Filter repositories" />}
                resetKey={found.q}
                count={found.count}
                action={
                  <Button variant="outline" size="sm" onClick={list.reload}>
                    <RefreshCw aria-hidden="true" />
                    Refresh
                  </Button>
                }
                empty={rows.length === 0 ? <Blank>No hosted or proxy repositories</Blank> : <Blank>Nothing matches the search</Blank>}
              />
            </Cell>
          </Cells>
        </Panel>
      )}
    </Fill>
  );
}

// A repository's top components, under its row.
const expand: Expand<RepoRisk> = {
  can: (r) => (r.top ?? []).length > 0,
  label: (r) => `Top components of ${r.repository}`,
  content: (r) => (
    <ul aria-label={`Top components of ${r.repository}`} className="flex flex-col gap-1">
      {(r.top ?? []).map((t) => {
        const v = findingView(t.severity);
        return (
          <li key={`${t.namespace}/${t.name}@${t.version}`} className="flex flex-wrap items-center gap-2">
            <StatusBadge tone={v.tone} label={v.label} />
            <Link to={componentLink(r.repository, t.namespace, t.name, t.version)} className={figure}>
              {packageName(r.format, t.namespace, t.name)} {t.version}
            </Link>
            <span className="text-xs text-muted-foreground">
              {t.advisories} {t.advisories === 1 ? "advisory" : "advisories"}
            </span>
          </li>
        );
      })}
    </ul>
  ),
};

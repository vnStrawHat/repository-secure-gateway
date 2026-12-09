import { ArrowRight, Check, CircleCheck, RefreshCw } from "lucide-react";
import { useState, type ReactNode } from "react";
import { Link, Navigate } from "react-router";
import { ackAlert, getOverview } from "@/api/endpoints";
import { ApiError } from "@/api/client";
import type { Overview, SecurityAlert } from "@/api/types";
import { useSession } from "@/auth/session";
import { PageHeader } from "@/components/PageHeader";
import { gate } from "@/components/gate";
import { Blank, Cell, Cells, figure, Panel, rowLink, Stat } from "@/components/panel";
import { StatusBadge } from "@/components/StatusBadge";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { statusView } from "@/features/intel/model";
import { findingView, severityKeys } from "@/features/risk/model";
import { ago, stamp } from "@/lib/dates";
import { useFetch } from "@/lib/useFetch";
import { cn } from "@/lib/utils";
import { repoLink } from "@/features/repositories/model";
import { alertLinkText, alertView, blockedComponent, share } from "./model";

/** S2 Overview: findings by severity, open alerts, recent blocks, intel freshness. */
export function OverviewPage() {
  const { can } = useSession();
  return can("policy:read") ? <Dashboard /> : <Navigate to="/repositories" replace />;
}

function Dashboard() {
  const { can } = useSession();
  const o = useFetch(getOverview, []);
  const d = o.data;
  const open = d?.alerts?.length ?? 0;
  return (
    <>
      <PageHeader
        title="Overview"
        description={d ? `${open} open ${open === 1 ? "alert" : "alerts"} · ${d.risk.components.toLocaleString("en-US")} stored components with findings` : "Loading…"}
        actions={
          <Button variant="outline" size="sm" onClick={o.reload}>
            <RefreshCw aria-hidden="true" />
            Refresh
          </Button>
        }
      />
      {o.error && (
        <Alert variant="destructive">
          <AlertDescription>{o.error.message}</AlertDescription>
        </Alert>
      )}
      {d && (
        <Panel>
          <Risk risk={d.risk} />
          <Cells>
            <Alerts alerts={d.alerts ?? []} canAck={can("policy:edit")} canIntel={can("intel:read")} canSettings={can("settings:read")} onChanged={o.reload} />
          </Cells>
          <Cells cols={3} grow>
            <Blocks blocks={d.recent_blocks ?? []} />
            <Intel intel={d.intel ?? []} canOpen={can("intel:read")} />
          </Cells>
        </Panel>
      )}
    </>
  );
}

const CellLink = ({ to, children }: { to: string; children: ReactNode }) => (
  <Button variant="ghost" size="xs" nativeButton={false} render={<Link to={to} />}>
    {children}
    <ArrowRight data-icon="inline-end" aria-hidden="true" />
  </Button>
);

function Alerts({
  alerts,
  canAck,
  canIntel,
  canSettings,
  onChanged,
}: {
  alerts: SecurityAlert[];
  canAck: boolean;
  canIntel: boolean;
  canSettings: boolean;
  onChanged: () => void;
}) {
  const [busy, setBusy] = useState<number>();
  const [error, setError] = useState("");

  async function ack(id: number) {
    setBusy(id);
    setError("");
    try {
      await ackAlert(id);
    } catch (err) {
      // 404: someone else acknowledged it first; the reload drops it.
      if (!(err instanceof ApiError && err.status === 404)) setError((err as Error).message);
    } finally {
      setBusy(undefined);
      onChanged();
    }
  }

  return (
    <Cell title="Needs attention" note={alerts.length ? `${alerts.length} open` : undefined} flush>
      {error && (
        <Alert variant="destructive" className="m-4 w-auto">
          <AlertDescription>{error}</AlertDescription>
        </Alert>
      )}
      {alerts.length === 0 && (
        <div className="flex h-24 flex-col items-center justify-center gap-1.5 text-sm text-muted-foreground">
          <CircleCheck aria-hidden="true" className="size-5" />
          No open alerts
        </div>
      )}
      {alerts.length > 0 && (
        <ul className="divide-y">
          {alerts.map((a, i) => {
            const v = alertView(a.severity);
            return (
              <li key={a.id ?? `${a.kind}-${i}`} className="flex min-h-8 flex-wrap items-center gap-x-3 gap-y-1 px-4 py-1">
                <StatusBadge tone={v.tone} label={v.label} />
                <span className="min-w-0 flex-1">{a.title}</span>
                {a.created_at && (
                  <time dateTime={a.created_at} title={stamp(a.created_at)} className={cn(figure, "text-muted-foreground")}>
                    {ago(a.created_at)}
                  </time>
                )}
                {(a.kind !== "intel" || canIntel) && (a.kind !== "scanner" || canSettings) && (
                  <Button variant="outline" size="xs" nativeButton={false} render={<Link to={a.link} />}>
                    {alertLinkText(a.kind)}
                  </Button>
                )}
                {canAck && a.id !== undefined && (
                  <Button variant="outline" size="xs" disabled={busy === a.id} onClick={() => ack(a.id!)}>
                    <Check aria-hidden="true" />
                    Acknowledge
                  </Button>
                )}
              </li>
            );
          })}
        </ul>
      )}
    </Cell>
  );
}

/** Findings on stored components: per severity its count and its share of the total, each a link to the risk overview. */
function Risk({ risk }: { risk: Overview["risk"] }) {
  const n = (v: number) => v.toLocaleString("en-US");
  const tile = "text-foreground hover:bg-muted";
  const total = severityKeys.reduce((sum, k) => sum + risk[k], 0);
  return (
    <>
      <Cells>
        <Cell title="Findings on stored components" note={`${n(total)} in total · each severity with its share`} flush />
      </Cells>
      <Cells className="grid-cols-2 sm:grid-cols-4 xl:grid-cols-7" aria-label="Findings on stored components">
      {severityKeys.map((k) => {
        const v = findingView(k.toUpperCase());
        const bad = risk[k] > 0 && (v.tone === "severe" || v.tone === "danger");
        return (
          <Link key={k} to="/risk" data-slot="stat" className="contents">
            <Stat label={v.label} value={<span className={cn(bad && "text-destructive")}>{n(risk[k])}</span>} className={tile}>
              {share(risk[k], total)}
            </Stat>
          </Link>
        );
      })}
      <Link to="/risk" data-slot="stat" className="contents">
        <Stat label="Components" value={n(risk.components)} className={tile}>
          affected
        </Stat>
      </Link>
      </Cells>
    </>
  );
}

function Intel({ intel, canOpen }: { intel: NonNullable<Overview["intel"]>; canOpen: boolean }) {
  return (
    <Cell title="Intel freshness" action={canOpen && <CellLink to="/intel">Intel sources</CellLink>} flush>
      {intel.length === 0 ? (
        <Blank>No intel sources are configured</Blank>
      ) : (
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead>Ecosystem</TableHead>
              <TableHead>Status</TableHead>
              <TableHead>Last load</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {intel.map((e, i) => {
              const s = statusView(e.status);
              return (
                <TableRow key={`${e.ecosystem}-${i}`}>
                  <TableCell className="font-medium">{e.ecosystem}</TableCell>
                  <TableCell>
                    <StatusBadge tone={s.tone} label={s.label} />
                  </TableCell>
                  <TableCell className={cn(figure, "text-muted-foreground")}>
                    {e.loaded_at ? <time dateTime={e.loaded_at} title={stamp(e.loaded_at)}>{ago(e.loaded_at)}</time> : "—"}
                  </TableCell>
                </TableRow>
              );
            })}
          </TableBody>
        </Table>
      )}
    </Cell>
  );
}

function Blocks({ blocks }: { blocks: NonNullable<Overview["recent_blocks"]> }) {
  return (
    <Cell title="Recent blocks" note="newest first" className="lg:col-span-2" flush>
      {blocks.length === 0 ? (
        <Blank>No blocked downloads recorded</Blank>
      ) : (
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead>Time</TableHead>
              <TableHead>Actor</TableHead>
              <TableHead>Repository</TableHead>
              <TableHead>Component</TableHead>
              <TableHead>Reasons</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {blocks.map((b, i) => {
              const c = blockedComponent(b.repository, b.component);
              return (
                <TableRow key={`${b.ts}-${i}`}>
                  <TableCell className={cn(figure, gate("block"), "text-muted-foreground")}>
                    <time dateTime={b.ts} title={stamp(b.ts)}>
                      {ago(b.ts)}
                    </time>
                  </TableCell>
                  <TableCell>{b.actor}</TableCell>
                  <TableCell className={figure}>
                    {b.repository ? <Link to={repoLink(b.repository)} className={cn(rowLink, "font-normal")}>{b.repository}</Link> : "—"}
                  </TableCell>
                  <TableCell className={cn(figure, "max-w-72 truncate")} title={c?.label ?? b.component}>
                    {c ? <Link to={c.link} className={cn(rowLink, "font-normal")}>{c.label}</Link> : b.component}
                  </TableCell>
                  {/* Takes the width that is left, so the table never scrolls sideways. */}
                  <TableCell className="w-full max-w-0 truncate text-muted-foreground" title={(b.reasons ?? []).join(" · ")}>
                    {(b.reasons ?? []).join(" · ") || "—"}
                  </TableCell>
                </TableRow>
              );
            })}
          </TableBody>
        </Table>
      )}
    </Cell>
  );
}

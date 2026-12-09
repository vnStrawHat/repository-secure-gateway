import { RefreshCw } from "lucide-react";
import { useEffect, useState, type ReactNode } from "react";
import { Link } from "react-router";
import { getImageScans, rescanImage } from "@/api/endpoints";
import type { ImageFinding, ImageScan } from "@/api/types";
import { useSession } from "@/auth/session";
import { DataTable, type Col } from "@/components/DataTable";
import { ListSearch } from "@/components/ListSearch";
import { Blank, Cell, figure } from "@/components/panel";
import { StatusBadge } from "@/components/StatusBadge";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Option, SelectBox } from "@/components/SelectBox";
import { stamp } from "@/lib/dates";
import { useFetch } from "@/lib/useFetch";
import { filter } from "@/lib/useSearch";
import { useSave } from "@/lib/useSave";
import { cn } from "@/lib/utils";
import {
  decisionView,
  findingTarget,
  scanStatusView,
  severityCounts,
  severityOrder,
  severityView,
  sortFindings,
  vendorStatus,
} from "./model";

const POLL_MS = 5000;

const columns: Col<ImageFinding>[] = [
  { id: "package", label: "Package", value: (f) => f.package, className: figure, cell: (f) => f.package },
  {
    id: "target",
    label: "Found in",
    value: (f) => f.target && findingTarget(f.target),
    className: cn(figure, "max-w-56 truncate text-muted-foreground"),
    title: (f) => f.target,
    cell: (f) => findingTarget(f.target),
  },
  { id: "advisory", label: "Advisory", fixed: true, value: (f) => f.id, className: cn(figure, "font-medium"), title: (f) => f.summary, cell: (f) => f.id },
  {
    id: "severity",
    label: "Severity",
    value: severityOrder,
    cell: (f) => <StatusBadge {...severityView(f)} />,
  },
  { id: "cvss", label: "CVSS", value: (f) => f.cvss, right: true, className: figure, cell: (f) => (f.cvss == null ? "—" : f.cvss.toFixed(1)) },
  {
    id: "fixed",
    label: "Fixed in",
    value: (f) => f.fixed,
    className: figure,
    cell: (f) => f.fixed || <span className="font-sans text-sm text-muted-foreground">None</span>,
  },
  { id: "status", label: "Vendor status", value: (f) => f.status, className: "text-muted-foreground", cell: (f) => vendorStatus(f.status) },
];

/**
 * The OS package scan of one Docker tag (spec 030): one block per image, or per
 * stored child of a multi-arch index. Polls while any image is pending. The
 * parent keys it by repository and tag.
 */
export function ImageScanPanel({ repository, image, tag }: { repository: string; image: string; tag: string }) {
  const { can } = useSession();
  const report = useFetch(() => getImageScans(repository, image, tag), []);
  const r = report.data;
  const pending = !!r?.images.some((i) => i.status === "pending");

  useEffect(() => {
    if (!pending) return;
    const t = setInterval(report.reload, POLL_MS);
    return () => clearInterval(t);
  }, [pending, report.reload]);

  return (
    <Cell aria-label={`Image scan · ${tag}`} title="Image scan" note={<span className="font-mono text-xs">{tag}</span>} flush>
      <p className="px-4 py-3 text-sm text-muted-foreground">
        The packages the scanner finds in the image (OS packages and language package files), matched with its
        vulnerability database.
      </p>
      {report.error && (
        <Alert variant="destructive" className="m-4 mt-0 w-auto">
          <AlertDescription>{report.error.message}</AlertDescription>
        </Alert>
      )}
      {!r && !report.error && <p className="px-4 pb-3 text-sm text-muted-foreground">Loading…</p>}
      {r && r.images.length === 0 && <Blank>No image of this tag is stored yet, so there is nothing to scan</Blank>}
      {r?.images.map((i) => (
        <ImageBlock
          key={i.digest}
          scan={i}
          holder={r.repository}
          multi={r.images.length > 1}
          canRescan={can("repositories:edit")}
          onQueued={report.reload}
        />
      ))}
    </Cell>
  );
}

function ImageBlock({
  scan,
  holder,
  multi,
  canRescan,
  onQueued,
}: {
  scan: ImageScan;
  holder: string;
  multi: boolean;
  canRescan: boolean;
  onQueued: () => void;
}) {
  const { can } = useSession();
  const [severity, setSeverity] = useState("");
  const [q, setQ] = useState("");
  const [queued, setQueued] = useState(false);
  const { failure, busy, run } = useSave();
  const counts = severityCounts(scan.findings);
  const rows = filter(sortFindings(scan.findings, severity), q, (f) => [f.id, f.package, f.target, f.fixed]);
  const d = scan.decision ?? { action: "allow", reasons: null };

  async function rescan() {
    setQueued(false);
    if (await run(() => rescanImage(holder, scan.digest))) {
      setQueued(true);
      onQueued();
    }
  }

  return (
    <div className="flex min-w-0 flex-col border-t">
      <div className="flex min-w-0 flex-col gap-3 p-4">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div className="flex min-w-0 flex-wrap items-center gap-2">
            <StatusBadge {...scanStatusView(scan.status)} />
            {multi && (
              <code className={cn(figure, "truncate text-muted-foreground")} title={scan.digest}>
                {scan.digest.slice(0, 19)}…
              </code>
            )}
          </div>
          {canRescan && (
            <div className="flex items-center gap-2">
              {queued && <span className="text-xs text-muted-foreground">Rescan queued</span>}
              {/* Each rescan queues a job: none while one is waiting. */}
              <Button variant="outline" size="xs" disabled={busy || scan.status === "pending"} onClick={rescan}>
                <RefreshCw aria-hidden="true" />
                Rescan
              </Button>
            </div>
          )}
        </div>

        {failure && (
          <Alert variant="destructive">
            <AlertDescription>{failure}</AlertDescription>
          </Alert>
        )}

        {scan.status === "pending" && (
          <p className="text-sm text-muted-foreground">Waiting for the scan job; this refreshes every few seconds</p>
        )}
        {scan.status === "no-data" && (
          <p className="text-sm">
            Not scanned yet, so not known to be clean. The image is scanned once the database is downloaded.
            {can("settings:read") && (
              <>
                {" "}
                See <Link to="/settings?tab=scanner">Settings · Image scanner</Link>.
              </>
            )}
          </p>
        )}
        {scan.eosl && (
          <p className="flex flex-wrap items-center gap-2 text-sm">
            <StatusBadge tone="warning" label="End of life" />
            The vendor no longer publishes fixes for {scan.os || "this OS"}.
          </p>
        )}
        {(scan.status === "unsupported" || scan.status === "failed") && (
          <p className="text-sm text-muted-foreground">{scan.error || "No reason given."}</p>
        )}

        {scan.status !== "pending" && (
          <dl className="grid grid-cols-[repeat(auto-fit,minmax(140px,1fr))] gap-3">
            <Fact label="OS">{scan.os || "—"}</Fact>
            <Fact label="Packages">{scan.status === "scanned" ? scan.packages : "—"}</Fact>
            <Fact label="Scanned">{stamp(scan.scanned_at)}</Fact>
            {!multi && (
              <Fact label="Digest">
                <code className="block truncate" title={scan.digest}>
                  {scan.digest}
                </code>
              </Fact>
            )}
          </dl>
        )}

        {d.action !== "allow" && (
          <div className="flex flex-col gap-1.5">
            <div className="flex items-center gap-2 text-sm">
              Image rules: <StatusBadge {...decisionView(d.action)} />
            </div>
            <ul className="list-disc pl-5 font-mono text-xs text-muted-foreground">
              {(d.reasons ?? []).map((x) => (
                <li key={x}>{x}</li>
              ))}
            </ul>
          </div>
        )}
      </div>

      {scan.status === "scanned" && (
        <DataTable
          aria-label="Image advisories"
          // The rows scroll inside 480px, so there are no pages; without a row the table is left out and the bar closes the block.
          pageSize={0}
          className="border-b-0 [&>:last-child]:border-b-0 [&>[data-slot=table-container]]:max-h-[480px] [&>[data-slot=table-container]]:overflow-y-auto [&>[data-slot=table-container]:has(tbody:empty)]:hidden [&:has(tbody:empty)>:first-child]:border-b-0"
          rows={rows}
          columns={columns}
          rowId={(f) => `${f.id}\n${f.package}\n${f.target ?? ""}`}
          resetKey={`${q}\n${severity}`}
          bar={
            <>
              <ListSearch value={q} onChange={setQ} label="Filter advisories" />
              <span className="text-sm font-medium">
                {scan.findings?.length
                  ? `${scan.findings.length} ${scan.findings.length === 1 ? "advisory" : "advisories"}`
                  : "No advisories found."}
              </span>
              {counts.length > 0 && (
                <SelectBox
                  aria-label="Filter by severity"
                  size="sm"
                  className="w-48"
                  value={severity}
                  onChange={(v) => setSeverity(v)}
                >
                  <Option value="">All severities</Option>
                  {counts.map((c) => (
                    <Option key={c.severity} value={c.severity}>
                      {severityView({ kind: "", severity: c.severity }).label} ({c.count})
                    </Option>
                  ))}
                </SelectBox>
              )}
            </>
          }
        />
      )}
    </div>
  );
}

function Fact({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="flex min-w-0 flex-col gap-1">
      <dt className="text-xs text-muted-foreground">{label}</dt>
      <dd className="min-w-0 font-mono text-xs break-words">{children}</dd>
    </div>
  );
}

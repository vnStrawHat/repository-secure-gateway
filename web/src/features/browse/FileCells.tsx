import { useState } from "react";
import { deleteFile, getNode, getRepo } from "@/api/endpoints";
import type { NodeDetail, Repository } from "@/api/types";
import { ConfirmDialog } from "@/components/ConfirmDialog";
import { CopyButton } from "@/components/CopyButton";
import { DayLine } from "@/components/DayLine";
import { Blank, Cell, Facts, figure } from "@/components/panel";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { repoUrl } from "@/features/repositories/model";
import { bytes } from "@/lib/bytes";
import { stamp } from "@/lib/dates";
import { useFetch } from "@/lib/useFetch";
import { cn } from "@/lib/utils";
import { selQuery, type Sel } from "./model";

const n = (v: number | undefined) => (v ?? 0).toLocaleString("en-US");
const mono = "font-mono text-xs";

type Row = [label: string, value: React.ReactNode];

/**
 * A file's details as cells (spec 069): its downloads by day, what it is,
 * where it is kept and where it came from, and who fetched it last.
 * Keyed by the caller: one file per mount. `pkg` is the package's name where
 * the caller knows it; `onGone` runs after the file was deleted.
 */
export function FileCells({ repo, info, sel, pkg, onGone }: { repo: string; info?: Repository; sel: Sel; pkg?: string; onGone: () => void }) {
  // ponytail: today's offset for all thirty days; a day is an hour off across a clock change.
  const detail = useFetch(() => getNode(repo, { ...selQuery(sel), offset: String(-new Date().getTimezoneOffset()) }), []);
  if (!detail.data) {
    return (
      <Cell title="File info">
        {detail.error ? (
          <Alert variant="destructive">
            <AlertDescription>{detail.error.message}</AlertDescription>
          </Alert>
        ) : (
          <p className="text-sm text-muted-foreground">Loading…</p>
        )}
      </Cell>
    );
  }
  return <File d={detail.data} repo={repo} info={info} sel={sel} pkg={pkg} onGone={onGone} />;
}

function File({ d, repo, info, sel, pkg, onGone }: { d: NodeDetail; repo: string; info?: Repository; sel: Sel; pkg?: string; onGone: () => void }) {
  const at = d.repository ?? repo;
  // The repository that holds the file: a group's member, which the viewer may not be allowed to read.
  const holder = useFetch(() => (info?.name === at ? Promise.resolve(info) : getRepo(at)), []).data;
  const [asking, setAsking] = useState(false);
  const format = holder?.format ?? info?.format;
  const path = d.path ?? "";
  const name = path.split("/").pop() ?? "";
  // Its address where it is browsed: a group serves a member's file at the same path. A Docker manifest has none.
  const url = format && format !== "docker" ? repoUrl(repo) + encodeURI(path.replace(/^\//, "")).replace(/[?#]/g, encodeURIComponent) : "";
  const whole = pkg ?? [sel.namespace, sel.name].filter(Boolean).join("/");
  const coordinate = sel.version && sel.version !== "-" ? `${whole}${format === "maven" || format === "docker" ? ":" : "@"}${sel.version}` : whole;
  const daily = d.daily ?? [];

  const origin: Row[] = d.last_verified
    ? [
        ...(holder?.proxy?.url ? ([["Upstream", <span className={cn(mono, "break-all")}>{holder.proxy.url}</span>]] as Row[]) : []),
        ["Last verified", <span className={mono}>{stamp(d.last_verified)}</span>],
        ...(d.upstream_etag ? ([["Upstream ETag", <span className={cn(mono, "break-all")}>{d.upstream_etag}</span>]] as Row[]) : []),
        ...(d.upstream_modified ? ([["Upstream Last-Modified", <span className={mono}>{d.upstream_modified}</span>]] as Row[]) : []),
      ]
    : [];

  return (
    <>
      <Cell title="Trends" note="downloads a day, 30 days" body="gap-3">
        <DayLine
          counts={daily}
          unit="download"
          label={`Downloads a day over the last ${daily.length} days: ${n(d.downloads_30d)} in all, at most ${n(Math.max(0, ...daily))} in a day`}
        />
        <dl className="grid grid-cols-3 gap-2 text-xs">
          {(
            [
              ["7 days", d.downloads_7d],
              ["30 days", d.downloads_30d],
              ["All time", d.downloads],
            ] as const
          ).map(([label, v]) => (
            <div key={label}>
              <dt className="text-muted-foreground">{label}</dt>
              <dd className="font-mono text-sm tabular-nums">{n(v)}</dd>
            </div>
          ))}
        </dl>
        <p className="text-xs text-muted-foreground">
          Last download <span className="font-mono">{stamp(d.last_downloaded, "never")}</span>
        </p>
      </Cell>
      <Cell
        title="File info"
        flush
        action={
          <span className="flex gap-1">
            {url && (
              <Button variant="outline" size="xs" nativeButton={false} render={<a href={url} download={name} />}>
                Download
              </Button>
            )}
            {url && <CopyButton text={url} label="Copy URL" className="font-medium text-foreground" />}
            {d.can_delete && (
              <Button variant="destructive" size="xs" onClick={() => setAsking(true)}>
                Delete
              </Button>
            )}
          </span>
        }
      >
        <Facts
          rows={[
            ["Coordinate", <span className={cn(mono, "break-all")}>{coordinate || "—"}</span>],
            ["Path", <span className={cn(mono, "break-all")}>{path}</span>],
            ["Size", <span className={mono}>{bytes(d.size ?? 0)}</span>],
            ["Content type", <span className={mono}>{d.content_type || "—"}</span>],
            [
              "SHA-256",
              <span className="inline-flex items-center justify-end gap-2">
                <span className={cn(mono, "break-all")}>{d.sha256}</span>
                {d.sha256 && <CopyButton icon text={d.sha256} label="Copy SHA-256" />}
              </span>,
            ],
          ]}
        />
      </Cell>
      <Cell title="Storage and origin" flush>
        <Facts
          rows={[
            ["Repository", <span className={mono}>{holder ? `${at} · ${holder.type}` : at}</span>],
            ["Stored", <span className={mono}>{stamp(d.created_at)}</span>],
            ["Blob store", <span className={mono}>{d.blob_store || "—"}</span>],
            ["Blob created", <span className={mono}>{stamp(d.blob_created)}</span>],
            ["Blob updated", <span className={mono}>{stamp(d.blob_touched)}</span>],
            ...origin,
          ]}
        />
      </Cell>
      <Recent d={d} />
      <ConfirmDialog
        open={asking}
        onOpenChange={setAsking}
        title={`Delete ${name}?`}
        description={
          holder?.type === "proxy"
            ? `It is removed from the cache of ${at}. The gateway fetches it again when it is next asked for, if the policy allows it.`
            : `It is removed from ${at}, and its version with it when this is its last file. This cannot be undone.`
        }
        action="Delete file"
        onConfirm={async () => {
          await deleteFile(at, path);
          onGone();
        }}
      />
    </>
  );
}

function Recent({ d }: { d: NodeDetail }) {
  const rows = d.recent ?? [];
  return (
    <Cell title="Recent downloads" flush>
      {rows.length === 0 ? (
        <Blank>Not downloaded yet</Blank>
      ) : (
        <Table aria-label="Recent downloads">
          <TableHeader>
            <TableRow>
              <TableHead>Time</TableHead>
              <TableHead>User</TableHead>
              <TableHead>Client IP</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {rows.map((x, i) => (
              <TableRow key={`${x.ts}-${i}`}>
                <TableCell className={cn(figure, "text-muted-foreground")}>{stamp(x.ts)}</TableCell>
                <TableCell>{x.user}</TableCell>
                <TableCell className={figure}>{x.client_ip}</TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
      )}
    </Cell>
  );
}

import { Plus, Trash2 } from "lucide-react";
import { useState } from "react";
import { Link, Navigate, useSearchParams } from "react-router";
import { deleteException, listExceptions, listRepos } from "@/api/endpoints";
import type { PolicyException } from "@/api/types";
import { useSession } from "@/auth/session";
import { RowAction } from "@/components/RowActions";
import { ConfirmDialog } from "@/components/ConfirmDialog";
import { DataTable, type Col } from "@/components/DataTable";
import { ListSearch } from "@/components/ListSearch";
import { PageHeader } from "@/components/PageHeader";
import { Blank, figure, Fill, pageTabs, rowLink, TabHead } from "@/components/panel";
import { StatusBadge } from "@/components/StatusBadge";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Tabs, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { day } from "@/lib/dates";
import { useFetch } from "@/lib/useFetch";
import { useSearch } from "@/lib/useSearch";
import { cn } from "@/lib/utils";
import { ExceptionDialog } from "./ExceptionDialog";
import { repoLink } from "@/features/repositories/model";
import { exceptionDraft, exceptionsOf, hasPrefill, prefillKeys, type ExceptionDraft } from "./model";

/** S11 Exceptions: approved ways through a malicious flag or a rule; active and expired lists. */
export function ExceptionsPage() {
  const { can } = useSession();
  return can("policy:read") ? <Exceptions canEdit={can("policy:edit")} /> : <Navigate to="/repositories" replace />;
}

function Exceptions({ canEdit }: { canEdit: boolean }) {
  const [params, setParams] = useSearchParams();
  const expired = params.get("tab") === "expired";
  // Tagged with its tab: useFetch keeps the other tab's rows until the new ones arrive.
  const list = useFetch(async () => ({ expired, rows: await listExceptions(expired) }), [expired]);
  const loaded = list.data?.expired === expired;
  const repos = useFetch(listRepos, []);
  // Another screen's "Add exception" link opens the form prefilled.
  const [creating, setCreating] = useState<ExceptionDraft | undefined>(() =>
    canEdit && hasPrefill(params) ? exceptionDraft(params) : undefined,
  );
  const [deleting, setDeleting] = useState<PolicyException>();
  const rows = loaded ? exceptionsOf(list.data!.rows, expired) : [];
  const found = useSearch(rows, (x) => [x.package, x.repository, x.format, x.versions, x.advisory_id, x.reason, x.approved_by]);

  function closeCreate() {
    setCreating(undefined);
    const p = new URLSearchParams(params);
    prefillKeys.forEach((k) => p.delete(k));
    setParams(p, { replace: true });
  }

  const columns: Col<PolicyException>[] = [
    {
      id: "scope",
      label: "Scope",
      value: (x) => x.repository,
      cell: (x) =>
        x.repository ? (
          <Link to={repoLink(x.repository)} className={cn(figure, rowLink, "font-normal")}>
            {x.repository}
          </Link>
        ) : (
          <span className="text-muted-foreground">Global</span>
        ),
    },
    { id: "format", label: "Format", value: (x) => x.format, cell: (x) => x.format },
    { id: "package", label: "Package", fixed: true, value: (x) => x.package, className: cn(figure, "font-medium"), cell: (x) => x.package },
    { id: "versions", label: "Versions", value: (x) => x.versions, className: cn(figure, "text-muted-foreground"), cell: (x) => x.versions || "all" },
    { id: "advisory", label: "Advisory", value: (x) => x.advisory_id, className: cn(figure, "text-muted-foreground"), cell: (x) => x.advisory_id || "any" },
    { id: "reason", label: "Reason", value: (x) => x.reason, className: "max-w-72 truncate", title: (x) => x.reason, cell: (x) => x.reason },
    { id: "approved-by", label: "Approved by", value: (x) => x.approved_by, cell: (x) => x.approved_by },
    {
      id: "expires",
      label: "Expires",
      value: (x) => x.expires_at,
      cell: (x) =>
        x.expires_at === null ? (
          <StatusBadge tone="neutral" label="Never" />
        ) : x.expired ? (
          <StatusBadge tone="danger" label={`Expired ${day(x.expires_at)}`} />
        ) : (
          <span className={figure}>{day(x.expires_at)}</span>
        ),
    },
  ];

  return (
    <Fill>
      <PageHeader
        title="Exceptions"
        description="Each exception lets matching versions through a malicious flag or a policy rule, never past the whitelist · expired exceptions stop matching"
      />
      {list.error && (
        <Alert variant="destructive">
          <AlertDescription>{list.error.message}</AlertDescription>
        </Alert>
      )}
      <Tabs
        value={expired ? "expired" : "active"}
        onValueChange={(t) => setParams(t === "expired" ? { tab: t } : {}, { replace: true })}
        className="min-h-0 flex-1 gap-0"
      >
        <TabsList variant="line" className={pageTabs} aria-label="Exception lists">
          <TabsTrigger value="active">Active</TabsTrigger>
          <TabsTrigger value="expired">Expired</TabsTrigger>
        </TabsList>
        {/* One list for both tabs: the tab picks which exceptions are fetched. */}
        <TabHead title={expired ? "Expired exceptions" : "Active exceptions"}>
          {expired ? "Past their end: they no longer match" : "In force: versions that match one pass the check it names"}
        </TabHead>
        <DataTable
          fill
          inset
          className="flex-1"
          aria-label={expired ? "Expired exceptions" : "Active exceptions"}
          rows={found.shown}
          columns={columns}
          rowId={(x) => String(x.id)}
          bar={<ListSearch value={found.q} onChange={found.setQ} label="Filter exceptions" />}
          resetKey={found.q}
          count={found.count}
          action={
            canEdit && (
              <Button size="sm" onClick={() => setCreating(exceptionDraft())}>
                <Plus aria-hidden="true" />
                Add exception
              </Button>
            )
          }
          actions={
            canEdit
              ? (x) => (
                  <RowAction label="Delete" tone="danger" onClick={() => setDeleting(x)}>
                    <Trash2 aria-hidden="true" />
                  </RowAction>
                )
              : undefined
          }
          empty={loaded && (rows.length === 0 ? <Blank>{expired ? "No expired exceptions." : "No active exceptions."}</Blank> : <Blank>Nothing matches the search</Blank>)}
        />
      </Tabs>

      {creating && (
        <ExceptionDialog
          initial={creating}
          repos={(repos.data ?? []).filter((r) => r.type !== "group")}
          onClose={closeCreate}
          onSaved={list.reload}
        />
      )}
      <ConfirmDialog
        open={!!deleting}
        onOpenChange={(o) => !o && setDeleting(undefined)}
        title={`Delete the exception for ${deleting?.package ?? ""}?`}
        description="Versions it lets through are checked again without it on their next request."
        action="Delete exception"
        onConfirm={async () => {
          await deleteException(deleting!.id);
          list.reload();
        }}
      />
    </Fill>
  );
}

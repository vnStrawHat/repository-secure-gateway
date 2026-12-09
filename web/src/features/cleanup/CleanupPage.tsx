import { Eye, Pencil, Plus, Trash2 } from "lucide-react";
import { useState } from "react";
import { Link, Navigate } from "react-router";
import { deleteCleanup, listCleanup } from "@/api/endpoints";
import type { CleanupPolicy } from "@/api/types";
import { useSession } from "@/auth/session";
import { RowAction } from "@/components/RowActions";
import { ConfirmDialog } from "@/components/ConfirmDialog";
import { DataTable, type Col } from "@/components/DataTable";
import { ListSearch } from "@/components/ListSearch";
import { PageHeader } from "@/components/PageHeader";
import { Blank, figure, Fill } from "@/components/panel";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { formatLabel, repoLink } from "@/features/repositories/model";
import { useFetch } from "@/lib/useFetch";
import { useSearch } from "@/lib/useSearch";
import { cn } from "@/lib/utils";
import { criteriaText } from "./model";
import { PolicyDialog } from "./PolicyDialog";
import { PreviewDialog } from "./PreviewDialog";

/** Cleanup policies (spec 023): what the daily cleanup task removes, and from where. */
export function CleanupPage() {
  const { can } = useSession();
  return can("repositories:read") ? <Policies canEdit={can("repositories:edit")} /> : <Navigate to="/" replace />;
}

function Policies({ canEdit }: { canEdit: boolean }) {
  const policies = useFetch(listCleanup, []);
  // undefined: closed; null: create; a policy: edit it.
  const [editing, setEditing] = useState<CleanupPolicy | null>();
  const [deleting, setDeleting] = useState<CleanupPolicy>();
  const [previewing, setPreviewing] = useState<{ policy: CleanupPolicy; repo: string }>();
  const rows = policies.data ?? [];
  const found = useSearch(rows, (p) => [p.name, p.description, p.format, ...p.repositories]);

  const columns: Col<CleanupPolicy>[] = [
    { id: "name", label: "Name", fixed: true, value: (p) => p.name, className: cn(figure, "font-medium"), cell: (p) => p.name },
    {
      id: "description",
      label: "Description",
      value: (p) => p.description,
      className: "max-w-64 truncate text-muted-foreground",
      title: (p) => p.description || undefined,
      cell: (p) => p.description,
    },
    { id: "format", label: "Format", value: (p) => formatLabel(p.format), className: "text-muted-foreground", cell: (p) => formatLabel(p.format) },
    { id: "removes", label: "Removes components", value: criteriaText, className: "whitespace-normal", cell: criteriaText },
    {
      id: "repositories",
      label: "Repositories",
      className: "whitespace-normal",
      cell: (p) =>
        p.repositories.length === 0 ? (
          <span className="text-muted-foreground">None</span>
        ) : (
          <ul className="flex flex-wrap items-center gap-x-3">
            {p.repositories.map((r) => (
              <li key={r} className="flex h-8 items-center gap-1">
                <Link to={repoLink(r, "cleanup")} className={figure}>
                  {r}
                </Link>
                <RowAction label="Preview" tone="run" onClick={() => setPreviewing({ policy: p, repo: r })}>
                  <Eye aria-hidden="true" />
                </RowAction>
              </li>
            ))}
          </ul>
        ),
    },
  ];

  return (
    <Fill>
      <PageHeader
        title="Cleanup policies"
        description={
          <>
            {rows.length} {rows.length === 1 ? "policy" : "policies"} · the daily <span className="font-mono">cleanup</span> task removes, from each attached
            hosted or proxy repository, the components a policy matches · proxies fetch a removed version again on the next request
          </>
        }
      />
      {policies.error && (
        <Alert variant="destructive">
          <AlertDescription>{policies.error.message}</AlertDescription>
        </Alert>
      )}
      <DataTable
        fill
        aria-label="Cleanup policies"
        className="flex-1"
        rows={found.shown}
        columns={columns}
        rowId={(p) => p.name}
        bar={<ListSearch value={found.q} onChange={found.setQ} label="Filter cleanup policies" />}
        resetKey={found.q}
        count={found.count}
        action={
          canEdit && (
            <Button size="sm" onClick={() => setEditing(null)}>
              <Plus aria-hidden="true" />
              Create policy
            </Button>
          )
        }
        actions={
          canEdit
            ? (p) => (
                <>
                  <RowAction label="Edit" onClick={() => setEditing(p)}>
                    <Pencil aria-hidden="true" />
                  </RowAction>
                  <RowAction label="Delete" tone="danger" onClick={() => setDeleting(p)}>
                    <Trash2 aria-hidden="true" />
                  </RowAction>
                </>
              )
            : undefined
        }
        empty={policies.data !== undefined && (rows.length === 0 ? <Blank>No cleanup policies</Blank> : <Blank>Nothing matches the search</Blank>)}
      />

      {editing !== undefined && (
        <PolicyDialog policy={editing ?? undefined} onClose={() => setEditing(undefined)} onSaved={policies.reload} />
      )}
      {previewing && (
        <PreviewDialog policy={previewing.policy} repository={previewing.repo} onClose={() => setPreviewing(undefined)} />
      )}
      <ConfirmDialog
        open={!!deleting}
        onOpenChange={(o) => !o && setDeleting(undefined)}
        title={`Delete cleanup policy ${deleting?.name ?? ""}?`}
        description="Its repositories are no longer cleaned by it. Components already removed stay removed. Deletion is audited."
        action="Delete policy"
        onConfirm={async () => {
          await deleteCleanup(deleting!.name);
          policies.reload();
        }}
      />
    </Fill>
  );
}

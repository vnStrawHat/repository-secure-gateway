import { Plus, Trash2 } from "lucide-react";
import { useState } from "react";
import { Navigate } from "react-router";
import { deleteBlobStore, listBlobStores } from "@/api/endpoints";
import type { BlobStore } from "@/api/types";
import { useSession } from "@/auth/session";
import { RowAction } from "@/components/RowActions";
import { ConfirmDialog } from "@/components/ConfirmDialog";
import { DataTable, type Col } from "@/components/DataTable";
import { ListSearch } from "@/components/ListSearch";
import { PageHeader } from "@/components/PageHeader";
import { Blank, figure, Fill } from "@/components/panel";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { bytes } from "@/lib/bytes";
import { useFetch } from "@/lib/useFetch";
import { useSearch } from "@/lib/useSearch";
import { cn } from "@/lib/utils";
import { CreateStoreDialog } from "./CreateStoreDialog";
import { location } from "./model";

/** S16 Blob stores: where repositories keep their files, with usage. */
export function BlobStoresPage() {
  const { can } = useSession();
  return can("blobstores:read") ? <Stores canEdit={can("blobstores:edit")} /> : <Navigate to="/" replace />;
}

function Stores({ canEdit }: { canEdit: boolean }) {
  const stores = useFetch(listBlobStores, []);
  const [creating, setCreating] = useState(false);
  const [deleting, setDeleting] = useState<BlobStore>();
  const rows = stores.data ?? [];
  const found = useSearch(rows, (s) => [s.name, s.type]);
  const n = (v: number | undefined) => (v ?? 0).toLocaleString("en-US");

  const columns: Col<BlobStore>[] = [
    { id: "name", label: "Name", fixed: true, value: (s) => s.name, className: cn(figure, "font-medium"), cell: (s) => s.name },
    { id: "type", label: "Type", value: (s) => s.type, cell: (s) => (s.type === "s3" ? "S3" : "File") },
    { id: "location", label: "Location", value: location, className: cn(figure, "text-muted-foreground"), cell: (s) => location(s) || "—" },
    { id: "blobs", label: "Blobs", value: (s) => s.usage?.blobs ?? 0, right: true, className: figure, cell: (s) => n(s.usage?.blobs) },
    { id: "size", label: "Size", value: (s) => s.usage?.bytes ?? 0, right: true, className: figure, cell: (s) => bytes(s.usage?.bytes ?? 0) },
    { id: "repositories", label: "Repositories", value: (s) => s.usage?.repositories ?? 0, right: true, className: figure, cell: (s) => n(s.usage?.repositories) },
  ];

  return (
    <Fill>
      <PageHeader
        title="Blob stores"
        description={`${rows.length} ${rows.length === 1 ? "store" : "stores"} · a store can be deleted only when no repository uses it and it holds no blobs`}
      />
      {stores.error && (
        <Alert variant="destructive">
          <AlertDescription>{stores.error.message}</AlertDescription>
        </Alert>
      )}
      <DataTable
        fill
        aria-label="Blob stores"
        className="flex-1"
        rows={found.shown}
        columns={columns}
        rowId={(s) => s.name}
        bar={<ListSearch value={found.q} onChange={found.setQ} label="Filter blob stores" />}
        resetKey={found.q}
        count={found.count}
        action={
          canEdit && (
            <Button size="sm" onClick={() => setCreating(true)}>
              <Plus aria-hidden="true" />
              Create blob store
            </Button>
          )
        }
        actions={
          canEdit
            ? (s) => (
                <RowAction label="Delete" tone="danger" onClick={() => setDeleting(s)}>
                  <Trash2 aria-hidden="true" />
                </RowAction>
              )
            : undefined
        }
        empty={stores.data && (rows.length === 0 ? <Blank>No blob stores</Blank> : <Blank>Nothing matches the search</Blank>)}
      />

      {creating && <CreateStoreDialog onClose={() => setCreating(false)} onSaved={stores.reload} />}
      <ConfirmDialog
        open={!!deleting}
        onOpenChange={(o) => !o && setDeleting(undefined)}
        title={`Delete blob store ${deleting?.name ?? ""}?`}
        description="The server refuses while a repository uses the store or it still holds blobs. Deletion is audited."
        action="Delete blob store"
        onConfirm={async () => {
          await deleteBlobStore(deleting!.name);
          stores.reload();
        }}
      />
    </Fill>
  );
}

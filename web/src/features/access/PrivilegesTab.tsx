import { Pencil, Plus, Trash2 } from "lucide-react";
import { useState } from "react";
import { deletePrivilege } from "@/api/endpoints";
import type { Privilege } from "@/api/types";
import { RowAction } from "@/components/RowActions";
import { ConfirmDialog } from "@/components/ConfirmDialog";
import { DataTable, type Col } from "@/components/DataTable";
import { ListSearch } from "@/components/ListSearch";
import { Blank, figure } from "@/components/panel";
import { StatusBadge } from "@/components/StatusBadge";
import { Button } from "@/components/ui/button";
import { useSearch } from "@/lib/useSearch";
import { cn } from "@/lib/utils";
import { privilegeSummary, privilegeTypes } from "./model";
import { PrivilegeDialog } from "./PrivilegeDialog";

const typeLabel = (t: string) => privilegeTypes.find((x) => x.key === t)?.label ?? t;

const columns: Col<Privilege>[] = [
  {
    id: "name",
    label: "Name",
    fixed: true,
    value: (p) => p.name,
    cell: (p) => (
      <span className="inline-flex items-center gap-2">
        <span className={cn(figure, "font-medium")}>{p.name}</span>
        {p.builtin && <StatusBadge tone="neutral" label="Built-in" />}
      </span>
    ),
  },
  { id: "type", label: "Type", value: (p) => typeLabel(p.type), className: "text-muted-foreground", cell: (p) => typeLabel(p.type) },
  { id: "grants", label: "Grants", value: privilegeSummary, className: cn(figure, "whitespace-normal"), title: (p) => p.paths?.join("\n"), cell: privilegeSummary },
  { id: "description", label: "Description", value: (p) => p.description, className: "whitespace-normal text-muted-foreground", cell: (p) => p.description || "—" },
];

/** Privileges: what a role grants. Built-in ones are read-only. */
export function PrivilegesTab({
  privileges,
  canEdit,
  onChanged,
}: {
  privileges: Privilege[];
  canEdit: boolean;
  onChanged: () => void;
}) {
  const found = useSearch(privileges, (p) => [p.name, p.description, p.type, p.repo]);
  // undefined: closed; null: create; a privilege: edit it.
  const [editing, setEditing] = useState<Privilege | null>();
  const [deleting, setDeleting] = useState<Privilege>();

  return (
    <>
      <DataTable
        fill
        aria-label="Privileges"
        className="flex-1 border-t-0"
        rows={found.shown}
        columns={columns}
        rowId={(p) => p.name}
        bar={<ListSearch value={found.q} onChange={found.setQ} label="Filter privileges" />}
        resetKey={found.q}
        count={found.count}
        action={
          canEdit && (
            <Button size="sm" onClick={() => setEditing(null)}>
              <Plus aria-hidden="true" />
              Create privilege
            </Button>
          )
        }
        actions={
          canEdit
            ? (p) =>
                !p.builtin && (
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
        empty={privileges.length > 0 && <Blank>Nothing matches the search</Blank>}
      />

      {editing !== undefined && (
        <PrivilegeDialog privilege={editing ?? undefined} onClose={() => setEditing(undefined)} onSaved={onChanged} />
      )}
      <ConfirmDialog
        open={!!deleting}
        onOpenChange={(o) => !o && setDeleting(undefined)}
        title={`Delete privilege ${deleting?.name ?? ""}?`}
        description="It is removed from every role that holds it; their users lose it on their next request."
        action="Delete privilege"
        onConfirm={async () => {
          await deletePrivilege(deleting!.name);
          onChanged();
        }}
      />
    </>
  );
}

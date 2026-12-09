import { Pencil, Plus, Trash2 } from "lucide-react";
import { useState } from "react";
import { deleteRole } from "@/api/endpoints";
import type { Privilege, Role } from "@/api/types";
import { RowAction } from "@/components/RowActions";
import { ConfirmDialog } from "@/components/ConfirmDialog";
import { DataTable, type Col } from "@/components/DataTable";
import { ListSearch } from "@/components/ListSearch";
import { Blank, figure } from "@/components/panel";
import { StatusBadge } from "@/components/StatusBadge";
import { Button } from "@/components/ui/button";
import { useSearch } from "@/lib/useSearch";
import { cn } from "@/lib/utils";
import { RoleDialog } from "./RoleDialog";

const names = (l: string[]) => (l.length ? l.join(", ") : <span className="text-muted-foreground">none</span>);

const columns: Col<Role>[] = [
  {
    id: "name",
    label: "Name",
    fixed: true,
    value: (r) => r.name,
    cell: (r) => (
      <span className="inline-flex items-center gap-2">
        <span className={cn(figure, "font-medium")}>{r.name}</span>
        {r.builtin && <StatusBadge tone="neutral" label="Built-in" />}
      </span>
    ),
  },
  { id: "description", label: "Description", value: (r) => r.description, className: "whitespace-normal text-muted-foreground", cell: (r) => r.description || "—" },
  { id: "children", label: "Child roles", className: cn(figure, "whitespace-normal"), cell: (r) => names(r.children) },
  { id: "privileges", label: "Privileges", className: cn(figure, "whitespace-normal"), cell: (r) => names(r.privileges) },
];

/** Roles: nested through child roles; built-in ones cannot be deleted. */
export function RolesTab({
  roles,
  privileges,
  canEdit,
  onChanged,
}: {
  roles: Role[];
  privileges: Privilege[];
  canEdit: boolean;
  onChanged: () => void;
}) {
  const found = useSearch(roles, (r) => [r.name, r.description]);
  // undefined: closed; null: create; a role: edit it.
  const [editing, setEditing] = useState<Role | null>();
  const [deleting, setDeleting] = useState<Role>();

  return (
    <>
      <DataTable
        fill
        aria-label="Roles"
        className="flex-1 border-t-0"
        rows={found.shown}
        columns={columns}
        rowId={(r) => r.name}
        bar={<ListSearch value={found.q} onChange={found.setQ} label="Filter roles" />}
        resetKey={found.q}
        count={found.count}
        action={
          canEdit && (
            <Button size="sm" onClick={() => setEditing(null)}>
              <Plus aria-hidden="true" />
              Create role
            </Button>
          )
        }
        actions={
          canEdit
            ? (r) => (
                <>
                  <RowAction label="Edit" onClick={() => setEditing(r)}>
                    <Pencil aria-hidden="true" />
                  </RowAction>
                  {!r.builtin && (
                    <RowAction label="Delete" tone="danger" onClick={() => setDeleting(r)}>
                      <Trash2 aria-hidden="true" />
                    </RowAction>
                  )}
                </>
              )
            : undefined
        }
        empty={roles.length > 0 && <Blank>Nothing matches the search</Blank>}
      />

      {editing !== undefined && (
        <RoleDialog
          role={editing ?? undefined}
          roles={roles}
          privileges={privileges}
          onClose={() => setEditing(undefined)}
          onSaved={onChanged}
        />
      )}
      <ConfirmDialog
        open={!!deleting}
        onOpenChange={(o) => !o && setDeleting(undefined)}
        title={`Delete role ${deleting?.name ?? ""}?`}
        description="Users and roles that hold it lose what it grants on their next request."
        action="Delete role"
        onConfirm={async () => {
          await deleteRole(deleting!.name);
          onChanged();
        }}
      />
    </>
  );
}

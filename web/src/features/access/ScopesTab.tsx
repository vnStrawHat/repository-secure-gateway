import { Pencil, Plus, Trash2 } from "lucide-react";
import { useState } from "react";
import { createScope, deleteScope, updateScope } from "@/api/endpoints";
import type { ContentScope } from "@/api/types";
import { RowAction } from "@/components/RowActions";
import { ConfirmDialog } from "@/components/ConfirmDialog";
import { DataTable, type Col } from "@/components/DataTable";
import { Field } from "@/components/Field";
import { ListSearch } from "@/components/ListSearch";
import { Blank, figure } from "@/components/panel";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { useSave } from "@/lib/useSave";
import { useSearch } from "@/lib/useSearch";
import { cn } from "@/lib/utils";
import { FormSheet } from "@/components/FormSheet";
import { cleanPaths } from "./model";
import { PathsField } from "./PathsField";

const columns: Col<ContentScope>[] = [
  { id: "name", label: "Name", fixed: true, value: (s) => s.name, className: cn(figure, "font-medium"), cell: (s) => s.name },
  { id: "paths", label: "Paths", className: cn(figure, "whitespace-normal"), cell: (s) => s.paths.join("  ") },
  { id: "used", label: "Used by", className: cn(figure, "whitespace-normal"), cell: (s) => s.privileges?.join(", ") || "—" },
  { id: "description", label: "Description", value: (s) => s.description, className: "whitespace-normal text-muted-foreground", cell: (s) => s.description || "—" },
];

/** Shared content scopes (spec 037): named path patterns that repo privileges reference. */
export function ScopesTab({ scopes, canEdit, onChanged }: { scopes: ContentScope[]; canEdit: boolean; onChanged: () => void }) {
  const found = useSearch(scopes, (s) => [s.name, s.description, ...s.paths]);
  // undefined: closed; null: create; a scope: edit it.
  const [editing, setEditing] = useState<ContentScope | null>();
  const [deleting, setDeleting] = useState<ContentScope>();

  return (
    <>
      <DataTable
        fill
        aria-label="Content scopes"
        className="flex-1 border-t-0"
        rows={found.shown}
        columns={columns}
        rowId={(s) => s.name}
        bar={<ListSearch value={found.q} onChange={found.setQ} label="Filter content scopes" />}
        resetKey={found.q}
        count={found.count}
        action={
          canEdit && (
            <Button size="sm" onClick={() => setEditing(null)}>
              <Plus aria-hidden="true" />
              Create scope
            </Button>
          )
        }
        actions={
          canEdit
            ? (s) => (
                <>
                  <RowAction label="Edit" onClick={() => setEditing(s)}>
                    <Pencil aria-hidden="true" />
                  </RowAction>
                  <RowAction label="Delete" tone="danger" onClick={() => setDeleting(s)}>
                    <Trash2 aria-hidden="true" />
                  </RowAction>
                </>
              )
            : undefined
        }
        empty={
          scopes.length === 0 ? <Blank>No content scopes. A scope holds path patterns that several privileges can share.</Blank> : <Blank>Nothing matches the search</Blank>
        }
      />

      {editing !== undefined && <ScopeDialog scope={editing ?? undefined} onClose={() => setEditing(undefined)} onSaved={onChanged} />}
      <ConfirmDialog
        open={!!deleting}
        onOpenChange={(o) => !o && setDeleting(undefined)}
        title={`Delete content scope ${deleting?.name ?? ""}?`}
        description="Only a scope no privilege uses can be deleted."
        action="Delete scope"
        onConfirm={async () => {
          await deleteScope(deleting!.name);
          onChanged();
        }}
      />
    </>
  );
}

function ScopeDialog({ scope, onClose, onSaved }: { scope?: ContentScope; onClose: () => void; onSaved: () => void }) {
  const [name, setName] = useState(scope?.name ?? "");
  const [description, setDescription] = useState(scope?.description ?? "");
  const [paths, setPaths] = useState<string[]>(scope?.paths ?? [""]);
  const { errors, failure, busy, run } = useSave();

  async function save() {
    const body = { name: name.trim(), description: description.trim(), paths: cleanPaths(paths) };
    if (await run(() => (scope ? updateScope(scope.name, body) : createScope(body)))) {
      onSaved();
      onClose();
    }
  }

  return (
    <FormSheet
      title={scope ? `Edit content scope ${scope.name}` : "Create content scope"}
      description="Privileges that name the scope are limited to its paths (and their own). A change applies to all of them on the next request and is audited."
      submit={scope ? "Save" : "Create scope"}
      busy={busy}
      failure={failure}
      onSubmit={save}
      onClose={onClose}
    >
      {!scope && (
        <Field label="Name" error={errors.name} help="Lowercase letters, digits, . _ -">
          <Input required maxLength={64} autoComplete="off" className="font-mono" value={name} onChange={(e) => setName(e.target.value)} />
        </Field>
      )}
      <Field label="Description" error={errors.description}>
        <Input maxLength={500} value={description} onChange={(e) => setDescription(e.target.value)} />
      </Field>
      <PathsField
        format="*"
        lines={paths}
        error={errors.paths}
        empty="No patterns yet: a scope needs at least one."
        help="One pattern per line, at least one."
        onChange={setPaths}
      />
    </FormSheet>
  );
}

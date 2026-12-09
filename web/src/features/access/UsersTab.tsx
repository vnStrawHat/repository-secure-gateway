import { KeyRound, Lock, Pencil, Plus, Trash2 } from "lucide-react";
import { useState } from "react";
import { useSearchParams } from "react-router";
import { deleteUser, listUsers } from "@/api/endpoints";
import type { Role, User } from "@/api/types";
import { useMe } from "@/auth/session";
import { RowAction } from "@/components/RowActions";
import { ConfirmDialog } from "@/components/ConfirmDialog";
import { DataTable, type Col } from "@/components/DataTable";
import { ListSearch } from "@/components/ListSearch";
import { Blank, figure } from "@/components/panel";
import { StatusBadge } from "@/components/StatusBadge";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { stamp } from "@/lib/dates";
import { useFetch } from "@/lib/useFetch";
import { countText } from "@/lib/useSearch";
import { cn } from "@/lib/utils";
import { userSource, userStatusView } from "./model";
import { PasswordDialog, UserDialog } from "./UserDialog";

const columns: Col<User>[] = [
  { id: "username", label: "Username", fixed: true, value: (u) => u.username, className: cn(figure, "font-medium"), cell: (u) => u.username },
  { id: "source", label: "Source", value: userSource, className: "text-muted-foreground", cell: userSource },
  { id: "email", label: "Email", value: (u) => u.email, className: "text-muted-foreground", cell: (u) => u.email || "—" },
  { id: "status", label: "Status", value: (u) => u.status, cell: (u) => <StatusBadge {...userStatusView(u.status)} /> },
  {
    id: "roles",
    label: "Roles",
    className: cn(figure, "whitespace-normal"),
    cell: (u) =>
      u.roles.length ? (
        u.roles.map((r, i) => (
          <span key={r}>
            {i > 0 && ", "}
            {r}
            {u.managed_roles?.includes(r) && (
              <span title="From sign-in provider">
                <Lock aria-hidden="true" className="ml-0.5 inline size-3 align-[-1px] text-muted-foreground" />
                <span className="sr-only"> (from sign-in provider)</span>
              </span>
            )}
          </span>
        ))
      ) : (
        <span className="text-muted-foreground">none</span>
      ),
  },
  { id: "last-login", label: "Last sign-in", value: (u) => u.last_login_at, className: cn(figure, "text-muted-foreground"), cell: (u) => stamp(u.last_login_at, "never") },
];

/** Users: search (server side, kept in the URL), create, edit, password reset, delete. */
export function UsersTab({ canEdit, roles, onChanged }: { canEdit: boolean; roles: Role[]; onChanged: () => void }) {
  const me = useMe().username;
  const [params, setParams] = useSearchParams();
  const q = params.get("q") ?? "";
  const users = useFetch(() => listUsers(q), [q]);
  const saved = () => {
    users.reload();
    onChanged();
  };
  // undefined: closed; null: create; a user: edit them.
  const [editing, setEditing] = useState<User | null>();
  const [resetting, setResetting] = useState<User>();
  const [deleting, setDeleting] = useState<User>();
  const rows = users.data ?? [];

  function search(v: string) {
    const p = new URLSearchParams(params);
    if (v) p.set("q", v);
    else p.delete("q");
    setParams(p, { replace: true });
  }

  return (
    <>
      {users.error && (
        // The frame has no rule of its own above its toolbar here: the alert's band closes on one.
        <div className="border-b">
          <Alert variant="destructive" className="m-4 w-auto">
            <AlertDescription>{users.error.message}</AlertDescription>
          </Alert>
        </div>
      )}
      <DataTable
        fill
        aria-label="Users"
        className="flex-1 border-t-0"
        rows={rows}
        columns={columns}
        rowId={(u) => u.username}
        // The server searches, and sends the whole result: the table sorts and pages it.
        bar={<ListSearch value={q} onChange={search} label="Search by username or email" className="sm:max-w-72" />}
        resetKey={q}
        count={users.data ? countText(rows.length, rows.length) : undefined}
        action={
          canEdit && (
            <Button size="sm" onClick={() => setEditing(null)}>
              <Plus aria-hidden="true" />
              Create user
            </Button>
          )
        }
        actions={
          canEdit
            ? (u) => (
                <>
                  <RowAction label="Edit" onClick={() => setEditing(u)}>
                    <Pencil aria-hidden="true" />
                  </RowAction>
                  {u.source === "local" && (
                    <RowAction label="Reset password" tone="warn" onClick={() => setResetting(u)}>
                      <KeyRound aria-hidden="true" />
                    </RowAction>
                  )}
                  {u.username !== me && (
                    <RowAction label="Delete" tone="danger" onClick={() => setDeleting(u)}>
                      <Trash2 aria-hidden="true" />
                    </RowAction>
                  )}
                </>
              )
            : undefined
        }
        empty={users.data && <Blank>{q ? `No user matches "${q}".` : "No users."}</Blank>}
      />

      {editing !== undefined && (
        <UserDialog user={editing ?? undefined} roles={roles} onClose={() => setEditing(undefined)} onSaved={saved} />
      )}
      {resetting && <PasswordDialog user={resetting} onClose={() => setResetting(undefined)} />}
      <ConfirmDialog
        open={!!deleting}
        onOpenChange={(o) => !o && setDeleting(undefined)}
        title={`Delete user ${deleting?.username ?? ""}?`}
        description="Their sessions and tokens stop working at once. This cannot be undone."
        action="Delete user"
        onConfirm={async () => {
          await deleteUser(deleting!.username);
          users.reload();
        }}
      />
    </>
  );
}

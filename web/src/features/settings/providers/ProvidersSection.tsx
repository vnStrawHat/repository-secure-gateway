import { FlaskConical, Pencil, Plus, Trash2 } from "lucide-react";
import { useState } from "react";
import { deleteProvider, listProviders, updateProvider } from "@/api/endpoints";
import type { AuthProvider, Role } from "@/api/types";
import { ActionsHead, RowAction, RowActions } from "@/components/RowActions";
import { ConfirmDialog } from "@/components/ConfirmDialog";
import { Blank, figure } from "@/components/panel";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Switch } from "@/components/ui/switch";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { useFetch } from "@/lib/useFetch";
import { cn } from "@/lib/utils";
import { SettingsGroup } from "../parts";
import { nextPosition, providerTarget, toggledBody } from "./model";
import { ProviderDialog } from "./ProviderDialog";
import { TestDialog } from "./TestDialog";

/** Sign-in providers (spec 025), in the order password sign-ins ask them. */
export function ProvidersSection({ roles, canEdit }: { roles: Role[]; canEdit: boolean }) {
  const providers = useFetch(listProviders, []);
  // undefined: closed; null: create; a provider: edit it.
  const [editing, setEditing] = useState<AuthProvider | null>();
  const [testing, setTesting] = useState<AuthProvider>();
  const [deleting, setDeleting] = useState<AuthProvider>();
  const [toggling, setToggling] = useState("");
  const [failure, setFailure] = useState("");
  const rows = providers.data ?? [];

  async function toggle(p: AuthProvider) {
    setToggling(p.name);
    setFailure("");
    try {
      await updateProvider(p.name, toggledBody(p));
      providers.reload();
    } catch (e) {
      setFailure(`${p.enabled ? "Disabling" : "Enabling"} ${p.name} failed: ${(e as Error).message}`);
    } finally {
      setToggling("");
    }
  }

  return (
    <>
      <SettingsGroup
        title="Providers"
        action={
          canEdit && (
            <Button variant="outline" size="xs" onClick={() => setEditing(null)}>
              <Plus aria-hidden="true" />
              Add provider
            </Button>
          )
        }
      >
        {(providers.error || failure) && (
          <Alert variant="destructive" className="m-4 w-auto">
            <AlertDescription>{failure || providers.error?.message}</AlertDescription>
          </Alert>
        )}
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead>Order</TableHead>
                <TableHead>Name</TableHead>
                <TableHead>Enabled</TableHead>
                <TableHead>Server</TableHead>
                <TableHead className="text-right">Users</TableHead>
                <TableHead className="text-right">Group mappings</TableHead>
                {canEdit && (
                  <ActionsHead />
                )}
              </TableRow>
            </TableHeader>
            <TableBody>
              {rows.map((p) => (
                <TableRow key={p.name}>
                  <TableCell className={cn(figure, "text-muted-foreground")}>{p.position}</TableCell>
                  <TableCell>
                    <span className="inline-flex items-center gap-2">
                      <span className={cn(figure, "font-medium")}>{p.name}</span>
                      <Badge variant="outline" className="text-muted-foreground">
                        {p.type.toUpperCase()}
                      </Badge>
                    </span>
                  </TableCell>
                  <TableCell>
                    <span className="inline-flex items-center gap-2">
                      <Switch
                        checked={p.enabled}
                        disabled={!canEdit || toggling === p.name}
                        aria-label={`${p.name} enabled`}
                        onCheckedChange={() => toggle(p)}
                      />
                      <span className="text-muted-foreground">{p.enabled ? "On" : "Off"}</span>
                    </span>
                  </TableCell>
                  <TableCell className={cn(figure, "max-w-56 truncate text-muted-foreground")} title={providerTarget(p) || undefined}>
                    {providerTarget(p) || "—"}
                  </TableCell>
                  <TableCell className={cn(figure, "text-right")}>{p.users}</TableCell>
                  <TableCell className={cn(figure, "text-right")}>{p.mappings.length}</TableCell>
                  {canEdit && (
                    <RowActions>
                      {/* The server tests LDAP providers only. */}
                      {p.type === "ldap" && (
                        <RowAction label="Test" tone="run" onClick={() => setTesting(p)}>
                          <FlaskConical aria-hidden="true" />
                        </RowAction>
                      )}
                      <RowAction label="Edit" onClick={() => setEditing(p)}>
                        <Pencil aria-hidden="true" />
                      </RowAction>
                      <RowAction label="Delete" tone="danger" onClick={() => setDeleting(p)}>
                        <Trash2 aria-hidden="true" />
                      </RowAction>
                    </RowActions>
                  )}
                </TableRow>
              ))}
            </TableBody>
          </Table>
          {providers.data && rows.length === 0 && <Blank>No sign-in providers · only local users can sign in</Blank>}
        <p className="px-4 py-3 text-sm text-muted-foreground">
          The first sign-in creates the user; every sign-in maps the roles again. One local admin always remains.
        </p>
      </SettingsGroup>

      {editing !== undefined && (
        <ProviderDialog
          provider={editing ?? undefined}
          position={nextPosition(rows)}
          roles={roles}
          onClose={() => setEditing(undefined)}
          onSaved={providers.reload}
        />
      )}
      {testing && <TestDialog provider={testing} onClose={() => setTesting(undefined)} />}
      <ConfirmDialog
        open={!!deleting}
        onOpenChange={(o) => !o && setDeleting(undefined)}
        title={`Delete sign-in provider ${deleting?.name ?? ""}?`}
        description={
          deleting?.users
            ? `${deleting.users} ${deleting.users === 1 ? "user has" : "users have"} signed in through it, so it cannot be deleted. Disable it instead.`
            : "Its settings and group mappings are removed. This cannot be undone."
        }
        action="Delete provider"
        onConfirm={async () => {
          await deleteProvider(deleting!.name);
          providers.reload();
        }}
      />
    </>
  );
}

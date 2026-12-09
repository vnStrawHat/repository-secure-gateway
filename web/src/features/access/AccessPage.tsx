import { Navigate, useSearchParams } from "react-router";
import { listPrivileges, listRoles, listScopes } from "@/api/endpoints";
import { useSession } from "@/auth/session";
import { PageHeader } from "@/components/PageHeader";
import { Fill, pageTabs, tabBody, TabHead } from "@/components/panel";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { useFetch } from "@/lib/useFetch";
import { PrivilegesTab } from "./PrivilegesTab";
import { RolesTab } from "./RolesTab";
import { ScopesTab } from "./ScopesTab";
import { UsersTab } from "./UsersTab";

/** S13 Access: users, roles and privileges; each tab behind its read permission. */
export function AccessPage() {
  const { can, reload } = useSession();
  const [params, setParams] = useSearchParams();
  const usersRead = can("users:read");
  const rolesRead = can("roles:read");
  // Roles feed the Users tab's picker too; without roles:read the pickers show only what is held.
  const roles = useFetch(() => (rolesRead ? listRoles() : Promise.resolve(null)), [rolesRead]);
  const privileges = useFetch(() => (rolesRead ? listPrivileges() : Promise.resolve(null)), [rolesRead]);
  const scopes = useFetch(() => (rolesRead ? listScopes() : Promise.resolve(null)), [rolesRead]);

  const tabs = [...(usersRead ? ["users"] : []), ...(rolesRead ? ["roles", "privileges", "scopes"] : [])];
  const labels: Record<string, string> = { users: "Users", roles: "Roles", privileges: "Privileges", scopes: "Content scopes" };
  if (tabs.length === 0) return <Navigate to="/" replace />;
  const tab = tabs.includes(params.get("tab") ?? "") ? params.get("tab")! : tabs[0];
  const error = roles.error || privileges.error || scopes.error;
  // Deleting a privilege removes it from its roles: reload both after any change,
  // and the session, whose own grants (sidebar, can()) may have changed too.
  const changed = () => {
    roles.reload();
    privileges.reload();
    scopes.reload();
    reload();
  };

  return (
    <Fill>
      <PageHeader
        title="Access"
        description="Every change is audited and applies on the next request"
      />
      {error && (
        <Alert variant="destructive">
          <AlertDescription>{error.message}</AlertDescription>
        </Alert>
      )}
      <Tabs value={tab} onValueChange={(t) => setParams({ tab: t }, { replace: true })} className="min-h-0 flex-1 gap-0">
        <TabsList variant="line" className={pageTabs} aria-label="Access sections">
          {tabs.map((t) => (
            <TabsTrigger key={t} value={t}>
              {labels[t]}
            </TabsTrigger>
          ))}
        </TabsList>
        {usersRead && (
          <TabsContent value="users" className={tabBody}>
            <TabHead title={labels.users}>Users hold roles; a user may do what the roles allow</TabHead>
            <UsersTab canEdit={can("users:edit")} roles={roles.data ?? []} onChanged={reload} />
          </TabsContent>
        )}
        {rolesRead && (
          <>
            <TabsContent value="roles" className={tabBody}>
              <TabHead title={labels.roles}>A role grants its privileges and the privileges of its child roles</TabHead>
              <RolesTab
                roles={roles.data ?? []}
                privileges={privileges.data ?? []}
                canEdit={can("roles:edit")}
                onChanged={changed}
              />
            </TabsContent>
            <TabsContent value="privileges" className={tabBody}>
              <TabHead title={labels.privileges}>Roles that hold a privilege grant it to their users</TabHead>
              <PrivilegesTab privileges={privileges.data ?? []} canEdit={can("roles:edit")} onChanged={changed} />
            </TabsContent>
            <TabsContent value="scopes" className={tabBody}>
              <TabHead title={labels.scopes}>Privileges that name a scope are limited to its paths</TabHead>
              <ScopesTab scopes={scopes.data ?? []} canEdit={can("roles:edit")} onChanged={changed} />
            </TabsContent>
          </>
        )}
      </Tabs>
    </Fill>
  );
}

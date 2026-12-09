import { useCallback, useState, type ReactNode } from "react";
import { Navigate, useSearchParams } from "react-router";
import { getOutbound, getRetention, getScanner, getSMTP, listRoles } from "@/api/endpoints";
import { useSession } from "@/auth/session";
import { PageHeader } from "@/components/PageHeader";
import { TabHead } from "@/components/panel";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { useFetch } from "@/lib/useFetch";
import { cn } from "@/lib/utils";
import { OutboundSection } from "./OutboundSection";
import { SaveContext } from "./parts";
import { ProvidersSection } from "./providers/ProvidersSection";
import { RetentionSection } from "./RetentionSection";
import { ChannelsSection } from "./notifications/ChannelsSection";
import { SmtpSection } from "./notifications/SmtpSection";
import { ScannerSection } from "./ScannerSection";
import { SigningKeysSection } from "./SigningKeysSection";

const labels: Record<string, string> = { general: "General", "sign-in": "Sign-in providers", scanner: "Image scanner", notifications: "Notifications", "signing-keys": "Signing keys" };

/** S19 Settings; sign-in providers need users:read instead of settings:read. */
export function SettingsPage() {
  const { can } = useSession();
  const settingsRead = can("settings:read");
  const usersRead = can("users:read");
  if (!settingsRead && !usersRead) return <Navigate to="/" replace />;
  return (
    <Settings
      settingsRead={settingsRead}
      canEdit={can("settings:edit")}
      usersRead={usersRead}
      usersEdit={can("users:edit")}
      rolesRead={can("roles:read")}
    />
  );
}

// The centred column: a row reads well up to 864px.
const column = "mx-auto w-[min(100%_-_2rem,54rem)]";
// A tab: its head, then its cards.
const group = cn(column, "flex flex-col gap-4 py-6");

/** A tab's cards (spec 063): one frame, the groups joined by a 1px rule. */
function Cards({ children }: { children: ReactNode }) {
  return <Card className="gap-px overflow-hidden bg-border py-0 empty:hidden">{children}</Card>;
}

function Settings({
  settingsRead,
  canEdit,
  usersRead,
  usersEdit,
  rolesRead,
}: {
  settingsRead: boolean;
  canEdit: boolean;
  usersRead: boolean;
  usersEdit: boolean;
  rolesRead: boolean;
}) {
  const [params, setParams] = useSearchParams();
  const outbound = useFetch(() => (settingsRead ? getOutbound() : Promise.resolve(null)), [settingsRead]);
  const scanner = useFetch(() => (settingsRead ? getScanner() : Promise.resolve(null)), [settingsRead]);
  const smtp = useFetch(() => (settingsRead ? getSMTP() : Promise.resolve(null)), [settingsRead]);
  const retention = useFetch(() => (settingsRead ? getRetention() : Promise.resolve(null)), [settingsRead]);
  // Without roles:read the pickers show only the roles already granted.
  const roles = useFetch(() => (rolesRead ? listRoles() : Promise.resolve(null)), [rolesRead]);
  const error = outbound.error || scanner.error || smtp.error || retention.error || roles.error;

  const tabs = [...(settingsRead ? ["general"] : []), ...(usersRead ? ["sign-in"] : []), ...(settingsRead ? ["scanner", "notifications", "signing-keys"] : [])];
  const tab = tabs.includes(params.get("tab") ?? "") ? params.get("tab")! : tabs[0];

  // The forms on the page, by "<tab>/<form>": the one Save in the title saves those that changed.
  const [forms, setForms] = useState<Record<string, { dirty: boolean; save: () => Promise<boolean> }>>({});
  const register = useCallback((id: string, entry: { dirty: boolean; save: () => Promise<boolean> } | null) => {
    setForms((f) => {
      const next = { ...f };
      if (entry) next[id] = entry;
      else delete next[id];
      return next;
    });
  }, []);
  const changed = Object.entries(forms).filter(([, f]) => f.dirty);
  const [busy, setBusy] = useState(false);
  async function save() {
    setBusy(true);
    for (const [, f] of changed) await f.save();
    setBusy(false);
  }

  return (
    <SaveContext.Provider value={register}>
      <PageHeader
        title="Settings"
        description="Gateway-wide settings · every change is audited"
        actions={
          canEdit && (
            <>
              <span className="font-mono text-xs text-muted-foreground">{changed.length ? "Unsaved changes" : "All changes saved"}</span>
              <Button size="sm" disabled={!changed.length || busy} onClick={save}>
                Save changes
              </Button>
            </>
          )
        }
      />
      {error && (
        <Alert variant="destructive">
          <AlertDescription>{error.message}</AlertDescription>
        </Alert>
      )}
      <Tabs value={tab} onValueChange={(t) => setParams({ tab: t }, { replace: true })} className="flex-1 gap-0 border-t bg-(--panel,var(--sidebar))">
        <div className="border-b">
          <div className={cn(column, "overflow-x-auto py-0.5 [scrollbar-width:none]")}>
            <TabsList variant="line" className="px-0" aria-label="Settings sections">
              {tabs.map((t) => (
                <TabsTrigger key={t} value={t} className="flex-none px-2">
                  {labels[t]}
                  {changed.some(([id]) => id.startsWith(t + "/")) && <span aria-label="unsaved changes" className="size-1.5 rounded-full bg-amber-500" />}
                </TabsTrigger>
              ))}
            </TabsList>
          </div>
        </div>
        {/* Forms render only once loaded: saving an empty form would overwrite the stored settings.
            Panels stay mounted, so a change waits for Save while another group is open. */}
        {settingsRead && (
          <TabsContent value="general" keepMounted className={group}>
            <TabHead plain title={labels.general}>Outbound connections and the download history</TabHead>
            <Cards>
              {outbound.data && <OutboundSection initial={outbound.data} canEdit={canEdit} />}
              {retention.data && <RetentionSection initial={retention.data} canEdit={canEdit} />}
            </Cards>
          </TabsContent>
        )}
        {usersRead && (
          <TabsContent value="sign-in" className={group}>
            <TabHead plain title={labels["sign-in"]}>Directories and single sign-on, asked in order</TabHead>
            <Cards>
              <ProvidersSection roles={roles.data ?? []} canEdit={usersEdit} />
            </Cards>
          </TabsContent>
        )}
        {settingsRead && (
          <TabsContent value="scanner" keepMounted className={group}>
            <TabHead plain title={labels.scanner}>Databases that Docker images are scanned against, downloaded daily</TabHead>
            <Cards>{scanner.data && <ScannerSection initial={scanner.data} canEdit={canEdit} />}</Cards>
          </TabsContent>
        )}
        {settingsRead && (
          <TabsContent value="notifications" keepMounted className={group}>
            <TabHead plain title={labels.notifications}>Channels and the mail server for e-mail</TabHead>
            <Cards>
              <ChannelsSection canEdit={canEdit} />
              {smtp.data && <SmtpSection initial={smtp.data} canEdit={canEdit} />}
            </Cards>
          </TabsContent>
        )}
        {settingsRead && (
          <TabsContent value="signing-keys" className={group}>
            <TabHead plain title={labels["signing-keys"]}>Keys that sign Alpine and Debian package indexes</TabHead>
            <Cards>
              <SigningKeysSection canEdit={canEdit} />
            </Cards>
          </TabsContent>
        )}
      </Tabs>
    </SaveContext.Provider>
  );
}

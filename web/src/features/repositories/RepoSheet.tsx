import { useState } from "react";
import { Link } from "react-router";
import { deleteRepo, getRepo, invalidateCache, listRepos, rebuildMetadata, setRepoStatus } from "@/api/endpoints";
import type { Repository } from "@/api/types";
import { useSession } from "@/auth/session";
import { ConfirmDialog } from "@/components/ConfirmDialog";
import { CopyButton } from "@/components/CopyButton";
import { figure, pageTabs, tabBody, TabHead } from "@/components/panel";
import { SideSheet } from "@/components/SideSheet";
import { StatusBadge } from "@/components/StatusBadge";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Label } from "@/components/ui/label";
import { Switch } from "@/components/ui/switch";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { JobDialog } from "@/features/tasks/JobDialog";
import { useFetch } from "@/lib/useFetch";
import { cn } from "@/lib/utils";
import { CleanupTab } from "./CleanupTab";
import { MembersTab } from "./MembersTab";
import { OverviewTab } from "./OverviewTab";
import { SettingsTab } from "./SettingsTab";
import { WhitelistTab } from "./WhitelistTab";
import { hasPolicy, maintenance, repoUrl, stateOf } from "./model";

/**
 * A repository (spec 061), in a sheet over the screen it was opened from: its
 * state and URL in the head with its actions beside them (spec 064), then its
 * tabs, which depend on its type.
 * `tab` names the tab it opens on. Mounted only while open.
 */
export function RepoSheet({
  name,
  tab: first = "",
  browse = true,
  onClose,
  onDeleted,
}: {
  name: string;
  tab?: string;
  /** Offer "Browse". */
  browse?: boolean;
  onClose: () => void;
  /** After the repository was deleted: the sheet has nothing left to show. */
  onDeleted: () => void;
}) {
  const { can } = useSession();
  const repo = useFetch(() => getRepo(name), [name]);
  // Every repository, for member names, types and states.
  const all = useFetch(listRepos, [name]);
  const [picked, setPicked] = useState(first);
  const [dirty, setDirty] = useState(false);
  const [deleting, setDeleting] = useState(false);
  const [actionError, setActionError] = useState("");
  const [actionDone, setActionDone] = useState("");
  const [confirm, setConfirm] = useState<"invalidate" | "rebuild">();
  const [rebuildJob, setRebuildJob] = useState<number>();
  const [jobOpen, setJobOpen] = useState(false);
  const [checkContent, setCheckContent] = useState(false);

  const r = repo.data;
  // ponytail: servers before M8 send no can_edit; fall back to the system permission.
  const canEdit = !!r && (r.can_edit ?? can("repositories:edit"));
  const acts = r ? maintenance(r) : { invalidate: false, rebuild: false };

  async function toggleStatus() {
    setActionError("");
    try {
      await setRepoStatus(r!.name, r!.status === "offline" ? "active" : "offline");
      repo.reload();
    } catch (e) {
      setActionError((e as Error).message);
    }
  }

  return (
    <SideSheet
      mid
      flush
      dirty={dirty}
      title={<span className="font-mono">{name}</span>}
      description={
        r ? (
          // One line: the URL is cut before the actions beside it wrap.
          <span className="flex min-w-0 items-center gap-x-2">
            <span className="shrink-0 whitespace-nowrap">
              {r.format} · {r.type}
            </span>
            <StatusBadge {...stateOf(r.status)} />
            <span className={cn(figure, "min-w-0 truncate")} title={repoUrl(r.name)}>/repo/{r.name}/</span>
            <CopyButton icon text={repoUrl(r.name)} label="Copy URL" />
          </span>
        ) : repo.error ? undefined : (
          "Loading…"
        )
      }
      actions={
        r && (
          <>
            {browse && (
              <Button variant="outline" size="sm" nativeButton={false} render={<Link to={`/browse/${encodeURIComponent(r.name)}`} />}>
                Browse
              </Button>
            )}
            {canEdit && acts.invalidate && (
              <Button variant="outline" size="sm" onClick={() => setConfirm("invalidate")}>
                Invalidate cache
              </Button>
            )}
            {canEdit && acts.rebuild && (
              <Button variant="outline" size="sm" onClick={() => setConfirm("rebuild")}>
                Rebuild metadata
              </Button>
            )}
            {canEdit && (
              <Button variant="outline" size="sm" disabled={r.status === "moving"} onClick={toggleStatus}>
                {r.status === "offline" ? "Set online" : "Set offline"}
              </Button>
            )}
            {can("repositories:edit") && (
              <Button variant="destructive" size="sm" onClick={() => setDeleting(true)}>
                Delete
              </Button>
            )}
          </>
        )
      }
      onClose={onClose}
    >
      {(repo.error || actionError || actionDone) && (
        <div className="flex flex-col gap-2 border-b p-4">
          {repo.error && (
            <Alert variant="destructive">
              <AlertDescription>{repo.error.message}</AlertDescription>
            </Alert>
          )}
          {actionError && (
            <Alert variant="destructive">
              <AlertDescription>{actionError}</AlertDescription>
            </Alert>
          )}
          {actionDone && (
            <Alert>
              <AlertDescription>
                {actionDone}
                {actionDone.startsWith("Rebuild") && rebuildJob !== undefined && can("tasks:read") && (
                  <>
                    {" "}
                    <Button variant="link" size="xs" className="h-auto p-0" onClick={() => setJobOpen(true)}>
                      View job #{rebuildJob}
                    </Button>
                  </>
                )}
              </AlertDescription>
            </Alert>
          )}
        </div>
      )}
      {r && <Sections r={r} all={all.data ?? []} canEdit={canEdit} picked={picked} onPick={setPicked} onDirty={setDirty} repo={repo} reloadAll={all.reload} />}
      {r && (
        <>
          <ConfirmDialog
            open={confirm === "invalidate"}
            onOpenChange={(o) => !o && setConfirm(undefined)}
            title={`Invalidate the cache of ${r.name}?`}
            description={
              r.type === "group"
                ? "Every proxy behind this group asks upstream again on the next request for its metadata and the files upstream can vouch for, and forgets the paths upstream did not have. Unchanged files are not downloaded again."
                : "The next request for metadata, and for each file upstream can vouch for, asks upstream whether it changed, and paths upstream did not have are asked for again. Unchanged files are not downloaded again; when upstream is down the cached copies are still served."
            }
            action="Invalidate cache"
            onConfirm={async () => {
              const res = await invalidateCache(r.name);
              setConfirm(undefined);
              setActionDone(`Cache invalidated: ${(res?.proxies ?? []).join(", ") || "no proxies"}.`);
              repo.reload();
            }}
          />
          <ConfirmDialog
            open={confirm === "rebuild"}
            onOpenChange={(o) => {
              if (!o) {
                setConfirm(undefined);
                setCheckContent(false);
              }
            }}
            title={`Rebuild the metadata of ${r.name}?`}
            description={
              r.type === "hosted" ? (
                <span className="flex flex-col gap-3">
                  <span>
                    Runs in the background: entries are added for stored packages the index lacks and dropped for packages that are gone. What clients
                    published with them (tags, descriptions) is kept. Nothing is fetched from upstream.
                  </span>
                  <span className="flex items-start gap-2.5">
                    <Switch id="check-content" checked={checkContent} onCheckedChange={setCheckContent} className="mt-px" />
                    <span className="flex flex-col gap-0.5">
                      <Label htmlFor="check-content">Also check stored content</Label>
                      <span className="text-xs text-muted-foreground">
                        Asks the blob store for every stored file and drops the entries whose content is gone, for example after a restore from backups taken
                        at different times. Takes longer on large repositories; uploads are not held up meanwhile.
                      </span>
                    </span>
                  </span>
                </span>
              ) : (
                "Runs in the background: the metadata derived from the stored upstream copies is derived again on the next request. Nothing is fetched from upstream."
              )
            }
            action="Rebuild metadata"
            onConfirm={async () => {
              const job = await rebuildMetadata(r.name, r.type === "hosted" && checkContent);
              setConfirm(undefined);
              setCheckContent(false);
              setRebuildJob(job?.id);
              const asked = r.type === "hosted" && checkContent;
              setActionDone(
                job?.check_content
                  ? "Rebuild with a content check queued."
                  : asked
                    ? "A rebuild without a content check was already queued; run it again with the check once that one ends."
                    : "Rebuild queued.",
              );
            }}
          />
          {jobOpen && rebuildJob !== undefined && <JobDialog id={rebuildJob} canCancel={false} onClose={() => setJobOpen(false)} />}
          <ConfirmDialog
            open={deleting}
            onOpenChange={setDeleting}
            title={`Delete ${r.name}?`}
            description="Clients that use its URL start to fail. This cannot be undone."
            action="Delete repository"
            typeToConfirm={r.name}
            onConfirm={async () => {
              await deleteRepo(r.name);
              onDeleted();
            }}
          />
        </>
      )}
    </SideSheet>
  );
}

/** The tabs of a repository: proxy and hosted have a whitelist and cleanup, a group its members. */
function Sections({
  r,
  all,
  canEdit,
  picked,
  onPick,
  onDirty,
  repo,
  reloadAll,
}: {
  r: Repository;
  all: Repository[];
  canEdit: boolean;
  picked: string;
  onPick: (tab: string) => void;
  onDirty: (dirty: boolean) => void;
  repo: { setData: (r: Repository) => void; reload: () => void };
  reloadAll: () => void;
}) {
  const { can } = useSession();
  // The policy list needs repositories:read, which a repository-level viewer may lack.
  const cleanup = r.type !== "group" && can("repositories:read");
  const tabs = [
    "overview",
    ...(r.type === "group" ? ["members"] : []),
    "settings",
    ...(r.type === "group" || !hasPolicy(r.format) ? [] : ["whitelist"]),
    ...(cleanup ? ["cleanup"] : []),
  ];
  const tab = tabs.includes(picked) ? picked : "overview";
  const saved = (next: Repository) => {
    repo.setData(next);
    reloadAll();
  };
  return (
    // A tab's head is on the ground of the cells under it, not on the sheet's.
    <Tabs value={tab} onValueChange={onPick} className="flex-1 gap-0 [&_[data-slot=tab-head]]:bg-(--panel,var(--sidebar))">
      {/* The sheet's head already rules the strip above. */}
      <TabsList variant="line" className={cn(pageTabs, "border-t-0")} aria-label="Repository sections">
        {tabs.map((t) => (
          <TabsTrigger key={t} value={t} className="capitalize">
            {t}
          </TabsTrigger>
        ))}
      </TabsList>
      <TabsContent value="overview" className={tabBody}>
        <TabHead title="Overview">How clients use this repository and how it is configured</TabHead>
        <OverviewTab repo={r} all={all} />
      </TabsContent>
      {r.type === "group" && (
        <TabsContent value="members" className={tabBody}>
          <TabHead title="Members">Repositories of the same format, in lookup order · the first member that has a file serves it</TabHead>
          <MembersTab repo={r} all={all} canEdit={canEdit} onSaved={saved} onDirty={onDirty} />
        </TabsContent>
      )}
      <TabsContent value="settings" className={tabBody}>
        <TabHead title="Settings">{r.type === "group" ? "A group has no upstream, storage or policy of its own" : "What can be changed after creation · saving is recorded in the audit log"}</TabHead>
        <SettingsTab repo={r} canEdit={canEdit} onSaved={saved} onDirty={onDirty} onReload={repo.reload} />
      </TabsContent>
      {r.type !== "group" && (
        <TabsContent value="whitelist" className={tabBody}>
          <TabHead title="Whitelist">When on, only packages that match an entry are served</TabHead>
          {/* Reload: the repository's whitelist_enabled changes, and Settings saves send it back. */}
          <WhitelistTab repo={r} canEdit={can("policy:edit")} onSaved={repo.reload} />
        </TabsContent>
      )}
      {cleanup && (
        <TabsContent value="cleanup" className={tabBody}>
          <TabHead title="Cleanup">The cleanup policies attached to this repository and the last cleanup run</TabHead>
          <CleanupTab repo={r} canEdit={can("repositories:edit")} canTasks={can("tasks:read")} />
        </TabsContent>
      )}
    </Tabs>
  );
}

import { ShieldPlus } from "lucide-react";
import { useEffect, useState, type ReactNode } from "react";
import { getComponent } from "@/api/endpoints";
import type { Repository, TreeNode } from "@/api/types";
import { useSession } from "@/auth/session";
import { gate } from "@/components/gate";
import { Blank, Cell, Cells, Facts, figure, pageTabs, rowLink, tabBody } from "@/components/panel";
import { StatusBadge } from "@/components/StatusBadge";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { Advisories, type PackageAdvisory } from "@/features/components/ComponentPage";
import { ImageScanPanel } from "@/features/components/ImageScanPanel";
import { decisionView, newestAllowed } from "@/features/components/model";
import { WhyPanel } from "@/features/components/WhyPanel";
import { AddException } from "@/features/policy/ExceptionDialog";
import { formatLabel, hasPolicy, stateOf, types } from "@/features/repositories/model";
import { SeverityMonths } from "@/features/risk/SeverityMonths";
import { reveal } from "@/lib/reveal";
import { useFetch } from "@/lib/useFetch";
import { cn } from "@/lib/utils";
import { selQuery, type Sel } from "./model";
import { AdvisorySheet } from "./AdvisorySheet";
import { FileCells } from "./FileCells";
import { NodeCells, Pane } from "./NodePane";
import { Children } from "./Tree";

const key = (s: Sel) => JSON.stringify(selQuery(s));
const mono = "font-mono text-xs";

// Two columns from 576px of the detail column's own width: a list, and what belongs to its picked row.
const pair = "@xl:grid-cols-[18rem_minmax(0,1fr)]";
// Overview with its list (spec 066): in two columns from lg up the row is as tall as the tab, and the list's rows scroll in it.
// Never under 31rem, the chart and 16rem of list: in a shorter window the tab scrolls.
const bounded = "lg:@xl:min-h-[31rem] lg:@xl:grid-rows-[minmax(0,1fr)]";
// The files of a version: wider once the details beside them keep the room their head needs (spec 070).
const files = "@xl:grid-cols-[18rem_minmax(0,1fr)] @3xl:grid-cols-[22rem_minmax(0,1fr)]";

/**
 * The detail column of a package's node (spec 068): the band, then Overview,
 * Versions and Files, each in columns. Keyed by the package: another version
 * or file of it keeps the component and reloads only that node's facts. The
 * tabs do not wait for the component, so a file's facts never hang on it.
 */
export function ComponentTabs({
  repo,
  info,
  sel,
  tab,
  onPick,
  onTab,
  onGone,
  onChanged,
}: {
  repo: string;
  /** The repository being browsed, once loaded. */
  info?: Repository;
  sel: Sel;
  tab: string;
  onPick: (s: Sel, tab?: string) => void;
  onTab: (tab: string) => void;
  onGone: () => void;
  /** After an exception was saved: what is shown is reloaded (spec 071). */
  onChanged: () => void;
}) {
  const { can } = useSession();
  const view = useFetch(() => getComponent(repo, sel.namespace, sel.name), []);
  const c = view.data;
  const versions = c?.versions ?? [];
  const docker = c?.format === "docker";
  // Docker findings come from image scans; raw files have no policy.
  const advisories = !!c && !docker && hasPolicy(c.format);
  const canEditPolicy = can("policy:edit");
  // A stored version is checked in the repository that holds it (a group member); others in this one.
  const holder = versions.find((v) => v.version === sel.version)?.repository || repo;
  const scan = docker && !!sel.version;
  // "Add exception" opens its form over this screen (spec 071).
  const [excepting, setExcepting] = useState(false);
  // The advisory whose sheet is open (spec 070).
  const [advisory, setAdvisory] = useState<PackageAdvisory>();

  // On Versions with no version picked, the newest stored one is (spec 070): by a click of the tab, or by an
  // address that names it. Its inputs are plain values: `onPick` is a new function at each render.
  const newest = versions[0]?.version;
  useEffect(() => {
    if (tab === "versions" && !sel.version && newest) onPick({ namespace: sel.namespace, name: sel.name, version: newest, path: "" }, "versions");
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [tab, sel.version, newest]);

  const pkg: Sel = { namespace: sel.namespace, name: sel.name, version: "", path: "" };
  const version: Sel = { ...pkg, version: sel.version };
  // What lists a version's files: the tree's own lines, one level of them.
  const parent: TreeNode = { level: "version", label: sel.version, namespace: sel.namespace, name: sel.name, version: sel.version, count: 1 };

  return (
    <Pane
      kind="Component"
      name={
        <button type="button" className={rowLink} onClick={() => onPick(pkg)}>
          {c?.package || sel.name}
        </button>
      }
      action={
        c &&
        canEditPolicy &&
        advisories && (
          <Button variant="outline" size="sm" onClick={() => setExcepting(true)}>
            <ShieldPlus aria-hidden="true" />
            Add exception
          </Button>
        )
      }
    >
      {view.error && (
        <Alert variant="destructive">
          <AlertDescription>{view.error.message}</AlertDescription>
        </Alert>
      )}
      <Tabs value={tab} onValueChange={onTab} className="flex-1 gap-0">
        <TabsList variant="line" className={pageTabs} aria-label="Component sections">
          <TabsTrigger value="overview">Overview</TabsTrigger>
          <TabsTrigger value="versions">Versions</TabsTrigger>
          <TabsTrigger value="files">Files</TabsTrigger>
        </TabsList>

        <TabsContent value="overview" className={tabBody}>
          <Cells grow className={cn(advisories && pair, advisories && bounded)}>
            <Beside>
              <NodeCells
                key={key(pkg)}
                repo={repo}
                sel={pkg}
                title="Information"
                lead={[
                  ["Package", <span className={cn(mono, "break-all")}>{c?.package || sel.name}</span>],
                  ...(c ? ([["Latest allowed", <span className={mono}>{newestAllowed(versions) ?? "none"}</span>]] as [string, ReactNode][]) : []),
                ]}
              />
              <Cell title="Repository" flush>
                <Facts rows={repoFacts(repo, info)} />
              </Cell>
            </Beside>
            {advisories && (
              <div className="flex min-w-0 flex-col gap-px lg:@xl:min-h-0 [&>section]:shrink-0">
                {(c.advisories ?? []).length > 0 && <SeverityMonths advisories={c.advisories ?? []} />}
                <Advisories c={c} fill className="flex-1 border-t-0" onOpen={setAdvisory} />
              </div>
            )}
          </Cells>
        </TabsContent>

        <TabsContent value="versions" className={tabBody}>
          <Cells grow={!scan} className={cn(sel.version && "@xl:grid-cols-[15rem_minmax(0,1fr)]")}>
            <Cell title="Versions" flush>
              {versions.length > 0 ? (
                <Table>
                  <TableHeader>
                    <TableRow>
                      <TableHead>{docker ? "Tag" : "Version"}</TableHead>
                      <TableHead>Decision</TableHead>
                    </TableRow>
                  </TableHeader>
                  <TableBody>
                    {versions.map((v) => (
                      <TableRow
                        key={`${v.repository}\n${v.version}`}
                        ref={v.version === sel.version ? reveal : undefined}
                        aria-selected={v.version === sel.version}
                        className={cn(v.version === sel.version && "bg-(--primary-ink,var(--primary))/10 hover:bg-(--primary-ink,var(--primary))/10")}
                      >
                        <TableCell className={gate(v.action)}>
                          <button type="button" className={cn(figure, rowLink)} onClick={() => onPick({ ...pkg, version: v.version }, "versions")}>
                            {v.version}
                          </button>
                        </TableCell>
                        <TableCell>
                          <StatusBadge {...decisionView(v.action)} />
                        </TableCell>
                      </TableRow>
                    ))}
                  </TableBody>
                </Table>
              ) : (
                <Blank>{c ? `No version of this package is stored in ${repo} yet` : view.error ? "The versions could not be loaded" : "Loading…"}</Blank>
              )}
            </Cell>
            {sel.version && (
              // Side by side from 768px: the version's facts, then its decision.
              <Beside className="@3xl:grid @3xl:grid-cols-[16rem_minmax(0,1fr)]">
                <NodeCells key={key(version)} repo={repo} sel={version} title="Information" lead={[[docker ? "Tag" : "Version", <span className={mono}>{sel.version}</span>]]} />
                {c || view.error ? (
                  <WhyPanel
                    key={`${holder}\n${sel.version}`}
                    title="Status"
                    repository={holder}
                    namespace={sel.namespace}
                    name={sel.name}
                    version={sel.version}
                    versions={versions}
                    canEditPolicy={canEditPolicy}
                    next={false}
                  />
                ) : (
                  // The component names the repository that holds the version (a group's member): the check waits for it.
                  <Cell title="Status">
                    <p className="text-sm text-muted-foreground">Checking {sel.version}…</p>
                  </Cell>
                )}
              </Beside>
            )}
          </Cells>
          {scan && (
            <Cells grow>
              <ImageScanPanel key={`${holder}\n${sel.version}`} repository={holder} image={sel.name} tag={sel.version} />
            </Cells>
          )}
        </TabsContent>

        <TabsContent value="files" className={tabBody}>
          {sel.version ? (
            <Cells grow className={files}>
              <Cell title="Files" note={<span className={mono}>{sel.version}</span>} flush>
                <div className="py-1">
                  <Children key={key(version)} flat repo={repo} filter="" sel={sel} onPick={(s) => onPick(s, "files")} parent={parent} depth={0} />
                </div>
              </Cell>
              {sel.path ? (
                <Beside>
                  <FileCells key={key(sel)} repo={repo} info={info} sel={sel} pkg={c?.package} onGone={onGone} />
                </Beside>
              ) : (
                <Cell>
                  <Blank>Select a file to see its details</Blank>
                </Cell>
              )}
            </Cells>
          ) : (
            <Cells grow>
              <Cell>
                <Blank>Select a version, in the tree or under Versions, to list its files</Blank>
              </Cell>
            </Cells>
          )}
        </TabsContent>
      </Tabs>
      {excepting && c && (
        <AddException
          prefill={{
            // The repository whose decision changes: the member that holds the version, or the newest one.
            repository: versions.find((v) => v.version === sel.version)?.repository ?? versions[0]?.repository ?? repo,
            format: c.format,
            package: c.package,
            versions: sel.version,
          }}
          onClose={() => setExcepting(false)}
          onSaved={onChanged}
        />
      )}
      {advisory && (
        <AdvisorySheet
          a={advisory}
          pkg={c?.package || sel.name}
          versions={versions}
          onPick={(v) => {
            setAdvisory(undefined);
            onPick({ ...pkg, version: v }, "versions");
          }}
          onClose={() => setAdvisory(undefined)}
        />
      )}
    </Pane>
  );
}

/**
 * A column of cells beside a longer one in the same scrolling tab: it stays in
 * view while the other scrolls, once the columns are side by side and the tab
 * is what scrolls (from lg; below, the page does, under the shell's header). The outer
 * box carries the ground to the row's end; nothing here clips, or the inner
 * one would stick to its own box.
 */
function Beside({ className, children }: { className?: string; children: ReactNode }) {
  return (
    <div className="min-w-0 bg-(--panel,var(--sidebar))">
      <div className={cn("flex flex-col gap-px bg-border lg:@xl:sticky lg:@xl:top-0", className)}>{children}</div>
    </div>
  );
}

/** The repository being browsed, in facts. A proxy's upstream is not among them. */
function repoFacts(repo: string, r?: Repository): [string, ReactNode][] {
  if (!r) return [["Name", <span className={mono}>{repo}</span>]];
  const yes = (on?: boolean) => (on ? "On" : "Off");
  return [
    ["Name", <span className={mono}>{r.name}</span>],
    ["Format", formatLabel(r.format)],
    ["Type", types.find((t) => t.key === r.type)?.label ?? r.type],
    ["State", <StatusBadge {...stateOf(r.status)} />],
    ...(r.type === "group"
      ? ([["Members", <span className={cn(mono, "break-words")}>{(r.members ?? []).join(", ") || "none"}</span>]] as [string, ReactNode][])
      : ([["Blob store", <span className={mono}>{r.blob_store || "—"}</span>]] as [string, ReactNode][])),
    ["Whitelist", yes(r.whitelist_enabled)],
    ["Anonymous access", yes(r.anonymous)],
  ];
}

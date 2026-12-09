import { ShieldPlus } from "lucide-react";
import { useMemo, useState, type ReactNode } from "react";
import { Link, useParams, useSearchParams } from "react-router";
import { getComponent } from "@/api/endpoints";
import type { ComponentView } from "@/api/types";
import { useSession } from "@/auth/session";
import { DataTable, type Col } from "@/components/DataTable";
import { gate } from "@/components/gate";
import { ListSearch } from "@/components/ListSearch";
import { PageHeader } from "@/components/PageHeader";
import { Blank, Cell, Cells, figure, pageTabs, Panel, rowLink, tabBody, TabHead } from "@/components/panel";
import { StatusBadge } from "@/components/StatusBadge";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { day } from "@/lib/dates";
import { useFetch } from "@/lib/useFetch";
import { useSearch } from "@/lib/useSearch";
import { cn } from "@/lib/utils";
import { AddException } from "../policy/ExceptionDialog";
import { hasPolicy, repoLink } from "../repositories/model";
import { decisionView, newestAllowed, severityOrder, severityView } from "./model";
import { ImageScanPanel } from "./ImageScanPanel";
import { WhyPanel } from "./WhyPanel";

/** What a frame draws around a component's content: the page's title, or a cell of Browse. */
export type ComponentFrame = (parts: { label: string; description?: ReactNode; actions?: ReactNode; children?: ReactNode }) => ReactNode;

/** S7 Component: the versions a repository holds with their decision and why; the package's advisories. */
export function ComponentPage() {
  const repo = useParams().name!;
  const [params, setParams] = useSearchParams();
  const namespace = params.get("namespace") ?? "";
  const name = params.get("name") ?? "";
  if (!name) {
    return (
      <Alert variant="destructive">
        <AlertDescription>
          No component named. <Link to={repoLink(repo)}>Back to {repo}</Link>
        </AlertDescription>
      </Alert>
    );
  }
  // set changes one query parameter, keeping the coordinate.
  const set = (key: "version" | "tab", value: string) => {
    const p = new URLSearchParams(params);
    if (value) p.set(key, value);
    else p.delete(key);
    setParams(p, { replace: true });
  };
  return (
    // Keyed: a new coordinate starts empty instead of showing the previous one.
    <ComponentBody
      key={`${repo}\n${namespace}\n${name}`}
      repo={repo}
      namespace={namespace}
      name={name}
      version={params.get("version") ?? ""}
      tab={params.get("tab") ?? ""}
      set={set}
      frame={(f) => (
        <>
          <PageHeader
            title={<span className="font-mono break-all">{f.label}</span>}
            crumbs={[{ label: "Repositories", to: "/repositories" }, { label: repo, to: repoLink(repo) }, { label: f.label }]}
            description={f.description}
            actions={f.actions}
          />
          {f.children}
        </>
      )}
    />
  );
}

/**
 * A component's content, for the page and for Browse's detail column (spec
 * 068): `frame` draws the title around it; the picked version and tab are the
 * caller's (the URL on the page, the pane's own state in Browse).
 */
export function ComponentBody({
  repo,
  namespace,
  name,
  version: selected,
  tab: asked,
  set,
  frame,
}: {
  repo: string;
  namespace: string;
  name: string;
  version: string;
  tab: string;
  set: (key: "version" | "tab", value: string) => void;
  frame: ComponentFrame;
}) {
  const { can } = useSession();
  const view = useFetch(() => getComponent(repo, namespace, name), []);
  // "Add exception" opens its form over this page (spec 071); a saved one reloads the decisions shown.
  const [excepting, setExcepting] = useState(false);
  const [rev, setRev] = useState(0);

  if (view.error) {
    // The decision for a version does not depend on the component listing: still show it.
    return frame({
      label: name,
      children: (
        <>
          <Alert variant="destructive">
            <AlertDescription>
              {view.error.message} <Link to={repoLink(repo)}>Back to {repo}</Link>
            </AlertDescription>
          </Alert>
          {selected && (
            <Panel>
              <Cells grow>
                <WhyPanel repository={repo} namespace={namespace} name={name} version={selected} versions={[]} canEditPolicy={can("policy:edit")} />
              </Cells>
            </Panel>
          )}
        </>
      ),
    });
  }
  const c = view.data;
  if (!c) return frame({ label: name, description: "Loading…" });

  const versions = c.versions ?? [];
  const docker = c.format === "docker";
  // Docker findings come from image scans; raw files have no policy.
  const advisories = !docker && hasPolicy(c.format);
  const tab = asked === "advisories" && advisories ? "advisories" : "versions";
  const latest = newestAllowed(versions);
  const canEditPolicy = can("policy:edit");
  // A stored version is checked in the repository that holds it (a group member); others in this one.
  const holder = versions.find((v) => v.version === selected)?.repository || repo;
  // Groups: show which member stores each version.
  const showHolder = versions.some((v) => v.repository !== repo);
  const scan = docker && !!selected;

  return frame({
    label: c.package || name,
    description: (
      <span className="flex flex-wrap items-center gap-x-2 gap-y-1">
        <span>
          {c.format} · repository{" "}
          <Link to={repoLink(c.repository)} className={figure}>
            {c.repository}
          </Link>
        </span>
        <StatusBadge tone={c.whitelist_enabled ? "info" : "neutral"} label={c.whitelist_enabled ? "Whitelist on (default deny)" : "Whitelist off"} />
        <span>
          latest allowed <span className={figure}>{latest ?? "none"}</span> · <span className={figure}>{versions.length}</span> versions stored
        </span>
      </span>
    ),
    actions: canEditPolicy && advisories && (
      <Button variant="outline" size="sm" onClick={() => setExcepting(true)}>
        <ShieldPlus aria-hidden="true" />
        Add exception
      </Button>
    ),
    children: (
      <>
        {excepting && (
          <AddException
            prefill={{
              // The repository whose decision changes: the member that holds the version, or the newest one.
              repository: versions.find((v) => v.version === selected)?.repository ?? versions[0]?.repository ?? repo,
              format: c.format,
              package: c.package,
              versions: selected,
            }}
            onClose={() => setExcepting(false)}
            onSaved={() => {
              view.reload();
              setRev((n) => n + 1);
            }}
          />
        )}
        <Tabs value={tab} onValueChange={(t) => set("tab", t === "versions" ? "" : t)} className="flex-1 gap-0">
        <TabsList variant="line" className={pageTabs} aria-label="Component sections">
          <TabsTrigger value="versions">Versions</TabsTrigger>
          {advisories && <TabsTrigger value="advisories">Advisories ({(c.advisories ?? []).length})</TabsTrigger>}
        </TabsList>
        <TabsContent value="versions" className={tabBody}>
          <TabHead title="Versions">Stored versions, newest first · select one to see why it is allowed or blocked</TabHead>
          {/* Side by side by the panel's own width: Browse's column is narrower than a page. */}
          <Panel className="@container border-t-0">
            <Cells grow={!scan} className="@4xl:grid-cols-[minmax(0,1.2fr)_minmax(0,1fr)]">
              <Cell aria-label="Versions" flush>
                <Table>
                  <TableHeader>
                    <TableRow>
                      <TableHead>{docker ? "Tag" : "Version"}</TableHead>
                      <TableHead>Decision</TableHead>
                      <TableHead>Reason</TableHead>
                      {showHolder && <TableHead>Stored in</TableHead>}
                    </TableRow>
                  </TableHeader>
                  <TableBody>
                    {versions.map((v) => (
                      <TableRow
                        key={`${v.repository}\n${v.version}`}
                        aria-selected={v.version === selected}
                        className={cn(v.version === selected && "bg-(--primary-ink,var(--primary))/10 hover:bg-(--primary-ink,var(--primary))/10")}
                      >
                        <TableCell className={gate(v.action)}>
                          <button
                            type="button"
                            className={cn(figure, rowLink)}
                            onClick={() => set("version", v.version)}
                          >
                            {v.version}
                          </button>
                        </TableCell>
                        <TableCell>
                          <StatusBadge {...decisionView(v.action)} />
                        </TableCell>
                        <TableCell className={cn(figure, "max-w-80 truncate text-muted-foreground")} title={(v.reasons ?? []).join("\n")}>
                          {(v.reasons ?? [])[0] ?? "—"}
                        </TableCell>
                        {showHolder && <TableCell className={cn(figure, "text-muted-foreground")}>{v.repository}</TableCell>}
                      </TableRow>
                    ))}
                  </TableBody>
                </Table>
                {versions.length === 0 && (
                  <Blank>
                    No version of this package is stored in {repo} yet. "Check a version" on the repository overview shows the
                    decision for any version.
                  </Blank>
                )}
              </Cell>
              {selected ? (
                <WhyPanel
                  key={`${holder}\n${selected}\n${rev}`}
                  repository={holder}
                  namespace={namespace}
                  name={name}
                  version={selected}
                  versions={versions}
                  canEditPolicy={canEditPolicy}
                  onExcept={() => setExcepting(true)}
                />
              ) : (
                <Cell>
                  <Blank>Select a version to see how it was evaluated</Blank>
                </Cell>
              )}
            </Cells>
            {scan && (
              <Cells grow>
                <ImageScanPanel key={`${holder}\n${selected}`} repository={holder} image={name} tag={selected} />
              </Cells>
            )}
          </Panel>
        </TabsContent>
        {advisories && (
          <TabsContent value="advisories" className={tabBody}>
            <TabHead title="Advisories">The advisories of this package, from the loaded intel data</TabHead>
            <Advisories c={c} fill />
          </TabsContent>
        )}
      </Tabs>
      </>
    ),
  });
}

export type PackageAdvisory = NonNullable<ComponentView["advisories"]>[number];

const affected = (a: PackageAdvisory) => (a.versions ?? []).join(", ") || "none";
const aliases = (a: PackageAdvisory) => (a.aliases ?? []).join(", ") || "—";

const advisoryColumns: Col<PackageAdvisory>[] = [
  { id: "advisory", label: "Advisory", fixed: true, value: (a) => a.id, className: cn(figure, "font-medium"), cell: (a) => a.id },
  { id: "kind", label: "Kind", value: (a) => a.kind, className: "text-muted-foreground", cell: (a) => a.kind },
  { id: "severity", label: "Severity", value: severityOrder, cell: (a) => <StatusBadge {...severityView(a)} /> },
  { id: "cvss", label: "CVSS", value: (a) => a.cvss, right: true, className: figure, cell: (a) => (a.cvss == null ? "—" : a.cvss.toFixed(1)) },
  { id: "published", label: "Published", value: (a) => a.published, className: cn(figure, "text-muted-foreground"), cell: (a) => day(a.published) },
  { id: "fix", label: "Fix", value: (a) => a.has_fix, cell: (a) => (a.has_fix ? "Available" : "None") },
  { id: "affected", label: "Stored versions affected", className: cn(figure, "max-w-48 truncate"), title: affected, cell: affected },
  { id: "summary", label: "Summary", value: (a) => a.summary, className: "max-w-96 truncate", title: (a) => a.summary, cell: (a) => a.summary },
  { id: "aliases", label: "Aliases", className: cn(figure, "max-w-64 truncate text-muted-foreground"), title: aliases, cell: aliases },
];

/** Browse's columns (spec 070): the ones that sort and compare; the id opens the rest in a sheet. */
const briefColumns = (onOpen: (a: PackageAdvisory) => void): Col<PackageAdvisory>[] => {
  const col = (id: string) => advisoryColumns.find((c) => c.id === id)!;
  return [
    {
      ...col("advisory"),
      cell: (a) => (
        <button type="button" className={rowLink} onClick={() => onOpen(a)}>
          {a.id}
        </button>
      ),
    },
    ...["aliases", "severity", "cvss", "fix", "published", "affected"].map(col),
  ];
};

/**
 * The package's advisories as a list; `className` places it (the page's tab,
 * Browse's column). With `onOpen` it is Browse's shorter list, and an
 * advisory's id calls it; pass a function that stays the same between renders.
 */
export function Advisories({
  c,
  className = "flex-1 border-t-0",
  fill,
  onOpen,
}: {
  c: ComponentView;
  className?: string;
  /** From lg up the foot ends the list's room; in a bounded column the rows scroll between the head and the foot (spec 066). */
  fill?: boolean;
  onOpen?: (a: PackageAdvisory) => void;
}) {
  const columns = useMemo(() => (onOpen ? briefColumns(onOpen) : advisoryColumns), [onOpen]);
  const rows = c.advisories ?? [];
  const found = useSearch(rows, (a) => [a.id, a.summary, a.severity, ...(a.aliases ?? [])]);
  return (
    <DataTable
      aria-label="Advisories"
      fill={fill}
      className={className}
      rows={found.shown}
      columns={columns}
      rowId={(a) => a.id}
      bar={<ListSearch value={found.q} onChange={found.setQ} label="Filter advisories" />}
      resetKey={found.q}
      count={found.count}
      empty={rows.length === 0 ? <Blank>No advisories for this package in the loaded intel data</Blank> : <Blank>Nothing matches the search</Blank>}
    />
  );
}

import { Plus } from "lucide-react";
import { useState } from "react";
import { Link, useSearchParams } from "react-router";
import { listRepos } from "@/api/endpoints";
import type { Repository } from "@/api/types";
import { useSession } from "@/auth/session";
import { CopyButton } from "@/components/CopyButton";
import { DataTable, type Col } from "@/components/DataTable";
import { ListSearch } from "@/components/ListSearch";
import { PageHeader } from "@/components/PageHeader";
import { Blank, figure, Fill, rowLink } from "@/components/panel";
import { StatusBadge } from "@/components/StatusBadge";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Option, SelectBox } from "@/components/SelectBox";
import { useFetch } from "@/lib/useFetch";
import { cn } from "@/lib/utils";
import { CreateSheet } from "./CreateSheet";
import { RepoSheet } from "./RepoSheet";
import { formats, repoUrl, stateOf, states, types } from "./model";

export function ListPage() {
  const { can } = useSession();
  const [params, setParams] = useSearchParams();
  const { data, error, reload } = useFetch(listRepos, []);
  const [creating, setCreating] = useState(false);
  const q = params.get("q") ?? "";
  const format = params.get("format") ?? "";
  const type = params.get("type") ?? "";
  const state = params.get("state") ?? "";
  // The repository whose sheet is open (spec 061): in the URL, so it can be linked to.
  const opened = params.get("repo") ?? "";

  // The list as it is, with that repository's sheet open, or with none.
  function sheet(name?: string) {
    const p = new URLSearchParams(params);
    p.delete("tab");
    if (name) p.set("repo", name);
    else p.delete("repo");
    return p;
  }
  // The row may have changed, or be gone.
  function closeSheet() {
    setParams(sheet(), { replace: true });
    reload();
  }

  // set changes one filter in the URL; the table goes back to its first page (`resetKey`).
  function set(key: string, value: string) {
    const p = new URLSearchParams(params);
    if (value) p.set(key, value);
    else p.delete(key);
    setParams(p, { replace: true });
  }

  const all = data ?? [];
  const rows = all.filter(
    (r) =>
      (!q || r.name.includes(q.toLowerCase())) &&
      (!format || r.format === format) &&
      (!type || r.type === type) &&
      (!state || r.status === state),
  );
  const count = (s: string) => all.filter((r) => !s || r.status === s).length;

  const columns: Col<Repository>[] = [
    {
      id: "name",
      label: "Name",
      fixed: true,
      value: (r) => r.name,
      cell: (r) => (
        <Link to={`?${sheet(r.name)}`} className={cn(figure, rowLink)}>
          {r.name}
        </Link>
      ),
    },
    { id: "format", label: "Format", value: (r) => r.format, cell: (r) => r.format },
    { id: "type", label: "Type", value: (r) => r.type, className: "text-muted-foreground", cell: (r) => r.type },
    { id: "state", label: "State", value: (r) => stateOf(r.status).label, cell: (r) => <StatusBadge {...stateOf(r.status)} /> },
    {
      id: "url",
      label: "URL",
      cell: (r) => (
        <div className="flex items-center gap-2">
          <span className={cn(figure, "text-muted-foreground")}>/repo/{r.name}/</span>
          <CopyButton icon label="Copy URL" text={repoUrl(r.name)} ariaLabel={`Copy URL of ${r.name}`} />
        </div>
      ),
    },
    { id: "blob-store", label: "Blob store", value: (r) => r.blob_store, className: cn(figure, "text-muted-foreground"), cell: (r) => r.blob_store || "—" },
  ];

  return (
    <Fill>
      <PageHeader
        title="Repositories"
        description={data ? `${all.length} repositories · ${count("offline")} offline` : "Loading…"}
      />
      {error && (
        <Alert variant="destructive">
          <AlertDescription>{error.message}</AlertDescription>
        </Alert>
      )}
      {creating && <CreateSheet onClose={() => setCreating(false)} onCreated={reload} />}
      {opened && <RepoSheet key={opened} name={opened} tab={params.get("tab") ?? undefined} onClose={closeSheet} onDeleted={closeSheet} />}

      <DataTable
        fill
        aria-label="Repository list"
        className="flex-1"
        rows={rows}
        columns={columns}
        rowId={(r) => r.name}
        bar={
          <>
            <ListSearch value={q} onChange={(v) => set("q", v)} label="Filter by name" />
            <SelectBox size="sm" aria-label="Format" value={format} onChange={(v) => set("format", v)}>
              <Option value="">All formats</Option>
              {formats.map((f) => (
                <Option key={f.key} value={f.key}>
                  {f.key}
                </Option>
              ))}
            </SelectBox>
            <SelectBox size="sm" aria-label="Type" value={type} onChange={(v) => set("type", v)}>
              <Option value="">All types</Option>
              {types.map((t) => (
                <Option key={t.key} value={t.key}>
                  {t.key}
                </Option>
              ))}
            </SelectBox>
            <SelectBox size="sm" aria-label="State" value={state} onChange={(v) => set("state", v)}>
              <Option value="">All states ({data ? count("") : "–"})</Option>
              {states.map((s) => (
                <Option key={s.key} value={s.key}>
                  {s.label} ({data ? count(s.key) : "–"})
                </Option>
              ))}
            </SelectBox>
          </>
        }
        resetKey={`${q}\n${format}\n${type}\n${state}`}
        count={rows.length ? `1–${rows.length} of ${rows.length}` : "0"}
        action={
          can("repositories:edit") && (
            <Button size="sm" onClick={() => setCreating(true)}>
              <Plus aria-hidden="true" />
              Create repository
            </Button>
          )
        }
        empty={data && <Blank>{all.length ? "No repositories match these filters." : "No repositories yet."}</Blank>}
      />
    </Fill>
  );
}

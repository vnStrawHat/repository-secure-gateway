import { Search } from "lucide-react";
import { Link, useSearchParams } from "react-router";
import { listRepos } from "@/api/endpoints";
import type { Repository } from "@/api/types";
import { DataTable, type Col } from "@/components/DataTable";
import { PageHeader } from "@/components/PageHeader";
import { Blank, figure, Fill, rowLink } from "@/components/panel";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { InputGroup, InputGroupAddon, InputGroupInput } from "@/components/ui/input-group";
import { Option, SelectBox } from "@/components/SelectBox";
import { formats, types } from "@/features/repositories/model";
import { useFetch } from "@/lib/useFetch";
import { countText } from "@/lib/useSearch";
import { cn } from "@/lib/utils";
import { browseLink } from "./model";

const columns: Col<Repository>[] = [
  {
    id: "repository",
    label: "Repository",
    fixed: true,
    value: (r) => r.name,
    cell: (r) => (
      <Link to={browseLink(r.name)} className={cn(figure, rowLink)}>
        {r.name}
      </Link>
    ),
  },
  { id: "format", label: "Format", value: (r) => r.format, cell: (r) => r.format },
  { id: "type", label: "Type", value: (r) => r.type, className: "text-muted-foreground", cell: (r) => r.type },
];

/** Browse step 1: pick one repository (filtered by name, format and type). */
export function RepoPicker() {
  const [params, setParams] = useSearchParams();
  const repos = useFetch(listRepos, []);
  const q = (params.get("q") ?? "").toLowerCase();
  const format = params.get("format") ?? "";
  const type = params.get("type") ?? "";

  function set(key: string, value: string) {
    const p = new URLSearchParams(params);
    if (value) p.set(key, value);
    else p.delete(key);
    setParams(p, { replace: true });
  }

  const rows = (repos.data ?? []).filter(
    (r) => r.name.includes(q) && (!format || r.format === format) && (!type || r.type === type),
  );
  return (
    <Fill>
      <PageHeader title="Browse" description="Pick a repository to walk its stored components as a tree" />
      {repos.error && (
        <Alert variant="destructive">
          <AlertDescription>{repos.error.message}</AlertDescription>
        </Alert>
      )}
      <DataTable
        fill
        aria-label="Repositories"
        className="flex-1"
        rows={rows}
        columns={columns}
        rowId={(r) => r.name}
        resetKey={`${q}\n${format}\n${type}`}
        bar={
          <>
            <InputGroup className="h-7 w-full sm:max-w-56">
              <InputGroupAddon>
                <Search />
              </InputGroupAddon>
              <InputGroupInput
                type="search"
                aria-label="Filter by name"
                placeholder="Filter by name"
                autoFocus
                value={params.get("q") ?? ""}
                onChange={(e) => set("q", e.target.value)}
              />
            </InputGroup>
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
          </>
        }
        count={repos.data ? countText(rows.length, repos.data.length) : undefined}
        empty={repos.data && <Blank>No repository matches these filters</Blank>}
      />
    </Fill>
  );
}

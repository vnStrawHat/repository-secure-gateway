import { FileSearch, Search } from "lucide-react";
import { useState, type FormEvent } from "react";
import { Link, useSearchParams } from "react-router";
import { search } from "@/api/endpoints";
import type { FoundFile, SearchItem } from "@/api/types";
import { DataTable, type Col } from "@/components/DataTable";
import { PageHeader } from "@/components/PageHeader";
import { Blank, Cell, Cells, figure, Fill, Panel, rowLink } from "@/components/panel";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { InputGroup, InputGroupAddon, InputGroupInput } from "@/components/ui/input-group";
import { browseLink } from "@/features/browse/model";
import { componentLink, packageName } from "@/features/components/model";
import { bytes } from "@/lib/bytes";
import { day, stamp } from "@/lib/dates";
import { useFetch } from "@/lib/useFetch";
import { cn } from "@/lib/utils";
import { FacetList } from "./Facets";
import { repoLink } from "@/features/repositories/model";
import { isSha256, minQuery, pageOf, pageSize, rangeText } from "./model";

const columns: Col<SearchItem>[] = [
  {
    id: "name",
    label: "Name",
    fixed: true,
    cell: (x) => (
      <Link to={componentLink(x.repository, x.namespace, x.name, x.version)} className={cn(figure, rowLink)}>
        {packageName(x.format, x.namespace, x.name)}
      </Link>
    ),
  },
  { id: "version", label: "Version", className: figure, cell: (x) => x.version },
  {
    id: "repository",
    label: "Repository",
    cell: (x) => (
      <Link to={repoLink(x.repository)} className={figure}>
        {x.repository}
      </Link>
    ),
  },
  { id: "format", label: "Format", cell: (x) => x.format },
  { id: "stored", label: "Stored", className: cn(figure, "text-muted-foreground"), cell: (x) => day(x.created_at) },
  { id: "downloaded", label: "Last download", className: cn(figure, "text-muted-foreground"), cell: (x) => stamp(x.last_downloaded, "never") },
];

/** S6 Search: stored components across the repositories the caller can see. */
export function SearchPage() {
  const [params, setParams] = useSearchParams();
  const q = params.get("q") ?? "";
  const format = params.get("format") ?? "";
  const repository = params.get("repository") ?? "";
  const page = pageOf(params.get("page"));
  const ready = q.trim().length >= minQuery;
  const res = useFetch(
    () => (ready ? search({ q, format, repository, offset: String((page - 1) * pageSize) }) : Promise.resolve(null)),
    [q, format, repository, page],
  );

  // set changes one parameter; any change but the page goes back to page 1.
  function set(key: string, value: string) {
    const p = new URLSearchParams(params);
    if (value) p.set(key, value);
    else p.delete(key);
    if (key !== "page") p.delete("page");
    setParams(p, key === "q" ? undefined : { replace: true });
  }

  const r = ready && !res.error ? res.data : null;
  const rows = r?.items ?? [];
  const total = r?.total ?? 0;
  const pages = Math.max(1, Math.ceil(total / pageSize));

  return (
    <Fill>
      <PageHeader
        title="Search"
        description="Stored components in every repository you can see · by name (part of it), exact version, or the sha256 of a file"
      />
      {res.error && ready && (
        <Alert variant="destructive">
          <AlertDescription>{res.error.message}</AlertDescription>
        </Alert>
      )}
      <Panel fill>
        <Cells>
          <Cell flush>
            {/* Keyed: the top bar can change q while this page is open. */}
            <SearchForm key={q} initial={q} onSearch={(v) => set("q", v)} />
          </Cell>
        </Cells>
        {r ? (
          <Cells fill className="lg:grid-cols-[14rem_minmax(0,1fr)]">
            <Cell aria-label="Filters" flush fill body="divide-y lg:overflow-y-auto">
              <FacetList title="Format" values={r.facets.format ?? []} active={format} onChange={(v) => set("format", v)} />
              <FacetList
                title="Repository"
                values={r.facets.repository ?? []}
                active={repository}
                onChange={(v) => set("repository", v)}
              />
            </Cell>
            <Cell flush fill>
              {r.file && <FileCard f={r.file} />}
              {isSha256(q) && !r.file && (
                <p className="border-b px-4 py-3 text-sm text-muted-foreground">No stored file has this sha256.</p>
              )}
              <DataTable
                aria-label="Results"
                fill
                inset
                className="flex-1"
                rows={rows}
                columns={columns}
                rowId={(x) => `${x.repository}\n${x.namespace}\n${x.name}\n${x.version}`}
                // The server searches and pages: no sorting, and the pager below is the page's own.
                sort={false}
                pageSize={0}
                count={rangeText(page, rows.length, total)}
                pager={
                  <nav aria-label="Pages" className="flex items-center gap-2">
                    <Button variant="outline" size="sm" disabled={page <= 1} onClick={() => set("page", String(page - 1))}>
                      Previous
                    </Button>
                    <Button variant="outline" size="sm" disabled={page >= pages} onClick={() => set("page", String(page + 1))}>
                      Next
                    </Button>
                  </nav>
                }
                empty={<Blank>Nothing stored matches "{q}".</Blank>}
              />
            </Cell>
          </Cells>
        ) : (
          <Cells grow>
            <Cell>{!ready && <Blank>Type at least {minQuery} characters to search.</Blank>}</Cell>
          </Cells>
        )}
      </Panel>
    </Fill>
  );
}

function SearchForm({ initial, onSearch }: { initial: string; onSearch: (q: string) => void }) {
  const [v, setV] = useState(initial);
  function submit(e: FormEvent) {
    e.preventDefault();
    onSearch(v.trim());
  }
  return (
    <form role="search" onSubmit={submit} className="flex min-h-10 items-center gap-2 px-2 py-1">
      <InputGroup className="h-7 max-w-2xl">
        <InputGroupAddon>
          <Search />
        </InputGroupAddon>
        <InputGroupInput
          type="search"
          aria-label="Search components"
          placeholder="Name, version or sha256"
          autoFocus={!initial}
          value={v}
          onChange={(e) => setV(e.target.value)}
        />
      </InputGroup>
      <Button type="submit" size="sm">
        Search
      </Button>
    </form>
  );
}

/** The file a sha256 query matched (the first one visible to the caller). */
function FileCard({ f }: { f: FoundFile }) {
  const sel = { namespace: f.namespace, name: f.name, version: f.version, path: f.path };
  return (
    <section aria-label="Matching file" className="flex items-start gap-3 border-b px-4 py-3">
      <FileSearch aria-hidden="true" className="mt-0.5 size-4 shrink-0 text-muted-foreground" />
      <div className="flex min-w-0 flex-col gap-1 text-sm">
        <span className="font-medium">File with this sha256</span>
        <span className="font-mono text-xs break-all">{f.path}</span>
        <span className="text-muted-foreground">
          {bytes(f.size)} in{" "}
          <Link to={repoLink(f.repository)} className={figure}>
            {f.repository}
          </Link>
          {f.name && (
            <>
              {" · "}
              <Link to={componentLink(f.repository, f.namespace, f.name, f.version)} className="font-mono text-xs">
                {f.namespace ? `${f.namespace}/` : ""}
                {f.name} {f.version}
              </Link>
            </>
          )}
          {" · "}
          <Link to={browseLink(f.repository, sel)}>Show in Browse</Link>
        </span>
      </div>
    </section>
  );
}

import { Search } from "lucide-react";
import { useState } from "react";
import { useNavigate, useParams, useSearchParams } from "react-router";
import { getNode, getRepo } from "@/api/endpoints";
import { PageHeader } from "@/components/PageHeader";
import { Cell, Cells, Fill, Panel } from "@/components/panel";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { InputGroup, InputGroupAddon, InputGroupInput } from "@/components/ui/input-group";
import { RepoSheet } from "@/features/repositories/RepoSheet";
import { useFetch } from "@/lib/useFetch";
import { hasSel, selOf, selQuery, tabOf, type Sel } from "./model";
import { NodePane } from "./NodePane";
import { RepoPicker } from "./RepoPicker";
import { Tree } from "./Tree";

/** S6b Browse: pick a repository, then walk it as a lazy tree with a detail pane. */
export function BrowsePage() {
  const repo = useParams().repo;
  // Keyed: another repository starts with a fresh tree.
  return repo ? <RepoBrowser key={repo} repo={repo} /> : <RepoPicker />;
}

function RepoBrowser({ repo }: { repo: string }) {
  const [params, setParams] = useSearchParams();
  const info = useFetch(() => getRepo(repo), []);
  const filter = params.get("filter") ?? "";
  const sel = selOf(params);
  const [details, setDetails] = useState(false);
  // Counts the deletes and the saved exceptions: a new one reloads the tree and the detail column.
  const [rev, setRev] = useState(0);
  const navigate = useNavigate();

  // The tab of the detail column: the one picked by hand, else the selection's own (spec 068).
  const tab = tabOf(params.get("tab"), sel);

  // The tree selects without a tab, so the selection's own opens; the detail column keeps the one it is on.
  function select(s: Sel, keep?: string) {
    const p = new URLSearchParams(selQuery(s));
    if (filter) p.set("filter", filter);
    if (keep) p.set("tab", keep);
    setParams(p, { replace: true });
  }

  // After a file was deleted (spec 069): the nearest level above it that still holds something.
  async function gone() {
    const none: Sel = { namespace: "", name: "", version: "", path: "" };
    let next = none;
    for (const s of [{ ...sel, path: "" }, { ...sel, version: "", path: "" }, { ...none, namespace: sel.namespace }]) {
      if (hasSel(s) && (await getNode(repo, selQuery(s)).then(() => true, () => false))) {
        next = s;
        break;
      }
    }
    setRev((n) => n + 1);
    select(next, next.version ? "files" : undefined);
  }

  function setTab(t: string) {
    const p = new URLSearchParams(params);
    p.set("tab", t);
    setParams(p, { replace: true });
  }

  function setFilter(v: string) {
    const p = new URLSearchParams(params);
    if (v) p.set("filter", v);
    else p.delete("filter");
    setParams(p, { replace: true });
  }

  const r = info.data;
  return (
    // As tall as the window (spec 068): the tree and the detail column scroll apart.
    <Fill>
      <PageHeader
        title={<span className="font-mono">{repo}</span>}
        crumbs={[{ label: "Browse", to: "/browse" }, { label: repo }]}
        description={
          r &&
          `${r.format} · ${r.type}${
            r.type === "group" ? " · a group shows the merged content of its members; a version's information names the member that serves it" : ""
          }`
        }
        actions={
          <Button variant="outline" size="sm" onClick={() => setDetails(true)}>
            Repository details
          </Button>
        }
      />
      {details && <RepoSheet name={repo} browse={false} onClose={() => setDetails(false)} onDeleted={() => navigate("/browse")} />}
      {info.error && (
        <Alert variant="destructive">
          <AlertDescription>{info.error.message}</AlertDescription>
        </Alert>
      )}
      <Panel fill>
        <Cells fill className="lg:grid-cols-[22rem_minmax(0,1fr)] xl:grid-cols-[27rem_minmax(0,1fr)]">
          <Cell aria-label="Tree" flush fill>
            <div className="flex min-h-10 items-center border-b bg-muted/30 px-2 py-1">
              <InputGroup className="h-7">
                <InputGroupAddon>
                  <Search />
                </InputGroupAddon>
                <InputGroupInput
                  type="search"
                  aria-label="Filter by name"
                  placeholder="Filter by name"
                  value={filter}
                  onChange={(e) => setFilter(e.target.value)}
                />
              </InputGroup>
            </div>
            {/* Keyed: a new filter, or a delete, reloads the tree from the root. */}
            <Tree key={`${rev}\n${filter}`} repo={repo} filter={filter} sel={sel} onPick={select} />
          </Cell>
          <NodePane key={rev} repo={repo} info={r} sel={sel} tab={tab} onPick={select} onTab={setTab} onGone={gone} onChanged={() => setRev((n) => n + 1)} />
        </Cells>
      </Panel>
    </Fill>
  );
}

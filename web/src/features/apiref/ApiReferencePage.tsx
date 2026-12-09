import { ChevronRight, Search } from "lucide-react";
import { useState } from "react";
import { getOpenAPI } from "@/api/endpoints";
import { tints, type Tone } from "@/components/tones";
import { PageHeader } from "@/components/PageHeader";
import { Blank, Cell, Cells, figure, Panel } from "@/components/panel";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { InputGroup, InputGroupAddon, InputGroupInput } from "@/components/ui/input-group";
import { Table, TableBody, TableCell, TableFrame, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { useFetch } from "@/lib/useFetch";
import { cn } from "@/lib/utils";
import { operations, type Operation } from "./model";

/** S20 API reference: the server's OpenAPI document as a list of operations. */
export function ApiReferencePage() {
  const doc = useFetch(getOpenAPI, []);
  const [q, setQ] = useState("");
  const groups = doc.data ? operations(doc.data) : [];
  const needle = q.trim().toLowerCase();
  const shown = groups
    .map((g) => ({
      ...g,
      ops: g.ops.filter((o) => !needle || `${o.method} ${o.path} ${o.summary}`.toLowerCase().includes(needle)),
    }))
    .filter((g) => g.ops.length > 0);

  return (
    <>
      <PageHeader
        title="API reference"
        description={
          <>
            Every route of the REST API under <span className="font-mono">/api/v1</span> · the raw document:{" "}
            <a href="/api/v1/openapi.json" className="font-mono">
              /api/v1/openapi.json
            </a>
          </>
        }
        actions={
          <InputGroup className="h-7 w-72">
            <InputGroupAddon>
              <Search />
            </InputGroupAddon>
            <InputGroupInput type="search" aria-label="Filter operations" placeholder="Filter by path or summary" value={q} onChange={(e) => setQ(e.target.value)} />
          </InputGroup>
        }
      />
      {doc.error && (
        <Alert variant="destructive">
          <AlertDescription>{doc.error.message}</AlertDescription>
        </Alert>
      )}
      <Panel>
        {shown.map((g) => (
          <Cells key={g.name}>
            <Cell title={<span className="font-mono">{g.name}</span>} note={`${g.ops.length} ${g.ops.length === 1 ? "operation" : "operations"}`} aria-label={g.name} flush>
              <ul className="divide-y">
                {g.ops.map((o) => (
                  <OperationRow key={`${o.method} ${o.path}`} o={o} />
                ))}
              </ul>
            </Cell>
          </Cells>
        ))}
        <Cells grow>
          <Cell flush>{!!doc.data && shown.length === 0 && <Blank>No operation matches "{q}"</Blank>}</Cell>
        </Cells>
      </Panel>
    </>
  );
}

// Reads, creates, changes, removes (spec 057); any other method is neutral.
const methods: Record<string, Tone> = { GET: "info", POST: "positive", PUT: "warning", PATCH: "warning", DELETE: "danger" };

function OperationRow({ o }: { o: Operation }) {
  const [open, setOpen] = useState(false);
  return (
    <li>
      <button type="button" aria-expanded={open} onClick={() => setOpen(!open)} className="flex h-8 w-full items-center gap-3 px-4 text-left hover:bg-muted/50">
        <ChevronRight aria-hidden="true" className={cn("size-4 shrink-0 text-muted-foreground transition-transform", open && "rotate-90")} />
        <Badge variant="outline" className={cn("w-16 font-mono", methods[o.method] && "border-transparent", tints[methods[o.method] ?? "neutral"])}>
          {o.method}
        </Badge>
        <span className={cn(figure, "shrink-0")}>{o.path}</span>
        <span className="min-w-0 truncate text-muted-foreground">{o.summary}</span>
      </button>
      {open && (
        <div className="flex flex-col gap-3 border-t px-4 py-3 pl-11">
          {o.params.length > 0 && (
            <TableFrame className="max-w-3xl">
              <Table aria-label="Parameters">
                <TableHeader>
                  <TableRow>
                    <TableHead>Parameter</TableHead>
                    <TableHead>In</TableHead>
                    <TableHead>Type</TableHead>
                    <TableHead>Required</TableHead>
                    <TableHead>Description</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {o.params.map((p) => (
                    <TableRow key={`${p.in}:${p.name}`}>
                      <TableCell className={figure}>{p.name}</TableCell>
                      <TableCell className="text-muted-foreground">{p.in}</TableCell>
                      <TableCell className={figure}>{p.type || "—"}</TableCell>
                      <TableCell>{p.required ? "yes" : "no"}</TableCell>
                      <TableCell className="py-1 whitespace-normal text-muted-foreground">{p.description}</TableCell>
                    </TableRow>
                  ))}
                </TableBody>
              </Table>
            </TableFrame>
          )}
          {o.request && (
            <p>
              <span className="text-muted-foreground">Request body:</span> <span className="font-mono text-xs">{o.request}</span>
            </p>
          )}
          <dl className="grid grid-cols-[auto_1fr] gap-x-4 gap-y-1">
            {o.responses.map((r) => (
              <div key={r.status} className="contents">
                <dt className="font-mono text-xs leading-5 font-medium">{r.status}</dt>
                <dd className="text-muted-foreground">
                  {r.description}
                  {r.schema && <span className="ml-2 font-mono text-xs text-foreground">{r.schema}</span>}
                </dd>
              </div>
            ))}
          </dl>
        </div>
      )}
    </li>
  );
}

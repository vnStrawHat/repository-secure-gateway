import { Ban, Plus } from "lucide-react";
import { useState } from "react";
import { listTokens, revokeToken } from "@/api/endpoints";
import type { Token } from "@/api/types";
import { RowAction } from "@/components/RowActions";
import { ConfirmDialog } from "@/components/ConfirmDialog";
import { CopyButton } from "@/components/CopyButton";
import { PageHeader } from "@/components/PageHeader";
import { DataTable, type Col } from "@/components/DataTable";
import { ListSearch } from "@/components/ListSearch";
import { Blank, Cell, Cells, figure, Fill, Panel } from "@/components/panel";
import { StatusBadge } from "@/components/StatusBadge";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { day, isPast } from "@/lib/dates";
import { useFetch } from "@/lib/useFetch";
import { useSearch } from "@/lib/useSearch";
import { cn } from "@/lib/utils";
import { CreateTokenSheet } from "./CreateTokenSheet";

const columns: Col<Token>[] = [
  { id: "name", label: "Name", fixed: true, value: (t) => t.name, className: figure, cell: (t) => t.name },
  { id: "hint", label: "Ends with", value: (t) => t.hint, className: cn(figure, "text-muted-foreground"), cell: (t) => <>…{t.hint}</> },
  { id: "created", label: "Created", value: (t) => t.created_at, className: cn(figure, "text-muted-foreground"), cell: (t) => day(t.created_at) },
  {
    id: "expires",
    label: "Expires",
    value: (t) => t.expires_at,
    cell: (t) =>
      t.expires_at === null ? (
        <StatusBadge tone="neutral" label="Never" />
      ) : isPast(t.expires_at) ? (
        <StatusBadge tone="danger" label={`Expired ${day(t.expires_at)}`} />
      ) : (
        <StatusBadge tone="positive" label={day(t.expires_at)} />
      ),
  },
  { id: "last-used", label: "Last used", value: (t) => t.last_used_at, className: cn(figure, "text-muted-foreground"), cell: (t) => day(t.last_used_at, "never") },
];

export function TokensPage() {
  const tokens = useFetch(listTokens, []);
  const found = useSearch(tokens.data, (t) => [t.name, t.hint]);
  const [creating, setCreating] = useState(false);
  const [created, setCreated] = useState<{ name: string; value: string }>();
  const [revoking, setRevoking] = useState<Token>();

  return (
    <Fill>
      <PageHeader
        title="My tokens"
        crumbs={[{ label: "My tokens" }]}
        description="Command-line clients (package managers, build tools, container clients) sign in with a token"
      />

      <Panel fill>
        <Cells fill>
          <Cell title="Tokens" aria-label="Tokens" flush fill>
            {tokens.error && (
              <Alert variant="destructive" className="m-4 w-auto">
                <AlertDescription>{tokens.error.message}</AlertDescription>
              </Alert>
            )}
            {/* The value cannot be fetched again: it stays here until the page is left. */}
            {created && (
              <Alert className="m-4 w-auto gap-2 border-amber-500/50">
                <AlertTitle>Copy the token "{created.name}" now: it is shown only once.</AlertTitle>
                <div className="flex min-w-0 gap-2">
                  <code className="flex-1 overflow-x-auto rounded-md border bg-background px-2.5 py-2 font-mono text-xs">{created.value}</code>
                  <CopyButton text={created.value} ariaLabel="Copy token" className="h-auto" />
                </div>
                <AlertDescription className="text-xs">It has the same access as your account, no more.</AlertDescription>
              </Alert>
            )}
            <DataTable
              fill
              inset
              className="flex-1"
              rows={found.shown}
              columns={columns}
              rowId={(t) => String(t.id)}
              bar={<ListSearch value={found.q} onChange={found.setQ} label="Filter tokens" />}
              resetKey={found.q}
              count={found.count}
              action={
                <Button size="sm" onClick={() => setCreating(true)}>
                  <Plus aria-hidden="true" />
                  Create token
                </Button>
              }
              actions={(t) => (
                <RowAction label="Revoke" tone="danger" onClick={() => setRevoking(t)}>
                  <Ban aria-hidden="true" />
                </RowAction>
              )}
              empty={tokens.data && (tokens.data.length === 0 ? <Blank>No tokens yet</Blank> : <Blank>Nothing matches the search</Blank>)}
            />
          </Cell>
        </Cells>
      </Panel>

      {creating && (
        <CreateTokenSheet
          onClose={() => setCreating(false)}
          onCreated={(t) => {
            setCreated(t);
            tokens.reload();
          }}
        />
      )}
      <ConfirmDialog
        open={!!revoking}
        onOpenChange={(o) => !o && setRevoking(undefined)}
        title={`Revoke ${revoking?.name ?? ""}?`}
        description="Clients that use this token stop working at once. This cannot be undone."
        action="Revoke token"
        onConfirm={async () => {
          await revokeToken(revoking!.id);
          tokens.reload();
        }}
      />
    </Fill>
  );
}

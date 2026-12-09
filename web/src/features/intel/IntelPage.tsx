import { Navigate } from "react-router";
import { listIntelSources } from "@/api/endpoints";
import { useSession } from "@/auth/session";
import { PageHeader } from "@/components/PageHeader";
import { Blank, Cell, Cells, Fill, Panel } from "@/components/panel";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { useFetch } from "@/lib/useFetch";
import { SourceCard } from "./SourceCard";

/** S12 Intel sources: freshness per source × ecosystem, Sync now, Import zip. */
export function IntelPage() {
  const { can } = useSession();
  return can("intel:read") ? <Sources canEdit={can("intel:edit")} /> : <Navigate to="/repositories" replace />;
}

function Sources({ canEdit }: { canEdit: boolean }) {
  const sources = useFetch(listIntelSources, []);
  const rows = sources.data;

  return (
    <Fill>
      <PageHeader
        title="Intel sources"
        description="Vulnerability and malicious-package data loaded into the gateway · requests are checked against this data only, never online"
      />
      {sources.error && (
        <Alert variant="destructive">
          <AlertDescription>
            {sources.error.message}{" "}
            <Button variant="link" size="xs" className="h-auto p-0" onClick={sources.reload}>
              Try again
            </Button>
          </AlertDescription>
        </Alert>
      )}
      {rows && (
        // The sources share the window's height, none under 16rem: one fills it, and many scroll the panel.
        <Panel fill className="lg:overflow-y-auto">
          {rows.map((s) => (
            <Cells key={s.name} fill className="lg:min-h-64">
              <SourceCard source={s} canEdit={canEdit} onChanged={sources.reload} />
            </Cells>
          ))}
          {rows.length === 0 && (
            <Cells grow>
              <Cell>
                <Blank>No intel sources are configured</Blank>
              </Cell>
            </Cells>
          )}
        </Panel>
      )}
    </Fill>
  );
}

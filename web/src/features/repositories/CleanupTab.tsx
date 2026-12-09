import { Eye } from "lucide-react";
import { useState } from "react";
import { Link } from "react-router";
import { listCleanup, listJobs } from "@/api/endpoints";
import type { CleanupPolicy, Repository } from "@/api/types";
import { ActionsHead, RowAction, RowActions } from "@/components/RowActions";
import { Blank, Cell, Cells, figure, Panel } from "@/components/panel";
import { StatusBadge } from "@/components/StatusBadge";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { criteriaText } from "@/features/cleanup/model";
import { PreviewDialog } from "@/features/cleanup/PreviewDialog";
import { JobDialog } from "@/features/tasks/JobDialog";
import { jobStatusView } from "@/features/tasks/model";
import { stamp } from "@/lib/dates";
import { useFetch } from "@/lib/useFetch";
import { cn } from "@/lib/utils";

/** Cleanup of a hosted or proxy repository: the policies attached to it and the last run. Attaching is done on the policy. */
export function CleanupTab({ repo, canEdit, canTasks }: { repo: Repository; canEdit: boolean; canTasks: boolean }) {
  const policies = useFetch(listCleanup, []);
  const lastRun = useFetch(
    () => (canTasks ? listJobs({ task: "cleanup", status: "", before: "", limit: "1" }) : Promise.resolve(null)),
    [canTasks],
  );
  const [previewing, setPreviewing] = useState<CleanupPolicy>();
  const [jobId, setJobId] = useState<number>();
  const attached = (policies.data ?? []).filter((p) => p.repositories.includes(repo.name));
  const job = lastRun.data?.[0];
  const [did, at] = !job
    ? []
    : job.finished_at
      ? ["Finished", stamp(job.finished_at)]
      : job.started_at
        ? ["Started", stamp(job.started_at)]
        : ["Queued for", stamp(job.run_at)];

  return (
    <>
      <Panel className="border-t-0">
        <Cells grow={!canTasks}>
          <Cell
            aria-label="Cleanup policies"
            title="Cleanup policies"
            action={
              <Button variant="ghost" size="xs" nativeButton={false} render={<Link to="/cleanup" />}>
                {canEdit ? "Attach or change policies" : "All cleanup policies"}
              </Button>
            }
            flush
          >
            {policies.error && (
              <Alert variant="destructive" className="m-4 w-auto">
                <AlertDescription>{policies.error.message}</AlertDescription>
              </Alert>
            )}
            {attached.length > 0 && (
              <Table>
                <TableHeader>
                  <TableRow>
                    <TableHead>Policy</TableHead>
                    <TableHead>Removes components</TableHead>
                    <ActionsHead />
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {attached.map((p) => (
                    <TableRow key={p.name}>
                      <TableCell className={cn(figure, "font-medium")}>{p.name}</TableCell>
                      <TableCell className="whitespace-normal">{criteriaText(p)}</TableCell>
                      <RowActions>
                        <RowAction label="Preview" tone="run" onClick={() => setPreviewing(p)}>
                          <Eye aria-hidden="true" />
                        </RowAction>
                      </RowActions>
                    </TableRow>
                  ))}
                </TableBody>
              </Table>
            )}
            {policies.data !== undefined && attached.length === 0 && (
              <Blank>No cleanup policy is attached: nothing is removed from this repository automatically</Blank>
            )}
          </Cell>
        </Cells>
        {canTasks && (
          <Cells grow>
            <Cell
              aria-label="Last cleanup run"
              title="Last cleanup run"
              action={
                <Button variant="ghost" size="xs" nativeButton={false} render={<Link to="/tasks" />}>
                  Tasks
                </Button>
              }
            >
              {lastRun.error && <p className="text-sm text-destructive">{lastRun.error.message}</p>}
              {lastRun.data !== undefined && !job && <p className="text-sm text-muted-foreground">The cleanup task has not run yet</p>}
              {job && (
                <div className="flex flex-wrap items-center gap-3 text-sm">
                  <StatusBadge {...jobStatusView(job.status)} />
                  <span className="text-muted-foreground">
                    {did} <span className={figure}>{at}</span>
                  </span>
                  <Button variant="outline" size="xs" onClick={() => setJobId(job.id)}>
                    View log
                  </Button>
                </div>
              )}
              <p className="text-xs text-muted-foreground">One run cleans every repository with attached policies; its log has the counts per repository.</p>
            </Cell>
          </Cells>
        )}
      </Panel>

      {previewing && <PreviewDialog policy={previewing} repository={repo.name} onClose={() => setPreviewing(undefined)} />}
      {jobId !== undefined && <JobDialog id={jobId} canCancel={false} onClose={() => setJobId(undefined)} />}
    </>
  );
}
